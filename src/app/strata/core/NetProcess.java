package app.strata.core;

import java.io.*;
import java.util.*;

/** Runs the transport helper (native/net) and speaks to it over its stdin and stdout. */
final class NetProcess {
    interface Events {
        void started();
        /** guest: someone who is not on the allowed list, connected only to ask. */
        /** nearby: over the Bluetooth mesh. */
        void up(long conn, String fp, boolean outgoing, boolean guest, boolean nearby);
        void down(long conn);
        void record(long conn, byte[] data);
        void media(long conn, byte[] data);
        void dialFailed(String fp, boolean nearby);
        /** For the Bluetooth radio to send; empty means end this link. */
        void radio(int link, byte[] data);
        /** A contact is this many hops away over Bluetooth, or gone for 0. */
        void sawNearby(String fp, int hops);
        /** There is a network, but nothing comes through it. */
        void quiet(boolean yes);
        void http(int id, int status, byte[] body);
        void update(int what, String version, int percent, String notes, String path);
        void exited(String why);
    }

    private static final int MAX = 1 << 20;
    private final Process process;
    private final DataOutputStream out;
    private final Identity me;
    private final Events events;

    NetProcess(String exe, Identity me, final Tor.Paths paths, Events events) throws IOException {
        this.me = me;
        this.events = events;
        process = new ProcessBuilder(exe).redirectErrorStream(false).start();
        out = new DataOutputStream(new BufferedOutputStream(process.getOutputStream()));
        Thread r = new Thread(new Runnable() { public void run() { read(); } }, "strata-net");
        r.setDaemon(true);
        r.start();
        final Process p = process;
        Thread e = new Thread(new Runnable() { public void run() {
            try (InputStream in = p.getErrorStream()) { byte[] b = new byte[4096]; while (in.read(b) > 0) { } } catch (IOException ignored) { }
        } }, "strata-net-err");
        e.setDaemon(true);
        e.start();
        final byte[] key = me.publicKey();
        send(1, new Wire.Writer() { public void write(DataOutputStream o) throws IOException {
            Wire.put(o, key);
            Wire.str(o, paths.socks.getPath()); Wire.str(o, paths.control.getPath()); Wire.str(o, paths.cookie.getPath());
            Wire.str(o, paths.listen.getPath());
        } });
    }

    void stop() { process.destroy(); }

    private Thread holder;
    private final List<Object[]> held = new ArrayList<Object[]>();  // {type, bytes}

    /** Until letGo, what this thread sends waits. Other threads go on as usual. */
    synchronized void hold() { holder = Thread.currentThread(); }

    /** Sends what was waiting; unless all, without records, permissions and Bluetooth keys, which tell others of a change. */
    synchronized void letGo(boolean all) {
        holder = null;
        for (Object[] h : held) { int type = (Integer) h[0]; if (all || type != 2 && type != 4 && type != 13) write(type, (byte[]) h[1]); }
        held.clear();
    }

    private synchronized void send(int type, Wire.Writer w) {
        byte[] b = Wire.build(w);
        if (holder == Thread.currentThread()) held.add(new Object[]{type, b}); else write(type, b);
    }

    private void write(int type, byte[] b) {
        try {
            out.writeInt(b.length + 1);
            out.writeByte(type);
            out.write(b);
            out.flush();
        } catch (IOException e) { /* the reader thread reports the exit */ }
    }

    void allow(final Collection<String> fps) {
        send(2, new Wire.Writer() { public void write(DataOutputStream o) throws IOException {
            o.writeInt(fps.size());
            for (String f : fps) Wire.put(o, Crypto.unhex(f));
        } });
    }

    void dial(final String fp, final String onion) {
        send(3, new Wire.Writer() { public void write(DataOutputStream o) throws IOException {
            Wire.put(o, Crypto.unhex(fp)); Wire.str(o, onion);
        } });
    }

    void record(long conn, byte[] data) { connData(4, conn, data); }
    void media(long conn, byte[] data) { connData(6, conn, data); }

    private void connData(int type, final long conn, final byte[] data) {
        send(type, new Wire.Writer() { public void write(DataOutputStream o) throws IOException { o.writeLong(conn); Wire.put(o, data); } });
    }

    void close(final long conn) {
        send(5, new Wire.Writer() { public void write(DataOutputStream o) throws IOException { o.writeLong(conn); } });
    }

    void http(final int id, final String method, final String url, final String body) {
        send(12, new Wire.Writer() { public void write(DataOutputStream o) throws IOException {
            o.writeInt(id); Wire.str(o, method); Wire.str(o, url); Wire.str(o, body);
        } });
    }

    /** Look for a version of Strata above ours, and maybe fetch this file of it. */
    void update(final String dir, final String file, final String ours, final boolean fetch) {
        send(17, new Wire.Writer() { public void write(DataOutputStream o) throws IOException { Wire.str(o, dir); Wire.str(o, file); Wire.str(o, ours); o.writeBoolean(fetch); } });
    }

    /** Our own beacon keys, and those of everyone we want to recognise. */
    void mesh(final boolean on, final List<byte[]> mine, final Map<String, List<byte[]>> people) {
        send(13, new Wire.Writer() { public void write(DataOutputStream o) throws IOException {
            o.writeBoolean(on);
            if (!on) return;
            o.writeInt(mine.size());
            for (byte[] k : mine) Wire.put(o, k);
            o.writeInt(people.size());
            for (Map.Entry<String, List<byte[]>> e : people.entrySet()) {
                Wire.put(o, Crypto.unhex(e.getKey()));
                o.writeInt(e.getValue().size());
                for (byte[] k : e.getValue()) Wire.put(o, k);
            }
        } });
    }

    /** What the radio reports: 1 a link of this size, 2 bytes, 3 the end of a link. */
    void radio(final int what, final int link, final int mtu, final byte[] data) {
        send(14, new Wire.Writer() { public void write(DataOutputStream o) throws IOException {
            o.writeByte(what); o.writeInt(link);
            if (what == 1) o.writeInt(mtu); else if (what == 2) Wire.put(o, data);
        } });
    }

    void dialNearby(final String fp) { send(15, new Wire.Writer() { public void write(DataOutputStream o) throws IOException { Wire.put(o, Crypto.unhex(fp)); } }); }
    void online(final boolean yes) { send(16, new Wire.Writer() { public void write(DataOutputStream o) throws IOException { o.writeBoolean(yes); } }); }

    void reload() { send(11, new Wire.Writer() { public void write(DataOutputStream o) { } }); }

    void renew() { send(10, new Wire.Writer() { public void write(DataOutputStream o) { } }); }

    private void sign(final int id, final byte[] digest) {
        // The Keystore can be slow, so it must not hold up the reader.
        Thread t = new Thread(new Runnable() { public void run() {
            byte[] sig;
            try { sig = me.signDigest(digest); } catch (Exception e) { sig = new byte[0]; }
            final byte[] s = sig;
            send(7, new Wire.Writer() { public void write(DataOutputStream o) throws IOException { o.writeInt(id); Wire.put(o, s); } });
        } }, "strata-sign");
        t.setDaemon(true);
        t.start();
    }

    private void read() {
        String why = "stopped";
        try {
            DataInputStream in = new DataInputStream(new BufferedInputStream(process.getInputStream()));
            while (true) {
                DataInputStream m = Wire.reader(Wire.get(in, MAX));
                switch (m.readByte()) {
                    case 1: events.started(); break;
                    case 2: sign(m.readInt(), Wire.get(m, 64)); break;
                    case 3: {
                        long conn = m.readLong();
                        String fp = Crypto.hex(Wire.get(m, 32));
                        int kind = m.readByte();
                        events.up(conn, fp, kind == 1, kind == 2, m.readByte() == 1);
                        break;
                    }
                    case 4: events.down(m.readLong()); break;
                    case 5: events.record(m.readLong(), Wire.get(m, MAX)); break;
                    case 6: events.media(m.readLong(), Wire.get(m, MAX)); break;
                    case 8: events.dialFailed(Crypto.hex(Wire.get(m, 32)), m.available() > 0); break;
                    case 11: events.radio(m.readInt(), Wire.get(m, MAX)); break;
                    case 13: events.quiet(m.readByte() == 1); break;
                    case 14: events.update(m.readByte(), Wire.str(m, 20), m.readInt(), Wire.str(m, 1 << 16), Wire.str(m, 1 << 12)); break;
                    case 12: events.sawNearby(Crypto.hex(Wire.get(m, 32)), m.readByte()); break;
                    case 10: events.http(m.readInt(), m.readInt(), Wire.get(m, MAX)); break;
                    case 9: why = Wire.str(m, MAX); break;
                    default: throw new IOException("unknown event");
                }
            }
        } catch (IOException e) {
            process.destroy();
            events.exited(why);
        }
    }
}
