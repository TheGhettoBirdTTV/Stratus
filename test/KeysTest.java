package app.strata.android;

import app.strata.core.*;
import java.io.*;
import java.lang.reflect.Field;
import java.nio.file.*;
import java.util.*;

/** Checks the phone's attachment storage on a desktop, with an ordinary key in place of the Keystore one. */
public class KeysTest {
    static void check(boolean ok, String what) { if (!ok) throw new AssertionError("FAILED: " + what); System.out.println("ok  " + what); }
    static boolean refused(Keys k, String n, int i) { try { k.getPiece(n, i); return false; } catch (IOException e) { return true; } }
    public static void main(String[] a) throws Exception {
        leftovers();
        Field u = sun.misc.Unsafe.class.getDeclaredField("theUnsafe"); u.setAccessible(true);
        Keys k = (Keys) ((sun.misc.Unsafe) u.get(null)).allocateInstance(Keys.class);
        File dir = Files.createTempDirectory("k").toFile();
        for (Object[] f : new Object[][]{{"blobs", dir}, {"dataKey", new javax.crypto.spec.SecretKeySpec(Crypto.random(32), "AES")}}) {
            Field x = Keys.class.getDeclaredField((String) f[0]); x.setAccessible(true); x.set(k, f[1]);
        }
        String n = Crypto.hex(Crypto.random(16)), m = Crypto.hex(Crypto.random(16));
        byte[][] p = {Crypto.random(Node.PIECE), Crypto.random(Node.PIECE), Crypto.random(777)};
        for (int i = 0; i < 3; i++) k.putPiece(n, i, p[i]);
        k.putPiece(n, 1, p[1]);
        for (int i = 0; i < 3; i++) check(Arrays.equals(k.getPiece(n, i), p[i]), "piece " + i + " round trip");
        check(refused(k, n, 3) && refused(k, m, 0), "missing pieces reported");
        byte[] raw = Files.readAllBytes(new File(dir, n).toPath());
        check(Collections.indexOfSubList(box(raw), box(Arrays.copyOf(p[0], 16))) < 0, "nothing readable on disk");
        Files.write(new File(dir, m).toPath(), raw);
        check(refused(k, m, 0), "a piece moved to another file is refused");
        raw[40] ^= 1; Files.write(new File(dir, n).toPath(), raw);
        check(refused(k, n, 0) && !refused(k, n, 1), "a changed piece is refused, others unaffected");
        k.keepBlobs(Collections.singleton(n)); check(dir.list().length == 1, "leftovers cleaned up");
        k.deleteBlob(n); check(dir.list().length == 0, "deleted");
        boolean bad = false; try { k.putPiece("../../x", 0, p[2]); } catch (IllegalArgumentException e) { bad = true; } check(bad, "names cannot leave the folder");
    }
    static void leftovers() throws Exception {
        File d = Files.createTempDirectory("i").toFile();
        new File(d, "store.bin").createNewFile();
        for (String s : new String[]{"aaaa", "bbbb"}) new File(d, "identities/" + s).mkdirs();
        check(Keys.leftovers(d, "main\nmain\naaaa\nbbbb").isEmpty(), "listed identities are kept");
        check(Keys.leftovers(d, "aaaa\nmain\naaaa").equals(Arrays.asList("bbbb")), "an interrupted erase is finished");
        check(Keys.leftovers(d, "aaaa\naaaa\nbbbb").equals(Arrays.asList("main")), "also for the first identity");
        for (String bad : new String[]{"", "\n", "zzzz\nzzzz", "main", "\0\0\0"}) check(Keys.leftovers(d, bad).isEmpty(), "a damaged list erases nothing");
    }
    static List<Byte> box(byte[] b) { List<Byte> l = new ArrayList<>(b.length); for (byte x : b) l.add(x); return l; }
}
