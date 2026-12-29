package app.strata.android;

import android.Manifest;
import android.app.Activity;
import android.app.KeyguardManager;
import android.content.*;
import android.content.pm.PackageManager;
import android.graphics.Color;
import android.net.Uri;
import android.os.*;
import android.view.*;
import android.view.inputmethod.EditorInfo;
import android.view.inputmethod.InputConnection;
import android.webkit.*;
import android.widget.TextView;
import app.strata.core.Api;
import app.strata.core.Node;
import app.strata.core.Profiles;
import java.io.*;
import java.util.*;

/**
 * Shows the screens in assets/ui. The web view is a drawing surface only: every request is answered from the app's
 * own files or refused, the page's own policy forbids network access, and what it can ask for is listed in Api.
 */
public final class MainActivity extends Activity implements Api.Platform {
    static final String CALENDAR = "app.strata.CALENDAR";
    private static final String HOME = "https://strata.invalid/";
    private static final int MIC = 1, CAMERA = 2, RECORD = 3, PICK = 4, SAVE = 5, UNLOCK = 6, NEARBY = 7, FIRST = 8;
    private static final int OVER_LOCK = WindowManager.LayoutParams.FLAG_SHOW_WHEN_LOCKED | WindowManager.LayoutParams.FLAG_TURN_SCREEN_ON;
    private static final String[] ICONS = {"geode", "pebble", "overlap"};

    private final Handler main = new Handler(Looper.getMainLooper());
    private WebView web;
    private NodeService service;
    private Profiles profiles;
    private Node savingFrom;
    private Api api;
    private boolean loaded;
    private Runnable afterMic;
    private String invite, saving;
    private boolean calendar;
    private WalletPage vault;
    private Runnable unlocked;
    private Api.Refused notUnlocked;
    private ValueCallback<Uri[]> picking;

    @Override protected void onCreate(Bundle b) {
        super.onCreate(b);
        getWindow().addFlags(WindowManager.LayoutParams.FLAG_SECURE);
        bars(0xFF3A1022, false);
        NodeService.screen = this;
        takeInvite(getIntent());
        startService(new Intent(this, NodeService.class));
        waitForService();
    }

    @Override protected void onNewIntent(Intent i) {
        super.onNewIntent(i);
        takeInvite(i);
        lockRules();
        openInvite();
    }

    private void takeInvite(Intent i) {
        if (i != null && Intent.ACTION_VIEW.equals(i.getAction()) && i.getDataString() != null) invite = i.getDataString();
        else if (i != null && CALENDAR.equals(i.getAction())) calendar = true;
    }

    /** Only shows the "Add ...?" question; nothing is added without a tap. */
    private void openInvite() {
        if (!loaded || locked()) return;
        if (calendar) { calendar = false; web.evaluateJavascript("app.calendar()", null); }
        if (invite == null) return;
        web.evaluateJavascript("app.open(" + Api.string(invite) + ")", null);
        invite = null;
    }

    private void waitForService() {
        service = NodeService.instance;
        if (service == null) {
            main.postDelayed(new Runnable() { public void run() { waitForService(); } }, 50);
            return;
        }
        if (service.profiles == null || service.audio == null) {
            TextView t = new TextView(this);
            t.setText("Strata could not start.\n\n" + service.error);
            t.setTextColor(Color.WHITE);
            t.setTextSize(18);
            t.setPadding(60, 120, 60, 60);
            setContentView(t);
            return;
        }
        profiles = service.profiles;
        api = new Api(profiles, this);
        lockRules();
        buildWeb();
    }

    private void buildWeb() {
        web = new WebView(this) {
            @Override public InputConnection onCreateInputConnection(EditorInfo e) {
                InputConnection c = super.onCreateInputConnection(e);
                e.imeOptions |= 0x1000000;  // IME_FLAG_NO_PERSONALIZED_LEARNING (API 26): ask the keyboard to forget
                return c;
            }
        };
        web.setBackgroundColor(0xFF3A1022);
        web.setOverScrollMode(View.OVER_SCROLL_NEVER);
        WebSettings s = web.getSettings();
        s.setJavaScriptEnabled(true);
        s.setAllowFileAccess(false);
        s.setAllowContentAccess(false);
        s.setGeolocationEnabled(false);
        s.setSaveFormData(false);
        s.setCacheMode(WebSettings.LOAD_NO_CACHE);
        s.setMediaPlaybackRequiresUserGesture(false);
        web.addJavascriptInterface(new Bridge(), "Native");
        web.setWebViewClient(new WebViewClient() {
            @Override public WebResourceResponse shouldInterceptRequest(WebView v, WebResourceRequest r) { return serve(r.getUrl().toString()); }
            @Override public boolean shouldOverrideUrlLoading(WebView v, String url) { return true; }  // the page never goes anywhere
            @Override public void onPageFinished(WebView v, String url) { loaded = true; openInvite(); }
        });
        web.setWebChromeClient(new WebChromeClient() {
            @Override public void onPermissionRequest(PermissionRequest r) {
                String[] what = r.getResources();
                String needs = what.length != 1 || !r.getOrigin().toString().equals(HOME) ? null
                        : what[0].equals(PermissionRequest.RESOURCE_VIDEO_CAPTURE) ? Manifest.permission.CAMERA
                        : what[0].equals(PermissionRequest.RESOURCE_AUDIO_CAPTURE) ? Manifest.permission.RECORD_AUDIO : null;
                if (needs != null && allowed(needs)) r.grant(what); else r.deny();
            }
            @Override public boolean onShowFileChooser(WebView v, ValueCallback<Uri[]> result, FileChooserParams p) {
                if (picking != null) picking.onReceiveValue(null);
                picking = result;
                boolean pictures = p.getAcceptTypes().length > 0 && p.getAcceptTypes()[0].equals("image/*");
                Intent i = new Intent(Intent.ACTION_GET_CONTENT).addCategory(Intent.CATEGORY_OPENABLE).setType(pictures ? "image/*" : "*/*")
                        .putExtra(Intent.EXTRA_ALLOW_MULTIPLE, p.getMode() == FileChooserParams.MODE_OPEN_MULTIPLE);
                try { startActivityForResult(i, PICK); }
                catch (ActivityNotFoundException e) { picking = null; result.onReceiveValue(null); say("There is no app on this phone to choose files with."); }
                return true;
            }
        });
        setContentView(web);
        web.loadUrl(HOME + "index.html");
    }

    @Override protected void onActivityResult(int code, int result, Intent data) {
        if (code == UNLOCK) {
            Runnable yes = unlocked;
            Api.Refused no = notUnlocked;
            unlocked = null;
            notUnlocked = null;
            if (result == RESULT_OK && yes != null) new Thread(yes, "strata-unlocked").start();
            else if (no != null) no.because("Not confirmed, so nothing was done.");
        } else if (code == PICK && picking != null) {
            List<Uri> chosen = new ArrayList<Uri>();
            if (result == RESULT_OK && data != null) {
                if (data.getClipData() != null) for (int i = 0; i < data.getClipData().getItemCount(); i++) chosen.add(data.getClipData().getItemAt(i).getUri());
                else if (data.getData() != null) chosen.add(data.getData());
            }
            // Only shared content: a rogue picker must not be able to point us at our own private files.
            for (Iterator<Uri> i = chosen.iterator(); i.hasNext(); ) { Uri u = i.next(); if (u == null || !"content".equals(u.getScheme())) i.remove(); }
            picking.onReceiveValue(chosen.isEmpty() ? null : chosen.toArray(new Uri[0]));
            picking = null;
        } else if (code == SAVE) {
            final String blob = saving;
            final Node node = savingFrom;
            saving = null;
            final Uri to = result == RESULT_OK && data != null ? data.getData() : null;
            if (blob == null || to == null) return;
            new Thread(new Runnable() { public void run() {
                boolean ok = false;
                try (InputStream in = node.openFile(blob); OutputStream out = getContentResolver().openOutputStream(to)) {
                    byte[] b = new byte[Node.PIECE];
                    for (int n; (n = in.read(b)) > 0; ) out.write(b, 0, n);
                    ok = true;
                } catch (Exception e) { android.util.Log.w("Strata", "save failed", e); }
                final String text = ok ? "Saved" : "It could not be saved there. Try another place.";
                main.post(new Runnable() { public void run() { say(text); } });
            } }, "strata-save").start();
        }
    }

    /** From anywhere. */
    static void tell(final String text) {
        final MainActivity m = NodeService.screen;
        if (m != null) m.main.post(new Runnable() { public void run() { m.say(text); } });
    }

    public void install(String path) { Installer.install(this, path, false); }

    private void say(String text) { if (loaded) web.evaluateJavascript("app.say(" + Api.string(text) + ")", null); }
    private boolean allowed(String permission) { return checkSelfPermission(permission) == PackageManager.PERMISSION_GRANTED; }

    private WebResourceResponse serve(String url) {
        if (url.startsWith("blob:") || url.startsWith("data:")) return null;  // made by the page itself; no network is involved
        if (url.startsWith(HOME + "blob/") || url.startsWith(HOME + "face/") || url.startsWith(HOME + "thumb/")) {
            Api.Picture p = api.picture(url.substring(HOME.length()));
            if (p != null) return new WebResourceResponse(p.type, null, p.data);
        }
        if (url.startsWith(HOME)) {
            String name = url.substring(HOME.length());
            String type = name.endsWith(".html") ? "text/html" : name.endsWith(".css") ? "text/css" : name.endsWith(".js") ? "text/javascript"
                    : name.endsWith(".svg") ? "image/svg+xml" : name.endsWith(".woff2") ? "font/woff2" : null;
            if (type != null && name.matches("[a-z0-9.-]+")) {
                try {
                    return new WebResourceResponse(type, type.startsWith("font") ? null : "utf-8", getAssets().open("ui/" + name));
                } catch (IOException e) { /* refused below */ }
            }
        }
        return new WebResourceResponse("text/plain", "utf-8", 404, "Not found", new HashMap<String, String>(), new ByteArrayInputStream(new byte[0]));
    }

    private final class Bridge {
        @JavascriptInterface public String call(String method, String a, String b) { return api.call(method, a, b); }
    }

    // ---- keeping the screen current ----

    void refresh() {
        lockRules();
        if (loaded) web.evaluateJavascript("app.changed()", null);
        askFirst();
    }

    /** Once, after the welcome screen: the Bluetooth backup is on by default, and Android 13 wants to be asked about notifications. */
    private void askFirst() {
        if (!loaded || profiles == null || NodeService.visible != this || locked() || profiles.current().node.name().isEmpty()) return;
        android.content.SharedPreferences asked = getSharedPreferences("asked", MODE_PRIVATE);
        if (asked.getBoolean("nearby", false)) return;
        asked.edit().putBoolean("nearby", true).apply();
        java.util.List<String> want = new java.util.ArrayList<String>();
        if (!Radio.allowed(this) && profiles.meshWanted()) want.addAll(java.util.Arrays.asList(Radio.permissions()));
        if (Build.VERSION.SDK_INT >= 33 && !allowed("android.permission.POST_NOTIFICATIONS")) want.add("android.permission.POST_NOTIFICATIONS");
        if (!want.isEmpty()) requestPermissions(want.toArray(new String[0]), FIRST);
    }

    public void askBluetooth() {
        main.post(new Runnable() { public void run() {
            if (!Radio.allowed(MainActivity.this)) requestPermissions(Radio.permissions(), NEARBY);
            else if (profiles.radioState().equals("off")) try { startActivity(new Intent(android.bluetooth.BluetoothAdapter.ACTION_REQUEST_ENABLE)); } catch (RuntimeException e) { say("Switch Bluetooth on in your phone's settings."); }
        } });
    }

    /** Only a call may appear over the lock screen; Api hands out nothing else while the phone is locked. */
    private void lockRules() {
        if (profiles != null && profiles.call() != null) getWindow().addFlags(OVER_LOCK); else getWindow().clearFlags(OVER_LOCK);
    }

    @Override protected void onResume() {
        super.onResume();
        NodeService.visible = this;
        if (service != null) service.clearNews();
        if (service != null && service.radio != null) service.radio.recheck();
        if (web != null) web.onResume();
        refresh();
        openInvite();
    }

    @Override protected void onPause() {
        NodeService.visible = null;
        NodeService.left = android.os.SystemClock.elapsedRealtime();
        super.onPause();
    }

    @Override protected void onStop() {
        if (web != null) web.onPause();
        super.onStop();
    }

    @Override public void onWindowFocusChanged(boolean focus) {
        super.onWindowFocusChanged(focus);
        if (focus) refresh();  // for example just after unlocking
    }

    @Override protected void onDestroy() {
        if (NodeService.screen == this) NodeService.screen = null;
        main.removeCallbacksAndMessages(null);
        if (web != null) web.destroy();
        if (vault != null) vault.close();
        super.onDestroy();
    }

    @Override public void onBackPressed() {
        if (!loaded) { moveTaskToBack(true); return; }
        web.evaluateJavascript("app.back()", new ValueCallback<String>() {
            public void onReceiveValue(String handled) { if (!"true".equals(handled)) moveTaskToBack(true); }
        });
    }

    // ---- Api.Platform (called on the web view's thread) ----

    public boolean locked() { return ((KeyguardManager) getSystemService(KEYGUARD_SERVICE)).isKeyguardLocked(); }
    public byte[] tune(String name) throws IOException {
        int id = getResources().getIdentifier(name.replace('-', '_'), "raw", getPackageName());
        if (id == 0) throw new IOException("no such sound");
        try (InputStream in = getResources().openRawResource(id)) {
            ByteArrayOutputStream out = new ByteArrayOutputStream();
            byte[] b = new byte[16384];
            for (int n; (n = in.read(b)) > 0; ) out.write(b, 0, n);
            return out.toByteArray();
        }
    }

    public boolean muted() { return service.audio.muted; }
    public boolean speaker() { return service.audio.speaker; }
    public void setMuted(boolean on) { service.audio.muted = on; }
    public int level(String fp) { return service.audio.level(fp); }

    public void setSpeaker(final boolean on) {
        service.audio.setSpeaker(on);
        main.post(new Runnable() { public void run() { service.proximity(); } });
    }

    public void share(final String text) {
        main.post(new Runnable() { public void run() {
            startActivity(Intent.createChooser(new Intent(Intent.ACTION_SEND).setType("text/plain").putExtra(Intent.EXTRA_TEXT, text), "Send an invite"));
        } });
    }

    public void shareApp() {
        main.post(new Runnable() { public void run() {
            Intent i = new Intent(Intent.ACTION_SEND).setType("application/vnd.android.package-archive").putExtra(Intent.EXTRA_STREAM, ShareProvider.APP);
            i.setClipData(ClipData.newRawUri("Strata", ShareProvider.APP));
            i.addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION);
            startActivity(Intent.createChooser(i, "Share Strata"));
        } });
    }

    public void copy(final String text) {
        main.post(new Runnable() { public void run() {
            ((ClipboardManager) getSystemService(CLIPBOARD_SERVICE)).setPrimaryClip(ClipData.newPlainText("Strata", text));
        } });
    }

    public void icon(String name) {
        if (!Arrays.asList(ICONS).contains(name)) return;
        PackageManager p = getPackageManager();
        // Turn the new one on first, so there is always one.
        List<String> order = new ArrayList<String>(Arrays.asList(ICONS));
        order.remove(name);
        order.add(0, name);
        for (String i : order) p.setComponentEnabledSetting(new ComponentName(this, "app.strata.icon." + i),
                i.equals(name) ? PackageManager.COMPONENT_ENABLED_STATE_ENABLED : PackageManager.COMPONENT_ENABLED_STATE_DISABLED,
                PackageManager.DONT_KILL_APP);
    }

    public void look(final String background, final boolean light) {
        main.post(new Runnable() { public void run() {
            try { bars(Color.parseColor(background), light); } catch (IllegalArgumentException ignored) { }
        } });
    }

    private void bars(int color, boolean light) {
        Window w = getWindow();
        w.setStatusBarColor(color);
        w.setNavigationBarColor(color);
        w.getDecorView().setBackgroundColor(color);
        if (web != null) web.setBackgroundColor(color);
        w.getDecorView().setSystemUiVisibility(light ? View.SYSTEM_UI_FLAG_LIGHT_STATUS_BAR | 0x10 : 0);  // 0x10: dark navigation icons (API 26)
    }

    // ---- the wallet ----

    public void confirm(final String why, final Runnable yes, final Api.Refused no) {
        main.post(new Runnable() { public void run() {
            Intent ask = ((KeyguardManager) getSystemService(KEYGUARD_SERVICE)).createConfirmDeviceCredentialIntent("Strata", why);
            if (ask == null) { no.because("Set a screen lock (PIN, pattern or password) in your phone's settings first. It protects your coins."); return; }
            if (unlocked != null) { no.because("Finish the confirmation that is already open."); return; }
            unlocked = yes;
            notUnlocked = no;
            startActivityForResult(ask, UNLOCK);
        } });
    }

    public void engine(final Profiles.Profile who, final String job, final String op, final String args, final String phrase) {
        main.post(new Runnable() { public void run() {
            if (isDestroyed()) return;
            if (vault != null && vault.owner != who) { vault.close(); vault = null; }
            if (vault == null) vault = new WalletPage(MainActivity.this, who, new WalletPage.Results() {
                public void done(final String job, final String result, final String phrase) {
                    new Thread(new Runnable() { public void run() { api.walletDone(job, result, phrase); } }, "strata-wallet").start();
                }
            });
            vault.run(job, op, args, phrase);
        } });
    }

    public void push(final String script) {
        main.post(new Runnable() { public void run() { if (loaded) web.evaluateJavascript(script, null); } });
    }

    // ---- permissions ----

    public void withMic(final Runnable then) {
        main.post(new Runnable() { public void run() {
            afterMic = new Runnable() { public void run() {
                startService(new Intent(MainActivity.this, NodeService.class));
                // Off the main thread: starting a call touches the network process.
                new Thread(then, "strata-call").start();
            } };
            if (checkSelfPermission(Manifest.permission.RECORD_AUDIO) == PackageManager.PERMISSION_GRANTED) runAfterMic();
            else requestPermissions(new String[]{Manifest.permission.RECORD_AUDIO}, MIC);
        } });
    }

    private void runAfterMic() { Runnable r = afterMic; afterMic = null; if (r != null) r.run(); }

    public void askCamera() {
        main.post(new Runnable() { public void run() {
            if (checkSelfPermission(Manifest.permission.CAMERA) == PackageManager.PERMISSION_GRANTED) camera(true);
            else requestPermissions(new String[]{Manifest.permission.CAMERA}, CAMERA);
        } });
    }

    public void askMic() {
        main.post(new Runnable() { public void run() {
            if (allowed(Manifest.permission.RECORD_AUDIO)) mic(true);
            else requestPermissions(new String[]{Manifest.permission.RECORD_AUDIO}, RECORD);
        } });
    }

    private void mic(boolean ok) { if (loaded) web.evaluateJavascript("app.mic(" + ok + ")", null); }

    public void save(final String blob, final String name, final String mime) {
        final Node from = profiles.current().node;
        main.post(new Runnable() { public void run() {
            saving = blob;
            savingFrom = from;
            try {
                startActivityForResult(new Intent(Intent.ACTION_CREATE_DOCUMENT).addCategory(Intent.CATEGORY_OPENABLE)
                        .setType(mime).putExtra(Intent.EXTRA_TITLE, name), SAVE);
            } catch (ActivityNotFoundException e) { saving = null; say("There is no app on this phone to save files with."); }
        } });
    }

    private void camera(boolean ok) { if (loaded) web.evaluateJavascript("app.camera(" + ok + ")", null); }

    @Override public void onRequestPermissionsResult(int code, String[] p, int[] result) {
        boolean ok = result.length > 0 && result[0] == PackageManager.PERMISSION_GRANTED;
        if (code == NEARBY || code == FIRST) {
            if (service != null && service.radio != null) service.radio.recheck();
            // Android stops asking after two refusals, and then only its settings can change it.
            if (code == NEARBY && !Radio.allowed(this) && !shouldShowRequestPermissionRationale(Radio.permissions()[0])) {
                say(Build.VERSION.SDK_INT >= 31 ? "Allow \"Nearby devices\" for Strata here." : "Allow \"Location\" for Strata here. Android guards Bluetooth with it.");
                startActivity(new Intent(android.provider.Settings.ACTION_APPLICATION_DETAILS_SETTINGS, Uri.fromParts("package", getPackageName(), null)));
            }
            return;
        }
        if (code == CAMERA) camera(ok);
        else if (code == RECORD) mic(ok);
        else if (ok) runAfterMic();
        else {
            afterMic = null;
            say("Strata needs the microphone for calls. You can allow it in your phone's settings.");
        }
    }
}
