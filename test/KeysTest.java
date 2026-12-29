package app.strata.android;

import app.strata.core.*;
import java.io.*;
import java.lang.reflect.Field;
import java.nio.file.*;
import java.util.*;

/** Checks the phone's storage on a desktop, with an ordinary key in place of the Keystore one. */
public class KeysTest {
    static void check(boolean ok, String what) { if (!ok) throw new AssertionError("FAILED: " + what); System.out.println("ok  " + what); }
    static boolean refused(Keys k, String n, int i) { try { k.getPiece(n, i); return false; } catch (IOException e) { return true; } }
    public static void main(String[] a) throws Exception {
        identities();
        Field u = sun.misc.Unsafe.class.getDeclaredField("theUnsafe"); u.setAccessible(true);
        Keys k = (Keys) ((sun.misc.Unsafe) u.get(null)).allocateInstance(Keys.class);
        File dir = Files.createTempDirectory("k").toFile();
        for (Object[] f : new Object[][]{{"blobs", dir}, {"dataKey", new javax.crypto.spec.SecretKeySpec(Crypto.random(32), "AES")}}) {
            Field x = Keys.class.getDeclaredField((String) f[0]); x.setAccessible(true); x.set(k, f[1]);
        }
        saving(k);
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
    /** A folder where the temporary file should go makes a write fail, as a full phone would. */
    static void saving(Keys k) throws Exception {
        File d = Files.createTempDirectory("s").toFile(), block = new File(d, "store.bin.tmp");
        Field x = Keys.class.getDeclaredField("file"); x.setAccessible(true); x.set(k, new File(d, "store.bin"));
        check(k.load() == null, "nothing stored yet");
        k.save(new byte[]{1, 2, 3});
        block.mkdir(); boolean no = false;
        new File(block, "x").createNewFile();
        try { k.save(new byte[]{4}); } catch (IOException e) { no = true; }
        check(no && Arrays.equals(k.load(), new byte[]{1, 2, 3}), "a failed save says so, and what was there before still is");
        new File(block, "x").delete(); block.delete();
        k.save(new byte[]{4});
        check(Arrays.equals(k.load(), new byte[]{4}), "and it works again");
        Files.write(new File(d, "store.bin").toPath(), new byte[60]); no = false;
        try { k.load(); } catch (IllegalStateException e) { no = true; }
        check(no && new File(d, "store.bin").length() == 60, "an unreadable store is reported, not replaced");
    }
    static void identities() throws Exception {
        File d = Files.createTempDirectory("i").toFile(), list = new File(d, "identities.txt");
        check(Keys.found(d).isEmpty() && Keys.loadList(list) == null, "a first start");
        new File(d, "datakey.bin").createNewFile(); new File(d, "store.bin").createNewFile();
        for (String s : new String[]{"aaaaaaaa", "bbbbbbbb", "cccccccc"}) { new File(d, "identities/" + s + "/blobs").mkdirs(); if (!s.startsWith("c")) new File(d, "identities/" + s + "/datakey.bin").createNewFile(); }
        new File(d, "identities/aaaaaaaa/blobs/f").createNewFile();
        check(Keys.found(d).equals(Arrays.asList("main", "aaaaaaaa", "bbbbbbbb")), "whoever has a key is found");
        Keys.saveList(list, "main\nmain"); check(Keys.loadList(list).equals("main\nmain"), "the list is stored");
        Keys.eraseFiles(d, "aaaaaaaa");
        check(!new File(d, "identities/aaaaaaaa").exists() && new File(d, "identities/bbbbbbbb/datakey.bin").exists() && new File(d, "store.bin").exists(), "one is erased, the others are not touched");
        Keys.eraseFiles(d, "main");
        check(!new File(d, "store.bin").exists() && new File(d, "identities/bbbbbbbb/datakey.bin").exists() && list.exists(), "also for the first one");
        new File(d, "identities/bbbbbbbb/blobs/x/y").mkdirs(); boolean no = false;
        try { Keys.eraseFiles(d, "bbbbbbbb"); } catch (IOException e) { no = true; }
        check(no, "files that will not go are reported");
    }
    static List<Byte> box(byte[] b) { List<Byte> l = new ArrayList<>(b.length); for (byte x : b) l.add(x); return l; }
}
