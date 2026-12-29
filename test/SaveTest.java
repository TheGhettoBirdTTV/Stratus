import app.strata.core.*;
import app.strata.core.Model.*;
import java.io.*;
import java.lang.reflect.Proxy;
import java.nio.file.*;
import java.security.*;
import java.util.*;
import java.util.function.Consumer;

/**
 * What happens when the phone cannot store something, and who learns what about whom. Drives the real Node, Profiles and Api
 * with a disk that can fail and a transport that only writes down what it is told. No network. Mirrors native/net/core/commit_test.go.
 */
public class SaveTest {
    static final byte MSG = 1, ACK = 2, GROUP = 3, CALL_INVITE = 4, HELLO = 8, FILE = 9, PART = 11, GOT = 13, GROUP_SET = 14, GROUP_LEFT = 15, FACE_ASK = 16, PLAN = 18;
    static int passed;
    static void check(boolean ok, String what) { if (!ok) throw new AssertionError("FAILED: " + what); passed++; System.out.println("ok  " + what); }

    static final class Disk implements Profiles.Vault {
        final KeyPair kp; byte[] blob; boolean full; int saves;
        final Map<String, byte[]> pieces = new HashMap<>();
        Disk() { try { KeyPairGenerator g = KeyPairGenerator.getInstance("EC"); g.initialize(new java.security.spec.ECGenParameterSpec("secp256r1")); kp = g.generateKeyPair(); } catch (Exception e) { throw new RuntimeException(e); } }
        public byte[] publicKey() { return kp.getPublic().getEncoded(); }
        public byte[] signDigest(byte[] d) { return new byte[0]; }
        public byte[] load() { return blob; }
        public void save(byte[] b) throws IOException { if (full) throw new IOException("full"); saves++; blob = b; }
        public void putPiece(String b, int i, byte[] d) { pieces.put(b + "/" + i, d); }
        public byte[] getPiece(String b, int i) throws IOException { byte[] d = pieces.get(b + "/" + i); if (d == null) throw new IOException(); return d; }
        public void finishBlob(String b) { }
        public void deleteBlob(String b) { pieces.keySet().removeIf(k -> k.startsWith(b)); }
        public void keepBlobs(Set<String> n) { pieces.keySet().removeIf(k -> !n.contains(k.split("/")[0])); }
        String words = "";
        public void putPhrase(String p) { words = p; }
        public String getPhrase() { return words; }
        public void forgetPhrase() { words = ""; }
    }

    /** A phone's identities, with a list that can fail to be stored. */
    static final class Home implements Profiles.Home, Profiles.Listener {
        final Map<String, Disk> disks = new TreeMap<>();
        String index, erasing; boolean full, unreadable, stuck;
        int messages, requests, news;
        public Profiles.Vault open(String id, boolean fresh) throws Exception {
            if (!disks.containsKey(id)) { if (!fresh) throw new IOException("no key"); disks.put(id, new Disk()); }
            return disks.get(id);
        }
        public void erase(String id) throws Exception { if (stuck) throw new IOException("stuck"); disks.remove(id); }
        public String loadIndex() throws IOException { if (unreadable) throw new IOException("unreadable"); return index; }
        public void saveIndex(String s) throws IOException { if (full) throw new IOException("full"); index = s; }
        public String loadErasing() { return erasing; }
        public void saveErasing(String s) throws IOException { if (full) throw new IOException("full"); erasing = s; }
        public List<String> found() { return new ArrayList<>(disks.keySet()); }
        public void changed() { } public void callChanged() { } public void audio(String f, int s, byte[] b) { }
        public void message(Message m) { messages++; } public void request(String n) { requests++; } public void plan(String n) { news++; }
        public void radio(boolean on) { } public void radioSend(int l, byte[] b) { } public void radioClose(int l) { }
    }

    static final class Sent { int type; long conn; byte[] rec; DataInputStream in() { return Wire.reader(rec); } }

    static String netStub, torStub; static DataInputStream told; static Path dir;

    static final class Rig {
        final Home home = new Home(); Profiles p; Api api; Node n; Disk d;
        Rig() throws Exception { open(); n.setName("Me"); n.address(onion('a')); }
        void open() throws Exception {
            p = new Profiles(home, home);
            p.start(netStub, torStub, new Tor.Paths(Files.createTempDirectory(dir, "t").toFile()), 1, "");
            n = p.current().node; d = home.disks.get(p.current().id);
            told = new DataInputStream(new BufferedInputStream(new FileInputStream(dir.resolve("out").toFile())));
            api = new Api(p, (Api.Platform) Proxy.newProxyInstance(SaveTest.class.getClassLoader(), new Class<?>[]{Api.Platform.class}, (x, m, a) -> m.getReturnType() == boolean.class ? false : m.getReturnType() == int.class ? 0 : null));
            n.started(); n.progress(100);
            drain();
        }
        void reopen() throws Exception { p.stop(); told.close(); open(); }
        /** What went to the transport because of f. */
        List<Sent> sent(Runnable f) throws Exception { drain(); f.run(); return drain(); }
        List<Sent> drain() throws Exception { n.networkChanged(); return mark(); }  // ends with "renew", which marks the place
        int closed;
        void reload() throws Exception { java.lang.reflect.Method m = Node.class.getDeclaredMethod("reloadTor"); m.setAccessible(true); m.invoke(n); }
        List<Sent> mark() throws Exception {
            List<Sent> r = new ArrayList<>();
            while (true) {
                byte[] b = new byte[told.readInt()];
                told.readFully(b);
                DataInputStream in = Wire.reader(b);
                Sent s = new Sent();
                s.type = in.readByte();
                if (s.type == 10 || s.type == 11) break;
                if (s.type == 5) closed++;
                if (s.type == 4) { s.conn = in.readLong(); s.rec = Wire.get(in, 1 << 20); } else s.rec = Arrays.copyOfRange(b, 1, b.length);
                if (s.type != 5) r.add(s);
            }
            return r;
        }
        void join(Person w, long id) { n.up(id, w.fp, false, false, false); n.record(id, hello(true, null, null)); }
        Person meet(char c, long id) throws Exception { Person w = new Person(c); n.addContact(w.n.invite()); join(w, id); n.record(id, hello(true, null, null)); return w; }
        String error(String method, String a, String b) { String s = api.call(method, a, b); return s.startsWith("{\"error\"") ? s : null; }
    }

    static String onion(char c) { return new String(new char[56]).replace('\0', c) + ".onion"; }

    static final class Person { final Disk d = new Disk(); final Node n; final String fp, onion;
        Person(char c) { n = new Node(d, d, (Node.Listener) Proxy.newProxyInstance(SaveTest.class.getClassLoader(), new Class<?>[]{Node.Listener.class}, (x, m, a) -> null)); n.setName("P" + c); n.address(onion = onion(c)); fp = n.myFp; } }

    interface Body { void write(DataOutputStream o) throws IOException; }
    static byte[] rec(byte type, String id, Body b) { return Wire.build(o -> { o.writeByte(type); Wire.str(o, id); b.write(o); }); }
    static byte[] ack(String id) { return rec(ACK, id, o -> { }); }
    static byte[] text(String id, String gid, String s) { return rec(MSG, id, o -> { Wire.str(o, gid); o.writeLong(1); Wire.str(o, s); }); }
    static byte[] file(String id, String gid, String kind, int size) { return rec(FILE, id, o -> {
        Wire.str(o, gid); o.writeLong(1); Wire.str(o, "look");
        Attachment a = new Attachment(); a.kind = kind; a.name = "n"; a.mime = kind.equals("image") ? "image/jpeg" : "audio/webm"; a.size = size; a.wave = new byte[0]; a.thumb = new byte[0]; invoke(a, o); }); }
    static void invoke(Attachment a, DataOutputStream o) { try { java.lang.reflect.Method m = Attachment.class.getDeclaredMethod("write", DataOutputStream.class); m.setAccessible(true); m.invoke(a, o); } catch (Exception e) { throw new RuntimeException(e); } }
    static byte[] hello(boolean contact, byte[] face, byte[] mesh) { return rec(HELLO, "h", o -> { o.writeBoolean(contact); if (face != null || mesh != null) Wire.put(o, face == null ? new byte[0] : face); if (mesh != null) Wire.put(o, mesh); }); }
    static boolean has(List<Sent> l, byte[] r) { for (Sent s : l) if (s.type == 4 && Arrays.equals(s.rec, r)) return true; return false; }
    /** The discovery keys that went to each connection. */
    static Map<Long, String> keys(List<Sent> l) throws IOException {
        Map<Long, String> r = new HashMap<>();
        for (Sent s : l) if (s.type == 4 && s.rec[0] == HELLO) { DataInputStream in = s.in(); in.readByte(); Wire.str(in, 64); in.readBoolean(); Wire.get(in, 32); if (in.available() > 0) { byte[] k = Wire.get(in, 64); if (k.length > 0) r.put(s.conn, Crypto.hex(k)); } }
        return r;
    }
    static List<String> allowed(List<Sent> l) throws IOException { List<String> r = null; for (Sent s : l) if (s.type == 2) { r = new ArrayList<>(); DataInputStream in = s.in(); for (int i = in.readInt(); i > 0; i--) r.add(Crypto.hex(Wire.get(in, 32))); } return r; }
    static byte[] members(byte type, String id, String gid, int version, String admin, Rig r, Person... all) { return rec(type, id, o -> {
        if (type == GROUP_SET) { Wire.str(o, gid); o.writeInt(version); }
        Wire.str(o, "Crew");
        if (type == GROUP_SET) Wire.str(o, admin);
        o.writeInt(all.length + 1);
        Wire.put(o, r.d.publicKey()); Wire.str(o, "Me"); Wire.str(o, onion('a'));
        for (Person p : all) { Wire.put(o, p.d.publicKey()); Wire.str(o, p.n.name()); Wire.str(o, p.onion); } }); }

    static void receipts() throws Exception {
        for (String kind : new String[]{"text", "file"}) {
            Rig r = new Rig(); Person b = r.meet('b', 1);
            byte[] m = kind.equals("text") ? text("m1", "", "hi") : file("m1", "", "file", 100000);
            r.d.full = true;
            for (int i = 0; i < 2; i++) {
                List<Sent> l = r.sent(() -> r.n.record(1, m)); r.join(b, 1);
                check(!has(l, ack("m1")) && r.n.history(b.fp).isEmpty() && r.n.unread(b.fp) == 0 && r.home.messages == 0, kind + ": no receipt, and nothing shown, counted or announced, while it cannot be stored");
            }
            check(!r.n.unsaved().isEmpty() && r.api.call("state", "", "").contains("cannot save anything"), "the user is told");
            r.d.full = false;
            check(has(r.sent(() -> r.n.record(1, m)), ack("m1")) && r.n.unsaved().isEmpty(), "a receipt once it is stored, and the warning goes");
            r.reopen(); r.join(b, 2);
            check(has(r.sent(() -> r.n.record(2, m)), ack("m1")), "a repeat after a restart is confirmed again");
            check(r.n.history(b.fp).size() == 1 && r.n.unread(b.fp) == 1 && r.home.messages == 1, "one message, one unread, one notification");
            r.p.stop();
        }
    }

    static void sending() throws Exception {
        Rig r = new Rig(); Person b = r.meet('b', 1);
        r.d.full = true;
        String[] e = new String[1];
        List<Sent> l = r.sent(() -> e[0] = r.error("send", b.fp, "one"));
        check(e[0].contains("not sent") && l.stream().noneMatch(s -> s.type == 4) && r.n.history(b.fp).isEmpty(), "what cannot be stored is not sent");
        r.d.full = false; r.join(b, 2);
        r.n.sendText(b.fp, "two");
        Message m = r.n.history(b.fp).get(0);
        r.n.record(2, ack("m-other"));
        check(m.waiting.size() == 1, "another receipt changes nothing");
        r.d.full = true; r.n.record(2, ack(m.id));
        check(r.n.history(b.fp).get(0).waiting.size() == 1, "still waiting while the receipt cannot be noted");
        r.d.full = false; r.n.record(2, ack(m.id)); r.reopen();
        check(r.n.history(b.fp).get(0).waiting.isEmpty(), "delivered");
        // A finished transfer is confirmed separately.
        r.join(b, 3); r.n.record(3, file("v1", "", "voice", 5));
        byte[] part = rec(PART, "v1", o -> { o.writeInt(0); Wire.put(o, "12345".getBytes()); }), got = rec(GOT, "v1", o -> { });
        r.d.full = true;
        check(!has(r.sent(() -> r.n.record(3, part)), got) && !r.n.history(b.fp).get(1).file.done(), "a transfer that cannot be noted is not confirmed");
        r.d.full = false; r.join(b, 4);
        check(has(r.sent(() -> r.n.record(4, part)), got) && r.n.history(b.fp).get(1).file.done(), "and then it is");
        r.p.stop();
    }

    static void otherRecords() throws Exception {
        Rig r = new Rig(); Person b = r.meet('b', 1), c = r.meet('c', 2);
        String pid = "p" + Crypto.hex(new byte[16]) + ".v1";
        byte[] plan = rec(PLAN, pid, o -> { Wire.str(o, ""); o.writeBoolean(false); o.writeInt(1); Wire.str(o, b.fp); o.writeBoolean(true); o.writeBoolean(false); o.writeLong(System.currentTimeMillis() + 100000000L); o.writeLong(1); o.writeInt(60); Wire.str(o, "Lunch"); Wire.str(o, ""); o.writeInt(0); });
        r.d.full = true;
        check(!has(r.sent(() -> r.n.record(1, plan)), ack(pid)) && r.n.plans(null).isEmpty() && r.home.news == 0, "a meeting that cannot be stored: no receipt, entry or news");
        r.d.full = false; r.join(b, 3);
        check(has(r.sent(() -> r.n.record(3, plan)), ack(pid)) && r.n.plans(null).size() == 1 && r.home.news == 1, "all of them after");
        r.join(b, 4); r.join(c, 5);
        Group g = r.n.createGroup("G", Arrays.asList(b.fp, c.fp));
        byte[] left = rec(GROUP_LEFT, "u1", o -> Wire.str(o, g.id));
        r.d.full = true;
        check(!has(r.sent(() -> r.n.record(4, left)), ack("u1")) && r.n.group(g.id).members.contains(b.fp), "a goodbye that is not stored is not confirmed");
        r.d.full = false; r.join(b, 6);
        check(has(r.sent(() -> r.n.record(6, left)), ack("u1")) && !r.n.group(g.id).members.contains(b.fp), "and then it is");
        r.n.remove(g.id); r.join(b, 7);
        r.d.full = true;
        check(has(r.sent(() -> r.n.record(7, text("m9", g.id, "x"))), ack("m9")), "a message for a group we left is waved through");
        r.p.stop();
    }

    static void actions() throws Exception {
        Rig r = new Rig(); Person b = r.meet('b', 1), c = r.meet('c', 2), q = new Person('d');
        String key = r.n.invite();
        r.d.full = true;
        check(r.error("resetInvite", "", "").contains("old invite still works") && r.n.invite().equals(key), "a failed reset says so and changes nothing");
        check(r.error("verify", b.fp, "1") != null && !r.n.contact(b.fp).verified, "not shown as verified");
        r.d.full = false;
        byte[] secret = Base64.getUrlDecoder().decode(key.substring(8)); byte[] last = Arrays.copyOfRange(secret, secret.length - 16, secret.length);
        r.n.up(9, q.fp, false, true, false);
        r.n.record(9, rec((byte) 7, "p", o -> { o.write(last); Wire.str(o, "Q"); Wire.put(o, q.d.publicKey()); Wire.str(o, q.onion); }));
        check(r.n.requests().size() == 1 && r.home.requests == 1, "someone asks");
        r.d.full = true;
        check(r.error("decline", q.fp, "").contains("blocked for now") && r.n.isBlocked(q.fp) && r.n.requests().isEmpty(), "a decline holds although it is not stored");
        r.n.record(1, text("m5", "", "x"));
        check(r.n.isBlocked(q.fp) && r.n.requests().isEmpty(), "also after other failures");
        check(r.error("remove", b.fp, "").contains("blocked for now") && r.n.isBlocked(b.fp) && (r.n.contact(b.fp) == null || !r.n.contact(b.fp).direct), "so does a block");
        check(r.error("saveAgain", "", "") != null && r.n.unsaved().contains("blocked for now"), "trying again too early says so");
        r.d.full = false;
        check(r.error("saveAgain", "", "") == null && r.n.unsaved().isEmpty(), "trying again works");
        r.reopen();
        check(r.n.isBlocked(b.fp) && r.n.isBlocked(q.fp) && r.n.contact(b.fp) == null && r.n.requests().isEmpty() && r.n.contact(c.fp) != null, "and survives a restart, and nobody else is touched");
        key = r.n.invite(); r.api.call("resetInvite", "", ""); String now = r.n.invite(); r.reopen();
        check(!now.equals(key) && r.n.invite().equals(now), "a reset that works is the one that is kept");
        r.api.call("remove", c.fp, "fresh");
        check(!r.n.invite().equals(now), "blocking can change the invite too");
        r.p.stop();
    }

    static void blocking() throws Exception {
        Rig r = new Rig(); Person b = r.meet('b', 1), c = r.meet('c', 2);
        Group g = r.n.createGroup("G", Arrays.asList(b.fp, c.fp));
        byte[] theirs = Crypto.random(16);
        r.n.record(1, hello(true, null, theirs));
        check(r.n.setting("mesh:" + b.fp).equals(Crypto.hex(theirs)), "a contact's key is learned");
        String invite = r.n.invite(), old = r.n.setting("mesh");
        r.join(b, 3); r.join(c, 4);
        Map<Long, String> k = keys(r.sent(() -> r.n.remove(b.fp)));
        check(k.get(3L) == null && r.n.setting("mesh").equals(k.get(4L)) && !old.equals(k.get(4L)), "after a block the others learn the new key, the blocked person does not");
        check(r.n.setting("mesh:" + b.fp).isEmpty() && r.n.invite().equals(invite), "theirs is forgotten; the invite stays");
        r.join(b, 5); r.join(c, 6);
        Consumer<Runnable> silent = f -> { try { for (long id : keys(r.sent(f)).keySet()) check(id != 5 && id != 7 && id != 8, "not told"); r.join(b, 7); } catch (Exception e) { throw new RuntimeException(e); } };
        silent.accept(() -> r.n.record(5, hello(true, null, theirs)));
        check(r.n.setting("mesh:" + b.fp).isEmpty(), "we do not learn theirs either");
        silent.accept(() -> r.join(b, 8));
        byte[] pic = new byte[50]; pic[0] = (byte) 0xff; pic[1] = (byte) 0xd8;
        silent.accept(() -> r.n.setFace(pic));
        r.reopen(); r.join(b, 5);
        silent.accept(() -> r.n.record(5, hello(true, null, theirs)));
        List<Sent> l = r.sent(() -> r.n.record(7, text("m7", "", "direct")));
        check(!has(l, ack("m7")) && r.n.history(b.fp).isEmpty(), "no direct messages"); r.join(b, 7);
        r.n.record(7, text("m8", g.id, "in the group"));
        check(r.n.history(g.id).stream().anyMatch(m -> m.text.equals("in the group")), "the group goes on");
        r.n.record(7, rec(CALL_INVITE, "c1", o -> Wire.str(o, "")));
        check(r.n.call() == null, "no direct calls");
        r.p.stop();
    }

    static void invitations() throws Exception {
        Rig r = new Rig(); Person b = r.meet('b', 1), s = new Person('e');
        String gid = "g" + Crypto.hex(Crypto.random(16));
        List<Sent> l = r.sent(() -> r.n.record(1, members(GROUP_SET, "u1", gid, 2, b.fp, r, b, s)));
        check(has(l, ack("u1")) && "Pb".equals(r.n.invitedBy(gid)) && r.n.unread(gid) == 1 && r.home.messages == 1, "being added to a group is an invitation");
        check(!allowed(l).contains(s.fp) && allowed(l).contains(b.fp), "the strangers in it are not let in yet");
        check(r.api.call("state", "", "").contains("\"by\":\"Pb\"") && r.api.call("get", "ask:" + gid, "").contains("error"), "the screen shows who asks");
        r.join(b, 2);
        r.n.record(2, text("m1", gid, "hello")); r.n.record(2, file("m2", gid, "image", 1000)); r.n.record(2, rec(CALL_INVITE, "c1", o -> Wire.str(o, gid)));
        check(r.home.messages == 1 && r.n.unread(gid) == 1 && r.n.call() == null && r.n.history(gid).stream().noneMatch(m -> m.file != null && m.file.wanted), "it does not ring, notify or fetch anything");
        check(r.error("send", gid, "hi").contains("Join") && r.n.history(gid).size() == 3, "and we cannot speak in it");
        r.n.up(5, s.fp, false, true, false); r.n.record(5, text("m3", gid, "psst"));
        check(r.n.history(gid).size() == 3 && !r.n.online(s.fp), "a stranger from it is only a guest");
        r.reopen();
        check(r.n.invitedBy(gid) != null, "still an invitation after a restart");
        l = r.sent(() -> r.api.call("join", gid, ""));
        check(r.n.invitedBy(gid) == null && allowed(l).contains(s.fp) && l.stream().anyMatch(x -> x.type == 3), "joining lets them in and calls them");
        r.join(s, 6); r.n.record(6, file("m4", gid, "image", 1000));
        check(r.n.history(gid).get(3).file != null && !r.n.history(gid).get(3).file.wanted, "photos from people we do not know wait for a tap");
        r.join(b, 7); r.n.record(7, file("m5", gid, "image", 1000));
        check(r.n.history(gid).get(4).file.wanted, "those from contacts arrive by themselves");
        String two = "g" + Crypto.hex(Crypto.random(16));
        r.n.record(7, members(GROUP, two, two, 1, b.fp, r, b, s));
        check(r.n.invitedBy(two) != null, "the older kind of group too");
        l = r.sent(() -> r.n.remove(two));
        check(r.n.group(two) == null && l.stream().anyMatch(x -> x.type == 4 && x.rec[0] == GROUP_LEFT), "declining tells the admin");
        r.p.stop();
    }

    /** Before 0.9.2 a blocked person in a shared group was told the new key. */
    static void rotation() throws Exception {
        Rig r = new Rig(); Person b = r.meet('b', 1);
        r.n.createGroup("G", Arrays.asList(b.fp)); r.n.remove(b.fp); r.n.setSetting("mesh2", "");
        String old = r.n.setting("mesh"); r.reopen(); String key = r.n.setting("mesh"); r.reopen();
        check(!old.equals(key) && r.n.setting("mesh").equals(key), "changed once more for those who know the old one, and only once");
        r.p.stop();
    }

    /** Fresh keys about every hour, but never in the middle of a call. */
    static void hourly() throws Exception {
        Rig r = new Rig(); Person b = r.meet('b', 1); r.n.down(1); r.n.up(2, b.fp, true, false, false); r.n.record(2, hello(true, null, null));
        java.lang.reflect.Field conns = Node.class.getDeclaredField("conns"); conns.setAccessible(true);
        Object c = ((Map<?, ?>) conns.get(r.n)).get(2L); java.lang.reflect.Field born = c.getClass().getDeclaredField("born"); born.setAccessible(true);
        java.lang.reflect.Method tick = Node.class.getDeclaredMethod("tick"); tick.setAccessible(true);
        java.util.concurrent.Callable<Integer> closed = () -> { r.closed = 0; r.drain(); r.closed = 0; tick.invoke(r.n); r.reload(); r.mark(); return r.closed; };
        r.n.startCall(b.fp); r.n.record(2, rec((byte) 5, r.n.call().id, o -> { }));
        born.set(c, System.currentTimeMillis() - 61 * 60000L);
        check(r.n.call().connected && closed.call() == 0, "a call that goes past the hour keeps its connection");
        r.n.hangUp();
        check(closed.call() == 1, "and once it is over, a new one takes its place");
        r.p.stop();
    }

    static void identities() throws Exception {
        Rig r = new Rig(); Home h = r.home; String one = r.p.current().id;
        r.p.add("Two"); String two = r.p.current().id;
        h.full = true;
        check(r.error("newIdentity", "Three", "").contains("not created") && r.p.all().size() == 2 && r.p.current().id.equals(two) && h.disks.size() == 2, "adding without room changes nothing");
        check(r.error("erase", two, "").contains("nothing was erased") && r.p.all().size() == 2 && h.disks.size() == 2 && r.p.current().id.equals(two), "nor does erasing");
        check(r.error("switch", one, "") != null && r.p.current().id.equals(two), "nor switching");
        h.full = false; h.stuck = true;
        check(r.error("erase", two, "").contains("could not be deleted yet") && r.p.all().size() == 1 && h.erasing.equals(two), "files that will not go are reported and remembered");
        h.stuck = false; r.p.stop(); told.close(); r.open();
        check(h.disks.keySet().equals(Collections.singleton(one)) && h.erasing.isEmpty(), "and finished at the next start");
        r.p.add("Two"); two = r.p.current().id; r.p.stop();
        for (String bad : new String[]{null, "", "x\ny", one, one + "\n" + one + "\n" + one, "../../etc\n../../etc"}) {
            h.index = bad; told.close(); r.open();
            check(r.p.all().size() == 2 && h.disks.size() == 2, "a missing or damaged list is rebuilt, and nothing is deleted: " + (bad == null ? "none" : bad.replace("\n", " ")));
            r.p.stop();
        }
        h.unreadable = true; boolean no = false;
        try { new Profiles(h, h).start(netStub, torStub, new Tor.Paths(dir.toFile()), 1, ""); } catch (IOException e) { no = true; }
        check(no && h.disks.size() == 2, "a list that cannot be read stops the start");
        h.unreadable = false; Disk lost = h.disks.remove(two); no = false;
        try { new Profiles(h, h).start(netStub, torStub, new Tor.Paths(dir.toFile()), 1, ""); } catch (IOException e) { no = true; }
        check(no && !h.disks.containsKey(two), "so does a missing key: it is never quietly replaced");
        h.disks.put(two, lost); lost.blob = new byte[]{9, 9, 9, 9, 9}; no = false;
        try { new Profiles(h, h).start(netStub, torStub, new Tor.Paths(dir.toFile()), 1, ""); } catch (IllegalStateException e) { no = true; }
        check(no && lost.blob.length == 5, "and an unreadable store is left alone");
    }

    static String script(String name, String body) throws IOException {
        Path f = dir.resolve(name); Files.write(f, ("#!/bin/sh\n" + body + "\n").getBytes()); f.toFile().setExecutable(true); return f.toString();
    }

    public static void main(String[] a) {
        try {
            dir = Files.createTempDirectory("sv");
            Process mk = new ProcessBuilder("mkfifo", dir.resolve("out").toString()).start(); mk.waitFor();
            netStub = script("net", "exec cat 3>&1 > " + dir.resolve("out"));
            torStub = script("tor", "exec sleep 600");
            receipts(); sending(); otherRecords(); actions(); blocking(); invitations(); rotation(); hourly(); identities();
            System.out.println(passed + " checks passed");
            System.exit(0);
        } catch (Throwable t) { t.printStackTrace(); System.exit(1); }
    }
}
