import app.strata.core.*;
import app.strata.core.Model.*;
import java.io.*;
import java.nio.file.*;
import java.security.*;
import java.util.*;
import java.util.concurrent.*;
import java.util.function.BooleanSupplier;

/** End-to-end: four phones' worth of real code, real transport processes, real onion services on a private Tor network. */
public class CoreTest {
    static int passed;
    static long t0 = System.currentTimeMillis();
    static void check(boolean ok, String what) {
        if (!ok) throw new AssertionError("FAILED: " + what);
        passed++; System.out.printf("ok %6.1fs  %s%n", (System.currentTimeMillis() - t0) / 1000.0, what);
    }
    static void await(int seconds, BooleanSupplier c, String what) throws Exception {
        long end = System.currentTimeMillis() + seconds * 1000L;
        while (!c.getAsBoolean() && System.currentTimeMillis() < end) Thread.sleep(20);
        check(c.getAsBoolean(), what);
    }
    static String netExe, torExe, torConf;

    static final class Peer implements Node.Listener, Node.Storage, app.strata.core.Identity {
        public void update(int what, String version, int percent, String notes, String path) { }
        public void updateLost() { }
        final KeyPair kp; final File dir; Node node; Tor tor; byte[] blob;
        final List<String> got = new CopyOnWriteArrayList<>();
        final List<String> asked = new CopyOnWriteArrayList<>();
        final List<byte[]> heard = new CopyOnWriteArrayList<>();
        Peer(String name) throws Exception {
            KeyPairGenerator g = KeyPairGenerator.getInstance("EC");
            g.initialize(new java.security.spec.ECGenParameterSpec("secp256r1"));
            kp = g.generateKeyPair();
            dir = Files.createTempDirectory("p").toFile();
            boot(); node.setName(name);
        }
        String attach(String chat, String kind, String name, byte[] data, String caption) {
            String b = node.beginFile();
            for (int at = 0; at < data.length; at += 6 * Node.PIECE) node.addToFile(b, Arrays.copyOfRange(data, at, Math.min(data.length, at + 6 * Node.PIECE)));
            node.sendFile(chat, b, kind, name, kind.equals("image") ? "image/jpeg" : "application/pdf", 10, 10, 0, new byte[0], new byte[0], caption);
            return b;
        }
        Attachment last(String chat) { List<Message> h = node.history(chat); return h.isEmpty() ? null : h.get(h.size() - 1).file; }
        byte[] bytes(Attachment a) { try (InputStream in = node.openFile(a.blob)) { return in == null ? null : in.readAllBytes(); } catch (IOException e) { throw new RuntimeException(e); } }
        final Map<String, byte[]> disk = new java.util.concurrent.ConcurrentHashMap<>();
        final java.util.concurrent.atomic.AtomicInteger puts = new java.util.concurrent.atomic.AtomicInteger();
        public void putPiece(String b, int i, byte[] d) { puts.incrementAndGet(); disk.put(b + "/" + i, d.clone()); }
        public byte[] getPiece(String b, int i) throws IOException { byte[] d = disk.get(b + "/" + i); if (d == null) throw new IOException("missing"); return d; }
        public void finishBlob(String b) { }
        public void deleteBlob(String b) { disk.keySet().removeIf(k -> k.startsWith(b)); }
        public void keepBlobs(Set<String> n) { disk.keySet().removeIf(k -> !n.contains(k.split("/")[0])); }
        void boot() throws Exception {
            Tor.Paths paths = new Tor.Paths(dir);
            node = new Node(this, this, this);
            node.start(netExe, paths);
            tor = new Tor(torExe, paths, (int) ProcessHandle.current().pid(), torConf);
            tor.add(paths, node);
            tor.start();
        }
        void halt() { node.stop(); tor.stop(); }
        public byte[] publicKey() { return kp.getPublic().getEncoded(); }
        public byte[] signDigest(byte[] d) throws Exception {
            Signature s = Signature.getInstance("NONEwithECDSA"); s.initSign(kp.getPrivate()); s.update(d); return s.sign();
        }
        public byte[] load() { return blob; }
        public void save(byte[] b) { blob = b; }
        public void changed() { }
        public void message(Message m) { got.add(m.text); }
        public void request(String name) { asked.add(name); }
        public void callChanged() { }
        public void radio(int link, byte[] b) { } public void radioReset() { }
        final List<String> news = new CopyOnWriteArrayList<>();
        public void plan(String n) { news.add(n); }
        public void audio(String fp, int seq, byte[] f) { heard.add(f); }
    }

    /** One phone with several identities. */
    static final class Multi implements Profiles.Home, Profiles.Listener {
        static final class Safe implements Profiles.Vault {
            final KeyPair kp; byte[] blob; final Map<String, byte[]> disk = new ConcurrentHashMap<>();
            Safe() throws Exception { KeyPairGenerator g = KeyPairGenerator.getInstance("EC"); g.initialize(new java.security.spec.ECGenParameterSpec("secp256r1")); kp = g.generateKeyPair(); }
            public byte[] publicKey() { return kp.getPublic().getEncoded(); }
            public byte[] signDigest(byte[] d) throws Exception { Signature s = Signature.getInstance("NONEwithECDSA"); s.initSign(kp.getPrivate()); s.update(d); return s.sign(); }
            public byte[] load() { return blob; }
            public void save(byte[] b) { blob = b; }
            public void putPiece(String b, int i, byte[] d) { disk.put(b + "/" + i, d); }
            public byte[] getPiece(String b, int i) throws IOException { byte[] d = disk.get(b + "/" + i); if (d == null) throw new IOException(); return d; }
            public void finishBlob(String b) { }
        public void deleteBlob(String b) { disk.keySet().removeIf(k -> k.startsWith(b)); }
            public void keepBlobs(Set<String> n) { }
            volatile String words = "";
            public void putPhrase(String p) { words = p; }
            public String getPhrase() { return words; }
            public void forgetPhrase() { words = ""; }
        }
        final Map<String, Safe> safes = new ConcurrentHashMap<>();
        final File dir; String index, erasing; Profiles p;
        Multi() throws Exception { dir = Files.createTempDirectory("m").toFile(); boot(); }
        void boot() throws Exception { p = new Profiles(this, this); p.start(netExe, torExe, new Tor.Paths(dir), (int) ProcessHandle.current().pid(), torConf); }
        public String loadErasing() { return erasing; }
        public void saveErasing(String s) { erasing = s; }
        public List<String> found() { return new ArrayList<>(safes.keySet()); }
        public Profiles.Vault open(String id, boolean fresh) throws Exception { Safe s = safes.get(id); if (s == null) safes.put(id, s = new Safe()); return s; }
        public void erase(String id) { safes.remove(id); }
        public String loadIndex() { return index; }
        public void saveIndex(String s) { index = s; }
        public void changed() { } public void message(Message m) { } public void request(String n) { } public void plan(String n) { } public void radio(boolean on) { } public void radioSend(int l, byte[] b) { } public void radioClose(int l) { } public void callChanged() { } public void audio(String f, int s, byte[] b) { }
        String control(String command) throws Exception {
            try (java.nio.channels.SocketChannel c = java.nio.channels.SocketChannel.open(java.net.UnixDomainSocketAddress.of(new File(dir, "c").toPath()))) {
                BufferedReader in = new BufferedReader(new InputStreamReader(java.nio.channels.Channels.newInputStream(c)));
                OutputStream out = java.nio.channels.Channels.newOutputStream(c);
                out.write(("AUTHENTICATE " + Crypto.hex(Files.readAllBytes(new File(dir, "cookie").toPath())) + "\r\n" + command + "\r\nQUIT\r\n").getBytes());
                StringBuilder s = new StringBuilder();
                for (String l; (l = in.readLine()) != null; ) s.append(l).append('\n');
                return s.toString();
            }
        }
    }

    /** Accepts an invitation to a group as soon as it is here. */
    static boolean joined(Node n, String gid) { if (n.group(gid) == null) return false; n.join(gid); return !n.group(gid).out; }

    static boolean has(Node n, String chat, String text) { return n.history(chat).stream().anyMatch(m -> m.text.equals(text)); }

    /** Sends a raw record, as a misbehaving or repeating peer would. */
    static void rep(Node n, String to, byte type, String id, byte[] body) throws Exception {
        java.lang.reflect.Method rel = Node.class.getDeclaredMethod("reliable", byte.class, String.class, byte[].class), send = Node.class.getDeclaredMethod("reply", String.class, byte[].class);
        rel.setAccessible(true); send.setAccessible(true);
        send.invoke(n, to, rel.invoke(null, type, id, body));
    }

    static byte[] jpeg(int n) { byte[] b = Crypto.random(n); b[0] = (byte) 0xff; b[1] = (byte) 0xd8; return b; }

    static Plan plan(Node n, String id) { for (Plan p : n.plans(null)) if (p.id.equals(id)) return p; return null; }

    static void groups() throws Exception {
        Peer a = new Peer("Ann"), b = new Peer("Ben"), c = new Peer("Cat"), d = new Peer("Dan");
        Peer[] all = {a, b, c, d};
        Runtime.getRuntime().addShutdownHook(new Thread(() -> { for (Peer p : all) p.halt(); }));
        await(180, () -> a.node.ready() && b.node.ready() && c.node.ready() && d.node.ready(), "four phones");
        String A = a.node.myFp, B = b.node.myFp, C = c.node.myFp, D = d.node.myFp;
        for (Peer p : new Peer[]{b, c, d}) { a.node.addContact(p.node.invite()); p.node.addContact(a.node.invite()); }
        await(120, () -> a.node.online(B) && a.node.online(C) && a.node.online(D), "all know Ann");
        // Pictures.
        byte[] pic = jpeg(9000);
        a.node.setFace(pic);
        await(30, () -> !b.node.faceOf(A).isEmpty() && Arrays.equals(b.disk.get(b.node.faceOf(A) + "/0"), pic), "a picture reaches contacts");
        byte[] pic2 = jpeg(7000);
        a.node.setFace(pic2);
        await(30, () -> Arrays.equals(b.disk.get(b.node.faceOf(A) + "/0"), pic2), "and updates");
        check(b.disk.size() == 1, "the old one is gone");
        boolean no = false; try { a.node.setFace(new byte[100]); } catch (IllegalArgumentException e) { no = true; } check(no, "only pictures accepted");

        Group g = a.node.createGroup("Crew", Arrays.asList(B));
        await(30, () -> b.node.group(g.id) != null, "group of two");
        check("Ann".equals(b.node.invitedBy(g.id)), "Ben is asked first"); b.node.join(g.id);
        a.node.sendText(g.id, "before cat");
        await(30, () -> has(b.node, g.id, "before cat"), "talking");
        // Tasks and meetings. HOUR is long enough that nothing falls due by itself.
        final long HOUR = 3600000, now = System.currentTimeMillis(), due = now + 30 * HOUR;
        final String task = a.node.savePlan("", g.id, false, "  Book the   venue ", "ask about parking", due, 0);
        await(30, () -> plan(b.node, task) != null && b.news.contains("New task"), "a task reaches the group, with a notification");
        check(plan(b.node, task).title.equals("Book the venue") && plan(b.node, task).at == due && b.node.unread(g.id) == 2 && has(b.node, g.id, "Ann added a task: Book the venue"), "whole, noted in the chat and counted as unread");
        String err = ""; try { b.node.savePlan("", g.id, false, "Do my chores", "", 0, 0); } catch (IllegalArgumentException e) { err = e.getMessage(); } check(err.contains("admin"), "members cannot add tasks");
        err = ""; try { b.node.savePlan(task, g.id, false, "Changed", "", 0, 0); } catch (IllegalArgumentException e) { err = e.getMessage(); } check(err.contains("admin"), "or change them");
        err = ""; try { a.node.savePlan("", B, false, "Do my chores", "", 0, 0); } catch (IllegalArgumentException e) { err = e.getMessage(); } check(err.contains("admin"), "tasks are for groups");
        rep(b.node, A, (byte) 18, "p" + "ab".repeat(16) + ".v1", Wire.build(o -> { Wire.str(o, g.id); o.writeBoolean(false); o.writeInt(1); Wire.str(o, B); o.writeBoolean(false); o.writeBoolean(false); o.writeLong(due); o.writeLong(now); o.writeInt(0); Wire.str(o, "Forged"); Wire.str(o, ""); o.writeInt(0); }));
        rep(b.node, A, (byte) 18, task + ".v9", Wire.build(o -> { Wire.str(o, g.id); o.writeBoolean(false); o.writeInt(9); Wire.str(o, A); o.writeBoolean(false); o.writeBoolean(true); o.writeLong(due); o.writeLong(now); o.writeInt(0); Wire.str(o, "Forged"); Wire.str(o, ""); o.writeInt(0); }));
        // Reminders: a day before, an hour before, at the deadline; each once, and not for finished tasks.
        check(b.node.nextReminder() == due - 24 * HOUR && b.node.remind(now).isEmpty(), "first reminder is a day before");
        check(b.node.remind(due - 24 * HOUR).equals(Arrays.asList("A task is due in a day")) && b.node.remind(due - 24 * HOUR + 1).isEmpty() && b.node.nextReminder() == due - HOUR, "given once, then an hour before");
        check(b.node.remind(due - HOUR).equals(Arrays.asList("A task is due in an hour")) && b.node.nextReminder() == due && b.node.remind(due + 5).equals(Arrays.asList("A task's deadline has passed")) && b.node.nextReminder() == 0, "then at the deadline");
        check(a.node.nextReminder() == due - 24 * HOUR, "the admin is reminded too");
        b.node.markPlan(task, 1);
        await(30, () -> B.equals(a.node.doneBy(plan(a.node, task))) && a.news.contains("A task was finished"), "anyone can finish it, and the others hear");
        check(a.node.nextReminder() == 0 && plan(a.node, task).title.equals("Book the venue") && a.node.plans(g.id).size() == 1, "no reminders once done; forged tasks and changes were ignored");
        check(!b.node.savePlan("", "", true, "Dentist", "", due, 30).isEmpty() && b.node.plans(null).size() == 2, "a private entry");
        a.node.addToGroup(g.id, Arrays.asList(C));
        await(30, () -> joined(c.node, g.id) && b.node.group(g.id).members.contains(C), "Cat is added later, and Ben learns of it");
        await(30, () -> plan(c.node, task) != null && B.equals(c.node.doneBy(plan(c.node, task))), "she gets the group's tasks, finished ones as such");
        check(c.news.isEmpty() && c.node.unread(g.id) == 0, "without a burst of notifications");
        c.node.markPlan(task, 0);
        await(60, () -> a.node.doneBy(plan(a.node, task)) == null && b.node.doneBy(plan(b.node, task)) == null, "and can reopen one");
        a.node.markPlan(task, 1); b.node.markPlan(task, 1); c.node.markPlan(task, 1);  // all at once
        Thread.sleep(4000);
        String winner = a.node.doneBy(plan(a.node, task)); check(winner != null && winner.equals(b.node.doneBy(plan(b.node, task))) && winner.equals(c.node.doneBy(plan(c.node, task))), "three finish it at once: everyone agrees on who");
        a.node.markPlan(task, 0); await(30, () -> c.node.doneBy(plan(c.node, task)) == null && b.node.doneBy(plan(b.node, task)) == null, "reopened");
        // A meeting called by a member.
        final long when = now + 50 * HOUR;
        final String meet = b.node.savePlan("", g.id, true, "Raid night", "", when, 60);
        await(60, () -> plan(a.node, meet) != null && plan(c.node, meet) != null && c.news.contains("New meeting"), "a member calls a meeting");
        a.node.markPlan(meet, 1); c.node.markPlan(meet, -1);
        await(60, () -> b.node.coming(plan(b.node, meet), A) == 1 && b.node.coming(plan(b.node, meet), C) == -1 && a.node.coming(plan(a.node, meet), C) == -1 && a.node.coming(plan(a.node, meet), B) == 1, "answers reach everyone");
        check(a.node.nextReminder() == due - 24 * HOUR && a.node.remind(when - HOUR).size() == 2 && a.node.remind(when - HOUR / 6).equals(Arrays.asList("A meeting starts in 10 minutes")), "reminded an hour and ten minutes before");
        check(c.node.remind(when - HOUR / 6).size() == 1, "but not someone who is not coming");
        err = ""; try { c.node.savePlan(meet, g.id, true, "Nope", "", when, 60); } catch (IllegalArgumentException e) { err = e.getMessage(); } check(err.contains("called it"), "others cannot move it");
        a.node.savePlan(meet, g.id, true, "Raid night", "", when + HOUR, 60);
        await(60, () -> plan(b.node, meet).at == when + HOUR && plan(c.node, meet).at == when + HOUR && b.news.contains("Meeting time changed"), "the admin can");
        check(c.node.coming(plan(c.node, meet), C) == 0 && b.node.coming(plan(b.node, meet), A) == 0 && b.node.coming(plan(b.node, meet), B) == 1, "and then people are asked again");
        final String gone = a.node.savePlan("", g.id, false, "Never mind", "", 0, 0);
        await(60, () -> plan(b.node, gone) != null && plan(c.node, gone) != null, "a task without a deadline"); a.node.deletePlan(gone);
        await(60, () -> plan(b.node, gone) == null && plan(c.node, gone) == null, "deleted for everyone");
        final String pair = a.node.savePlan("", B, true, "Coffee", "", when, 30);
        await(30, () -> plan(b.node, pair) != null, "a meeting between two"); check(plan(b.node, pair).chat.equals(A), "in their own chat");
        for (Peer p : new Peer[]{b, c}) p.node.markRead(g.id);
        check(!has(c.node, g.id, "before cat") && has(b.node, g.id, "Ann added Cat") && has(c.node, g.id, "Ann added you") && has(a.node, g.id, "You added Cat"), "no old messages for her; everyone sees a note");
        check(c.node.unread(g.id) == 0, "notes are not unread messages");
        c.node.sendText(g.id, "hi both");
        await(60, () -> has(a.node, g.id, "hi both") && has(b.node, g.id, "hi both"), "Cat talks to Ben, whom she never met");
        check(c.node.faceOf(B).isEmpty() && b.node.faceOf(C).isEmpty(), "no pictures between people who only share a group");

        // Only the admin decides.
        no = false; try { b.node.addToGroup(g.id, Arrays.asList(A)); } catch (IllegalArgumentException e) { no = true; } check(no, "others cannot add");
        no = false; try { b.node.removeFromGroup(g.id, C); } catch (IllegalArgumentException e) { no = true; } check(no, "or remove");
        final List<byte[]> keys = Arrays.asList(b.publicKey());
        String onionB = a.node.contact(B).onion;
        rep(b.node, A, (byte) 14, "ufake", Wire.build(o -> { Wire.str(o, g.id); o.writeInt(99); Wire.str(o, "Mine now"); Wire.str(o, B); o.writeInt(1); Wire.put(o, keys.get(0)); Wire.str(o, "Ben"); Wire.str(o, onionB); }));
        Thread.sleep(1500);
        check(a.node.group(g.id).members.size() == 3 && a.node.group(g.id).creator.equals(A), "a forged list from a member is ignored");

        // Removing during a call.
        a.node.startCall(g.id);
        await(30, () -> b.node.call() != null && c.node.call() != null, "group call"); b.node.answer(); c.node.answer();
        await(30, () -> a.node.call().joined.size() == 2 && b.node.call().joined.size() == 2, "all in it");
        a.node.removeFromGroup(g.id, C);
        await(30, () -> c.node.group(g.id).out && c.node.call() == null && a.node.call().joined.size() == 1 && b.node.call() != null && b.node.call().joined.size() == 1, "Cat is removed and drops out of the call");
        a.node.hangUp(); b.node.hangUp();
        check(has(c.node, g.id, "Ann removed you") && has(c.node, g.id, "hi both"), "she is told, and keeps what she had");
        await(20, () -> c.node.contact(B) == null && b.node.contact(C) == null && !b.node.online(C), "Ben and Cat no longer reach each other");
        a.node.sendText(g.id, "secret from cat"); rep(c.node, A, (byte) 1, "mraw", Wire.build(o -> { Wire.str(o, g.id); o.writeLong(1); Wire.str(o, "let me in"); }));
        await(30, () -> has(b.node, g.id, "secret from cat"), "others carry on");
        Thread.sleep(1500);
        check(!has(c.node, g.id, "secret from cat") && !has(a.node, g.id, "let me in"), "nothing passes to or from her");
        a.node.addToGroup(g.id, Arrays.asList(C, D));
        await(60, () -> joined(c.node, g.id) && joined(d.node, g.id) && b.node.group(g.id).members.size() == 4, "added back, with Dan");
        c.node.sendText(g.id, "back"); await(60, () -> has(b.node, g.id, "back") && has(d.node, g.id, "back"), "and heard by all");

        // Leaving, also while someone is offline.
        d.node.remove(g.id);
        await(60, () -> a.node.group(g.id).members.size() == 3 && b.node.group(g.id).members.size() == 3 && c.node.group(g.id).members.size() == 3, "Dan leaves by himself");
        check(has(a.node, g.id, "Dan left") && d.node.group(g.id) == null, "with a note");
        await(30, () -> d.node.contact(B) == null, "and stops knowing the others");
        check(plan(c.node, task) != null && plan(c.node, meet) != null, "tasks are still there after being removed and added back");
        c.halt();
        await(90, () -> !a.node.online(C), "Cat goes offline");
        a.node.remove(g.id);
        await(60, () -> b.node.group(g.id).creator.equals(B) && b.node.group(g.id).members.size() == 2, "admin leaves: the longest-standing member takes over");
        check(has(b.node, g.id, "Ann left") && has(b.node, g.id, "You are now the owner"), "and is told");
        b.node.savePlan(task, g.id, false, "Book the bigger venue", "", due, 0);
        c.boot();
        await(240, () -> c.node.group(g.id).creator.equals(B) && c.node.group(g.id).members.size() == 2, "Cat catches up after coming back");
        await(60, () -> plan(c.node, task) != null && plan(c.node, task).title.equals("Book the bigger venue"), "with what the new admin changed meanwhile, on top of the tasks she had stored");
        b.node.makeOwner(g.id, C);
        await(60, () -> c.node.group(g.id).creator.equals(C), "admin handed over");
        check(b.node.canChange(plan(b.node, task)) && c.node.canChange(plan(c.node, task)), "whoever hands over stays an admin");
        c.node.setAdmin(g.id, B, false);
        await(60, () -> !b.node.canChange(plan(b.node, task)) && has(b.node, g.id, "You are no longer an admin"), "until the new owner says otherwise");
        final String hers = c.node.savePlan("", g.id, false, "Pick a date", "", 0, 0);
        await(60, () -> plan(b.node, hers) != null, "the new admin adds a task");
        b.node.remove(g.id);
        await(60, () -> c.node.group(g.id).members.size() == 1, "last other person leaves");
        check(a.node.contact(B).direct, "contacts are unaffected throughout");
        for (Peer p : all) p.halt();
    }

    static void identities() throws Exception {
        Multi m = new Multi();
        Peer fr = new Peer("Friend");
        Runtime.getRuntime().addShutdownHook(new Thread(() -> { m.p.stop(); fr.halt(); }));
        Node one = m.p.current().node; one.setName("Bird");
        await(120, () -> one.ready() && fr.node.ready(), "first identity ready");
        long t = System.currentTimeMillis();
        Node two = m.p.add("Night Owl").node;
        check(m.p.current().node == two && m.p.all().size() == 2, "second identity added and on screen");
        await(60, two::ready, "it gets its own address without a restart");
        String F = fr.node.myFp, inv1 = one.invite(), inv2 = two.invite();
        check(!one.myFp.equals(two.myFp) && !one.readInvite(inv2).onion.equals(two.readInvite(inv1).onion), "different key and address (" + (System.currentTimeMillis() - t) / 1000 + " s)");
        // Both identities call out to the same friend.
        one.addContact(fr.node.invite()); two.addContact(fr.node.invite());
        await(120, () -> fr.node.requests().size() == 2, "a friend sees two separate people");
        fr.node.acceptRequest(one.myFp); fr.node.acceptRequest(two.myFp);
        await(60, () -> one.online(F) && two.online(F), "both connected at once");
        String target = fr.node.readInvite(inv1).onion.isEmpty() ? "" : one.contact(F).onion;
        List<String> circuits = new ArrayList<>();
        for (String l : m.control("GETINFO stream-status").split("\n")) if (l.contains(target)) circuits.add(l.replace("250-stream-status=", "").trim().split(" ")[2]);
        check(circuits.size() >= 2 && new HashSet<>(circuits).size() == circuits.size(), "they never share a Tor circuit, so the friend cannot link them (circuits " + circuits + ")");
        fr.node.sendText(one.myFp, "to bird"); fr.node.sendText(two.myFp, "to owl");
        await(60, () -> has(one, F, "to bird") && has(two, F, "to owl"), "both receive while only one is on screen");
        check(!has(one, F, "to owl") && !has(two, F, "to bird") && one.unreadTotal() == 1 && two.unreadTotal() == 1, "nothing crosses over");
        m.p.switchTo(Profiles.FIRST);
        check(m.p.current().node == one, "switching");

        Peer ot = new Peer("Other");
        Runtime.getRuntime().addShutdownHook(new Thread(ot::halt));
        await(120, ot.node::ready, "another friend");
        two.addContact(ot.node.invite()); ot.node.addContact(two.invite());
        await(120, () -> two.online(ot.node.myFp) && ot.node.online(two.myFp), "who only knows the second identity");
        fr.node.startCall(one.myFp);
        await(30, () -> m.p.call() != null && m.p.onCall().node == one, "call reaches the first identity"); one.answer();
        await(30, () -> fr.node.call() != null && fr.node.call().connected, "and connects");
        ot.node.startCall(two.myFp);
        await(30, () -> ot.node.call() == null, "a call to the other identity meanwhile gets busy");
        check(two.call() == null && one.call() != null, "without disturbing the first");
        boolean no = false; try { two.startCall(ot.node.myFp); } catch (IllegalStateException e) { no = true; } check(no, "and it cannot start one");
        one.hangUp();
        await(30, () -> fr.node.call() == null && m.p.call() == null, "hang up frees the line");
        two.startCall(ot.node.myFp);
        await(30, () -> ot.node.call() != null, "now the second can call"); two.hangUp();

        m.p.networkChanged();
        await(20, () -> !one.online(F), "network change drops both");
        await(120, () -> one.online(F) && two.online(F), "both come back");

        m.p.stop(); Thread.sleep(1500); m.boot();
        check(m.p.all().size() == 2 && m.p.current().id.equals(Profiles.FIRST) && m.p.all().get(1).node.name().equals("Night Owl"), "both survive a restart");
        Node one2 = m.p.all().get(0).node, two2 = m.p.all().get(1).node;
        await(180, () -> one2.online(F) && two2.online(F), "and reconnect");
        String gone = m.p.all().get(1).id;
        m.p.erase(gone);
        Thread.sleep(1500);
        check(!m.safes.containsKey(gone) && !new File(m.dir, "onion-" + gone).exists() && !m.index.contains(gone), "erased: keys, chats and address destroyed");
        await(100, () -> !fr.node.online(two.myFp), "its contacts lose it");
        fr.node.sendText(one.myFp, "still you?");
        await(60, () -> has(one2, F, "still you?"), "the other identity is untouched");
        m.p.erase(Profiles.FIRST);
        check(m.p.all().size() == 1 && m.p.current().node.name().isEmpty() && m.p.current().node.contacts().isEmpty() && !m.p.current().node.myFp.equals(one.myFp), "erasing the last one leaves a fresh start");
        await(60, () -> m.p.current().node.ready(), "which works straight away");
        for (int i = 0; i < 4; i++) m.p.add("n" + i);
        no = false; try { m.p.add("one too many"); } catch (IllegalArgumentException e) { no = true; } check(no, "five at most");
        m.p.stop(); fr.halt(); ot.halt();
    }

    static void voice() {
        Voice enc = new Voice();
        double err = 0, sig = 0;
        for (int f = 0; f < 50; f++) {
            short[] pcm = new short[Voice.SAMPLES];
            for (int i = 0; i < pcm.length; i++) {
                double t = (f * pcm.length + i) / 16000.0;
                pcm[i] = (short) (6000 * Math.sin(2 * Math.PI * 220 * t) + 3000 * Math.sin(2 * Math.PI * 1100 * t));
            }
            short[] back = Voice.decode(enc.encode(pcm));
            if (f > 1) for (int i = 0; i < pcm.length; i++) { err += Math.pow(pcm[i] - back[i], 2); sig += Math.pow(pcm[i], 2); }
        }
        double snr = 10 * Math.log10(sig / err);
        check(snr > 20, String.format("voice codec quality (%.0f dB SNR)", snr));
        Voice.Jitter j = new Voice.Jitter();
        List<Integer> out = new ArrayList<>();
        for (int s : new int[]{0, 2, 1, 3, 4, 6, 5, 7}) j.push(s, new byte[]{(byte) s});
        for (int i = 0; i < 8; i++) { byte[] b = j.poll(); if (b != null) out.add((int) b[0]); }
        check(out.equals(Arrays.asList(0, 1, 2, 3, 4, 5, 6, 7)), "out-of-order audio is put back in order");
        // Bursty arrival (nothing for 600 ms, then 30 frames at once) must settle without constant gaps.
        j = new Voice.Jitter();
        int seq = 0, silent = 0;
        for (int tick = 0; tick < 3000; tick++) {
            if (tick % 30 == 0) for (int k = 0; k < 30; k++) j.push(seq++, new byte[1]);
            if (j.poll() == null && tick > 1500) silent++;
        }
        check(silent < 60, "jitter buffer adapts to bursty delivery (" + silent + " of 1500 frames silent)");
    }

    public static void main(String[] a) {
        try { run(a); } catch (Throwable t) { t.printStackTrace(); System.exit(1); }
    }

    static void run(String[] a) throws Exception {
        netExe = a[0]; torExe = a[1]; torConf = new String(Files.readAllBytes(Paths.get(a[2])));
        voice();
        identities();
        groups();
        Peer al = new Peer("Alice"), bo = new Peer("Bob"), cy = new Peer("Cy"), eve = new Peer("Eve");
        Runtime.getRuntime().addShutdownHook(new Thread(() -> { for (Peer p : new Peer[]{al, bo, cy, eve}) p.halt(); }));
        await(180, () -> al.node.ready() && bo.node.ready() && cy.node.ready() && eve.node.ready(), "Tor ready with an onion address each");
        String inv = new String(Base64.getUrlDecoder().decode(al.node.invite().substring(8)), "ISO-8859-1");
        check(!inv.contains("127.0.0.1") && inv.contains(".onion"), "invite holds an onion address and no IP address");
        for (String bad : new String[]{"strata:3AAAA", "strata2:AAAA", "junk", "", al.node.invite().substring(0, 60), al.node.invite()}) {
            boolean no = false;
            try { al.node.addContact(bad); } catch (IllegalArgumentException e) { no = e.getMessage().startsWith("Th"); }
            check(no, "bad invite refused with a clear message");
        }

        // The wallet's way out goes to listed servers only.
        final int[] status = {-1};
        al.node.http("GET", "https://example.com/", "", (st, body) -> status[0] = st);
        await(20, () -> status[0] == 0, "a web request to anyone but the wallet's servers goes nowhere");

        // One-sided: Bob uses Alice's invite, she accepts.
        bo.node.addContact("Hey, add me: " + al.node.invite() + " see you there");
        bo.node.sendText(al.node.myFp, "typed before you accepted");
        await(120, () -> al.asked.contains("Bob") && al.node.requests().size() == 1, "request arrives");
        Thread.sleep(2000);
        check(al.got.isEmpty() && !al.node.online(bo.node.myFp) && !bo.node.online(al.node.myFp)
                && !bo.node.contact(al.node.myFp).accepted, "nothing gets through before it is accepted");
        al.node.acceptRequest(bo.node.myFp);
        await(120, () -> al.got.contains("typed before you accepted"), "accepted: waiting message delivered");
        check(al.node.contact(bo.node.myFp).name.equals("Bob") && al.node.unread(bo.node.myFp) == 1, "named and unread");
        // Both add each other: no question asked.
        al.node.addContact(cy.node.invite()); cy.node.addContact(al.node.invite());
        await(200, () -> al.node.online(cy.node.myFp) && cy.node.online(al.node.myFp), "mutual invites connect without a request");
        check(al.node.requests().isEmpty() && cy.node.requests().isEmpty(), "no leftover requests");
        al.node.sendText(bo.node.myFp, "hello bob");
        await(180, () -> bo.got.contains("hello bob"), "direct message delivered over Tor");
        await(60, () -> al.node.history(bo.node.myFp).get(1).waiting.isEmpty(), "delivery acknowledged");

        String oldInvite = al.node.invite();
        al.node.resetInvite();
        eve.node.addContact(oldInvite);
        eve.node.sendText(al.node.myFp, "spam");
        Thread.sleep(8000);
        check(al.got.size() == 1 && al.node.requests().isEmpty() && !eve.node.online(al.node.myFp), "a reset invite no longer works");
        eve.node.addContact(al.node.invite());
        await(60, () -> al.node.requests().size() == 1, "the new invite does");
        al.node.declineRequest(eve.node.myFp);
        Thread.sleep(14000);
        check(al.got.size() == 1 && al.node.requests().isEmpty() && !al.node.online(eve.node.myFp), "declined person cannot ask again");

        Group grp = al.node.createGroup("Crew", Arrays.asList(bo.node.myFp, cy.node.myFp));
        await(60, () -> joined(bo.node, grp.id) && joined(cy.node, grp.id), "group reaches members");
        bo.node.sendText(grp.id, "bob to all");
        await(180, () -> al.got.contains("bob to all") && cy.got.contains("bob to all"), "group message between members who never swapped invites");
        cy.node.sendText(bo.node.myFp, "psst");
        Thread.sleep(3000);
        check(!bo.got.contains("psst"), "group-only member cannot message directly");

        al.node.startCall(grp.id);
        await(60, () -> bo.node.call() != null && cy.node.call() != null, "group call rings");
        bo.node.answer(); cy.node.answer();
        await(60, () -> al.node.call().joined.size() == 2 && bo.node.call().joined.size() == 2 && cy.node.call().joined.size() == 2, "call forms a full mesh");
        byte[] frame = Crypto.random(Voice.ENCODED);
        await(60, () -> { bo.node.sendAudio(frame); return al.heard.size() > 30 && cy.heard.size() > 30; }, "audio arrives through Tor");
        check(Arrays.equals(al.heard.get(0), frame), "audio intact");
        al.node.hangUp();
        await(30, () -> bo.node.call().joined.size() == 1 && cy.node.call().joined.size() == 1, "one leaves, others stay");
        bo.node.hangUp();
        await(30, () -> cy.node.call() == null, "call ends when the last peer leaves");

        al.node.startCall(bo.node.myFp);
        await(30, () -> bo.node.call() != null, "direct call rings");
        bo.node.hangUp();
        await(30, () -> al.node.call() == null, "decline ends the call");

        al.node.networkChanged();
        await(15, () -> !al.node.online(bo.node.myFp), "network change drops old connections");
        al.node.sendText(bo.node.myFp, "from the new network");
        await(180, () -> bo.got.contains("from the new network"), "reconnects after a network change");

        // ---- photos, voice messages and files ----
        String A = al.node.myFp, B = bo.node.myFp, C = cy.node.myFp;
        await(120, () -> al.node.online(B) && al.node.online(C) && bo.node.online(C), "everyone connected");
        byte[] photo = Crypto.random(300000);
        al.attach(B, "image", "", photo, "look");
        await(60, () -> bo.last(A) != null && bo.last(A).done(), "photo arrives by itself");
        check(Arrays.equals(bo.bytes(bo.last(A)), photo) && bo.node.history(A).get(bo.node.history(A).size() - 1).text.equals("look"), "photo and caption intact");
        await(30, () -> al.last(B).missing.isEmpty(), "sender knows it arrived");

        byte[] big = Crypto.random(6000001);
        al.attach(B, "file", "../../evil\u202Efdp.exe", big, "");
        await(60, () -> bo.last(A).kind.equals("file"), "file offered");
        Thread.sleep(2500);
        check(bo.last(A).got == 0 && bo.node.openFile(bo.last(A).blob) == null, "file waits for a tap");
        check(bo.last(A).name.equals("_.._evil_fdp.exe"), "disguised name is cleaned up: " + bo.last(A).name);
        bo.puts.set(0);
        bo.node.download(bo.last(A).blob, true);
        await(60, () -> bo.last(A).got > 20, "download starts");
        al.node.networkChanged();
        int had = bo.last(A).got;
        await(120, () -> bo.last(A).done(), "download resumes after a dropped connection (had " + had + " of " + bo.last(A).pieces() + ")");
        check(Arrays.equals(bo.bytes(bo.last(A)), big) && bo.puts.get() == bo.last(A).pieces(), "file intact, nothing fetched twice");

        bo.attach(grp.id, "file", "plan.pdf", photo, "");
        await(60, () -> al.last(grp.id) != null && cy.last(grp.id) != null, "group file offered to all");
        al.node.download(al.last(grp.id).blob, true); cy.node.download(cy.last(grp.id).blob, true);
        await(60, () -> al.last(grp.id).done() && cy.last(grp.id).done() && bo.last(grp.id).missing.isEmpty(), "group file reaches everyone");

        // Someone who was not sent a file cannot fetch it, even knowing its id.
        String secret = al.node.history(B).get(al.node.history(B).size() - 1).id;
        java.lang.reflect.Method rel = Node.class.getDeclaredMethod("reliable", byte.class, String.class, byte[].class), rep = Node.class.getDeclaredMethod("reply", String.class, byte[].class), sent = Node.class.getDeclaredMethod("sentTo", Attachment.class, String.class);
        for (java.lang.reflect.Method m : new java.lang.reflect.Method[]{rel, rep, sent}) m.setAccessible(true);
        rep.invoke(cy.node, A, rel.invoke(null, (byte) 10, secret, new byte[4]));
        Thread.sleep(2000);
        check((Integer) sent.invoke(al.node, al.last(B), C) == 0, "a file cannot be fetched by someone it was not sent to");

        al.attach(B, "file", "big.bin", big, "");
        await(60, () -> bo.last(A).name.equals("big.bin"), "another file offered");
        al.node.startCall(B);
        await(30, () -> bo.node.call() != null, "call during transfers"); bo.node.answer();
        await(30, () -> al.node.call().connected, "call connected");
        bo.node.download(bo.last(A).blob, true);
        Thread.sleep(3000);
        check(bo.last(A).got == 0, "downloads wait while on a call");
        bo.node.hangUp();
        await(60, () -> bo.last(A).got > 3, "and continue after it");
        String gone = al.last(B).blob;
        al.node.deleteMessage(B, al.node.history(B).get(al.node.history(B).size() - 1).id);
        await(60, () -> bo.last(A).gone, "deleted by the sender mid-download: receiver is told");
        check(al.disk.keySet().stream().noneMatch(k -> k.startsWith(gone)), "deleting removes the stored bytes");
        String over = al.node.beginFile();
        boolean refused = false;
        try { for (int i = 0; i < 101; i++) al.node.addToFile(over, new byte[1 << 20]); } catch (IllegalArgumentException e) { refused = true; }
        check(refused && al.disk.keySet().stream().noneMatch(k -> k.startsWith(over)), "files over 100 MB refused and cleaned up");

        // ---- deleting a chat ----
        cy.node.sendText(A, "from cy");
        await(60, () -> has(al.node, C, "from cy"), "chat with history");
        String ph = cy.attach(A, "image", "", photo, "");
        await(60, () -> al.last(C) != null && al.last(C).done(), "and a photo");
        String kept2 = al.last(C).blob;
        al.node.deleteChat(C);
        check(al.node.history(C).isEmpty() && al.node.hidden(C) && al.node.unread(C) == 0 && al.disk.keySet().stream().noneMatch(k -> k.startsWith(kept2)), "chat and its photo deleted, off the list");
        check(al.node.contact(C).direct && al.node.contact(C).accepted && al.node.online(C) && has(cy.node, A, "from cy"), "contact stays, their copy stays");
        Message again = cy.node.history(A).get(cy.node.history(A).size() - 2);
        rep(cy.node, A, (byte) 1, again.id, Wire.build(o -> { Wire.str(o, ""); o.writeLong(again.time); Wire.str(o, again.text); }));
        Thread.sleep(1500);
        check(al.node.history(C).isEmpty(), "a repeat does not bring it back");
        al.node.deleteChat(grp.id);
        check(al.node.hidden(grp.id) && al.node.group(grp.id) != null, "group chat deleted, still a member");
        bo.node.sendText(grp.id, "anyone?");
        await(60, () -> has(al.node, grp.id, "anyone?") && !al.node.hidden(grp.id), "and it returns with the next message");

        bo.halt();
        await(90, () -> !al.node.online(bo.node.myFp), "disconnect noticed");
        al.node.sendText(bo.node.myFp, "while you were out");
        al.halt(); Thread.sleep(1500);
        al.boot(); bo.boot();
        await(400, () -> bo.got.contains("while you were out"), "queued message delivered after both restart");
        check(Collections.frequency(bo.got, "hello bob") == 1, "nothing delivered twice");
        boolean kept = false;
        for (Message m : bo.node.history(A)) if (m.file != null && m.file.size == photo.length) kept = Arrays.equals(bo.bytes(m.file), photo);
        check(kept, "photos survive a restart");
        check(al.node.hidden(C) && al.node.history(C).isEmpty(), "deleted chat stays deleted after a restart");
        rep(cy.node, A, (byte) 1, again.id, Wire.build(o -> { Wire.str(o, ""); o.writeLong(again.time); Wire.str(o, again.text); }));
        await(60, () -> al.node.online(C), "peer back");
        rep(cy.node, A, (byte) 1, again.id, Wire.build(o -> { Wire.str(o, ""); o.writeLong(again.time); Wire.str(o, again.text); }));
        Thread.sleep(1500);
        check(al.node.history(C).isEmpty(), "even if a repeat arrives");

        await(200, () -> al.node.online(cy.node.myFp), "group member back online");
        al.node.remove(cy.node.myFp);
        cy.node.sendText(al.node.myFp, "still there?");
        Thread.sleep(4000);
        check(!al.got.contains("still there?"), "blocked contact cannot message directly");
        check(!cy.node.contact(al.node.myFp).accepted, "and their phone knows it");
        check(al.disk.size() > 0, "group file still stored");
        al.node.remove(grp.id);
        await(20, () -> !al.node.online(cy.node.myFp) && al.node.contact(cy.node.myFp) == null, "leaving the last shared group cuts them off");
        check(al.node.history(B).stream().noneMatch(m -> m.chat.equals(grp.id)) && al.disk.keySet().stream().map(k -> k.split("/")[0]).distinct().count()
                == al.node.history(B).stream().filter(m -> m.file != null).count(), "leaving a group deletes its files");
        // A 0.2 data file must still open.
        Peer old = new Peer("Old");
        final byte[] k = bo.publicKey();
        old.blob = Wire.build(o -> { o.writeInt(2); Wire.str(o, "Me"); Wire.str(o, ""); o.writeBoolean(true);
            o.writeInt(1); Wire.put(o, k); Wire.str(o, "Bobby"); Wire.str(o, "x"); o.writeBoolean(true);
            for (int i = 0; i < 4; i++) o.writeInt(0); });
        Node up = new Node(old, old, old);
        check(up.name().isEmpty() && up.contacts().get(0).name.equals("Bobby") && up.contacts().get(0).accepted, "data from 0.2 opens");
        old.blob = Wire.build(o -> { o.writeInt(3); Wire.str(o, "Ann"); Wire.str(o, ""); Wire.put(o, new byte[16]);
            for (int i = 0; i < 7; i++) o.writeInt(0);
            o.writeInt(1); Wire.str(o, "m1"); Wire.str(o, "chat"); Wire.str(o, "x"); Wire.str(o, "kept"); o.writeLong(5); o.writeInt(0); o.writeInt(0); });
        up = new Node(old, old, old);
        check(up.history("chat").get(0).text.equals("kept") && up.history("chat").get(0).file == null, "data from 0.3 opens");
        final byte[] pk = bo.publicKey();
        old.blob = Wire.build(o -> { o.writeInt(5); Wire.str(o, "Ann"); Wire.str(o, ""); Wire.put(o, new byte[16]);
            o.writeInt(1); Wire.put(o, pk); Wire.str(o, "Bo"); Wire.str(o, "x"); Wire.put(o, new byte[16]); o.writeBoolean(true); o.writeBoolean(true); o.writeBoolean(true);
            for (int i = 0; i < 4; i++) o.writeInt(0);
            o.writeInt(1); Wire.str(o, "g1"); Wire.str(o, "Crew"); Wire.str(o, Crypto.fingerprint(pk)); o.writeInt(1); Wire.str(o, Crypto.fingerprint(pk));
            o.writeInt(1); Wire.str(o, "gleft");
            o.writeInt(1); Wire.str(o, "m1"); Wire.str(o, "g1"); Wire.str(o, "x"); Wire.str(o, "kept"); o.writeLong(5); o.writeInt(0); o.writeBoolean(false);
            o.writeInt(0); o.writeInt(1); Wire.str(o, "hid"); o.writeInt(0); });
        up = new Node(old, old, old);
        check(up.history("g1").get(0).text.equals("kept") && up.group("g1").members.size() == 1 && !up.group("g1").out && up.contacts().get(0).verified && up.hidden("hid"), "data from 0.5.1 opens");
        // 0.6 and 0.7 stored the same, without plans at the end.
        java.lang.reflect.Method keep = Node.class.getDeclaredMethod("save"); keep.setAccessible(true); keep.invoke(up);
        byte[] six = Arrays.copyOf(old.blob, old.blob.length - 4); six[3] = 6; old.blob = six;
        Node seven = new Node(old, old, old);
        check(seven.group("g1") != null && seven.contacts().get(0).verified && seven.plans(null).isEmpty(), "data from 0.6 and 0.7 opens");
        String mineOnly = seven.savePlan("", "", true, "Dentist", "", System.currentTimeMillis() + 9000000, 30);
        check(plan(new Node(old, old, old), mineOnly).title.equals("Dentist"), "plans survive a restart");
        System.out.println(passed + " checks passed");
        System.exit(0);
    }
}
