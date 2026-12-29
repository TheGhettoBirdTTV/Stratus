package app.strata.core;

import java.io.File;

/**
 * Keeps this app at the newest version. Looking for one, checking it and fetching it is done by the transport
 * (native/net/transport/update.go); putting it in place is done by Android, which insists on the same signature again.
 */
public final class Updates {
    public interface Listener {
        /** Whether a big download is fine now, without anyone asking for it: not over a connection that is paid by the megabyte. */
        boolean plenty();
        /** A new version is here and checked, or, where plenty() was false, can be fetched. path is null in that case. */
        void found(String version, String path);
    }

    private static final long EVERY = 6 * 3600000L, AGAIN = 30 * 60000L;
    private final Profiles profiles;
    private final File dir;
    private final String file, now;
    private final Listener listener;
    private String state = "", version = "", notes = "", path = "", told = "";
    private int percent;
    private long looked, answered;

    Updates(Profiles profiles, String now, String file, File dir, Listener listener) {
        this.profiles = profiles; this.now = now; this.file = file; this.dir = dir; this.listener = listener;
    }

    synchronized String show() {
        return Api.obj("now", now, "state", state, "version", version, "percent", percent, "notes", notes, "checked", answered, "self", true);
    }

    /** wanted: someone asked for it, so it is fetched whatever the connection costs. */
    void look(boolean wanted) {
        boolean fetch = wanted || listener.plenty();
        Node n = profiles.current().node;
        synchronized (this) {
            looked = System.currentTimeMillis();
            if (busy()) return;
            if (!state.equals("ready")) state = "asking";
        }
        if (!n.update(dir.getPath(), file, now, fetch)) lost();
        profiles.changed();
    }

    /** Called every few minutes. */
    public void due() {
        Node n = profiles.current().node;
        synchronized (this) {
            long since = System.currentTimeMillis() - looked;
            if (busy() || !n.ready() || !n.hasNetwork() || since >= 0 && since < (state.equals("failed") ? AGAIN : EVERY)) return;
        }
        look(false);
    }

    private boolean busy() { return state.equals("asking") || state.equals("loading"); }

    /** What the transport found: 0 nothing, 1 something new, 2 on its way, 3 here and checked, 4 failed. */
    public void said(int what, String version, int percent, String notes, String path) {
        boolean fresh = false;
        synchronized (this) {
            if (what == 4) {
                if (!state.equals("ready")) state = "failed";  // that one is still here and checked
            } else if (what >= 0 && what < 4) {
                state = new String[]{"none", "new", "loading", "ready"}[what];
                this.version = version; this.percent = percent; this.notes = notes; this.path = path;
                answered = System.currentTimeMillis();
                String news = state + version;
                fresh = (what == 1 || what == 3) && !news.equals(told);
                if (fresh) told = news;
            }
        }
        if (fresh) listener.found(version, what == 3 ? path : null);
        profiles.changed();
    }

    /** The transport ended, and with it whatever it was fetching. It goes on from there next time. */
    synchronized void lost() { if (busy()) state = "failed"; }

    /** The checked installer, or an explanation why not. */
    public String ready() {
        synchronized (this) { if (!state.equals("ready")) throw new IllegalStateException("There is nothing to install yet."); }
        if (profiles.onCall() != null) throw new IllegalStateException("Finish your call first.");
        return path;
    }
}
