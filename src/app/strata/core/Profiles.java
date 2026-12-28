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
        void forgetPhrase();
    }

    public interface Home {
        Vault open(String id) throws Exception;
        /** Destroys the keys and everything stored. */
        void erase(String id);
        /** Which identities exist: ids only. */
        String loadIndex();
        void saveIndex(String index);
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
        String[] lines = (index == null || index.trim().isEmpty() ? FIRST + "\n" + FIRST : index.trim()).split("\n");  // the current one, then all
        for (int i = 1; i < lines.length; i++) {
            Profile p = open(lines[i]);
            if (current == null || p.id.equals(lines[0])) current = p;
        }
        for (Profile p : all) tor.add(p.paths, p.node);
        tor.start();
    }

    public synchronized void stop() {
        if (tor != null) tor.stop();
        for (Profile p : all) p.node.stop();
    }

    private Profile open(String id) throws Exception {
        Vault v = home.open(id);
        final Node[] self = new Node[1];
        Node n = new Node(v, v, new Node.Listener() {
            public void changed() { listener.changed(); }
            public void message(Model.Message m) { listener.message(m); }
            public void request(String name) { listener.request(name); }
            public void callChanged() { listener.callChanged(); }
            public void plan(String news) { listener.plan(news); }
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

    private void saveIndex() {
        StringBuilder s = new StringBuilder(current.id);
        for (Profile p : all) s.append('\n').append(p.id);
        home.saveIndex(s.toString());
    }

    public List<Profile> all() { return new ArrayList<Profile>(all); }
    public Profile current() { return current; }

    private Profile find(String id) {
        for (Profile p : all) if (p.id.equals(id)) return p;
        throw new IllegalArgumentException("That identity is gone.");
    }

    public void switchTo(String id) {
        synchronized (this) { current = find(id); saveIndex(); moveMesh(); }
        listener.changed();
    }

    /** Creates another identity and switches to it. */
    public Profile add(String name) {
        Profile p;
        synchronized (this) {
            if (name.trim().isEmpty()) throw new IllegalArgumentException("Give it a name first.");
            if (all.size() >= MAX) throw new IllegalArgumentException("You can have " + MAX + " identities on one phone.");
            try { p = open(Crypto.hex(Crypto.random(4))); }
            catch (Exception e) { throw new IllegalStateException("That identity could not be created."); }
            p.node.setName(name);
            tor.add(p.paths, p.node);
            p.node.reloadTor();
            current = p;
            saveIndex();
            moveMesh();
        }
        listener.changed();
        return p;
    }

    /** Erases an identity for good. Erasing the only one leaves a blank one to start again with. */
    public void erase(String id) throws Exception {
        synchronized (this) {
            Profile p = find(id);
            p.node.hangUp();
            all.remove(p);
            tor.remove(p.paths);
            boolean last = all.isEmpty();
            // Forget it in the index before destroying anything, so a crash half way cannot leave a broken identity behind.
            if (last) current = null; else { if (current == p) current = all.get(0); saveIndex(); }
            if (!last) all.get(0).node.reloadTor();
            p.node.stop();
            home.erase(id);
            p.paths.erase();
            if (last) {
                current = open(Crypto.hex(Crypto.random(4)));
                tor.add(current.paths, current.node);
                current.node.reloadTor();
                saveIndex();
            }
            moveMesh();
        }
        listener.changed();
        listener.callChanged();
    }

    // ---- the Bluetooth backup ----

    private boolean mesh;
    private volatile String radioState = "";

    /** Only the identity on screen takes part. The others' links are dropped, so nothing connects the two. */
    private void moveMesh() {
        for (Profile p : all) if (p != current) p.node.setMesh(false);
        current.node.setMesh(mesh);
        listener.radio(mesh);
    }

    /** Follows the setting, which is on unless the user turned it off. */
    public synchronized void bluetooth() {
        boolean on = !current.node.setting("bluetooth").equals("off");
        if (on == mesh) return;
        mesh = on;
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
