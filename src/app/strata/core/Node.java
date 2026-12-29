package app.strata.core;

import app.strata.core.Model.*;
import java.io.*;
import java.util.*;
import java.util.concurrent.*;
import java.util.concurrent.atomic.AtomicReference;
import java.util.regex.Pattern;

/** This device's peer: contacts, groups, reliable messages and calls, on top of the encrypted transport. */
public final class Node implements NetProcess.Events, Tor.Listener {
    static final byte MSG = 1, ACK = 2, GROUP = 3, CALL_INVITE = 4, CALL_ACCEPT = 5, CALL_LEAVE = 6, PAIR = 7, HELLO = 8,
            FILE = 9, GET = 10, PART = 11, GONE = 12, GOT = 13, GROUP_SET = 14, GROUP_LEFT = 15, FACE_ASK = 16, FACE = 17, PLAN = 18, MARK = 19;
    public static final int MAX_CHARS = 4000;
    /** Two admins can add people at the same moment. */
    static final int MAX_LIST = 150;
    /** No honest version is this far ahead of ours. */
    private static final int MAX_LEAP = 1 << 20;
    private static final int MAX_TEXT = 16000, MAX_MEMBERS = 100, MAX_IN_CALL = 16, MAX_DIALING = 24, HISTORY = 500, MAX_REQUESTS = 20;
    /** Files travel in pieces the receiver asks for, so a broken connection only costs the piece in flight. */
    public static final int PIECE = 32 * 1024, MAX_THUMB = 6 * 1024, MAX_FACE = PIECE;
    public static final long MAX_FILE = 100L << 20;
    private static final int WINDOW = 6;
    private static final long AUTO_IMAGE = 8L << 20, AUTO_VOICE = 4L << 20, STALL_MS = 20000;
    private static final long RING_MS = 60000, SIGNAL_MS = 60000, REKEY_MS = 60 * 60 * 1000, MAX_BACKOFF_MS = 5 * 60 * 1000;
    private static final Pattern ONION = Pattern.compile("[a-z2-7]{56}\\.onion");

    public interface Storage {
        byte[] load();
        /** Returns only once the data will survive a restart. If it throws, what was saved before is still there. */
        void save(byte[] data) throws IOException;
        /** Attachment pieces, encrypted at rest. Names are 32 hex digits. */
        void putPiece(String blob, int index, byte[] data) throws IOException;
        byte[] getPiece(String blob, int index) throws IOException;
        /** Makes sure that all its pieces are really on the storage chip. */
        void finishBlob(String blob) throws IOException;
        void deleteBlob(String blob);
        /** Deletes every attachment not named here. */
        void keepBlobs(Set<String> names);
    }

    public interface Reply { /** status 0: could not be reached. */ void got(int status, String body); }

    public interface Listener {
        void changed();
        void message(Message m);
        /** Someone with our invite asks to connect. */
        void request(String name);
        void callChanged();
        /** News about a new version of the app, and the end of the transport that was looking. See Updates. */
        void update(int what, String version, int percent, String notes, String path);
        void updateLost();
        /** News about a task or meeting, in words that give nothing away. */
        void plan(String news);
        /** A decoded-later voice frame (see Voice) with its position in the sender's stream. */
        void audio(String peerFp, int seq, byte[] frame);
        /** For the Bluetooth radio to send; empty means end this link. */
        void radio(int link, byte[] data);
        /** The mesh has started afresh and knows no links. */
        void radioReset();
    }

    private final Identity me;
    private final Storage storage;
    private final Listener listener;
    public final String myFp;
    private String myName = "", myOnion = "";
    private byte[] inviteSecret = Crypto.random(16);

    private final Map<String, Contact> contacts = new LinkedHashMap<String, Contact>();
    private final Map<String, Group> groups = new LinkedHashMap<String, Group>();
    private final Map<String, Contact> requests = new LinkedHashMap<String, Contact>();
    private final Set<String> blocked = new LinkedHashSet<String>();
    private final Map<String, Integer> unread = new HashMap<String, Integer>();
    private final Map<String, String> settings = new HashMap<String, String>();
    /** Deleted chats: out of the list until something new is said. The person or group itself stays. */
    private final Set<String> hidden = new LinkedHashSet<String>();
    /** Received messages we deleted, so a late repeat from the sender does not bring them back after a restart. */
    private final LinkedHashSet<String> deleted = new LinkedHashSet<String>();
    private final Map<String, Integer> leftGroups = new LinkedHashMap<String, Integer>();  // id -> version when we left
    private String myFace = "";
    private byte[] myFaceHash = new byte[0];
    private final List<Message> messages = new ArrayList<Message>();
    private final Map<String, Plan> plans = new LinkedHashMap<String, Plan>();
    private final List<Pending> pending = new ArrayList<Pending>();
    private final LinkedHashSet<String> seen = new LinkedHashSet<String>();
    private final Map<String, Fetch> fetches = new HashMap<String, Fetch>();   // by peer
    private final Map<String, long[]> uploads = new HashMap<String, long[]>();  // blob -> {pieces, bytes, closed}
    private final Map<Long, Conn> conns = new LinkedHashMap<Long, Conn>();
    private final Set<String> dialing = new HashSet<String>();
    private final List<Object[]> signals = new ArrayList<Object[]>();         // {peer, record, expiry}
    private Call call;
    /** The phone line: whichever identity is on a call holds it. Shared by all identities on this phone. */
    private AtomicReference<Node> line = new AtomicReference<Node>();

    private boolean mesh, offline, quiet;
    /** Contacts seen over Bluetooth, and how many hops away. */
    private final Map<String, Integer> near = new HashMap<String, Integer>();

    private String netExe;
    private Tor.Paths paths;
    private NetProcess net;
    private boolean netReady;
    private int torPercent;
    private volatile boolean running;
    private boolean stopped;
    private ScheduledExecutorService ticker;

    public Node(Identity me, Storage storage, Listener listener) {
        this.me = me;
        this.storage = storage;
        this.listener = listener;
        this.myFp = Crypto.fingerprint(me.publicKey());
        load(storage.load());
        rotateOnce();
        Set<String> used = new HashSet<String>();
        for (Message m : messages) if (m.file != null) used.add(m.file.blob);
        used.add(myFace);
        for (Contact c : contacts.values()) used.add(c.face);
        storage.keepBlobs(used);
    }

    void shareLine(AtomicReference<Node> shared) { line = shared; }
    private void clearCall() { call = null; line.compareAndSet(this, null); }
    void reloadTor() { NetProcess n = net; if (n != null) n.reload(); }

    public synchronized void start(String netExe, Tor.Paths paths) throws IOException {
        this.netExe = netExe;
        this.paths = paths;
        paths.dir.mkdirs();
        running = true;
        launch();
        ticker = Executors.newSingleThreadScheduledExecutor();
        ticker.scheduleWithFixedDelay(new Runnable() { public void run() { tick(); } }, 1, 1, TimeUnit.SECONDS);
    }

    private void launch() throws IOException {
        netReady = false;
        net = new NetProcess(netExe, me, paths, this);
        updateAllowed();
        if (mesh) later(new Runnable() { public void run() { listener.radioReset(); } });
    }

    private static void later(Runnable r) { Thread t = new Thread(r, "strata-later"); t.setDaemon(true); t.start(); }

    public synchronized void stop() {
        running = false;
        if (call != null) endCall();
        stopped = true;
        if (ticker != null) ticker.shutdownNow();
        if (net != null) net.stop();
        conns.clear();
    }

    public synchronized int torPercent() { return torPercent; }
    public synchronized boolean ready() { return torPercent == 100 && !myOnion.isEmpty(); }
    public synchronized String name() { return myName; }
    public synchronized void setName(String n) { begin(); try { if (!n.trim().isEmpty()) { myName = clip(n.trim(), 40); save(); } done(); } finally { end(); } }
    public synchronized String setting(String key) { String v = settings.get(key); return v == null ? "" : v; }
    public void setSetting(String key, String value) { setSettings(key, value); }
    /** All of them or none. */
    public synchronized void setSettings(String... pairs) {
        begin(); try {
            for (int i = 0; i < pairs.length; i += 2) settings.put(pairs[i], pairs[i + 1]);
            save();
            done();
        } finally { end(); }
    }

    /** The phone moved to another network: rebuild connections now instead of waiting for timeouts. */
    public synchronized void networkChanged() { networkChanged(true); }

    /** restartTor: once is enough however many identities there are. */
    synchronized void networkChanged(boolean restartTor) {
        if (net == null) return;
        for (Conn c : conns.values()) net.close(c.id);
        for (Contact c : contacts.values()) { c.nextDial = System.currentTimeMillis() + 4000; c.delay = 0; }
        if (restartTor) net.renew();
    }

    // ---- Tor ----

    public void progress(int percent) {
        synchronized (this) {
            torPercent = percent;
            if (percent == 100) for (Contact c : contacts.values()) { c.nextDial = 0; c.delay = 0; }
        }
        listener.changed();
    }

    public void address(String onion) {
        if (ONION.matcher(onion).matches()) try {
            synchronized (this) { torOnion = onion; begin(); try { if (!onion.equals(myOnion)) { myOnion = onion; save(); } done(); } finally { end(); } }
        } catch (Unsaved e) { /* Tor tells us again after a restart */ }
        listener.changed();
    }

    // ---- contacts, invites, groups ----

    private static final String INVITE = "strata:3";

    /** Our address plus a secret. Holding it lets someone ask to connect; the user still has to accept. */
    public synchronized String invite() {
        if (myOnion.isEmpty()) throw new IllegalStateException(!hasNetwork() ? "Strata needs the internet once, to make your address. After that, invites work without it." : "Still getting an address from Tor. Try again in a moment.");
        byte[] b = Wire.build(new Wire.Writer() { public void write(DataOutputStream o) throws IOException {
            Wire.str(o, myName); Wire.put(o, me.publicKey()); Wire.str(o, myOnion); o.write(inviteSecret);
        } });
        return INVITE + Base64.getUrlEncoder().withoutPadding().encodeToString(b);
    }

    /** Old invites stop working; existing contacts are unaffected. If it cannot be stored, the old one stays. */
    public synchronized void resetInvite() { begin(); try { inviteSecret = Crypto.random(16); save(); updateMesh(); done(); } finally { end(); } }

    /** Reads an invite without acting on it. */
    public Contact readInvite(String text) {
        try {
            int at = text.indexOf(INVITE);
            if (at < 0) throw new IllegalArgumentException("That is not a Strata invite.");
            String t = text.substring(at + INVITE.length()).split("[^A-Za-z0-9_-]", 2)[0];
            DataInputStream in = Wire.reader(Base64.getUrlDecoder().decode(t));
            Contact c = new Contact();
            c.name = clip(Wire.str(in, 256).trim(), 40);
            c.key = Wire.get(in, 200);
            c.onion = Wire.str(in, 100);
            c.secret = new byte[16];
            in.readFully(c.secret);
            Crypto.checkPublicKey(c.key);
            c.fp = Crypto.fingerprint(c.key);
            if (!ONION.matcher(c.onion).matches()) throw new IOException("bad address");
            if (c.fp.equals(myFp)) throw new IllegalArgumentException("That is your own invite.");
            return c;
        } catch (IllegalArgumentException e) {
            if (e.getMessage() != null && e.getMessage().startsWith("That is")) throw e;
            throw new IllegalArgumentException("This invite is damaged or incomplete. Ask for it again.");
        } catch (Exception e) {
            throw new IllegalArgumentException("This invite is damaged or incomplete. Ask for it again.");
        }
    }

    /** Adds whoever sent this invite and asks them to accept us. */
    public Contact addContact(String invite) {
        Contact n = readInvite(invite), c;
        synchronized (this) {
            begin(); try {
            c = contacts.get(n.fp);
            if (c == null) { c = n; contacts.put(c.fp, c); }
            boolean asked = requests.remove(c.fp) != null;
            if (!c.direct || !c.accepted) c.accepted = asked;
            c.name = n.name; c.onion = n.onion; c.secret = n.secret; c.direct = true;
            blocked.remove(c.fp);
            hidden.remove(c.fp);
            save();
            admit(c);
            done(); } finally { end(); }
        }
        listener.changed();
        return c;
    }

    public synchronized List<Contact> requests() { return new ArrayList<Contact>(requests.values()); }

    public void acceptRequest(String fp) {
        synchronized (this) {
            begin(); try {
            Contact r = requests.remove(fp);
            if (r == null) return;
            Contact c = contacts.get(fp);
            if (c == null) { c = r; contacts.put(fp, c); }
            c.name = r.name; c.onion = r.onion; c.direct = true; c.accepted = true;
            save();
            admit(c);
            done(); } finally { end(); }
        }
        listener.changed();
    }

    /** They are not told, and cannot ask again unless we add them. */
    public void declineRequest(String fp) {
        synchronized (this) {
            begin(); try {
            if (requests.remove(fp) == null) return;
            blocked.add(fp);
            enforce.add(fp);
            for (Conn c : conns.values()) if (c.guest && c.fp.equals(fp)) net.close(c.id);
            save();
            done(); } finally { end(); }
        }
        listener.changed();
    }

    /** Someone has just become a contact: use the connection they asked on, if it is still open, or call them. */
    private void admit(Contact c) {
        updateAllowed();
        boolean open = false;
        for (Conn k : conns.values()) if (k.fp.equals(c.fp)) { k.guest = false; open = true; greet(k, c); }
        if (!open) dial(c, true);
    }

    public synchronized void setVerified(String fp, boolean on) { begin(); try { Contact c = contacts.get(fp); if (c != null) { c.verified = on; save(); } done(); } finally { end(); } }

    public synchronized int unread(String chat) { Integer n = unread.get(chat); return n == null ? 0 : n; }
    public synchronized int unreadTotal() { int n = requests.size(); for (int k : unread.values()) n += k; return n; }
    public synchronized void markRead(String chat) { begin(); try { if (unread.remove(chat) != null) save(); done(); } finally { end(); } }

    /**
     * Blocks and forgets a contact, or leaves a group. Its history and unsent messages go too. With freshInvite, the invite
     * they may still hold stops working as well, for everyone who has it.
     */
    public void remove(String chat, boolean freshInvite) {
        try {
            synchronized (this) {
                begin(); try {
                if (call != null && call.chat.equals(chat)) endCall();
                Group left = groups.get(chat);
                if (left != null) leaveGroup(left);
                if (freshInvite) inviteSecret = Crypto.random(16);
                block(chat);
                done(); } finally { end(); }
            }
        } finally {
            listener.changed();
            listener.callChanged();
        }
    }
    public void remove(String chat) { remove(chat, false); }

    /** Does the rest of remove. It can be done again, for when it could not be stored at first. */
    private void block(String chat) {
        Contact c = contacts.get(chat);
        if (c != null) {
            c.direct = false; c.verified = false;
            blocked.add(chat);
            enforce.add(chat);
            settings.remove("mesh:" + chat);
            newMeshKey();
            // They no longer recognise us nearby; everyone else learns the new key.
            for (Conn o : conns.values()) { Contact x = contacts.get(o.fp); if (x != null && !o.guest && !o.fp.equals(chat)) greet(o, x); }
        }
        unread.remove(chat);
        hidden.remove(chat);
        for (Iterator<Plan> i = plans.values().iterator(); i.hasNext(); ) if (i.next().chat.equals(chat)) i.remove();
        for (Iterator<Message> i = messages.iterator(); i.hasNext(); ) {
            Message m = i.next();
            if (m.chat.equals(chat)) { forget(m); i.remove(); }
        }
        prune();
        Set<String> live = new HashSet<String>();
        for (Message m : messages) live.add(m.id);
        for (Iterator<Pending> i = pending.iterator(); i.hasNext(); ) {
            Pending p = i.next();
            if (!contacts.containsKey(p.peer) || !live.contains(p.id) && !groups.containsKey(p.id) && !p.id.startsWith("u") && !plans.containsKey(planId(p.id))) i.remove();
        }
        save();
        updateAllowed();
        // Still in a group together: the connection stays, so tell their phone we are no longer a contact.
        Conn k = anyConn(chat);
        if (k != null && contacts.containsKey(chat)) greet(k, c);
    }

    /** People known only through groups are dropped, and lose access, once no shared group is left and nothing is owed to them. */
    private void prune() {
        for (Iterator<Contact> i = contacts.values().iterator(); i.hasNext(); ) {
            Contact k = i.next();
            boolean keep = k.direct;
            for (Group g : groups.values()) keep |= !g.out && g.members.contains(k.fp);
            for (Pending p : pending) keep |= p.peer.equals(k.fp) && p.id.startsWith("u");
            if (keep) continue;
            if (!k.face.isEmpty()) dropBlob(k.face);
            i.remove();
            settings.remove("mesh:" + k.fp);
        }
    }

    private long pruneAt;
    /** Not at once: they are still owed a confirmation, and dropping them closes the connection it travels on. */
    private void pruneSoon() { pruneAt = System.currentTimeMillis() + 5000; }

    private void updateAllowed() { 
        if (net != null) {
            List<String> fps = new ArrayList<String>();
            for (Contact c : contacts.values()) if (reachable(c)) fps.add(c.fp);
            net.allow(fps);
        }
        updateMesh();
    }

    public Group createGroup(String name, List<String> memberFps) {
        final Group g = new Group();
        synchronized (this) {
            begin(); try {
            if (myOnion.isEmpty()) throw new IllegalStateException("Still getting an address from Tor. Try again in a moment.");
            g.id = "g" + Crypto.hex(Crypto.random(16));
            g.name = clip(name, 40);
            g.creator = myFp;
            g.members.add(myFp);
            for (String f : memberFps) if (contacts.containsKey(f) && !g.members.contains(f)) g.members.add(f);
            if (g.members.size() > MAX_MEMBERS) throw new IllegalArgumentException("Groups are limited to " + MAX_MEMBERS);
            groups.put(g.id, g);
            byte[] body = Wire.build(new Wire.Writer() { public void write(DataOutputStream o) throws IOException {
                Wire.str(o, g.name);
                o.writeInt(g.members.size());
                for (String f : g.members) {
                    Contact c = contacts.get(f);
                    Wire.put(o, c == null ? me.publicKey() : c.key);
                    Wire.str(o, c == null ? myName : c.name);
                    Wire.str(o, c == null ? myOnion : c.onion);
                }
            } });
            for (String f : g.members) if (!f.equals(myFp)) queue(g.id, f, reliable(GROUP, g.id, body));
            save();
            flush();
            done(); } finally { end(); }
        }
        listener.changed();
        return g;
    }

    public synchronized List<Contact> contacts() { return new ArrayList<Contact>(contacts.values()); }
    public synchronized List<Group> groups() { return new ArrayList<Group>(groups.values()); }
    public synchronized Contact contact(String fp) { return contacts.get(fp); }
    public synchronized Group group(String id) { return groups.get(id); }
    public synchronized boolean online(String fp) { return conn(fp) != null; }

    public synchronized String title(String chat) {
        Group g = groups.get(chat);
        if (g != null) return g.name;
        Contact c = contacts.get(chat);
        return c == null ? "Unknown" : c.name;
    }

    public synchronized List<Message> history(String chat) {
        List<Message> r = new ArrayList<Message>();
        for (Message m : messages) if (m.chat.equals(chat)) r.add(m);
        return r;
    }

    /** Everyone else in a chat. */
    private List<String> peers(String chat) {
        List<String> r = new ArrayList<String>();
        Group g = groups.get(chat);
        if (g != null) { if (!g.out) for (String f : g.members) if (!f.equals(myFp)) r.add(f); }
        else if (contacts.containsKey(chat)) r.add(chat);
        return r;
    }

    // ---- messages ----

    public void sendText(String chat, String text) { post(chat, text, null); }

    private void post(final String chat, String text, final Attachment file) {
        synchronized (this) {
            begin(); try {
            mustJoin(chat);
            final boolean isGroup = groups.containsKey(chat);
            final Message m = new Message();
            m.id = "m" + Crypto.hex(Crypto.random(16));
            m.chat = chat; m.from = myFp; m.text = clip(text, MAX_CHARS); m.time = System.currentTimeMillis(); m.file = file;
            byte[] body = Wire.build(new Wire.Writer() { public void write(DataOutputStream o) throws IOException {
                Wire.str(o, isGroup ? m.chat : ""); o.writeLong(m.time); Wire.str(o, m.text);
                if (file != null) file.write(o);
            } });
            for (String f : peers(chat)) {
                m.waiting.add(f);
                if (file != null) file.missing.add(f);
                sendReliable(f, m.id, reliable(file == null ? MSG : FILE, m.id, body));
            }
            addMessage(m);
            save();
            done(); } finally { end(); }
        }
        listener.changed();
    }

    private void sendReliable(String peer, String id, byte[] record) {
        if (record.length > 6 && record[4] == 1 && record[5] == '#') record = reliable(record[0], id, Arrays.copyOfRange(record, 6, record.length));
        queue(id, peer, record);
        Conn c = conn(peer);
        if (c != null) net.record(c.id, record); else dial(contacts.get(peer), true);
    }

    // ---- photos, voice messages and files ----

    /** Starts storing something to send. Add its bytes in order, then send or discard it. */
    public synchronized String beginFile() {
        String blob = Crypto.hex(Crypto.random(16));
        uploads.put(blob, new long[3]);
        return blob;
    }

    /** Every call except the last must bring a multiple of PIECE bytes. */
    public synchronized void addToFile(String blob, byte[] data) {
        long[] u = uploads.get(blob);
        if (u == null || u[2] != 0) throw new IllegalStateException("That file is no longer being prepared.");
        if (u[1] + data.length > MAX_FILE) { discardFile(blob); throw new IllegalArgumentException("Files can be up to 100 MB."); }
        try {
            for (int at = 0; at < data.length; at += PIECE)
                storage.putPiece(blob, (int) u[0]++, Arrays.copyOfRange(data, at, Math.min(data.length, at + PIECE)));
        } catch (IOException e) { discardFile(blob); throw new IllegalStateException("There is not enough space on this phone."); }
        u[1] += data.length;
        if (data.length % PIECE != 0) u[2] = 1;
    }

    public synchronized void discardFile(String blob) { if (uploads.remove(blob) != null) storage.deleteBlob(blob); }

    public void sendFile(String chat, String blob, String kind, String name, String mime, int w, int h, int ms, byte[] wave, byte[] thumb, String caption) {
        Attachment a;
        synchronized (this) {
            if (peers(chat).isEmpty()) throw new IllegalArgumentException("This chat is gone.");
            long[] u = uploads.get(blob);
            if (u == null || u[1] == 0) throw new IllegalArgumentException("That file is empty.");
            a = new Attachment();
            a.kind = kind; a.name = cleanName(name); a.mime = mime; a.size = u[1];
            a.w = w; a.h = h; a.ms = ms; a.wave = Arrays.copyOf(wave, Math.min(64, wave.length));
            if (thumb.length <= MAX_THUMB) a.thumb = thumb;
            final Attachment check = a;
            // The receiver applies these same rules, so apply them here first.
            try { a = Attachment.read(Wire.reader(Wire.build(new Wire.Writer() { public void write(DataOutputStream o) throws IOException { check.write(o); } }))); }
            catch (IOException e) { throw new IllegalArgumentException("That file cannot be sent."); }
            a.blob = blob;
            a.got = a.pieces();
            try { storage.finishBlob(blob); } catch (IOException e) { throw new IllegalStateException("There is not enough space on this phone."); }
        }
        post(chat, caption, a);
        synchronized (this) { uploads.remove(blob); }  // if it could not be sent now, it can be tried again
    }

    /** No folders, control characters or text-direction tricks that could disguise a name. */
    static String cleanName(String n) {
        n = n.replaceAll("[\\p{Cntrl}\\p{Cf}\\u2028\\u2029/\\\\:*?\"<>|]", "_").trim();
        while (n.startsWith(".")) n = n.substring(1);
        if (n.length() <= 100) return n;
        int dot = n.lastIndexOf('.');
        String end = dot > 0 && n.length() - dot <= 12 ? n.substring(dot) : "";
        return n.substring(0, 100 - end.length()) + end;
    }

    private Attachment attachment(String blob) {
        for (Message m : messages) if (m.file != null && m.file.blob.equals(blob)) return m.file;
        return null;
    }

    synchronized int sentTo(Attachment a, String peer) { Integer n = a.sent.get(peer); return n == null ? 0 : n; }

    public synchronized Attachment file(String blob) { return attachment(blob); }

    /** The decrypted contents, or null unless all of it is here. */
    public synchronized InputStream openFile(final String blob) {
        final Attachment a = attachment(blob);
        if (a == null || !a.done()) return null;
        final int pieces = a.pieces();
        return new InputStream() {
            private byte[] now = new byte[0];
            private int at, next;
            private boolean more() throws IOException {
                while (at == now.length) {
                    if (next == pieces) return false;
                    now = storage.getPiece(blob, next++);
                    at = 0;
                }
                return true;
            }
            @Override public int read() throws IOException { return more() ? now[at++] & 255 : -1; }
            @Override public int read(byte[] b, int off, int len) throws IOException {
                if (len == 0) return 0;
                if (!more()) return -1;
                int n = Math.min(len, now.length - at);
                System.arraycopy(now, at, b, off, n);
                at += n;
                return n;
            }
            @Override public int available() { return now.length - at; }
        };
    }

    /** What a picture really is, judged by its content and never by what the sender claims; null if not a known kind. */
    public static String imageType(byte[] b) {
        if (b.length < 12) return null;
        if ((b[0] & 255) == 0xff && (b[1] & 255) == 0xd8) return "image/jpeg";
        if ((b[0] & 255) == 0x89 && b[1] == 'P' && b[2] == 'N' && b[3] == 'G') return "image/png";
        if (b[0] == 'G' && b[1] == 'I' && b[2] == 'F' && b[3] == '8') return "image/gif";
        if (b[0] == 'R' && b[1] == 'I' && b[2] == 'F' && b[3] == 'F' && b[8] == 'W' && b[9] == 'E' && b[10] == 'B' && b[11] == 'P') return "image/webp";
        return null;
    }

    public synchronized byte[] firstPiece(String blob) throws IOException {
        Attachment a = attachment(blob);
        return a == null || a.got == 0 ? new byte[0] : storage.getPiece(blob, 0);
    }

    public void download(String blob, boolean on) {
        synchronized (this) {
            begin(); try {
            Attachment a = attachment(blob);
            if (a == null || a.done()) return;
            a.wanted = on;
            if (on) a.gone = false;
            save();
            pump();
            done(); } finally { end(); }
        }
        listener.changed();
    }

    /** Removes a message from this phone only. If it was still on its way out, it stops. */
    public void deleteMessage(String chat, String id) {
        synchronized (this) {
            begin(); try {
            for (Iterator<Message> i = messages.iterator(); i.hasNext(); ) {
                Message m = i.next();
                if (!m.chat.equals(chat) || !m.id.equals(id)) continue;
                forget(m);
                i.remove();
                if (m.from.equals(myFp)) for (Iterator<Pending> k = pending.iterator(); k.hasNext(); ) if (k.next().id.equals(id)) k.remove();
                break;
            }
            save();
            done(); } finally { end(); }
        }
        listener.changed();
    }

    /** Empties a chat on this phone and takes it off the list. Anything still waiting to be sent in it is dropped. */
    public void deleteChat(String chat) {
        synchronized (this) {
            begin(); try {
            Set<String> mine = new HashSet<String>();
            for (Iterator<Message> i = messages.iterator(); i.hasNext(); ) {
                Message m = i.next();
                if (!m.chat.equals(chat)) continue;
                if (m.from.equals(myFp)) mine.add(m.id);
                forget(m);
                i.remove();
            }
            for (Iterator<Pending> i = pending.iterator(); i.hasNext(); ) if (mine.contains(i.next().id)) i.remove();
            unread.remove(chat);
            if (groups.containsKey(chat) || contacts.containsKey(chat)) hidden.add(chat);
            save();
            done(); } finally { end(); }
        }
        listener.changed();
    }

    public synchronized boolean hidden(String chat) { return hidden.contains(chat); }

    private void forget(Message m) {
        if (m.file != null) dropBlob(m.file.blob);
        if (m.from.equals(myFp) || m.note) return;
        deleted.add(m.from + m.id);
        while (deleted.size() > 2000) { Iterator<String> i = deleted.iterator(); i.next(); i.remove(); }
    }

    /** Asks each connected peer for the next pieces of the smallest thing we want from them. Calls come first. */
    private void pump() {
        if (line.get() != null) { fetches.clear(); return; }
        long now = System.currentTimeMillis();
        Map<String, Message> want = new HashMap<String, Message>();
        for (Message m : messages) {
            if (m.file == null || !m.file.wanted || m.file.gone || m.file.done() || conn(m.from) == null || held(m.from, m.file)) continue;
            Message best = want.get(m.from);
            if (best == null || m.file.size < best.file.size) want.put(m.from, m);
        }
        fetches.keySet().retainAll(want.keySet());
        for (Map.Entry<String, Message> e : want.entrySet()) {
            final Message m = e.getValue();
            Fetch f = fetches.get(e.getKey());
            if (f == null || !f.blob.equals(m.file.blob) || now - f.at > (isNearby(e.getKey()) ? 6 * STALL_MS : STALL_MS)) {
                f = new Fetch();
                f.blob = m.file.blob; f.next = m.file.got; f.at = now;
                fetches.put(e.getKey(), f);
            }
            while (f.next < m.file.pieces() && f.next < m.file.got + (isNearby(e.getKey()) ? 1 : WINDOW)) {
                final int index = f.next++;
                reply(m.from, reliable(GET, m.id, Wire.build(new Wire.Writer() { public void write(DataOutputStream o) throws IOException { o.writeInt(index); } })));
            }
        }
    }

    /** A recipient asks for a piece of something we sent them. */
    private void serve(String from, String id, final int index) throws IOException {
        if (line.get() != null) return;  // on a call; they ask again shortly
        for (Message m : messages) {
            if (!m.id.equals(id) || !m.from.equals(myFp) || m.file == null || !peers(m.chat).contains(from)) continue;
            if (index < 0 || index >= m.file.pieces()) return;
            final byte[] data = storage.getPiece(m.file.blob, index);
            m.file.sent.put(from, index + 1);
            reply(from, reliable(PART, id, Wire.build(new Wire.Writer() { public void write(DataOutputStream o) throws IOException { o.writeInt(index); Wire.put(o, data); } })));
            return;
        }
        reply(from, reliable(GONE, id, new byte[0]));
    }

    private void part(String from, String id, int index, byte[] data) {
        for (Message m : messages) {
            if (!m.id.equals(id) || !m.from.equals(from) || m.file == null) continue;
            Attachment a = m.file;
            if (!a.wanted || a.done() || index != a.got) return;
            if (data.length != Math.min(PIECE, a.size - (long) index * PIECE)) return;
            try { storage.putPiece(a.blob, index, data); }
            catch (IOException e) { a.wanted = false; save(); return; }  // out of space: back to offering a download
            a.got++;
            if (a.done()) try { storage.finishBlob(a.blob); }
            catch (IOException e) { a.got = 0; a.wanted = false; save(); return; }
            Fetch f = fetches.get(from);
            if (f != null) f.at = System.currentTimeMillis();
            if (a.done()) sendReliable(from, id, reliable(GOT, id, new byte[0]));
            if (a.done() || a.got % 32 == 0) save();
            pump();
            return;
        }
    }

    private Message invitation;  // from the record being handled

    private static byte[] reliable(final byte type, final String id, final byte[] body) {
        return Wire.build(new Wire.Writer() { public void write(DataOutputStream o) throws IOException {
            o.writeByte(type); Wire.str(o, id); o.write(body);
        } });
    }

    private void queue(String id, String peer, byte[] record) {
        Pending p = new Pending();
        p.id = id; p.peer = peer; p.record = record;
        pending.add(p);
    }

    private void addMessage(Message m) {
        hidden.remove(m.chat);
        messages.add(m);
        int count = 0;
        for (int i = messages.size() - 1; i >= 0; i--)
            if (messages.get(i).chat.equals(m.chat) && ++count > HISTORY) forget(messages.remove(i));
    }

    /** Resends everything unacknowledged to whoever is connected; receivers ignore duplicates. */
    private void flush() {
        for (Pending p : pending) {
            Conn c = conn(p.peer);
            if (c != null) net.record(c.id, p.record);
        }
    }

    // ---- connections ----

    /** The connection to use for sending: only once the other side has said hello as a contact. */
    private Conn conn(String fp) {
        Conn best = null;
        for (Conn c : conns.values()) if (c.fp.equals(fp) && c.hello && !c.guest) best = c;  // newest wins
        return best;
    }

    private Conn anyConn(String fp) {
        Conn best = null;
        for (Conn c : conns.values()) if (c.fp.equals(fp)) best = c;
        return best;
    }

    /** First thing sent on a connection: whether we count them as a contact and, if they may not have us yet, a request. */
    private void greet(Conn c, final Contact k) {
        net.record(c.id, reliable(HELLO, "h", Wire.build(new Wire.Writer() { public void write(DataOutputStream o) throws IOException {
            o.writeBoolean(k.direct);
            Wire.put(o, k.direct && k.accepted ? myFaceHash : new byte[0]);
            if (recognisable(k.fp)) Wire.put(o, meshKey());
        } })));
        if (k.direct && !k.accepted && k.secret.length == 16) net.record(c.id, reliable(PAIR, "p", Wire.build(new Wire.Writer() {
            public void write(DataOutputStream o) throws IOException {
                o.write(k.secret); Wire.str(o, myName); Wire.put(o, me.publicKey()); Wire.str(o, myOnion);
            }
        })));
        if (c.hello) sendWaiting(c);
    }

    private void sendWaiting(Conn c) {
        for (Iterator<Object[]> i = signals.iterator(); i.hasNext(); ) {
            Object[] q = i.next();
            if (q[0].equals(c.fp)) { net.record(c.id, (byte[]) q[1]); i.remove(); }
        }
        for (Pending p : pending) if (p.peer.equals(c.fp)) net.record(c.id, p.record);
    }

    private void dial(Contact c, boolean now) {
        long t = System.currentTimeMillis();
        if (c != null && now) c.eager = t + 10 * 60 * 1000;
        if (c == null || net == null || !netReady || !reachable(c)) return;
        dialNearby(c);
        // The internet is the better way, so look for it even while Bluetooth connects us.
        Conn open = anyConn(c.fp);
        if (!internet() || open != null && !open.nearby) return;
        if (now) c.delay = 0; else if (t < c.nextDial) return;
        // In a big group most people are away, and Tor copes badly with a hundred attempts at once.
        if (dialing.size() >= (now ? 2 * MAX_DIALING : MAX_DIALING) || !dialing.add(c.fp)) return;
        net.dial(c.fp, c.onion);
    }

    public void started() {
        synchronized (this) { netReady = true; }
        listener.changed();
    }

    public void exited(String why) {
        listener.updateLost();
        synchronized (this) {
            conns.clear();
            dialing.clear();
            near.clear();
            netReady = false;
            final List<Reply> lost = new ArrayList<Reply>(asks.values());
            asks.clear();
            new Thread(new Runnable() { public void run() { for (Reply r : lost) r.got(0, ""); } }, "strata-lost").start();
            if (!running) return;
            ticker.schedule(new Runnable() { public void run() {
                synchronized (Node.this) {
                    try { if (running) launch(); } catch (IOException e) { exited(e.toString()); }
                }
            } }, 3, TimeUnit.SECONDS);
        }
        listener.changed();
    }

    public void up(long id, String fp, boolean outgoing, boolean guest, boolean nearby) {
        synchronized (this) {
            begin(); try {
            Contact k = contacts.get(fp);
            if (k != null && !reachable(k)) k = null;
            Conn c = new Conn();
            c.id = id; c.fp = fp; c.outgoing = outgoing; c.nearby = nearby; c.born = System.currentTimeMillis();
            c.guest = k == null;
            if (outgoing) dialing.remove(nearby ? "near:" + fp : fp);
            if (k == null && (blocked.contains(fp) || !guest)) { net.close(id); return; }
            Conn old = anyConn(fp);
            if (old != null) {
                // Both sides dialled at once: both keep the one started by the lower key. Otherwise the newest wins.
                boolean race = old.outgoing != outgoing && old.nearby == nearby && c.born - old.born < 30000;
                boolean mineWins = myFp.compareTo(fp) < 0;
                if (race && outgoing != mineWins) { net.close(id); return; }
                net.close(old.id);
                conns.remove(old.id);
            }
            conns.put(id, c);
            if (k != null) greet(c, k);
            done(); } finally { end(); }
        }
    }

    public void down(long id) {
        synchronized (this) {
            Conn c = conns.remove(id);
            if (c == null) return;
            Contact k = contacts.get(c.fp);
            if (k != null && c.hello) k.nextDial = System.currentTimeMillis() + 1000;
            else if (k != null) backOff(k);
            // A call survives a short interruption; tick() drops the peer if it does not come back.
        }
        listener.changed();
    }

    public synchronized void dialFailed(String fp, boolean nearby) {
        if (nearby) { dialing.remove("near:" + fp); return; }  // tried again when they are next seen
        dialing.remove(fp);
        Contact c = contacts.get(fp);
        if (c != null) backOff(c);
    }

    private static void backOff(Contact c) {
        // Quick at first: a phone that has only just connected needs a few seconds before its address can be found.
        c.delay = Math.min(System.currentTimeMillis() < c.eager ? 30000 : MAX_BACKOFF_MS, Math.max(2500, c.delay * 8 / 5));
        c.nextDial = System.currentTimeMillis() + c.delay + Crypto.RNG.nextInt(1000);
    }

    public void record(long id, byte[] data) {
        String fp;
        boolean guest;
        synchronized (this) { Conn c = conns.get(id); if (c == null) return; fp = c.fp; guest = c.guest; }
        try {
            if (data.length > 0 && (data[0] == PAIR || data[0] == HELLO)) introduce(id, fp, data);
            else if (!guest) handle(fp, data);
        } catch (Unsaved e) {
            // Nothing was confirmed, so they send it again. But a greeting is only said once per connection: start a new one then.
            if (data[0] == PAIR || data[0] == HELLO) closeSoon(id);
        } catch (IOException | RuntimeException e) {
            synchronized (this) { net.close(id); }  // malformed data from a peer
        }
    }

    /** Hello and requests: the only records a guest can send. */
    private void introduce(long id, String fp, byte[] data) throws IOException {
        DataInputStream in = Wire.reader(data);
        byte type = in.readByte();
        Wire.str(in, 64);
        String asked = null;
        synchronized (this) {
            begin(); try {
            Conn c = conns.get(id);
            if (c == null) return;
            Contact k = contacts.get(fp);
            if (type == HELLO) {
                boolean first = !c.hello;
                c.hello = true;
                if (k != null && reachable(k)) {
                    boolean now = in.readBoolean();
                    if (k.direct && k.accepted != now) {
                        k.accepted = now;
                        save();
                        if (now && !c.guest) greet(c, k);  // from now on they may see our picture and recognise us over Bluetooth
                    }
                    k.delay = 0;
                    if (first && !c.guest) { sendWaiting(c); fetches.remove(fp); pump(); }
                    if (in.available() >= 4) { byte[] face = Wire.get(in, 32); if (k.direct && !c.guest) faceNews(k, face); }
                    if (!c.guest && in.available() >= 4) learnMeshKey(fp, Wire.get(in, 64));
                }
            } else if (type == PAIR) {
                byte[] secret = new byte[16];
                in.readFully(secret);
                Contact q = new Contact();
                q.name = clip(Wire.str(in, 256).trim(), 40);
                q.key = Wire.get(in, 200);
                q.onion = Wire.str(in, 100);
                q.fp = fp;
                // The key must be the one this connection was authenticated with.
                if (!java.security.MessageDigest.isEqual(secret, inviteSecret) || !Crypto.fingerprint(q.key).equals(fp)
                        || !ONION.matcher(q.onion).matches()) {
                    if (c.guest) net.close(id);
                    return;
                }
                if (k != null && k.direct || blocked.contains(fp) || requests.containsKey(fp) || requests.size() >= MAX_REQUESTS) return;
                if (q.name.isEmpty()) q.name = "Someone";
                requests.put(fp, q);
                save();
                asked = q.name;
            }
            done(); } finally { end(); }
        }
        if (asked != null) listener.request(asked);
        listener.changed();
    }

    private void reply(String fp, byte[] record) { Conn c = conn(fp); if (c != null) net.record(c.id, record); }

    private void handle(final String from, byte[] record) throws IOException {
        DataInputStream in = Wire.reader(record);
        byte type = in.readByte();
        final String id = Wire.str(in, 64);
        Message delivered = null;
        String news = null;
        boolean callTouched = false;
        synchronized (this) {
            begin(); try {
            Contact sender = contacts.get(from);
            if (sender == null) return;
            boolean ack = false;
            invitation = null;
            if (type == ACK) {
                for (Iterator<Pending> i = pending.iterator(); i.hasNext(); ) {
                    Pending p = i.next();
                    if (p.peer.equals(from) && p.id.equals(id)) i.remove();
                }
                if (id.startsWith("u")) pruneSoon();
                for (Message m : messages) if (m.id.equals(id)) m.waiting.remove(from);
                save();
            } else if (type == GET) {
                serve(from, id, in.readInt());
            } else if (type == PART) {
                part(from, id, in.readInt(), Wire.get(in, PIECE));
            } else if (type == GONE) {
                for (Message m : messages) if (m.id.equals(id) && m.from.equals(from) && m.file != null && !m.file.done()) m.file.gone = true;
                save();
                pump();
            } else if (type == GOT) {
                ack = true;
                for (Message m : messages) if (m.id.equals(id) && m.from.equals(myFp) && m.file != null) m.file.missing.remove(from);
                save();
            } else if (type == MSG || type == FILE) {
                String gid = Wire.str(in, 64);
                long time = in.readLong();
                String text = Wire.str(in, MAX_TEXT);
                Attachment file = type == FILE ? Attachment.read(in) : null;
                // A group message can arrive before the group itself: leave it unacknowledged and it is resent.
                ack = permitted(sender, gid) || leftGroups.containsKey(gid) || groups.containsKey(gid) && groups.get(gid).out;
                if (permitted(sender, gid) && seen.add(from + id)) {
                    while (seen.size() > 20000) { Iterator<String> i = seen.iterator(); i.next(); i.remove(); }
                    fresh.add(from + id);
                    delivered = new Message();
                    delivered.id = id; delivered.chat = gid.isEmpty() ? from : gid;
                    delivered.from = from; delivered.text = clip(text, MAX_CHARS); delivered.time = time;
                    if (file != null) {
                        file.blob = Crypto.hex(Crypto.random(16));
                        // Photos and voice messages arrive by themselves; anything bigger or stranger waits for a tap.
                        // So does anything from someone we do not know ourselves, or from a group we have not joined.
                        file.wanted = sender.direct && !invited(gid) && (file.kind.equals("image") && file.size <= AUTO_IMAGE || file.kind.equals("voice") && file.size <= AUTO_VOICE);
                        delivered.file = file;
                    }
                    addMessage(delivered);
                    if (!stir(delivered.chat)) delivered = null;
                    save();
                }
            } else if (type == GROUP) {
                ack = leftGroups.containsKey(id) || acceptGroup(sender, id, in);
            } else if (type == GROUP_SET) {
                ack = acceptGroupSet(sender, in);
                callTouched = true;
            } else if (type == GROUP_LEFT) {
                ack = true;
                callTouched = goodbye(sender, in);
            } else if (type == PLAN || type == MARK) {
                String[] out = new String[1];
                ack = type == PLAN ? acceptPlan(sender, id, in, out) : acceptMark(sender, id, in, out);
                news = out[0];
            } else if (type == FACE_ASK) {
                if (sender.direct && sender.accepted && !myFace.isEmpty()) reply(from, reliable(FACE, "f", storage.getPiece(myFace, 0)));
            } else if (type == FACE) {
                acceptFace(sender, in);
            } else if (type == CALL_INVITE) {
                String gid = Wire.str(in, 64);
                if (permitted(sender, gid) && !invited(gid)) {
                    if (call == null && line.compareAndSet(null, this)) {
                        newCall(id, gid.isEmpty() ? from : gid);
                        call.ringing = true;
                        call.joined.add(from);
                        callTouched = true;
                    } else if (call == null || !call.id.equals(id)) {
                        reply(from, signal(CALL_LEAVE, id, ""));  // busy
                    }
                }
            } else if (call != null && call.id.equals(id) && peers(call.chat).contains(from)) {
                if (type == CALL_ACCEPT && !callFull() && call.joined.add(from)) {
                    if (!call.ringing) { connected(); reply(from, signal(CALL_ACCEPT, id, "")); }
                    callTouched = true;
                } else if (type == CALL_LEAVE) {
                    leftCall(from);
                    callTouched = true;
                }
            }
            if (invitation != null) { delivered = invitation; invitation = null; }
            if (ack) reply(from, reliable(ACK, id, new byte[0]));
            if (type == FILE || type == CALL_LEAVE) pump();
            done(); } finally { end(); }
        }
        if (delivered != null) listener.message(delivered);
        if (news != null) listener.plan(news);
        if (type == ACK || type == MSG || type == GROUP || type >= FILE) listener.changed();
        if (callTouched) listener.callChanged();
    }

    private boolean permitted(Contact from, String gid) {
        if (gid.isEmpty()) return from.direct;
        Group g = groups.get(gid);
        return g != null && !g.out && g.members.contains(from.fp);
    }

    /** Only a direct contact can put us in a group. */
    private boolean acceptGroup(Contact creator, String id, DataInputStream in) throws IOException {
        if (!creator.direct || !id.matches("g[0-9a-f]{32}")) return false;
        Group old = groups.get(id);
        if (old != null) return true;  // later news got here first
        Group g = new Group();
        g.id = id; g.creator = creator.fp; g.name = clip(Wire.str(in, 256), 40);
        int n = in.readInt();
        if (n < 2 || n > MAX_LIST) return false;
        List<Contact> learned = new ArrayList<Contact>();
        for (int i = 0; i < n; i++) {
            Contact c = new Contact();
            c.key = Wire.get(in, 200);
            try { Crypto.checkPublicKey(c.key); } catch (Exception e) { return false; }
            c.fp = Crypto.fingerprint(c.key);
            c.name = clip(Wire.str(in, 256), 40);
            c.onion = Wire.str(in, 100);
            if (!ONION.matcher(c.onion).matches() || g.members.contains(c.fp)) return false;
            g.members.add(c.fp);
            if (!c.fp.equals(myFp) && !contacts.containsKey(c.fp)) learned.add(c);
        }
        if (!g.members.contains(myFp) || !g.members.contains(creator.fp)) return false;
        for (Contact c : learned) contacts.put(c.fp, c);
        groups.put(id, g);
        invitation = askFirst(g, creator.fp);
        save();
        updateAllowed();
        return true;
    }

    // ---- being asked ----
    // Someone we know can put us in a group, but until we have said yes it is only an invitation: it does not ring, remind
    // or notify, fetches nothing, and we neither call nor answer the people in it whom we do not know ourselves.

    private boolean invited(String gid) { return !setting("ask:" + gid).isEmpty(); }
    /** Who invited us to this group, or null if we have joined it. */
    public synchronized String invitedBy(String gid) { return invited(gid) ? title(setting("ask:" + gid)) : null; }

    /** Returns what to announce. */
    private Message askFirst(Group g, String by) {
        settings.put("ask:" + g.id, by);
        unread.put(g.id, 1);
        Message m = new Message();
        m.id = ""; m.chat = g.id; m.from = by; m.text = ""; m.note = true;
        return m;
    }

    private void mustJoin(String chat) { if (invited(chat)) throw new IllegalStateException("Join this group first."); }

    public void join(String gid) {
        synchronized (this) {
            begin(); try {
            if (invited(gid)) {
                List<Contact> fresh = new ArrayList<Contact>();
                for (String f : peers(gid)) { Contact c = contacts.get(f); if (c != null && !reachable(c)) fresh.add(c); }
                settings.remove("ask:" + gid);
                unread.remove(gid);
                save();
                updateAllowed();
                for (Contact c : fresh) admit(c);
            }
            done(); } finally { end(); }
        }
        listener.changed();
    }

    /**
     * Whether we call them and let them in: people we know, those in a group we joined, and whoever is still owed the news
     * that we left one.
     */
    private boolean reachable(Contact c) {
        if (c.direct) return true;
        for (Group g : groups.values()) if (!g.out && !invited(g.id) && g.members.contains(c.fp)) return true;
        for (Pending p : pending) if (p.peer.equals(c.fp) && p.id.startsWith("u")) return true;
        return false;
    }

    /** Counts news in a chat, unless we have only been invited to it. Returns whether it is worth telling. */
    private boolean stir(String chat) {
        if (invited(chat)) return false;
        unread.put(chat, unread(chat) + 1);
        return true;
    }

    // ---- changing a group ----

    private void note(String chat, String text) {
        Message m = new Message();
        m.id = "n" + Crypto.hex(Crypto.random(16));
        m.chat = chat; m.from = ""; m.text = text; m.time = System.currentTimeMillis(); m.note = true;
        addMessage(m);
    }

    private Contact self() {
        Contact c = new Contact();
        c.fp = myFp; c.key = me.publicKey(); c.name = myName; c.onion = myOnion;
        return c;
    }

    // ---- who is in it ----
    // The owner says who the admins are, and every admin can add and remove people. Each change to a person carries a
    // version above all that its author knew of, and of two changes to the same person the later one counts. So lists are
    // merged, not replaced: admins who act at the same moment do not undo each other, and everyone ends up with the same
    // people in whatever order the news arrives. The same rules, step by step, are in native/net/core/groups.go.

    private void sendGroup(final Group g, Collection<String> to) {
        g.tidy();
        byte[] body = Wire.build(new Wire.Writer() { public void write(DataOutputStream o) throws IOException {
            Wire.str(o, g.id); o.writeInt(g.version); Wire.str(o, g.name); Wire.str(o, g.creator);
            o.writeInt(g.members.size());
            for (String f : g.members) {
                Contact c = f.equals(myFp) ? self() : contacts.get(f);
                Wire.put(o, c.key); Wire.str(o, c.name); Wire.str(o, c.onion);
            }
            o.writeInt(g.proof.size());
            for (Decision d : g.proof) d.write(o);
            o.writeInt(g.marks.size());
            for (Map.Entry<String, Integer> e : g.marks.entrySet()) { Wire.str(o, e.getKey()); o.writeInt(e.getValue()); }
            o.writeInt(g.byes.size());
            for (Bye b : g.byes) b.write(o);
        } });
        for (String f : to) if (contacts.containsKey(f)) sendReliable(f, "u" + Crypto.hex(Crypto.random(16)), reliableBody(GROUP_SET, body));
    }

    /** Sends our list to everyone in it, and to others it concerns. Changes are marked with g.version + 1 beforehand. */
    private void publish(Group g, Collection<String> others) {
        g.version++;
        Set<String> to = new LinkedHashSet<String>(g.members);
        to.addAll(others);
        to.remove(myFp);
        sendGroup(g, to);
    }
    private void publish(Group g, String... others) { publish(g, Arrays.asList(others)); }

    /** Makes and signs a decision. Only the owner's own device can. */
    private void decide(Group g, String owner, Collection<String> admins) {
        Decision d = new Decision();
        d.version = g.version + 1; d.owner = owner; d.admins.addAll(admins); d.key = me.publicKey();
        try { d.sig = me.signDigest(Crypto.sha256(d.text(g.id))); } catch (Exception e) { throw new IllegalStateException("That did not work. Try again."); }
        g.take(d);
    }

    private static List<String> without(Collection<String> l, String s) { List<String> r = new ArrayList<String>(l); while (r.remove(s)) { } return r; }

    private Group mine(String id) {
        Group g = groups.get(id);
        if (g == null || g.out || !g.admin(myFp)) throw new IllegalArgumentException("Only the group's admins can do that.");
        return g;
    }

    private Group owned(String id) {
        Group g = mine(id);
        if (!g.creator.equals(myFp)) throw new IllegalArgumentException("Only the group's owner can do that.");
        return g;
    }

    /** Admin only. New people see what is said from now on. */
    public void addToGroup(String id, List<String> fps) {
        synchronized (this) {
            begin(); try {
            Group g = mine(id);
            if (myOnion.isEmpty()) throw new IllegalStateException("Still connecting. Try again in a moment.");
            List<String> added = new ArrayList<String>();
            for (String f : fps) {
                Contact c = contacts.get(f);
                if (c != null && c.direct && c.accepted && !g.members.contains(f) && !added.contains(f)) added.add(f);
            }
            if (added.isEmpty()) return;
            if (g.members.size() + added.size() > MAX_MEMBERS) throw new IllegalArgumentException("A group can have " + MAX_MEMBERS + " people at most.");
            g.members.addAll(added);
            for (String f : added) { g.marks.put(f, g.version + 1); note(id, "You added " + title(f)); }
            publish(g);
            for (String f : added) relayPlans(g, f);
            save();
            done(); } finally { end(); }
        }
        listener.changed();
    }

    public void removeFromGroup(String id, String fp) {
        synchronized (this) {
            begin(); try {
            Group g = mine(id);
            if (fp.equals(myFp) || !g.members.contains(fp)) return;
            if (g.admin(fp) && !g.creator.equals(myFp)) throw new IllegalArgumentException("Only the group's owner can remove another admin.");
            note(id, "You removed " + title(fp));
            dropMember(g, fp);
            g.marks.put(fp, g.version + 1);
            if (g.admins.contains(fp)) decide(g, myFp, without(g.admins, fp));
            publish(g, fp);
            save();
            done(); } finally { end(); }
        }
        listener.changed();
        listener.callChanged();
    }

    /** Makes someone an admin as well, or an ordinary member again. */
    public void setAdmin(String id, String fp, boolean yes) {
        synchronized (this) {
            begin(); try {
            Group g = owned(id);
            if (fp.equals(myFp) || !g.members.contains(fp) || g.admins.contains(fp) == yes) return;
            List<String> admins = without(g.admins, fp);
            if (yes) admins.add(fp);
            decide(g, myFp, admins);
            note(id, title(fp) + (yes ? " is now an admin" : " is no longer an admin"));
            publish(g);
            // Their own tasks are refused from now on, so whatever they had not got round to delivering comes from us.
            if (!yes) for (String f : without(g.members, myFp)) relayPlans(g, f);
            save();
            done(); } finally { end(); }
        }
        listener.changed();
    }

    /** Hands the group over. We stay an admin. */
    public void makeOwner(String id, String fp) {
        synchronized (this) {
            begin(); try {
            Group g = owned(id);
            if (fp.equals(myFp) || !g.members.contains(fp)) return;
            List<String> admins = without(g.admins, fp);
            admins.add(myFp);
            decide(g, fp, admins);
            note(id, title(fp) + " is now the owner");
            publish(g);
            save();
            done(); } finally { end(); }
        }
        listener.changed();
    }

    /** Takes someone out of our copy: nothing more goes to them, and if they are in its call they drop out. */
    private void dropMember(Group g, String fp) {
        g.members.remove(fp);
        Set<String> ids = new HashSet<String>();
        for (Message m : messages) if (m.chat.equals(g.id)) {
            ids.add(m.id);
            m.waiting.remove(fp);
            if (m.file != null) m.file.missing.remove(fp);
        }
        for (Iterator<Pending> i = pending.iterator(); i.hasNext(); ) { Pending p = i.next(); if (p.peer.equals(fp) && (ids.contains(p.id) || plans.containsKey(planId(p.id)) && plans.get(planId(p.id)).chat.equals(g.id))) i.remove(); }
        if (call != null && call.chat.equals(g.id) && call.joined.contains(fp)) leftCall(fp);
    }

    /** An owner who leaves passes that on, to an admin if there is one, or else to whoever has been there longest. */
    private void leaveGroup(final Group g) {
        if (!g.out && g.members.size() > 1) {
            boolean owner = g.creator.equals(myFp);
            g.members.remove(myFp);
            final Bye bye = new Bye();
            bye.version = g.version; bye.key = me.publicKey();
            try { bye.sig = me.signDigest(Crypto.sha256(bye.text(g.id))); } catch (Exception e) { /* then only the owner can pass it on */ }
            byte[] body = Wire.build(new Wire.Writer() { public void write(DataOutputStream o) throws IOException { Wire.str(o, g.id); bye.write(o); } });
            // The owner has to hear it for certain, and passes it on. The rest are told if they are connected: once they know
            // it from the owner they no longer let us in, so a goodbye still waiting for them would wait for ever.
            for (String f : g.members) {
                if (f.equals(g.creator)) sendReliable(f, "u" + Crypto.hex(Crypto.random(16)), reliableBody(GROUP_LEFT, body));
                else reply(f, reliable(GROUP_LEFT, "u", body));
            }
            if (owner) resign(g);  // after the goodbye, so it reads in that order
        }
        groups.remove(g.id);
        settings.remove("ask:" + g.id);
        leftGroups.put(g.id, g.version);
    }

    /** We are the owner and not in it any more. */
    private void resign(Group g) {
        String heir = g.heir();
        decide(g, heir, without(g.admins, heir));
        g.marks.put(myFp, g.version + 1);
        publish(g);
        settings.put("resigned:" + g.id, String.valueOf(g.version));
    }

    /** Someone left by themselves. Returns whether that is news. */
    private boolean goodbye(Contact from, DataInputStream in) throws IOException {
        Group g = groups.get(Wire.str(in, 64));
        if (g == null || g.out || !g.members.contains(from.fp)) return false;
        Bye b = new Bye();
        b.version = g.version; b.key = from.key;
        if (in.available() > 0) {  // nothing more before 0.10
            b = Bye.read(in);
            if (!Crypto.fingerprint(b.key).equals(from.fp)) return false;
        }
        if (!gone(g, b)) return false;
        if (g.creator.equals(myFp)) publish(g);  // so that nobody puts them back from an older list
        else if (b.sig.length > 0) sendGroup(g, Arrays.asList(g.creator));  // they may have thought that we are the owner
        pruneSoon();
        save();
        return true;
    }

    /** Takes someone out who has said that they left. Returns false if that is not so, or no news. */
    private boolean gone(Group g, Bye b) {
        String fp = Crypto.fingerprint(b.key);
        int at = b.version + 1;
        if (!g.members.contains(fp) || fp.equals(myFp) || at <= g.mark(fp) || at > g.version + MAX_LEAP || b.sig.length > 0 && !Crypto.verify(b.key, b.text(g.id), b.sig)) return false;  // or they have been added back since
        note(g.id, title(fp) + " left");
        boolean wasAdmin = g.admins.contains(fp);
        dropMember(g, fp);
        g.marks.put(fp, at);
        g.version = Math.max(g.version, at);
        if (b.sig.length > 0) { g.byes.add(b); if (g.byes.size() > Bye.MAX) g.byes.remove(0); }
        if (wasAdmin && g.creator.equals(myFp)) {
            decide(g, myFp, without(g.admins, fp));
            for (String f : without(g.members, myFp)) relayPlans(g, f);
        }
        return true;
    }

    private static final String SLOT = "#";
    /** A record whose id is filled in by sendReliable. */
    private static byte[] reliableBody(byte type, byte[] body) { return reliable(type, SLOT, body); }

    /** A list as it arrived. */
    private static final class GroupNews {
        String id, name, owner;
        int version;
        final Map<String, Contact> people = new LinkedHashMap<String, Contact>();
        final List<Decision> chain = new ArrayList<Decision>();
        /** By the last of them. */
        List<String> admins = new ArrayList<String>();
        Map<String, Integer> marks = new HashMap<String, Integer>();
        final List<Bye> byes = new ArrayList<Bye>();
        /** From before 0.10: only the owner sends one, and it is the whole truth. */
        boolean old;
        int roles() { return chain.isEmpty() ? 0 : chain.get(chain.size() - 1).version; }
        int mark(String fp) { Integer v = marks.get(fp); return v == null ? 0 : v; }

        /** Null if it is not a proper one. */
        static GroupNews read(DataInputStream in) throws IOException {
            GroupNews s = new GroupNews();
            s.id = Wire.str(in, 64); s.version = in.readInt(); s.name = clip(Wire.str(in, 256), 40); s.owner = Wire.str(in, 64);
            int n = in.readInt();
            if (!s.id.matches("g[0-9a-f]{32}") || s.version < 0 || s.version > 1 << 30 || n < 1 || n > MAX_LIST) return null;
            for (; n > 0; n--) {
                Contact c = new Contact();
                c.key = Wire.get(in, 200);
                try { Crypto.checkPublicKey(c.key); } catch (Exception e) { return null; }
                c.fp = Crypto.fingerprint(c.key);
                c.name = clip(Wire.str(in, 256), 40);
                c.onion = Wire.str(in, 100);
                if (!ONION.matcher(c.onion).matches() || s.people.put(c.fp, c) != null) return null;
            }
            if (s.old = in.available() == 0) return s;
            n = in.readInt();
            if (n < 0 || n > Decision.MAX) return null;
            for (; n > 0; n--) {
                Decision d = Decision.read(in);
                try { Crypto.checkPublicKey(d.key); } catch (Exception e) { return null; }
                if (d.version > s.version) return null;
                s.chain.add(d);
                s.owner = d.owner; s.admins = d.admins;
            }
            n = in.readInt();
            if (n < 0 || n > MAX_LIST + Group.MAX_GONE) return null;
            for (; n > 0; n--) {
                String f = Wire.str(in, 64);
                int v = in.readInt();
                if (v < 0 || v > s.version) return null;
                s.marks.put(f, v);
            }
            n = in.readInt();
            if (n < 0 || n > Bye.MAX) return null;
            for (; n > 0; n--) s.byes.add(Bye.read(in));
            return s;
        }
    }

    private void meet(GroupNews s) { for (Contact c : s.people.values()) if (!c.fp.equals(myFp) && !contacts.containsKey(c.fp)) contacts.put(c.fp, c); }

    /** Returns whether to confirm it; without that it is sent again, for when other news has to come first. */
    private boolean acceptGroupSet(Contact sender, DataInputStream in) throws IOException {
        GroupNews s = GroupNews.read(in);
        if (s == null) return false;
        boolean here = s.people.containsKey(myFp), claims = s.owner.equals(sender.fp) || s.admins.contains(sender.fp)
                || !s.chain.isEmpty() && Crypto.fingerprint(s.chain.get(s.chain.size() - 1).key).equals(sender.fp);  // an owner's last word as they hand it over and leave
        Group g = groups.get(s.id);
        String who = title(sender.fp);
        if (g == null || g.out) {
            // Only what was decided about us since we went counts. The list itself may be newer, from someone yet to hear it.
            boolean went = g != null || leftGroups.containsKey(s.id);
            int left = !went ? 0 : g == null ? leftGroups.get(s.id) : g.marks.containsKey(myFp) && !s.old ? g.mark(myFp) : g.version;
            if (!here && g == null && sender.direct && s.mark(myFp) > left) {
                leftGroups.put(s.id, s.mark(myFp));  // we were taken out before we had even heard that someone put us in
                save();
            }
            if (!here || went && s.owner.equals(myFp) && !s.old && g == null && s.mark(myFp) <= left) {
                // They made us the owner while we were leaving. But never hand the same group over twice, or it would split.
                String r = setting("resigned:" + s.id);
                if (here && s.version <= left + MAX_LEAP && s.roles() > (r.isEmpty() ? 0 : Integer.parseInt(r)) && s.people.size() > 1) {
                    g = fromNews(s);
                    g.members.remove(myFp);
                    meet(s);
                    resign(g);
                    leftGroups.put(g.id, g.version);
                    save();
                    updateAllowed();
                }
                return true;
            }
            if (g != null && !s.old && !g.creator.equals(myFp) && g.follow(s.chain) && g.creator.equals(myFp)) {  // or while someone else was removing us
                meet(s);
                g.out = false; g.name = s.name; g.marks = s.marks; g.version = Math.max(g.version, s.version);
                g.members.clear(); g.members.addAll(s.people.keySet());
                g.marks.put(myFp, g.version + 1);
                note(g.id, "You are now the owner");
                publish(g);
                save();
                updateAllowed();
                return true;
            }
            if (went && (s.old ? s.version : s.mark(myFp)) <= left) return true;
            // Only someone we know ourselves can put us in a group.
            if (!claims) return true;
            if (!sender.direct) return false;
            leftGroups.remove(s.id);
            meet(s);
            g = fromNews(s);
            groups.put(g.id, g);
            note(g.id, who + " added you");
            invitation = askFirst(g, sender.fp);
        } else if (!merge(g, s, sender, who)) return true;
        pruneSoon();
        save();
        updateAllowed();
        return true;
    }

    private static Group fromNews(GroupNews s) {
        Group g = new Group();
        g.id = s.id; g.name = s.name; g.creator = s.owner; g.version = s.version; g.admins = new ArrayList<String>(s.admins); g.roles = s.roles();
        g.proof = s.chain; g.marks = s.marks; g.byes = s.byes;
        g.members.addAll(s.people.keySet());
        return g;
    }

    private static boolean differs(Group g, GroupNews s) { return g.members.size() != s.people.size() || !s.people.keySet().containsAll(g.members); }

    /** Takes in what an admin's list knows and ours does not. Returns false if there was nothing to take. */
    private boolean merge(Group g, GroupNews s, Contact sender, String who) {
        if (s.version > g.version + MAX_LEAP || s.old && s.version <= g.version) return false;
        String owner = g.creator;
        List<String> admins = g.admins;
        boolean boss = owner.equals(sender.fp);
        if (s.old && boss && !s.owner.equals(owner)) {  // from before decisions were signed, but from the owner's own mouth
            g.creator = s.owner; g.admins = new ArrayList<String>();
            tellRoles(owner, admins, g, s);
        } else if (g.follow(s.chain)) tellRoles(owner, admins, g, s);
        boss |= g.creator.equals(sender.fp);
        // What an owner sends along with handing it over is still theirs to say.
        Decision last = s.chain.isEmpty() ? null : s.chain.get(s.chain.size() - 1);
        boss |= last != null && last.version == s.version && s.version == g.roles && Crypto.fingerprint(last.key).equals(sender.fp);
        boolean left = false;
        for (Bye b : s.byes) left |= b.sig.length > 0 && gone(g, b);
        if (left && g.creator.equals(myFp)) publish(g);
        // What an admin did before leaving counts, though the goodbye got here first.
        boolean parting = g.admins.contains(sender.fp) && !g.members.contains(sender.fp) && s.version < g.mark(sender.fp);
        if (!boss && !g.admin(sender.fp) && !parting) {
            if (!g.creator.equals(myFp)) {
                // Perhaps they were one when they made this change, and have stopped since. The owner knows, and answers.
                if (differs(g, s)) sendGroup(g, Arrays.asList(g.creator));
                save();
                return false;
            }
            // They were an admin until we said otherwise, and may have changed something without knowing. Others may have
            // believed them, so say it once more, with a version above theirs.
            boolean again = false;
            int top = Math.max(s.version, g.version);
            for (Map.Entry<String, Integer> e : s.marks.entrySet()) {
                String f = e.getKey();
                if (e.getValue() > 0 && e.getValue() >= g.mark(f) && s.people.containsKey(f) != g.members.contains(f)) { again = true; g.marks.put(f, top + 1); }
            }
            if (again) {
                g.version = top;
                meet(s);  // for as long as it takes to tell them
                List<String> all = new ArrayList<String>(s.people.keySet());
                all.add(sender.fp);
                publish(g, all);
            } else if (differs(g, s)) sendGroup(g, Arrays.asList(sender.fp));
            save();
            return false;
        }
        if (s.old) {  // the whole truth, from someone who knows no marks
            for (String f : s.people.keySet()) if (!g.members.contains(f)) s.marks.put(f, s.version);
            for (String f : g.members) if (!s.people.containsKey(f)) s.marks.put(f, s.version);
        }
        List<String> came = new ArrayList<String>();
        boolean insist = false, news = false;  // news: we know something they do not
        for (Map.Entry<String, Integer> e : g.marks.entrySet()) news |= e.getValue() > s.mark(e.getKey());
        Set<String> everyone = new LinkedHashSet<String>(g.members);
        everyone.addAll(s.people.keySet());
        everyone.addAll(s.marks.keySet());
        for (String f : everyone) {
            int v = s.mark(f), mine = g.mark(f);
            boolean was = g.members.contains(f), is = s.people.containsKey(f);
            // Of two changes with the same version, going wins. With none at all it is from before 0.10, which only the owner knows.
            if (v < mine || v == mine && (was == is || is && v > 0 || v == 0 && !boss)) continue;
            if (was && !is && !boss && !f.equals(sender.fp) && g.admin(f)) {
                if (g.creator.equals(myFp)) { insist = true; g.marks.put(f, Math.max(g.version, s.version) + 1); }
                continue;  // only the owner can do that, and if that is us we say so
            }
            g.marks.put(f, v);
            if (is && !was) {
                came.add(f);
                g.members.add(f);
                if (!f.equals(myFp)) note(g.id, who + " added " + s.people.get(f).name);
            } else if (was && !is && f.equals(myFp)) {
                putOut(g, s, who);
                return true;
            } else if (was && !is) {
                note(g.id, title(f) + " is no longer in the group");  // removed, or left and we have yet to hear it from them
                dropMember(g, f);
            }
        }
        meet(s);
        g.version = Math.max(g.version, s.version);
        if (boss) g.name = s.name;
        // Another admin's newcomers have only that admin's list: if ours knows more, they need it from us. And whoever the
        // sender did not know of has not had theirs.
        if (insist) publish(g, sender.fp);
        else if (g.admin(myFp)) {
            List<String> to = new ArrayList<String>();
            if (news || g.creator.equals(myFp)) to.addAll(came);  // from the owner in any case, so that they know who that is
            for (String f : g.members) if (!f.equals(myFp) && !s.people.containsKey(f)) to.add(f);
            to.remove(myFp);
            if (!to.isEmpty()) sendGroup(g, to);
        }
        return true;
    }

    /** Says in the chat what has changed about who is what. */
    private void tellRoles(String owner, List<String> admins, Group g, GroupNews s) {
        if (!g.creator.equals(owner)) tellRole(g, s, g.creator, "now the owner");
        for (String f : g.admins) if (!f.equals(owner) && !admins.contains(f)) tellRole(g, s, f, "now an admin");
        for (String f : admins) if (!f.equals(g.creator) && !g.admins.contains(f) && s.people.containsKey(f)) {
            tellRole(g, s, f, "no longer an admin");
            if (f.equals(myFp)) dropTasks(g);
        }
        if (g.creator.equals(myFp) && !g.admins.contains(owner))
            for (String f : without(g.members, myFp)) if (s.people.containsKey(f)) relayPlans(g, f);  // whatever the last owner had not got round to delivering
    }

    private void tellRole(Group g, GroupNews s, String f, String what) {
        if (f.equals(myFp)) note(g.id, "You are " + what);
        else if (s.people.containsKey(f)) note(g.id, s.people.get(f).name + " is " + what);
        else if (contacts.containsKey(f)) note(g.id, title(f) + " is " + what);
    }

    /** We were removed. */
    private void putOut(Group g, GroupNews s, String who) {
        note(g.id, who + " removed you");
        if (call != null && call.chat.equals(g.id)) endCall();
        for (String f : without(g.members, myFp)) dropMember(g, f);
        g.out = true;
        g.version = Math.max(g.version, s.version);
        settings.remove("ask:" + g.id);
    }

    // ---- tasks and meetings ----
    // A group's admins make its tasks, and any member can finish one. Anyone can call a meeting; whoever called it, or an
    // admin, can change it. The highest version wins, or of two equal ones the same one everywhere (beats); answers are
    // settled by Mark.

    private static final Pattern PLAN_ID = Pattern.compile("p[0-9a-f]{32}\\.[vm][0-9]{1,10}");
    private static final int MAX_PLANS = 300, MAX_NOTES = 1000;
    private static final long DAY = 24 * 60 * 60 * 1000L, FAR = 4102444800000L;  // the year 2100

    private static String planId(String pendingId) { int dot = pendingId.indexOf('.'); return dot < 0 ? pendingId : pendingId.substring(0, dot); }

    /** For one chat, or all of them for null. */
    public synchronized List<Plan> plans(String chat) {
        List<Plan> r = new ArrayList<Plan>();
        for (Plan p : plans.values()) if (p.version > 0 && !p.gone && (chat == null ? active(p) : p.chat.equals(chat))) r.add(p);
        return r;
    }

    private boolean active(Plan p) { Group g = groups.get(p.chat); return p.chat.isEmpty() || g != null && !g.out && !invited(p.chat) || contacts.containsKey(p.chat) && contacts.get(p.chat).direct; }
    private boolean admin(String chat) { Group g = groups.get(chat); return g != null && !g.out && g.admin(myFp); }
    public synchronized boolean canChange(Plan p) { return active(p) && (p.chat.isEmpty() || admin(p.chat) || p.meeting && p.owner.equals(myFp)); }

    /** Who finished a task, or null. */
    public synchronized String doneBy(Plan p) { Mark m = p.marks.get(""); return m != null && m.value == 1 ? m.by : null; }
    public synchronized long doneAt(Plan p) { Mark m = p.marks.get(""); return m == null ? 0 : m.time; }
    /** 1 coming, -1 not coming, 0 has not said (since the time was last changed). */
    public synchronized int coming(Plan p, String fp) {
        if (p.owner.equals(fp) && !p.marks.containsKey(fp)) return 1;
        Mark m = p.marks.get(fp);
        return m == null || m.about != p.at && !p.owner.equals(fp) ? 0 : m.value;
    }

    /** id is empty for a new one. Returns its id. */
    public String savePlan(String id, String chat, boolean meeting, String title, String notes, long at, int mins) {
        Plan p;
        synchronized (this) {
            begin(); try {
            title = clip(title.trim().replaceAll("\\s+", " "), 100);
            if (title.isEmpty()) throw new IllegalArgumentException(meeting ? "Give the meeting a name." : "Say what needs doing.");
            if (at < 0 || at > FAR || meeting && at == 0) throw new IllegalArgumentException("Choose a date and time.");
            mustJoin(chat);
            long now = System.currentTimeMillis();
            if (id.isEmpty()) {
                if (!meeting && !admin(chat)) throw new IllegalArgumentException("Only the group's admins can add tasks.");
                p = new Plan();
                p.id = "p" + Crypto.hex(Crypto.random(16)); p.chat = chat; p.owner = myFp; p.meeting = meeting; p.created = now;
                if (!active(p)) throw new IllegalArgumentException("This chat is gone.");
                tidyPlans(now);
                if (count(chat) >= MAX_PLANS) throw new IllegalArgumentException("That is too many. Delete some old ones first.");
                plans.put(p.id, p);
            } else p = changeable(id);
            if (at != p.at || p.version == 0) p.told = now;
            boolean moved = p.at != at;
            p.title = title; p.notes = clip(notes.trim(), MAX_NOTES); p.at = at; p.mins = Math.max(0, Math.min(mins, 24 * 60));
            p.version++;
            if (!p.chat.isEmpty()) note(p.chat, "You " + (p.version == 1 ? meeting ? "called a meeting: " : "added a task: " : moved ? "changed the time of: " : "changed: ") + title);
            tellPlan(p);
            save();
            done(); } finally { end(); }
        }
        listener.changed();
        return p.id;
    }

    private int count(String chat) { int n = 0; for (Plan p : plans.values()) if (p.chat.equals(chat)) n++; return n; }

    private Plan changeable(String id) {
        Plan p = plans.get(id);
        if (p == null || p.gone) throw new IllegalArgumentException("That was deleted.");
        if (!canChange(p)) throw new IllegalArgumentException(p.meeting ? "Only whoever called it, or an admin, can change that." : "Only the group's admins can change tasks.");
        return p;
    }

    public void deletePlan(String id) {
        synchronized (this) {
            begin(); try {
            Plan p = changeable(id);
            if (p.chat.isEmpty()) plans.remove(id);
            else {
                p.gone = true;
                p.version++;
                note(p.chat, "You " + (p.meeting ? "cancelled the meeting: " : "deleted the task: ") + p.title);
                tellPlan(p);
            }
            save();
            done(); } finally { end(); }
        }
        listener.changed();
    }

    /** Finishes or reopens a task (1 or 0), or says whether we are coming to a meeting (1 or -1). */
    public void markPlan(String id, final int value) {
        synchronized (this) {
            begin(); try {
            final Plan p = plans.get(id);
            if (p == null || p.gone || p.version == 0) throw new IllegalArgumentException("That was deleted.");
            mustJoin(p.chat);
            if (!active(p)) throw new IllegalArgumentException("You are no longer in this group.");
            if (value != 1 && value != (p.meeting ? -1 : 0)) throw new IllegalArgumentException("Unknown answer");
            String key = p.meeting ? myFp : "";
            Mark old = p.marks.get(key);
            if (p.meeting ? coming(p, myFp) == value : value == (old == null ? 0 : old.value)) return;
            final Mark m = new Mark();
            m.by = myFp; m.n = old == null ? 1 : old.n + 1; m.value = value; m.time = System.currentTimeMillis(); m.about = p.at;
            p.marks.put(key, m);
            if (!p.meeting) note(p.chat, "You " + (value == 1 ? "finished: " : "reopened: ") + p.title);
            byte[] body = Wire.build(new Wire.Writer() { public void write(DataOutputStream o) throws IOException {
                Wire.str(o, groups.containsKey(p.chat) ? p.chat : ""); writeMark(o, m);
            } });
            for (String f : peers(p.chat)) { dropPending(f, p.id + ".m"); sendReliable(f, p.id + ".m" + m.n, reliable(MARK, p.id + ".m" + m.n, body)); }
            save();
            done(); } finally { end(); }
        }
        listener.changed();
    }

    private static void writeMark(DataOutputStream o, Mark m) throws IOException { o.writeInt(m.n); o.writeInt(m.value); o.writeLong(m.time); o.writeLong(m.about); }
    private static Mark readMark(DataInputStream in, String by) throws IOException {
        Mark m = new Mark();
        m.by = by; m.n = in.readInt(); m.value = in.readInt(); m.time = in.readLong(); m.about = in.readLong();
        if (m.n < 1 || m.value < -1 || m.value > 1 || m.time < 0) throw new IOException("bad answer");
        m.time = Math.min(m.time, System.currentTimeMillis());
        return m;
    }

    private void dropPending(String peer, String prefix) {
        for (Iterator<Pending> i = pending.iterator(); i.hasNext(); ) { Pending p = i.next(); if (p.peer.equals(peer) && p.id.startsWith(prefix)) i.remove(); }
    }

    private void tellPlan(Plan p) { for (String f : peers(p.chat)) { dropPending(f, p.id + ".v"); sendPlan(p, f, false); } }

    /** quiet: for someone who is catching up, so that a whole history is not announced as news. */
    private void sendPlan(final Plan p, String to, final boolean quiet) {
        final boolean group = groups.containsKey(p.chat);
        byte[] body = Wire.build(new Wire.Writer() { public void write(DataOutputStream o) throws IOException {
            Wire.str(o, group ? p.chat : ""); o.writeBoolean(quiet); o.writeInt(p.version); Wire.str(o, p.owner);
            o.writeBoolean(p.meeting); o.writeBoolean(p.gone); o.writeLong(p.at); o.writeLong(p.created); o.writeInt(p.mins);
            Wire.str(o, p.title); Wire.str(o, p.notes);
            Map<String, Mark> all = group && admin(p.chat) ? p.marks : new HashMap<String, Mark>();
            o.writeInt(Math.min(all.size(), 64));
            int n = 0;
            for (Map.Entry<String, Mark> e : all.entrySet()) if (n++ < 64) { Wire.str(o, e.getKey()); Wire.str(o, e.getValue().by); writeMark(o, e.getValue()); }
        } });
        sendReliable(to, p.id + ".v" + p.version, reliable(PLAN, p.id + ".v" + p.version, body));
    }

    /** Everything a group has planned, for someone who has just joined, or from a new admin. */
    private void relayPlans(Group g, String to) {
        Set<String> owed = new HashSet<String>();
        for (Pending p : pending) if (p.peer.equals(to) && p.id.contains(".v")) owed.add(planId(p.id));
        for (Plan p : new ArrayList<Plan>(plans.values())) if (p.chat.equals(g.id) && p.version > 0 && !owed.contains(p.id)) sendPlan(p, to, true);
    }

    /** Of two changes made at the same moment, everyone keeps the same one. */
    private static boolean beats(Plan p, Plan old) {
        if (p.version != old.version || p.gone != old.gone) return p.version > old.version || p.version == old.version && p.gone;
        return order(p).compareTo(order(old)) > 0;
    }
    /** Hexadecimal, so that it compares the same as the bytes do in the other core. */
    private static String order(Plan p) { return Crypto.hex(Crypto.utf8(String.format(Locale.ROOT, "%020d %06d %s\n%s", p.at, p.mins, p.title, p.notes))); }

    /** Once we are no longer an admin, tasks from us are refused. */
    private void dropTasks(Group g) {
        for (Iterator<Pending> i = pending.iterator(); i.hasNext(); ) {
            Pending w = i.next();
            Plan p = plans.get(planId(w.id));
            if (p != null && p.chat.equals(g.id) && w.id.contains(".v") && !(p.meeting && p.owner.equals(myFp))) i.remove();
        }
    }

    /** Returns whether to confirm it; without that it is sent again, for when the group's own news is still on its way. */
    private boolean acceptPlan(Contact from, String id, DataInputStream in, String[] news) throws IOException {
        if (!PLAN_ID.matcher(id).matches()) return true;
        String gid = Wire.str(in, 64), chat = gid.isEmpty() ? from.fp : gid;
        boolean quiet = in.readBoolean();
        Plan p = new Plan();
        p.id = planId(id); p.chat = chat; p.version = in.readInt(); p.owner = Wire.str(in, 64);
        p.meeting = in.readBoolean(); p.gone = in.readBoolean(); p.at = in.readLong(); p.created = in.readLong(); p.mins = in.readInt();
        p.title = clip(Wire.str(in, 1024).trim(), 100); p.notes = clip(Wire.str(in, 4096), MAX_NOTES);
        int count = in.readInt();
        if (p.version < 1 || p.version > 1000000 || p.title.isEmpty() || p.at < 0 || p.at > FAR || p.meeting && p.at == 0 || p.mins < 0 || p.mins > 24 * 60 || count < 0 || count > 64) return true;
        Group g = groups.get(gid);
        if (leftGroups.containsKey(gid) || g != null && g.out) return true;
        if (!permitted(from, gid)) return false;
        boolean boss = g != null && g.admin(from.fp);
        Plan old = plans.get(p.id);
        if (old != null && !old.chat.equals(chat)) return true;
        if (old != null && old.version > 0 && old.meeting != p.meeting) return true;
        if (old != null && old.version > 0 && !boss && !old.owner.equals(from.fp)) return g == null;  // perhaps news of a new admin has yet to arrive
        if (!p.meeting && g == null) return true;
        if (!boss && (!p.meeting || !p.owner.equals(from.fp))) return false;
        long now = System.currentTimeMillis();
        if (old == null) { tidyPlans(now); if (count(chat) >= MAX_PLANS) return true; }
        boolean known = old != null && old.version > 0;
        if (known && old.gone) return true;
        if (old != null) p.marks.putAll(old.marks);
        for (int i = 0; i < count; i++) {
            String key = Wire.str(in, 64), by = Wire.str(in, 64);
            Mark m = readMark(in, by);
            if (boss && (p.meeting ? key.equals(by) : key.isEmpty()) && !by.equals(p.meeting ? myFp : "") && m.beats(p.marks.get(key))) p.marks.put(key, m);
        }
        if (known && !beats(p, old) && !(p.gone && !old.gone)) {
            old.marks.putAll(p.marks);
            save();
            return true;
        }
        boolean moved = !known || old.at != p.at;
        p.told = moved ? now : old.told;
        if (known) p.owner = old.owner;
        plans.put(p.id, p);
        if (!quiet && !(p.gone && !known)) {
            String who = title(from.fp), thing = p.meeting ? "meeting" : "task";
            note(chat, who + (p.gone ? p.meeting ? " cancelled the meeting: " : " deleted the task: " : !known ? p.meeting ? " called a meeting: " : " added a task: " : moved ? " changed the time of: " : " changed: ") + p.title);
            if (stir(chat)) news[0] = p.gone ? p.meeting ? "Meeting cancelled" : "Task deleted" : !known ? "New " + thing : moved && !p.meeting ? "Task deadline changed" : p.meeting && moved ? "Meeting time changed" : (p.meeting ? "Meeting" : "Task") + " changed";
        }
        save();
        return true;
    }

    private boolean acceptMark(Contact from, String id, DataInputStream in, String[] news) throws IOException {
        if (!PLAN_ID.matcher(id).matches()) return true;
        String gid = Wire.str(in, 64), chat = gid.isEmpty() ? from.fp : gid;
        Mark m = readMark(in, from.fp);
        if (leftGroups.containsKey(gid) || groups.containsKey(gid) && groups.get(gid).out) return true;
        if (!permitted(from, gid)) return false;
        Plan p = plans.get(planId(id));
        if (p == null) {  // the answer has overtaken the question
            if (count(chat) >= MAX_PLANS) return true;
            p = new Plan();
            p.id = planId(id); p.chat = chat; p.created = System.currentTimeMillis();
            // Kept under both keys until we know which kind it is; the other is never looked at.
            p.marks.put("", m); p.marks.put(from.fp, m);
            plans.put(p.id, p);
            save();
            return true;
        }
        if (!p.chat.equals(chat) || p.gone) return true;
        for (String key : p.version == 0 ? Arrays.asList("", from.fp) : Arrays.asList(p.meeting ? from.fp : "")) {
            Mark old = p.marks.get(key);
            if (!m.beats(old) || m.n > (old == null ? 0 : old.n) + 10000) continue;
            p.marks.put(key, m);
            if (p.version == 0 || p.meeting || (old == null ? 0 : old.value) == m.value) continue;
            note(chat, title(from.fp) + (m.value == 1 ? " finished: " : " reopened: ") + p.title);
            if (stir(chat)) news[0] = m.value == 1 ? "A task was finished" : "A task was reopened";
        }
        save();
        return true;
    }

    /** Drops what is long over. Deleted ones are remembered for a while, so that a late copy does not bring them back. */
    private void tidyPlans(long now) {
        for (Iterator<Plan> i = plans.values().iterator(); i.hasNext(); ) {
            Plan p = i.next();
            long last = Math.max(p.created, Math.max(p.at, doneAt(p)));
            if (now - last > (p.version == 0 ? 60 : p.gone ? 90 : p.meeting || doneBy(p) != null ? 365 : 3650) * DAY) i.remove();
        }
    }

    private static final long[] TASK_WARNINGS = {DAY, DAY / 24, 0}, MEETING_WARNINGS = {DAY / 24, DAY / 144};  // before it: a day, an hour, now; an hour, ten minutes

    private boolean remindable(Plan p) { return p.version > 0 && !p.gone && p.at > 0 && active(p) && (p.meeting ? coming(p, myFp) >= 0 : doneBy(p) == null); }

    /** When the next reminder is due, or 0. */
    public synchronized long nextReminder() {
        long next = 0;
        for (Plan p : plans.values()) if (remindable(p))
            for (long w : p.meeting ? MEETING_WARNINGS : TASK_WARNINGS) if (p.at - w > p.told && (next == 0 || p.at - w < next)) next = p.at - w;
        return next;
    }

    /** What to remind the user of at this moment. Each is returned once. */
    public synchronized List<String> remind(long now) {
        List<String> r = new ArrayList<String>();
        for (Plan p : plans.values()) {
            if (!remindable(p)) continue;
            boolean due = false;
            for (long w : p.meeting ? MEETING_WARNINGS : TASK_WARNINGS) due |= p.at - w > p.told && p.at - w <= now;
            if (!due) continue;
            p.told = now;
            long left = p.at - now;
            if (p.meeting && left < -5 * 60000L) continue;  // the phone was off
            r.add(p.meeting ? left < 60000 ? "A meeting is starting" : "A meeting starts in " + span(left) : left <= 0 ? "A task's deadline has passed" : "A task is due in " + span(left));
        }
        if (!r.isEmpty()) save();  // if that fails, they stay told until a restart
        return r;
    }

    private static String span(long ms) {
        long m = Math.max(1, Math.round(ms / 60000.0));
        if (m >= 23 * 60) return "a day";
        return m >= 90 ? Math.round(m / 60.0) + " hours" : m >= 55 ? "an hour" : m == 1 ? "a minute" : m + " minutes";
    }

    // ---- the wallet's requests ----

    private final Map<Integer, Reply> asks = new HashMap<Integer, Reply>();
    private int askCount;

    /** Through this identity's own Tor circuits, to the servers listed in native/net/transport/http.go only. */
    public void http(String method, String url, String body, Reply reply) {
        synchronized (this) {
            if (net != null && netReady && torPercent == 100) {
                asks.put(++askCount, reply);
                net.http(askCount, method, url, body);
                return;
            }
        }
        reply.got(0, "");
    }

    public void http(int id, int status, byte[] body) {
        Reply r;
        synchronized (this) { r = asks.remove(id); }
        if (r != null) r.got(status, new String(body, java.nio.charset.StandardCharsets.UTF_8));
    }

    // ---- new versions of the app (see Updates) ----

    /** False if it cannot be asked now. */
    synchronized boolean update(String dir, String file, String ours, boolean fetch) {
        if (net == null || !netReady || torPercent < 100) return false;
        net.update(dir, file, ours, fetch);
        return true;
    }

    public void update(int what, String version, int percent, String notes, String path) { listener.update(what, version, percent, notes, path); }

    // ---- the Bluetooth backup, as one identity sees it (the mesh itself is in native/net/transport/mesh.go) ----
    // We always help carry other people's packets. Our own traffic takes this way only when there is no internet, or when
    // a contact without internet calls us. Only the identity on screen takes part, so that nobody nearby can tell that
    // two identities share a phone.

    private static final long MAX_NEARBY_FILE = 1L << 20;  // bigger ones wait for the internet

    private static byte[] inviteMeshKey(byte[] secret) { return Arrays.copyOf(Crypto.sha256(Crypto.utf8("strata mesh invite"), secret), 16); }

    /** What our contacts recognise us by. They get it in every hello. */
    private byte[] meshKey() { String s = setting("mesh"); return s.length() == 32 ? Crypto.unhex(s) : newMeshKey(); }
    private byte[] newMeshKey() { byte[] b = Crypto.random(16); settings.put("mesh", Crypto.hex(b)); return b; }

    /**
     * Who may learn how to recognise us nearby, and whom we look for ourselves. Never someone we blocked, although a group
     * we share keeps them in our list, nor the strangers in a group we have not joined.
     */
    private boolean recognisable(String fp) { Contact c = contacts.get(fp); return !blocked.contains(fp) && c != null && reachable(c); }

    /** Until 0.9.2, blocking someone in a shared group told them the new key. Change it once more. */
    private void rotateOnce() {
        if (!setting("mesh2").isEmpty()) return;
        settings.put("mesh2", "1");
        if (blocked.isEmpty()) return;
        for (String fp : blocked) settings.remove("mesh:" + fp);
        newMeshKey();
        save();
    }

    private void learnMeshKey(String fp, byte[] key) {
        if (!recognisable(fp)) return;
        String s = Crypto.hex(key);
        if (key.length != 16 || s.equals(settings.get("mesh:" + fp))) return;
        settings.put("mesh:" + fp, s);
        save();
        updateMesh();
    }

    private void updateMesh() {
        if (net == null) return;
        Map<String, List<byte[]>> people = new LinkedHashMap<String, List<byte[]>>();
        if (mesh) for (Contact c : contacts.values()) {
            List<byte[]> keys = new ArrayList<byte[]>();
            if (!recognisable(c.fp)) { people.put(c.fp, keys); continue; }
            String s = setting("mesh:" + c.fp);
            if (s.length() == 32) keys.add(Crypto.unhex(s));
            if (c.secret.length == 16 && (keys.isEmpty() || !c.accepted)) keys.add(inviteMeshKey(c.secret));
            people.put(c.fp, keys);
        }
        net.mesh(mesh, mesh ? Arrays.asList(meshKey(), inviteMeshKey(inviteSecret)) : new ArrayList<byte[]>(), people);
    }

    synchronized void setMesh(boolean on) {
        begin(); try {
        if (mesh == on) return;
        mesh = on;
        near.clear();
        updateMesh();
        later(new Runnable() { public void run() { listener.changed(); } });
        done(); } finally { end(); }
    }

    /** Whether this phone has any network at all. first: one identity is enough to tell the shared Tor. */
    void setOnline(boolean yes, boolean first) {
        synchronized (this) {
            if (offline == !yes) return;
            offline = !yes;
            if (first && net != null) net.online(yes);
            if (!yes) for (Conn c : conns.values()) if (!c.nearby) net.close(c.id);
            for (Contact c : contacts.values()) { c.nextDial = yes ? System.currentTimeMillis() + 3000 : 0; c.delay = 0; }
        }
        listener.changed();
    }

    private boolean internet() { return hasNetwork() && torPercent == 100; }
    public synchronized boolean hasNetwork() { return !offline && !quiet; }

    /** There is a network, but nothing comes through it. */
    public void quiet(boolean yes) {
        synchronized (this) {
            quiet = yes;
            if (yes && net != null) for (Conn c : conns.values()) if (!c.nearby) net.close(c.id);
            for (Contact c : contacts.values()) { c.nextDial = 0; c.delay = 0; }
        }
        listener.changed();
    }
    public synchronized int nearCount() { return near.size(); }
    public synchronized boolean isNearby(String fp) { Conn c = conn(fp); return c != null && c.nearby; }

    public void radio(int link, byte[] data) { listener.radio(link, data); }

    public void sawNearby(String fp, int hops) {
        boolean news;
        synchronized (this) {
            Contact c = contacts.get(fp);
            if (c == null || !recognisable(fp)) return;
            news = near.containsKey(fp) != hops > 0;
            if (hops > 0) { near.put(fp, hops); dialNearby(c); } else near.remove(fp);
        }
        if (news) listener.changed();
    }

    private void dialNearby(Contact c) {
        long now = System.currentTimeMillis();
        if (!near.containsKey(c.fp) || internet() || anyConn(c.fp) != null || now < c.nextNear || !dialing.add("near:" + c.fp)) return;
        c.nextNear = now + 20000;
        net.dialNearby(c.fp);
    }

    /** This has to wait for the internet, because the only way to them right now is Bluetooth. */
    synchronized boolean held(String peer, Attachment a) { return a.size > MAX_NEARBY_FILE && isNearby(peer); }

    /** What the radio reports: 1 a link of this size, 2 bytes, 3 the end of a link. */
    synchronized void fromRadio(int what, int link, int mtu, byte[] data) { if (net != null) net.radio(what, link, mtu, data); }

    // ---- pictures ----

    public synchronized String myFace() { return myFace; }

    /** A small JPEG, or null for none. Only accepted contacts ever get it. */
    public void setFace(byte[] jpeg) {
        synchronized (this) {
            begin(); try {
            if (jpeg != null && (jpeg.length > MAX_FACE || !"image/jpeg".equals(imageType(jpeg)))) throw new IllegalArgumentException("That picture cannot be used.");
            String old = myFace;
            if (jpeg == null) { myFace = ""; myFaceHash = new byte[0]; }
            else {
                String blob = Crypto.hex(Crypto.random(16));
                try { storage.putPiece(blob, 0, jpeg); } catch (IOException e) { throw new IllegalStateException("There is not enough space on this phone."); }
                myFace = blob;
                myFaceHash = Crypto.sha256(jpeg);
            }
            if (!old.isEmpty()) dropBlob(old);
            save();
            for (Conn c : conns.values()) { Contact k = contacts.get(c.fp); if (k != null && !c.guest) greet(c, k); }
            done(); } finally { end(); }
        }
        listener.changed();
    }

    private void faceNews(Contact k, byte[] hash) {
        if (Arrays.equals(hash, k.faceHash) && (hash.length == 0 || !k.face.isEmpty())) return;
        k.faceHash = hash;
        if (hash.length == 0) { if (!k.face.isEmpty()) dropBlob(k.face); k.face = ""; }
        else reply(k.fp, reliable(FACE_ASK, "f", new byte[0]));
        save();
    }

    private void acceptFace(Contact k, DataInputStream in) throws IOException {
        byte[] b = new byte[in.available()];
        in.readFully(b);
        if (!k.direct || b.length > MAX_FACE || !Arrays.equals(Crypto.sha256(b), k.faceHash) || !"image/jpeg".equals(imageType(b))) return;
        String blob = Crypto.hex(Crypto.random(16));
        storage.putPiece(blob, 0, b);
        if (!k.face.isEmpty()) dropBlob(k.face);
        k.face = blob;
        save();
    }

    /** The picture stored under this name, if it is ours or a contact's. */
    synchronized byte[] face(String blob) throws IOException {
        boolean known = !blob.isEmpty() && blob.equals(myFace);
        for (Contact c : contacts.values()) known |= !blob.isEmpty() && blob.equals(c.face);
        return known ? storage.getPiece(blob, 0) : null;
    }

    public synchronized String faceOf(String fp) {
        if (fp.equals(myFp)) return myFace;
        Contact c = contacts.get(fp);
        return c == null || !c.direct ? "" : c.face;
    }

    // ---- calls ----

    private void newCall(String id, String chat) {
        call = new Call();
        call.id = id; call.chat = chat; call.started = System.currentTimeMillis();
        call.tag = Arrays.copyOf(Crypto.sha256(Crypto.utf8(id)), 8);
    }

    private void connected() { if (!call.connected) { call.connected = true; call.since = System.currentTimeMillis(); } }

    private static byte[] signal(final byte type, final String id, final String gid) {
        return Wire.build(new Wire.Writer() { public void write(DataOutputStream o) throws IOException {
            o.writeByte(type); Wire.str(o, id); if (type == CALL_INVITE) Wire.str(o, gid);
        } });
    }

    /** Call signals are only meaningful now, so they wait in memory briefly and are never stored. */
    private void sendSignal(String fp, byte[] record) {
        Conn c = conn(fp);
        if (c != null) { net.record(c.id, record); return; }
        signals.add(new Object[]{fp, record, System.currentTimeMillis() + SIGNAL_MS});
        dial(contacts.get(fp), true);
    }

    public synchronized Call call() { return call; }

    /** Everyone in a call sends their voice to everyone else, and more than this is too much for a phone over Tor. */
    public synchronized boolean callFull() { return call != null && call.joined.size() >= MAX_IN_CALL - 1; }

    /** Says why not, before anyone is asked for the microphone. */
    public synchronized void canCall(String chat) {
        boolean reach = internet();
        for (String f : peers(chat)) { Conn c = conn(f); reach |= c != null && !c.nearby; }
        if (!reach) throw new IllegalStateException("Calls need the internet. Messages still work over Bluetooth.");
    }

    public void startCall(String chat) {
        synchronized (this) {
            if (call != null || peers(chat).isEmpty()) return;
            mustJoin(chat);
            canCall(chat);
            if (!line.compareAndSet(null, this)) throw new IllegalStateException("Finish your other call first.");
            newCall("c" + Crypto.hex(Crypto.random(16)), chat);
            call.outgoing = true;
            String gid = groups.containsKey(chat) ? chat : "";
            for (String f : peers(chat)) sendSignal(f, signal(CALL_INVITE, call.id, gid));
        }
        listener.callChanged();
    }

    public void answer() {
        synchronized (this) {
            if (call == null || !call.ringing) return;
            call.ringing = false;
            connected();
            for (String f : peers(call.chat)) sendSignal(f, signal(CALL_ACCEPT, call.id, ""));
        }
        listener.callChanged();
    }

    public void hangUp() {
        synchronized (this) {
            if (call == null) return;
            endCall();
        }
        listener.callChanged();
    }

    private void endCall() {
        String id = call.id;
        signals.clear();
        for (String f : peers(call.chat)) {
            Conn c = conn(f);
            if (c != null) net.record(c.id, signal(CALL_LEAVE, id, ""));
        }
        clearCall();
    }

    private void leftCall(String fp) {
        boolean was = call.joined.remove(fp);
        if (!groups.containsKey(call.chat) || was && call.joined.isEmpty()) { signals.clear(); clearCall(); }
    }

    /** Sends one voice frame to everyone who has joined. */
    public synchronized void sendAudio(final byte[] frame) {
        if (call == null || call.ringing) return;
        final Call k = call;
        byte[] b = null;
        for (String f : k.joined) {
            Conn c = conn(f);
            if (c == null || c.nearby) continue;
            if (b == null) b = Wire.build(new Wire.Writer() { public void write(DataOutputStream o) throws IOException {
                o.write(k.tag); o.writeInt(k.seq); o.write(frame);
            } });
            net.media(c.id, b);
        }
        k.seq++;
    }

    public void media(long id, byte[] data) {
        String fp;
        synchronized (this) {
            Conn c = conns.get(id);
            if (c == null || call == null || call.ringing || data.length != 12 + Voice.ENCODED || !call.joined.contains(c.fp)
                    || !Arrays.equals(Arrays.copyOf(data, 8), call.tag)) return;
            fp = c.fp;
        }
        int seq = (data[8] & 255) << 24 | (data[9] & 255) << 16 | (data[10] & 255) << 8 | data[11] & 255;
        listener.audio(fp, seq, Arrays.copyOfRange(data, 12, data.length));
    }

    private int ticks;
    private final Map<String, Long> missing = new HashMap<String, Long>();

    private void tick() {
        try {
            boolean touched = false;
            synchronized (this) {
                begin(); try {
                long now = System.currentTimeMillis();
                for (Iterator<Object[]> i = signals.iterator(); i.hasNext(); ) if ((Long) i.next()[2] < now) i.remove();
                if (call != null && !call.connected && now - call.started > RING_MS) { endCall(); touched = true; }
                if (call == null) missing.clear();
                else for (String f : new ArrayList<String>(call.joined)) {
                    if (conn(f) != null) { missing.remove(f); continue; }
                    dial(contacts.get(f), false);
                    if (!missing.containsKey(f)) missing.put(f, now);
                    else if (now - missing.get(f) > 45000) { missing.remove(f); leftCall(f); touched = true; if (call == null) break; }
                }
                if (pruneAt != 0 && now > pruneAt) { pruneAt = 0; prune(); save(); updateAllowed(); }
                for (Contact c : contacts.values()) dial(c, false);
                // Fresh keys every hour: a new handshake replaces the connection. Unacknowledged items are resent.
                if (call == null) for (Conn c : new ArrayList<Conn>(conns.values()))
                    if (c.outgoing && now - c.born > REKEY_MS) net.close(c.id);
                if (++ticks % 20 == 0) flush();
                if (!problem.isEmpty() && now > retryAt) { retryAt = now + RETRY_MS; again(); }
                pump();
                done(); } finally { end(); }
            }
            if (touched) listener.callChanged();
        } catch (RuntimeException ignored) { }
    }

    // ---- persistence ----

    private static String clip(String s, int n) { return s.length() > n ? s.substring(0, n) : s; }

    /**
     * Every change is made in full or not at all. Between begin and end nothing leaves: records for others, deletions and
     * news wait. If something has to be stored it is stored first (done), and only then do they go. If storing fails,
     * everything stored about us goes back to how it was last saved, and the waiting is thrown away. So a receipt never
     * outlives its message, and nobody is told of a change that a restart would undo.
     *
     * Blocking is the exception: it stays in force although it could not be saved, and is tried again until it is.
     */
    public static final class Unsaved extends IllegalStateException { Unsaved(Exception e) { super(NOT_SAVED, e); } }

    public static final String NOT_SAVED = "That could not be saved, so nothing was changed. This phone may be full.",
            STILL_BLOCKED = "They are blocked for now, but that could not be saved. If Strata restarts first, the block may be gone. Strata keeps trying.";
    private static final String NOT_STORED = "Strata cannot save anything at the moment. This phone may be full. New messages wait with their senders.";
    private static final long RETRY_MS = 15000;

    private int depth;
    private boolean dirty, finished;
    private NetProcess waiting;                                          // holds back what we send
    private final List<Runnable> onSaved = new ArrayList<Runnable>();
    private final List<String> fresh = new ArrayList<String>();          // what this change added to seen
    private final Set<String> enforce = new LinkedHashSet<String>();     // people this change blocks
    private byte[] last;                                                 // what was last stored
    private final Set<String> held = new LinkedHashSet<String>();        // blocked, but not stored yet
    private String heldMesh = "", torOnion = "", problem = "";
    private long retryAt;

    private void begin() {
        if (depth++ > 0) return;
        dirty = finished = false;
        waiting = net;
        if (waiting != null) waiting.hold();
    }

    /** The end of a change that went well. Stores it, or throws Unsaved. */
    private void done() {
        if (depth > 1) return;
        finished = true;
        if (dirty) try { commit(); }
        catch (IOException e) { failed(); throw new Unsaved(e); }
        for (Runnable r : onSaved) r.run();
        letGo(true);
    }

    private void end() {
        if (--depth > 0) return;
        if (!finished) {  // given up half way
            if (dirty) rollback();
            letGo(!dirty);
        }
        dirty = false;
        onSaved.clear(); fresh.clear(); enforce.clear();
        waiting = null;
    }

    private void letGo(boolean all) { if (waiting != null) waiting.letGo(all); }

    /** Marks that something has to be stored, or stores it now outside begin and end. */
    private synchronized void save() {
        if (depth > 0) { dirty = true; return; }
        try { commit(); } catch (IOException e) { rollback(); }
    }

    private void commit() throws IOException {
        if (stopped) return;  // late events must not bring back an erased identity's files
        byte[] b = snapshot();
        storage.save(b);
        last = b;
        if (held.isEmpty()) problem = "";
    }

    private void rollback() {
        seen.removeAll(fresh);
        Map<String, Contact> old = new HashMap<String, Contact>(contacts);
        Map<String, Plan> before = new HashMap<String, Plan>(plans);
        for (Map<?, ?> m : Arrays.<Map<?, ?>>asList(contacts, requests, groups, unread, settings, leftGroups, plans, fetches)) m.clear();
        for (Collection<?> c : Arrays.<Collection<?>>asList(blocked, hidden, deleted, messages, pending)) c.clear();
        load(last);
        for (Contact c : contacts.values()) {  // how hard we are trying to reach someone is not part of it
            Contact o = old.get(c.fp);
            if (o != null) { c.eager = o.eager; c.nextDial = o.nextDial; c.nextNear = o.nextNear; c.delay = o.delay; }
        }
        for (Plan p : plans.values()) {  // and nobody wants the same reminder over and over
            Plan o = before.get(p.id);
            if (o != null && o.at == p.at) p.told = Math.max(p.told, o.told);
        }
        if (!torOnion.isEmpty()) myOnion = torOnion;  // Tor says so, saved or not
        restrict();
    }

    /** The change is undone, except that anyone it blocked stays blocked. */
    private void failed() {
        for (String fp : enforce) { held.add(fp); heldMesh = setting("mesh"); }
        rollback();
        letGo(false);
        problem = held.isEmpty() ? NOT_STORED : STILL_BLOCKED;
        if (!enforce.isEmpty()) {
            if (net != null) { net.hold(); waiting = net; }
            updateAllowed();
            for (String fp : enforce) {
                Contact c = contacts.get(fp);
                for (Conn k : conns.values()) if (k.fp.equals(fp)) { if (k.guest) net.close(k.id); else if (c != null) greet(k, c); }
            }
            letGo(true);
        }
        retryAt = System.currentTimeMillis() + RETRY_MS;
        later(new Runnable() { public void run() { listener.changed(); } });
    }

    /** Puts blocks that could not be stored back in force. */
    private void restrict() {
        for (String fp : held) {
            blocked.add(fp);
            requests.remove(fp);
            settings.remove("mesh:" + fp);
            Contact c = contacts.get(fp);
            if (c != null) { c.direct = false; c.verified = false; }
            settings.put("mesh", heldMesh);
        }
    }

    private void again() {
        for (String fp : new ArrayList<String>(held)) block(fp);
        onSaved(new Runnable() { public void run() {
            held.clear();
            problem = "";
            later(new Runnable() { public void run() { listener.changed(); } });
        } });
        save();
    }

    /** Finishes what could not be stored before. Done now and then, and when the user asks. */
    public synchronized void saveAgain() { begin(); try { again(); done(); } finally { end(); } }

    /** What the user should know about storage, or nothing. */
    public synchronized String unsaved() { return problem; }
    public synchronized boolean isBlocked(String fp) { return blocked.contains(fp); }

    /** Runs once this change is stored, and never if it is not. */
    private void onSaved(Runnable r) { if (depth > 0) onSaved.add(r); else r.run(); }

    private void dropBlob(final String blob) { onSaved(new Runnable() { public void run() { storage.deleteBlob(blob); } }); }

    private void closeSoon(final long id) {
        final ScheduledExecutorService t = ticker;
        if (t != null) t.schedule(new Runnable() { public void run() { synchronized (Node.this) { if (net != null) net.close(id); } } }, 30, TimeUnit.SECONDS);
    }

    private byte[] snapshot() {
        return Wire.build(new Wire.Writer() { public void write(DataOutputStream o) throws IOException {
            o.writeInt(8);
            Wire.str(o, myName); Wire.str(o, myOnion); Wire.put(o, inviteSecret);
            for (Map<String, Contact> set : Arrays.asList(contacts, requests)) {
                o.writeInt(set.size());
                for (Contact c : set.values()) {
                    Wire.put(o, c.key); Wire.str(o, c.name); Wire.str(o, c.onion); Wire.put(o, c.secret);
                    o.writeBoolean(c.direct); o.writeBoolean(c.accepted); o.writeBoolean(c.verified);
                    Wire.str(o, c.face); Wire.put(o, c.faceHash);
                }
            }
            o.writeInt(blocked.size());
            for (String b : blocked) Wire.str(o, b);
            o.writeInt(unread.size());
            for (Map.Entry<String, Integer> e : unread.entrySet()) { Wire.str(o, e.getKey()); o.writeInt(e.getValue()); }
            o.writeInt(settings.size());
            for (Map.Entry<String, String> e : settings.entrySet()) { Wire.str(o, e.getKey()); Wire.str(o, e.getValue()); }
            o.writeInt(groups.size());
            for (Group g : groups.values()) {
                Wire.str(o, g.id); Wire.str(o, g.name); Wire.str(o, g.creator);
                o.writeInt(g.members.size());
                for (String f : g.members) Wire.str(o, f);
                o.writeInt(g.version); o.writeBoolean(g.out);
                o.writeInt(g.admins.size());
                for (String f : g.admins) Wire.str(o, f);
                o.writeInt(g.roles);
                o.writeInt(g.proof.size());
                for (Decision d : g.proof) d.write(o);
                o.writeInt(g.marks.size());
                for (Map.Entry<String, Integer> e : g.marks.entrySet()) { Wire.str(o, e.getKey()); o.writeInt(e.getValue()); }
                o.writeInt(g.byes.size());
                for (Bye b : g.byes) b.write(o);
            }
            o.writeInt(leftGroups.size());
            for (Map.Entry<String, Integer> g : leftGroups.entrySet()) { Wire.str(o, g.getKey()); o.writeInt(g.getValue()); }
            Wire.str(o, myFace); Wire.put(o, myFaceHash);
            o.writeInt(messages.size());
            for (Message m : messages) {
                Wire.str(o, m.id); Wire.str(o, m.chat); Wire.str(o, m.from); Wire.str(o, m.text); o.writeLong(m.time); o.writeBoolean(m.note);
                o.writeInt(m.waiting.size());
                for (String f : m.waiting) Wire.str(o, f);
                Attachment a = m.file;
                o.writeBoolean(a != null);
                if (a == null) continue;
                a.write(o);
                Wire.str(o, a.blob); o.writeInt(a.got); o.writeBoolean(a.wanted); o.writeBoolean(a.gone);
                o.writeInt(a.missing.size());
                for (String f : a.missing) Wire.str(o, f);
            }
            o.writeInt(pending.size());
            for (Pending p : pending) { Wire.str(o, p.id); Wire.str(o, p.peer); Wire.put(o, p.record); }
            for (Set<String> set : Arrays.asList(hidden, deleted)) {
                o.writeInt(set.size());
                for (String x : set) Wire.str(o, x);
            }
            o.writeInt(plans.size());
            for (Plan p : plans.values()) {
                Wire.str(o, p.id); Wire.str(o, p.chat); Wire.str(o, p.owner); Wire.str(o, p.title); Wire.str(o, p.notes);
                o.writeBoolean(p.meeting); o.writeBoolean(p.gone); o.writeLong(p.at); o.writeLong(p.created); o.writeLong(p.told);
                o.writeInt(p.mins); o.writeInt(p.version);
                o.writeInt(p.marks.size());
                for (Map.Entry<String, Mark> e : p.marks.entrySet()) { Wire.str(o, e.getKey()); Wire.str(o, e.getValue().by); writeMark(o, e.getValue()); }
            }
        } });
    }

    private void load(byte[] data) {
        last = data;
        if (data == null) return;
        final int big = 1 << 20;
        try {
            DataInputStream in = Wire.reader(data);
            int version = in.readInt();
            if (version < 2 || version > 8) throw new IOException("unknown format");
            myName = Wire.str(in, big); myOnion = Wire.str(in, big);
            if (version == 2) {
                in.readBoolean();  // the old direct calls switch
                if (myName.equals("Me")) myName = "";
            } else inviteSecret = Wire.get(in, 16);
            for (Map<String, Contact> set : version == 2 ? Arrays.asList(contacts) : Arrays.asList(contacts, requests))
                for (int n = in.readInt(); n > 0; n--) {
                    Contact c = new Contact();
                    c.key = Wire.get(in, 200); c.fp = Crypto.fingerprint(c.key); c.name = Wire.str(in, big); c.onion = Wire.str(in, big);
                    if (version > 2) c.secret = Wire.get(in, 16);
                    c.direct = in.readBoolean();
                    if (version > 2) { c.accepted = in.readBoolean(); c.verified = in.readBoolean(); }
                    if (version > 5) { c.face = Wire.str(in, big); c.faceHash = Wire.get(in, 32); }
                    set.put(c.fp, c);
                }
            if (version > 2) {
                for (int n = in.readInt(); n > 0; n--) blocked.add(Wire.str(in, big));
                for (int n = in.readInt(); n > 0; n--) unread.put(Wire.str(in, big), in.readInt());
                for (int n = in.readInt(); n > 0; n--) settings.put(Wire.str(in, big), Wire.str(in, big));
            }
            for (int n = in.readInt(); n > 0; n--) {
                Group g = new Group();
                g.id = Wire.str(in, big); g.name = Wire.str(in, big); g.creator = Wire.str(in, big);
                for (int k = in.readInt(); k > 0; k--) g.members.add(Wire.str(in, big));
                if (version > 5) { g.version = in.readInt(); g.out = in.readBoolean(); }
                if (version > 7) {
                    for (int k = in.readInt(); k > 0; k--) g.admins.add(Wire.str(in, big));
                    g.roles = in.readInt();
                    for (int k = in.readInt(); k > 0; k--) g.proof.add(Decision.read(in));
                    for (int k = in.readInt(); k > 0; k--) g.marks.put(Wire.str(in, big), in.readInt());
                    for (int k = in.readInt(); k > 0; k--) g.byes.add(Bye.read(in));
                }
                groups.put(g.id, g);
            }
            for (int n = in.readInt(); n > 0; n--) leftGroups.put(Wire.str(in, big), version > 5 ? in.readInt() : 1);
            if (version > 5) { myFace = Wire.str(in, big); myFaceHash = Wire.get(in, 32); }
            for (int n = in.readInt(); n > 0; n--) {
                Message m = new Message();
                m.id = Wire.str(in, big); m.chat = Wire.str(in, big); m.from = Wire.str(in, big);
                m.text = Wire.str(in, big); m.time = in.readLong(); m.note = version > 5 && in.readBoolean();
                for (int k = in.readInt(); k > 0; k--) m.waiting.add(Wire.str(in, big));
                if (version > 3 && in.readBoolean()) {
                    Attachment a = m.file = Attachment.read(in);
                    a.blob = Wire.str(in, big); a.got = in.readInt(); a.wanted = in.readBoolean(); a.gone = in.readBoolean();
                    for (int k = in.readInt(); k > 0; k--) a.missing.add(Wire.str(in, big));
                }
                messages.add(m);
                seen.add(m.from + m.id);
            }
            for (int n = in.readInt(); n > 0; n--) queue(Wire.str(in, big), Wire.str(in, big), Wire.get(in, big));
            if (version > 4) {
                for (int n = in.readInt(); n > 0; n--) hidden.add(Wire.str(in, big));
                for (int n = in.readInt(); n > 0; n--) deleted.add(Wire.str(in, big));
                seen.addAll(deleted);
            }
            if (version > 6) for (int n = in.readInt(); n > 0; n--) {
                Plan p = new Plan();
                p.id = Wire.str(in, big); p.chat = Wire.str(in, big); p.owner = Wire.str(in, big); p.title = Wire.str(in, big); p.notes = Wire.str(in, big);
                p.meeting = in.readBoolean(); p.gone = in.readBoolean(); p.at = in.readLong(); p.created = in.readLong(); p.told = in.readLong();
                p.mins = in.readInt(); p.version = in.readInt();
                for (int k = in.readInt(); k > 0; k--) { String key = Wire.str(in, big); p.marks.put(key, readMark(in, Wire.str(in, big))); }
                plans.put(p.id, p);
            }
        } catch (IOException e) {
            throw new IllegalStateException("Stored data is unreadable", e);
        }
    }
}
