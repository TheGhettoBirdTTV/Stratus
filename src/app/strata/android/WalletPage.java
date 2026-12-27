package app.strata.android;

import android.content.Context;
import android.os.Handler;
import android.os.Looper;
import android.webkit.*;
import app.strata.core.Api;
import app.strata.core.Node;
import app.strata.core.Profiles;
import java.io.ByteArrayInputStream;
import java.io.IOException;
import java.util.*;

/**
 * Runs the wallet engine (assets/vault, built from wallet/) in a web view of its own that is never shown and that the
 * app's screens cannot reach. It can do two things: ask one identity's Node for a web request, and hand back a result.
 */
final class WalletPage {
    interface Results { void done(String job, String result, String phrase); }
    private static final String HOME = "https://vault.invalid/";

    final Profiles.Profile owner;
    private final Handler main = new Handler(Looper.getMainLooper());
    private final Results results;
    private final List<String> waiting = new ArrayList<String>();
    private WebView web;
    private boolean ready;

    /** Main thread only, as for everything here except the bridge. */
    WalletPage(final Context context, Profiles.Profile owner, Results results) {
        this.owner = owner;
        this.results = results;
        web = new WebView(context);
        WebSettings s = web.getSettings();
        s.setJavaScriptEnabled(true);
        s.setAllowFileAccess(false);
        s.setAllowContentAccess(false);
        s.setGeolocationEnabled(false);
        s.setCacheMode(WebSettings.LOAD_NO_CACHE);
        web.addJavascriptInterface(new Bridge(), "Vault");
        web.setWebViewClient(new WebViewClient() {
            @Override public WebResourceResponse shouldInterceptRequest(WebView v, WebResourceRequest r) {
                String url = r.getUrl().toString();
                try {
                    if (url.equals(HOME + "index.html")) return new WebResourceResponse("text/html", "utf-8", context.getAssets().open("vault/index.html"));
                    if (url.equals(HOME + "engine.js")) return new WebResourceResponse("text/javascript", "utf-8", context.getAssets().open("vault/engine.js"));
                } catch (IOException e) { /* refused below */ }
                return new WebResourceResponse("text/plain", "utf-8", 404, "Not found", new HashMap<String, String>(), new ByteArrayInputStream(new byte[0]));
            }
            @Override public boolean shouldOverrideUrlLoading(WebView v, String url) { return true; }
            @Override public void onPageFinished(WebView v, String url) {
                ready = true;
                for (String w : waiting) web.evaluateJavascript(w, null);
                waiting.clear();
            }
        });
        web.loadUrl(HOME + "index.html");
    }

    void run(String job, String op, String args, String phrase) {
        script("vault.run(" + Api.string(job) + "," + Api.string(op) + "," + Api.string(args) + "," + Api.string(phrase) + ")");
    }

    private void script(String s) {
        if (web == null) return;
        if (ready) web.evaluateJavascript(s, null); else waiting.add(s);
    }

    void close() {
        waiting.clear();
        if (web != null) web.destroy();
        web = null;
    }

    private final class Bridge {
        @JavascriptInterface public void http(final String id, String url, String method, String body) {
            owner.node.http(method, url, body == null ? "" : body, new Node.Reply() { public void got(final int status, final String text) {
                main.post(new Runnable() { public void run() { script("vault.answer(" + Api.string(id) + "," + status + "," + Api.string(text) + ")"); } });
            } });
        }
        @JavascriptInterface public void done(String job, String result, String phrase) { results.done(job, result, phrase == null ? "" : phrase); }
    }
}
