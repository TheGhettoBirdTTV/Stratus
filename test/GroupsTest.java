import app.strata.core.*;
import app.strata.core.Model.*;
import java.io.*;
import java.lang.reflect.*;
import java.security.*;
import java.util.*;

/**
 * Admins act at the same moment, news arrives in any order, and still everyone ends up with the same group. Real Nodes, no
 * network: records are handed from one to the other. Mirrors native/net/core/groups_test.go.
 */
public class GroupsTest {
    static int passed;
    static void check(boolean ok, String what) { if (!ok) throw new AssertionError("FAILED: " + what); passed++; System.out.println("ok  " + what); }

    static final class Phone implements Node.Listener, Node.Storage, app.strata.core.Identity {
        public void update(int what, String version, int percent, String notes, String path) { }
        public void updateLost() { }
        final KeyPair kp; byte[] blob; Node n; String name;
        Phone(KeyPairGenerator g, int i) { kp = g.generateKeyPair(); name = "n" + i; open(); n.setName(name); n.address(String.join("", Collections.nCopies(56, "" + "abcdefghijklmnopqrstuvwxyz234567".charAt(i % 32))) + ".onion"); }
        void open() { n = new Node(this, this, this); }
        public byte[] publicKey() { return kp.getPublic().getEncoded(); }
        public byte[] signDigest(byte[] d) throws Exception { Signature s = Signature.getInstance("NONEwithECDSA"); s.initSign(kp.getPrivate()); s.update(d); return s.sign(); }
        public byte[] load() { return blob; }
        public void save(byte[] b) { blob = b; }
        public void putPiece(String b, int i, byte[] d) { } public byte[] getPiece(String b, int i) { return null; } public void finishBlob(String b) { } public void deleteBlob(String b) { } public void keepBlobs(Set<String> n) { }
        public void changed() { } public void message(Message m) { } public void request(String s) { } public void callChanged() { } public void plan(String s) { } public void audio(String f, int s, byte[] b) { } public void radio(int l, byte[] b) { } public void radioReset() { }
    }

    static Field f(Class<?> c, String n) throws Exception { Field f = c.getDeclaredField(n); f.setAccessible(true); return f; }
    static Object get(Object o, String n) { try { return f(o.getClass(), n).get(o); } catch (Exception e) { throw new RuntimeException(e); } }
    static Object call(Object o, String n, Class<?>[] t, Object... a) throws Exception { Method m = o.getClass().getDeclaredMethod(n, t); m.setAccessible(true); try { return m.invoke(o, a); } catch (InvocationTargetException e) { if (e.getCause() instanceof RuntimeException) throw (RuntimeException) e.getCause(); throw e; } }

    static List<Phone> all; static Map<String, Phone> by; static Random rng;

    static void crowd(int size, long seed) throws Exception {
        KeyPairGenerator g = KeyPairGenerator.getInstance("EC"); g.initialize(new java.security.spec.ECGenParameterSpec("secp256r1"));
        all = new ArrayList<>(); by = new HashMap<>(); rng = new Random(seed);
        for (int i = 0; i < size; i++) { Phone p = new Phone(g, i); all.add(p); by.put(p.n.myFp, p); }
        for (Phone p : all) for (Phone q : all) if (p != q) {
            Contact c = new Contact(); c.key = q.publicKey(); c.fp = q.n.myFp; c.name = q.name; f(Contact.class, "onion").set(c, get(q.n, "myOnion")); c.direct = true;
            ((Map<String, Contact>) get(p.n, "contacts")).put(c.fp, c);
        }
    }

    static boolean step() throws Exception {
        int start = rng.nextInt(all.size());
        for (int i = 0; i < all.size(); i++) {
            Phone p = all.get((start + i) % all.size());
            Collection<Object> pending = (Collection<Object>) get(p.n, "pending");
            if (pending.isEmpty()) continue;
            Object w = new ArrayList<>(pending).get(rng.nextInt(pending.size()));
            Phone to = by.get(get(w, "peer"));
            DataInputStream in = Wire.reader((byte[]) get(w, "record"));
            int kind = in.readByte(); String id = Wire.str(in, 64);
            Contact from = to.n.contact(p.n.myFp);
            boolean ack = true;
            Class<?>[] t = {Contact.class, DataInputStream.class};
            if (kind == 3) ack = ((Map<?, ?>) get(to.n, "leftGroups")).containsKey(id) || (Boolean) call(to.n, "acceptGroup", new Class<?>[]{Contact.class, String.class, DataInputStream.class}, from, id, in);
            else if (kind == 14) ack = (Boolean) call(to.n, "acceptGroupSet", t, from, in);
            else if (kind == 15) call(to.n, "goodbye", t, from, in);
            ((Map<String, String>) get(to.n, "settings")).keySet().removeIf(k -> k.startsWith("ask:"));
            if (ack) pending.remove(w);
            return true;
        }
        return false;
    }
    static void settle(long seed) throws Exception { for (int i = 0; i < 60000; i++) if (!step()) return; for (Phone p : all) for (Object w : (Collection<Object>) get(p.n, "pending")) { DataInputStream in = Wire.reader((byte[]) get(w, "record")); System.out.println(p.name + " still owes " + by.get(get(w, "peer")).name + " kind " + in.readByte()); } throw new AssertionError("never settles: " + seed); }

    static String names(Collection<String> l) { TreeSet<String> s = new TreeSet<>(); for (String x : l) s.add(by.get(x).name); return s.toString(); }

    static void agree(String id, String what) {
        String want = null; int in = 0, size = 0;
        for (Phone p : all) {
            Group g = p.n.group(id);
            if (g == null || g.out) continue;
            in++; size = g.members.size();
            List<String> admins = new ArrayList<>(); for (String x : g.members) if (g.admin(x)) admins.add(x);
            String got = names(g.members) + " " + names(admins) + " " + by.get(g.creator).name;
            if (want == null) want = got; else if (!want.equals(got)) throw new AssertionError(what + ": " + p.name + " sees " + got + ", others " + want);
        }
        if (in != size) throw new AssertionError(what + ": " + in + " think they are in it, and it has " + want);
    }

    static String attempt(Runnable r) { try { r.run(); return ""; } catch (IllegalArgumentException | IllegalStateException e) { return e.getMessage(); } }
    static List<String> fps(int a, int b) { List<String> l = new ArrayList<>(); for (Phone p : all.subList(a, b)) l.add(p.n.myFp); return l; }

    public static void main(String[] x) throws Exception {
        for (long seed = 0; seed < 300; seed++) {
            crowd(9, seed);
            String id = all.get(0).n.createGroup("Crew", fps(1, 5)).id;
            for (int i = 0, k = 1 + rng.nextInt(3); i < k; i++) all.get(0).n.setAdmin(id, all.get(i + 1).n.myFp, true);
            settle(seed);
            for (int i = 0, k = 1 + rng.nextInt(12); i < k; i++) {
                Phone p = all.get(rng.nextInt(9)), q = all.get(rng.nextInt(9));
                Group g = p.n.group(id);
                if (g == null || !g.admin(p.n.myFp) && rng.nextInt(5) > 0) continue;
                for (int j = rng.nextInt(40) - 25; j > 0; j--) step();
                if (p.n.group(id) == null || p.n.group(id).out) continue;
                String f = q.n.myFp;
                attempt(() -> { switch (rng.nextInt(9)) {
                    case 0: case 1: case 2: p.n.addToGroup(id, Arrays.asList(f)); break;
                    case 3: case 4: p.n.removeFromGroup(id, f); break;
                    case 5: case 6: p.n.setAdmin(id, f, true); break;
                    case 7: p.n.setAdmin(id, f, false); break;
                    default: if (rng.nextInt(3) == 0) p.n.makeOwner(id, f); else if (rng.nextInt(3) == 0) try { call(p.n, "leaveGroup", new Class<?>[]{Group.class}, p.n.group(id)); } catch (Exception e) { throw new RuntimeException(e); }
                } });
                if (rng.nextInt(4) == 0) p.open();  // and phones restart
            }
            settle(seed);
            agree(id, "history " + seed);
        }
        check(true, "in 300 random histories everyone ends up with the same group");

        crowd(6, 1);
        Node a = all.get(0).n, b = all.get(1).n, d = all.get(2).n; String e = all.get(3).n.myFp;
        String id = a.createGroup("Crew", fps(1, 3)).id; settle(0);
        check(attempt(() -> b.addToGroup(id, Arrays.asList(e))).contains("admins"), "an ordinary member cannot add people");
        a.setAdmin(id, b.myFp, true); settle(0);
        check(attempt(() -> b.addToGroup(id, Arrays.asList(e))).isEmpty() && attempt(() -> b.removeFromGroup(id, a.myFp)).contains("owner") && attempt(() -> b.setAdmin(id, d.myFp, true)).contains("owner"), "an admin can, but not remove another or appoint one");
        settle(0);
        Group g = b.group(id);
        call(b, "decide", new Class<?>[]{Group.class, String.class, Collection.class}, g, b.myFp, new ArrayList<String>()); g.members.remove(a.myFp); ((Map<String, Integer>) get(g, "marks")).put(a.myFp, (Integer) get(g, "version") + 1);
        call(b, "publish", new Class<?>[]{Group.class, Collection.class}, g, new ArrayList<String>());
        for (int i = 0; i < 200; i++) step();
        boolean fooled = false; for (Phone p : all) if (p.n != b && p.n.group(id) != null) fooled |= !p.n.group(id).creator.equals(a.myFp) || !p.n.group(id).members.contains(a.myFp);
        check(!fooled, "nobody believes an admin who makes themselves the owner");

        crowd(102, 7);
        Node o = all.get(0).n; String big = o.createGroup("Everyone", fps(1, 51)).id; settle(0);
        o.setAdmin(big, all.get(1).n.myFp, true); o.addToGroup(big, fps(51, 100)); settle(0); agree(big, "a hundred");
        check(o.group(big).members.size() == 100 && attempt(() -> all.get(1).n.addToGroup(big, fps(100, 101))).contains("100"), "a group has room for 100 people, and no more");

        // The other core signs the same bytes: this is what TestDecisionText in native/net/core checks as well.
        Class<?> k = Class.forName("app.strata.core.Model$Decision"); Constructor<?> c = k.getDeclaredConstructor(); c.setAccessible(true); Object q = c.newInstance();
        f(k, "version").set(q, 7); f(k, "owner").set(q, "abc"); f(k, "admins").set(q, Arrays.asList("d", "ef"));
        check(Crypto.hex(Crypto.sha256((byte[]) call(q, "text", new Class<?>[]{String.class}, "g1"))).equals("1e7084391ebfdf336182e07d3f6d88dd74bf03450b451c055c1cae8142624378"), "both cores sign the same text");
        System.out.println(passed + " group checks passed");
    }
}
