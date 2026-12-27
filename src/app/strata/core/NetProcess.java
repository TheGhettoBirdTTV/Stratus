package app.strata.core;

import java.io.*;
import java.util.*;

/** Runs the transport helper (native/net) and speaks to it over its stdin and stdout. */
final class NetProcess {
    interface Events {
        void started();
        /** guest: someone who is not on the allowed list, connected only to ask. */
        void up(long conn, String fp, boolean outgoing, boolean guest);
        void down(long conn);
        void record(long conn, byte[] data);
        void media(long conn, byte[] data);
        void dialFailed(String fp);
        void http(int id, int status, byte[] body);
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

    private synchronized void send(int type, Wire.Writer w) {
        byte[] b = Wire.build(w);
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
                        events.up(conn, fp, kind == 1, kind == 2);
                        break;
                    }
                    case 4: events.down(m.readLong()); break;
                    case 5: events.record(m.readLong(), Wire.get(m, MAX)); break;
                    case 6: events.media(m.readLong(), Wire.get(m, MAX)); break;
                    case 8: events.dialFailed(Crypto.hex(Wire.get(m, 32))); break;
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
