import app.strata.core.*;
import app.strata.core.Model.*;
import com.sun.net.httpserver.*;
import java.io.*;
import java.net.*;
import java.nio.file.*;
import java.security.*;
import java.util.*;
import java.util.concurrent.atomic.*;

/** Runs real peers and exposes each one's Api on localhost, so test/ui.py can drive the real screens. Tests only. */
public class UiServer {
    static final class Vault implements Profiles.Vault {
        final KeyPair kp; byte[] blob;
        final Phone on;
        Vault(Phone on) throws Exception {
            this.on = on;
            KeyPairGenerator g = KeyPairGenerator.getInstance("EC");
            g.initialize(new java.security.spec.ECGenParameterSpec("secp256r1"));
            kp = g.generateKeyPair();
        }
        public byte[] publicKey() { return kp.getPublic().getEncoded(); }
        public byte[] signDigest(byte[] d) throws Exception { Signature s = Signature.getInstance("NONEwithECDSA"); s.initSign(kp.getPrivate()); s.update(d); return s.sign(); }
        public byte[] load() { return blob; }
        public void save(byte[] b) throws IOException { if (on.full) throw new IOException("no space"); blob = b; }
        final Map<String, byte[]> disk = new java.util.concurrent.ConcurrentHashMap<>();
        public void putPiece(String b, int i, byte[] d) { disk.put(b + "/" + i, d.clone()); }
        public byte[] getPiece(String b, int i) throws IOException { byte[] d = disk.get(b + "/" + i); if (d == null) throw new IOException("missing"); return d; }
        public void finishBlob(String b) { }
        public void deleteBlob(String b) { disk.keySet().removeIf(k -> k.startsWith(b)); }
        public void keepBlobs(Set<String> n) { disk.keySet().removeIf(k -> !n.contains(k.split("/")[0])); }
        volatile String words = "";
        public void putPhrase(String p) { words = p; }
        public String getPhrase() { return words; }
        public void forgetPhrase() { words = ""; }
    }

    static final class Phone implements Profiles.Home, Profiles.Listener, Api.Platform {
        final Profiles profiles; final Api api; String index;
        final AtomicInteger version = new AtomicInteger();
        final List<String> log = Collections.synchronizedList(new ArrayList<String>());
        volatile boolean mute, loud, lock, full;
        Phone(String net, String torExe, String conf) throws Exception {
            profiles = new Profiles(this, this);
            api = new Api(profiles, this);
            profiles.start(net, torExe, new Tor.Paths(Files.createTempDirectory("p").toFile()), (int) ProcessHandle.current().pid(), conf);
            profiles.bluetooth();
        }
        public Profiles.Vault open(String id, boolean fresh) throws Exception { return new Vault(this); }
        String erasing;
        public String loadErasing() { return erasing; }
        public void saveErasing(String s) throws IOException { if (full) throw new IOException("no space"); erasing = s; }
        public List<String> found() { return new ArrayList<>(); }
        public void erase(String id) { log.add("erase " + id); }
        public String loadIndex() { return index; }
        public void saveIndex(String s) throws IOException { if (full) throw new IOException("no space"); index = s; }
        public void changed() { version.incrementAndGet(); }
        public void message(Message m) { version.incrementAndGet(); }
        public void request(String n) { log.add("request " + n); version.incrementAndGet(); }
        public void plan(String n) { log.add("plan " + n); version.incrementAndGet(); }
        public void callChanged() { version.incrementAndGet(); }
        public void audio(String fp, int seq, byte[] f) { }
        public void withMic(Runnable r) { r.run(); }
        public boolean muted() { return mute; }
        public boolean speaker() { return loud; }
        public void setMuted(boolean on) { mute = on; }
        public void setSpeaker(boolean on) { loud = on; }
        public int level(String fp) { return (int) (50 + 45 * Math.sin(System.currentTimeMillis() / 180.0 + (fp == null ? 0 : fp.hashCode() % 7))); }
        public void share(String t) { log.add("share " + t); }
        public void copy(String t) { log.add("copy " + t); }
        public void icon(String n) { log.add("icon " + n); }
        public void look(String bg, boolean light) { log.add("look " + bg + " " + light); }
        public void askCamera() { log.add("camera"); }
        public void shareApp() { log.add("shareapp"); }
        final Queue<String> air = new java.util.concurrent.ConcurrentLinkedQueue<>();
        public void radio(boolean on) { air.add("off"); if (on) air.add("on"); }
        public void radioSend(int l, byte[] b) { air.add("send " + l + " " + Crypto.hex(b)); }
        public void radioClose(int l) { air.add("close " + l); }
        public void askBluetooth() { log.add("askBluetooth"); }
        public void install(String path) { log.add("install " + path); }
        public void askMic() { log.add("mic"); }
        public void save(String b, String n, String t) { log.add("save " + n + " " + t); }
        public byte[] tune(String n) throws IOException { return Files.readAllBytes(Paths.get("assets/ui/" + n + ".wav")); }
        public boolean locked() { return lock; }
        final Queue<String> todo = new java.util.concurrent.ConcurrentLinkedQueue<>();  // for ui.py: script to run in the vault page, or in the main one
        volatile boolean refuse; volatile Profiles.Profile owner;
        public void confirm(String why, Runnable yes, Api.Refused no) { log.add("confirm " + why); new Thread(() -> { if (refuse) no.because("Not confirmed, so nothing was done."); else yes.run(); }).start(); }
        public void engine(Profiles.Profile who, String job, String op, String args, String phrase) {
            owner = who;
            todo.add("Vvault.run(" + Api.string(job) + "," + Api.string(op) + "," + Api.string(args) + "," + Api.string(phrase) + ")");
        }
        public void push(String s) { todo.add("M" + s); }
    }

    public static void main(String[] a) throws Exception {
        final String conf = new String(Files.readAllBytes(Paths.get(a[2])));
        final Phone[] phones = new Phone[4];
        for (int i = 0; i < 4; i++) phones[i] = new Phone(a[0], a[1], conf);
        Runtime.getRuntime().addShutdownHook(new Thread(() -> { for (Phone p : phones) p.profiles.stop(); }));
        HttpServer s = HttpServer.create(new InetSocketAddress("127.0.0.1", 18080), 0);
        s.createContext("/", x -> {
            DataInputStream in = new DataInputStream(x.getRequestBody());
            Phone p = phones[in.readInt()];
            String m = Wire.str(in, 100), b = Wire.str(in, 1 << 20), c = Wire.str(in, 1 << 20), r;
            if (m.equals("#version")) r = "" + p.version.get();
            else if (m.equals("#log")) r = String.join("\u0001", p.log);
            else if (m.equals("#lock")) { p.lock = b.equals("1"); r = ""; }
            else if (m.equals("#full")) { p.full = b.equals("1"); r = ""; }
            else if (m.equals("#todo")) { r = p.todo.poll(); if (r == null) r = ""; }
            else if (m.equals("#refuse")) { p.refuse = b.equals("1"); r = ""; }
            else if (m.equals("#done")) { String[] f = c.split("\u0001", -1); p.api.walletDone(b, f[0], f[1]); r = ""; }
            else if (m.equals("#http")) {
                String[] f = c.split("\u0001", -1);
                java.util.concurrent.CompletableFuture<String> w = new java.util.concurrent.CompletableFuture<>();
                p.owner.node.http(b, f[0], f[1], (st, body) -> w.complete(st + "\u0001" + body));
                r = w.join();
            }
            else if (m.equals("#air")) { StringBuilder all = new StringBuilder(); for (String l; (l = p.air.poll()) != null; ) all.append(l).append('\n'); r = all.toString(); }
            else if (m.equals("#radio")) {
                String[] f = b.split(" "); r = "";
                if (f[0].equals("up")) p.profiles.radioUp(Integer.parseInt(f[1]), Integer.parseInt(f[2]));
                else if (f[0].equals("data")) p.profiles.radioData(Integer.parseInt(f[1]), Crypto.unhex(f[2]));
                else if (f[0].equals("down")) p.profiles.radioDown(Integer.parseInt(f[1]));
                else p.profiles.radioState(f[1]);
            }
            else if (m.equals("#update")) {  // what the transport would say: state, version, percent, notes, path
                if (p.profiles.updates() == null) p.profiles.keepUpdated("0.10.0", "Strata-android.apk", new File("/nowhere"), new Updates.Listener() {
                    public boolean plenty() { return true; }
                    public void found(String v, String at) { p.log.add("found " + v + " " + at); }
                });
                String[] f = b.split("\\|", -1); r = "";
                p.profiles.updates().said(Integer.parseInt(f[0]), f[1], Integer.parseInt(f[2]), f[3], f[4]);
            }
            else if (m.equals("#online")) { p.profiles.setOnline(b.equals("1")); r = ""; }
            else if (m.equals("#picture")) r = "";
            else if (m.equals("#attach")) {  // chat, then kind|name|type|w|h|ms|wave|path of the contents|path of a thumbnail or nothing
                String[] f = c.split("\\|", 9);
                byte[] all = Files.readAllBytes(Paths.get(f[7]));
                String id = p.profiles.current().node.beginFile();
                for (int at = 0; at < all.length; at += Node.PIECE) p.profiles.current().node.addToFile(id, Arrays.copyOfRange(all, at, Math.min(all.length, at + Node.PIECE)));
                p.profiles.current().node.sendFile(b, id, f[0], f[1], f[2], Integer.parseInt(f[3]), Integer.parseInt(f[4]), Integer.parseInt(f[5]), Crypto.unhex(f[6]),
                        f[8].isEmpty() ? new byte[0] : Files.readAllBytes(Paths.get(f[8])), "");
                r = id;
            } else r = p.api.call(m, b, c);
            byte[] o = Crypto.utf8(r);
            if (m.equals("#picture")) {
                Api.Picture pic = p.api.picture(b);
                if (pic != null) { x.getResponseHeaders().set("Content-Type", pic.type); o = pic.data.readAllBytes(); }
            }
            x.sendResponseHeaders(200, o.length == 0 ? -1 : o.length);
            x.getResponseBody().write(o);
            x.close();
        });
        s.setExecutor(java.util.concurrent.Executors.newCachedThreadPool());
        s.start();
        System.out.println("up");
        Thread.sleep(Long.MAX_VALUE);
    }
}
