package app.strata.core;

import java.io.*;
import java.util.*;
import java.util.concurrent.CopyOnWriteArrayList;
import java.util.concurrent.atomic.AtomicReference;

/**
 * The identities on this phone. Each is a complete, separate person: its own keys, address, contacts, chats, files and
 * transport process. They share only the Tor client and the microphone. All of them stay reachable; one is on screen.
 */
public final class Profiles {
    public static final int MAX = 5;
    /** The identity from before there could be several. Its files stay where they always were. */
    public static final String FIRST = "main";

    /** One identity's keys and storage. */
    public interface Vault extends Identity, Node.Storage {
        /** The wallet's recovery phrase. Both need the user to have unlocked the phone moments ago (Api.Platform.confirm). */
        void putPhrase(String phrase) throws Exception;
        String getPhrase() throws Exception;
        void forgetPhrase() throws Exception;
    }

    public interface Home {
        /** fresh: make its keys. Otherwise they must be there already: never quietly new ones in place of someone's own. */
        Vault open(String id, boolean fresh) throws Exception;
        /** Destroys the keys and everything stored. Throws if something could not be deleted. */
        void erase(String id) throws Exception;
        /** Which identities exist (ids only), or null if that was never stored. Throws if it is there but cannot be read. */
        String loadIndex() throws IOException;
        void saveIndex(String index) throws IOException;
        /** Identities whose removal was begun, the same way. */
        String loadErasing() throws IOException;
        void saveErasing(String ids) throws IOException;
        /** Every identity there are keys for, listed or not. */
        List<String> found();
    }

    public interface Listener {
        void changed();
        void message(Model.Message m);
        void request(String name);
        void callChanged();
        /** News about a task or meeting, for the identity on screen or another. */
        void plan(String news);
        void audio(String peerFp, int seq, byte[] frame);
        /** The Bluetooth radio: switch it on (ending any links it has) or off, send bytes over a link, or end one. */
        void radio(boolean on);
        void radioSend(int link, byte[] data);
        void radioClose(int link);
    }

    public static final class Profile {
        public final String id;
        public final Node node;
        final Tor.Paths paths;
        final Vault vault;
        Profile(String id, Node node, Tor.Paths paths, Vault vault) { this.id = id; this.node = node; this.paths = paths; this.vault = vault; }
    }

    private final Home home;
    private final Listener listener;
    private final List<Profile> all = new CopyOnWriteArrayList<Profile>();
    private final AtomicReference<Node> line = new AtomicReference<Node>();
    private volatile Profile current;
    private String netExe;
    private Tor.Paths paths;
    private Tor tor;

    public Profiles(Home home, Listener listener) { this.home = home; this.listener = listener; }

    public synchronized void start(String netExe, String torExe, Tor.Paths paths, int ownerPid, String torConfig) throws Exception {
        this.netExe = netExe;
        this.paths = paths;
        tor = new Tor(torExe, paths, ownerPid, torConfig);
        String index = home.loadIndex();
        List<String> ids = readIndex(index);  // the current one, then all
        boolean first = index == null && home.found().isEmpty();
        for (String id : ids.subList(1, ids.size())) {
            Profile p = open(id, first);
            if (current == null || p.id.equals(ids.get(0))) current = p;
        }
        try { saveIndex(); } catch (IOException e) { if (index == null) throw e; }
        for (Profile p : all) tor.add(p.paths, p.node);
        // Finish what was interrupted, now that the index is known to be good.
        try { finishErasing(); } catch (Exception e) { /* next time */ }
        tor.start();
    }

    private static final java.util.regex.Pattern NAME = java.util.regex.Pattern.compile("[0-9a-f]{8}|" + FIRST);

    /**
     * A missing index is a first start only if there are no identities either. A damaged one is rebuilt from what is there.
     * Nothing is ever deleted because the index does not mention it: the index itself may be what went wrong.
     */
    private List<String> readIndex(String index) throws IOException {
        List<String> ids = words(index);
        boolean good = ids.size() > 1 && ids.size() <= 1 + MAX && ids.lastIndexOf(ids.get(0)) > 0 && new HashSet<String>(ids).size() == ids.size() - 1;
        for (String id : ids) good &= NAME.matcher(id).matches();
        if (good) return ids;
        List<String> found = new ArrayList<String>(home.found());
        found.removeAll(words(home.loadErasing()));
        if (found.isEmpty() && !ids.isEmpty()) throw new IOException("The list of identities is damaged.");
        if (found.size() > MAX) throw new IOException("The list of identities is damaged, and there are more of them than there can be.");
        if (found.isEmpty()) found.add(FIRST);
        found.add(0, found.contains(FIRST) ? FIRST : found.get(0));
        return found;
    }

    private static List<String> words(String s) { return s == null || s.trim().isEmpty() ? new ArrayList<String>() : new ArrayList<String>(Arrays.asList(s.trim().split("\\s+"))); }

    /** Deletes every identity whose removal was begun and that is out of the index. What fails is tried again next time. */
    private void finishErasing() throws Exception {
        List<String> begun = words(home.loadErasing()), left = new ArrayList<String>();
        if (begun.isEmpty()) return;
        Exception failed = null;
        for (String id : begun) {
            boolean used = !NAME.matcher(id).matches();
            for (Profile p : all) used |= p.id.equals(id);
            if (used) continue;  // the removal never got as far as the index
            try { home.erase(id); (id.equals(FIRST) ? paths : paths.of(id)).erase(); } catch (Exception e) { failed = e; left.add(id); }
        }
        home.saveErasing(join(left));
        if (failed != null) throw failed;
    }

    private static String join(List<String> l) { StringBuilder s = new StringBuilder(); for (String x : l) s.append(s.length() == 0 ? "" : "\n").append(x); return s.toString(); }

    public synchronized void stop() {
        if (tor != null) tor.stop();
        for (Profile p : all) p.node.stop();
    }

    private Profile open(String id, boolean fresh) throws Exception {
        Vault v = home.open(id, fresh);
        final Node[] self = new Node[1];
        Node n = new Node(v, v, new Node.Listener() {
            public void changed() { listener.changed(); }
            public void message(Model.Message m) { listener.message(m); }
            public void request(String name) { listener.request(name); }
            public void callChanged() { listener.callChanged(); }
            public void plan(String news) { listener.plan(news); }
            public void update(int what, String version, int percent, String notes, String path) { if (updates != null) updates.said(what, version, percent, notes, path); }
            public void updateLost() { if (updates != null) updates.lost(); }
            public void radio(int link, byte[] data) {
                if (current == null || current.node != self[0]) return;
                if (data.length == 0) listener.radioClose(link); else listener.radioSend(link, data);
            }
            public void radioReset() { if (current != null && current.node == self[0]) listener.radio(true); }
            public void audio(String fp, int seq, byte[] f) { if (line.get() == self[0]) listener.audio(fp, seq, f); }
        });
        self[0] = n;
        n.shareLine(line);
        Profile p = new Profile(id, n, id.equals(FIRST) ? paths : paths.of(id), v);
        n.start(netExe, p.paths);
        all.add(p);
        return p;
    }

    /** Takes back an identity that was just opened and could not be recorded. */
    private void undo(Profile p) {
        all.remove(p);
        tor.remove(p.paths);
        p.node.stop();
        try { home.erase(p.id); p.paths.erase(); } catch (Exception e) { /* empty, and in no list */ }
    }

    private void saveIndex() throws IOException {
        List<String> l = new ArrayList<String>();
        l.add(current.id);
        for (Profile p : all) l.add(p.id);
        home.saveIndex(join(l));
    }

    public List<Profile> all() { return new ArrayList<Profile>(all); }
    public Profile current() { return current; }

    private Profile find(String id) {
        for (Profile p : all) if (p.id.equals(id)) return p;
        throw new IllegalArgumentException("That identity is gone.");
    }

    public void switchTo(String id) {
        synchronized (this) {
            Profile was = current;
            current = find(id);
            try { saveIndex(); } catch (IOException e) { current = was; throw new Node.Unsaved(e); }
            moveMesh();
        }
        listener.changed();
    }

    /** Creates another identity and switches to it. */
    public Profile add(String name) {
        Profile p;
        synchronized (this) {
            if (name.trim().isEmpty()) throw new IllegalArgumentException("Give it a name first.");
            if (all.size() >= MAX) throw new IllegalArgumentException("You can have " + MAX + " identities on one phone.");
            Profile was = current;
            try { p = open(Crypto.hex(Crypto.random(4)), true); }
            catch (Exception e) { throw new IllegalStateException("That identity could not be created."); }
            tor.add(p.paths, p.node);
            current = p;
            try { p.node.setName(name); saveIndex(); }
            catch (Exception e) {
                current = was;
                undo(p);
                throw new IllegalStateException("That identity could not be saved, so it was not created. This phone may be full.");
            }
            p.node.reloadTor();
            moveMesh();
        }
        listener.changed();
        return p;
    }

    /**
     * Removes an identity. Erasing the only one leaves a blank one to start again with. First it is noted that this was
     * begun, then the index forgets it, and only then is anything deleted, so that it can be finished after an interruption
     * and no other identity is ever touched.
     */
    public void erase(String id) {
        boolean clean = true;
        synchronized (this) {
            Profile p = find(id), was = current, blank = null;
            p.node.hangUp();
            List<Profile> before = new ArrayList<Profile>(all);
            try {
                List<String> begun = words(home.loadErasing());
                if (!begun.contains(id)) begun.add(id);
                home.saveErasing(join(begun));
                if (before.size() == 1) { blank = open(Crypto.hex(Crypto.random(4)), true); tor.add(blank.paths, blank.node); }
                all.remove(p);
                if (current == p) current = all.get(0);
                saveIndex();
            } catch (Exception e) {
                current = was;
                if (blank != null) undo(blank);
                all.clear();
                all.addAll(before);
                throw new IllegalStateException("That could not be saved, so nothing was erased. Try again.");
            }
            tor.remove(p.paths);
            current.node.reloadTor();
            p.node.stop();
            moveMesh();
            try { finishErasing(); } catch (Exception e) { clean = false; }
        }
        listener.changed();
        listener.callChanged();
        if (!clean) throw new IllegalStateException("It is gone from Strata, but some of its files could not be deleted yet. Strata tries again the next time it starts.");
    }

    // ---- new versions ----

    private volatile Updates updates;

    /** now: our own version. file: the one in a release that is for this device. dir: where to put it. */
    public Updates keepUpdated(String now, String file, java.io.File dir, Updates.Listener l) { return updates = new Updates(this, now, file, dir, l); }
    public Updates updates() { return updates; }
    void changed() { listener.changed(); }

    // ---- the Bluetooth network ----

    private boolean mesh;
    private volatile String radioState = "";

    /** Only the identity on screen takes part. The others' links are dropped, so nothing connects the two. */
    private void moveMesh() {
        for (Profile p : all) if (p != current) p.node.setMesh(false);
        current.node.setMesh(mesh);
        listener.radio(mesh);
    }

    /** Always on: a network that is there in an emergency needs every device to help carry. */
    public synchronized void bluetooth() {
        if (mesh) return;
        mesh = true;
        moveMesh();
    }

    public synchronized boolean meshWanted() { return mesh; }

    /** on, off (Bluetooth itself is off), denied, or none (this phone cannot do it). */
    public void radioState(String s) { if (!s.equals(radioState)) { radioState = s; listener.changed(); } }
    public String radioState() { return radioState; }
    public void radioUp(int link, int mtu) { current.node.fromRadio(1, link, mtu, null); }
    public void radioData(int link, byte[] data) { current.node.fromRadio(2, link, 0, data); }
    public void radioDown(int link) { current.node.fromRadio(3, link, 0, null); }

    public void setOnline(boolean yes) {
        boolean first = true;
        for (Profile p : all) { p.node.setOnline(yes, first); first = false; }
    }

    public void networkChanged() {
        boolean first = true;
        for (Profile p : all) { p.node.networkChanged(first); first = false; }
    }

    /** When any identity next has something to be reminded of, or 0. */
    public long nextReminder() {
        long next = 0;
        for (Profile p : all) { long t = p.node.nextReminder(); if (t != 0 && (next == 0 || t < next)) next = t; }
        return next;
    }

    /** Titles for reminders due now. They never say what it is about, only whether to look under another identity. */
    public List<String> remind(long now) {
        List<String> r = new ArrayList<String>();
        for (Profile p : all) for (String s : p.node.remind(now)) r.add(p == current ? s : s + ", for another identity");
        return r;
    }

    /** The identity that is on a call, or null. */
    public Profile onCall() {
        Node n = line.get();
        for (Profile p : all) if (p.node == n) return p;
        return null;
    }

    public Model.Call call() { Profile p = onCall(); return p == null ? null : p.node.call(); }
    public void sendAudio(byte[] frame) { Node n = line.get(); if (n != null) n.sendAudio(frame); }
}
