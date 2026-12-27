package app.strata.core;

import java.io.*;

/** Length-checked encoding helpers. */
public final class Wire {
    public interface Writer { void write(DataOutputStream o) throws IOException; }

    public static byte[] build(Writer w) {
        try {
            ByteArrayOutputStream b = new ByteArrayOutputStream();
            DataOutputStream o = new DataOutputStream(b);
            w.write(o);
            o.flush();
            return b.toByteArray();
        } catch (IOException e) { throw new IllegalStateException(e); }
    }

    public static DataInputStream reader(byte[] data) { return new DataInputStream(new ByteArrayInputStream(data)); }

    public static void put(DataOutputStream o, byte[] b) throws IOException { o.writeInt(b.length); o.write(b); }

    public static byte[] get(DataInputStream in, int max) throws IOException {
        int n = in.readInt();
        if (n < 0 || n > max) throw new IOException("bad length " + n);
        byte[] b = new byte[n];
        in.readFully(b);
        return b;
    }

    public static void str(DataOutputStream o, String s) throws IOException { put(o, Crypto.utf8(s)); }

    public static String str(DataInputStream in, int max) throws IOException { return new String(get(in, max), "UTF-8"); }
}
