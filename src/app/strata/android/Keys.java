package app.strata.android;

import android.content.Context;
import android.security.keystore.KeyGenParameterSpec;
import android.security.keystore.KeyProperties;
import app.strata.core.Crypto;
import app.strata.core.Node;
import app.strata.core.Profiles;
import java.io.*;
import java.security.*;
import java.security.spec.ECGenParameterSpec;
import java.util.Arrays;
import javax.crypto.*;
import javax.crypto.spec.GCMParameterSpec;
import javax.crypto.spec.SecretKeySpec;

/** One identity's signing key and at-rest encryption, both rooted in the Android Keystore. */
final class Keys implements Profiles.Vault {
    private final PrivateKey signing;
    private final byte[] publicKey;
    private final File file, blobs;
    private final byte[] wrappedDataKey;
    private final SecretKeySpec dataKey;
    private final File phrase;
    private final String phraseAlias;

    private static String alias(String id) { return id.equals(Profiles.FIRST) ? "identity2" : "identity-" + id; }

    /** The first identity's files sit where they did before there could be others. */
    private static File folder(Context c, String id) {
        return id.equals(Profiles.FIRST) ? c.getFilesDir() : new File(new File(c.getFilesDir(), "identities"), id);
    }

    /** Destroys the keys first. It makes no promise about what the storage chip itself still holds. */
    static void erase(Context c, String id) throws Exception {
        KeyStore ks = KeyStore.getInstance("AndroidKeyStore");
        ks.load(null);
        ks.deleteEntry(alias(id));
        ks.deleteEntry("wallet-" + id);
        eraseFiles(c.getFilesDir(), id);
    }

    static void eraseFiles(File files, String id) throws IOException {
        File dir = id.equals(Profiles.FIRST) ? files : new File(new File(files, "identities"), id), blobs = new File(dir, "blobs");
        boolean clean = true;
        for (String name : new String[]{"datakey.bin", "phrase.bin", "store.bin"}) clean &= gone(new File(dir, name)) & gone(new File(dir, name + ".tmp"));
        File[] all = blobs.listFiles();
        if (all != null) for (File f : all) clean &= gone(f);
        clean &= gone(blobs);
        if (!id.equals(Profiles.FIRST)) clean &= gone(dir);
        if (!clean) throw new IOException("not everything could be deleted");
    }

    private static boolean gone(File f) { return f.delete() || !f.exists(); }

    /** Null if it was never written; an exception if it is there and cannot be read. */
    static String loadList(File f) throws IOException { return f.exists() ? new String(read(f), "UTF-8") : null; }
    static void saveList(File f, String s) throws IOException { write(f, Crypto.utf8(s)); }

    /** Every identity with a key on this phone. */
    static java.util.List<String> found(File files) {
        java.util.List<String> r = new java.util.ArrayList<String>();
        if (new File(files, "datakey.bin").exists()) r.add(Profiles.FIRST);
        String[] all = new File(files, "identities").list();
        if (all != null) { Arrays.sort(all); for (String id : all) if (new File(files, "identities/" + id + "/datakey.bin").exists()) r.add(id); }
        return r;
    }

    Keys(Context context, String id, boolean fresh) throws Exception {
        String alias = alias(id);
        File dir = folder(context, id);
        dir.mkdirs();
        KeyStore ks = KeyStore.getInstance("AndroidKeyStore");
        ks.load(null);
        if (!fresh && !(ks.containsAlias(alias) && ks.containsAlias("wrap") && new File(dir, "datakey.bin").exists()))
            throw new IOException("This identity's keys are missing from the phone's key store.");
        if (!ks.containsAlias(alias)) {
            KeyPairGenerator g = KeyPairGenerator.getInstance(KeyProperties.KEY_ALGORITHM_EC, "AndroidKeyStore");
            g.initialize(new KeyGenParameterSpec.Builder(alias, KeyProperties.PURPOSE_SIGN)
                    .setAlgorithmParameterSpec(new ECGenParameterSpec("secp256r1"))
                    .setDigests(KeyProperties.DIGEST_NONE).build());
            g.generateKeyPair();
        }
        if (!ks.containsAlias("wrap")) {
            KeyGenerator g = KeyGenerator.getInstance(KeyProperties.KEY_ALGORITHM_AES, "AndroidKeyStore");
            g.init(new KeyGenParameterSpec.Builder("wrap", KeyProperties.PURPOSE_ENCRYPT | KeyProperties.PURPOSE_DECRYPT)
                    .setBlockModes(KeyProperties.BLOCK_MODE_GCM)
                    .setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE).setKeySize(256).build());
            g.generateKey();
        }
        signing = (PrivateKey) ks.getKey(alias, null);
        publicKey = ks.getCertificate(alias).getPublicKey().getEncoded();
        SecretKey wrap = (SecretKey) ks.getKey("wrap", null);
        file = new File(dir, "store.bin");
        phrase = new File(dir, "phrase.bin");
        phraseAlias = "wallet-" + id;
        blobs = new File(dir, "blobs");
        blobs.mkdirs();

        // A random data key, itself encrypted by the Keystore key: bulk encryption stays fast.
        File keyFile = new File(dir, "datakey.bin");
        Cipher c = Cipher.getInstance("AES/GCM/NoPadding");
        byte[] raw;
        if (keyFile.exists()) {
            wrappedDataKey = read(keyFile);
            c.init(Cipher.DECRYPT_MODE, wrap, new GCMParameterSpec(128, wrappedDataKey, 0, 12));
            raw = c.doFinal(wrappedDataKey, 12, wrappedDataKey.length - 12);
        } else {
            raw = Crypto.random(32);
            c.init(Cipher.ENCRYPT_MODE, wrap);
            wrappedDataKey = join(c.getIV(), c.doFinal(raw));
            write(keyFile, wrappedDataKey);
        }
        dataKey = new SecretKeySpec(raw, "AES");
    }

    public byte[] publicKey() { return publicKey; }

    /** The caller has already hashed the data. */
    public byte[] signDigest(byte[] digest) throws Exception {
        if (digest.length != 32) throw new SignatureException("expected a SHA-256 digest");
        Signature s = Signature.getInstance("NONEwithECDSA");
        s.initSign(signing);
        s.update(digest);
        return s.sign();
    }

    public byte[] load() {
        if (!file.exists()) return null;
        try {
            byte[] all = read(file);
            Cipher c = Cipher.getInstance("AES/GCM/NoPadding");
            c.init(Cipher.DECRYPT_MODE, dataKey, new GCMParameterSpec(128, all, 0, 12));
            return c.doFinal(all, 12, all.length - 12);
        } catch (Exception e) {
            throw new IllegalStateException("Cannot decrypt stored data", e);
        }
    }

    public void save(byte[] data) throws IOException {
        try {
            byte[] iv = Crypto.random(12);
            Cipher c = Cipher.getInstance("AES/GCM/NoPadding");
            c.init(Cipher.ENCRYPT_MODE, dataKey, new GCMParameterSpec(128, iv));
            write(file, join(iv, c.doFinal(data)));
        } catch (GeneralSecurityException e) { throw new IOException(e); }
    }

    // ---- attachments: one file each, every piece sealed on its own and bound to its place ----

    private static final int SEALED = 12 + Node.PIECE + 16;

    private File blob(String name) {
        if (!name.matches("[0-9a-f]{32}")) throw new IllegalArgumentException("bad name");
        return new File(blobs, name);
    }

    private Cipher piece(int mode, String name, int index, byte[] iv, int at) throws GeneralSecurityException {
        Cipher c = Cipher.getInstance("AES/GCM/NoPadding");
        c.init(mode, dataKey, new GCMParameterSpec(128, iv, at, 12));
        c.updateAAD(Crypto.utf8(name + "/" + index));
        return c;
    }

    public void putPiece(String name, int index, byte[] data) throws IOException {
        if (blobs.getUsableSpace() < 50L << 20) throw new IOException("low on space");
        try (RandomAccessFile f = new RandomAccessFile(blob(name), "rw")) {
            byte[] iv = Crypto.random(12);
            f.seek((long) index * SEALED);
            f.write(join(iv, piece(Cipher.ENCRYPT_MODE, name, index, iv, 0).doFinal(data)));
        } catch (GeneralSecurityException e) { throw new IOException(e); }
    }

    public byte[] getPiece(String name, int index) throws IOException {
        File file = blob(name);
        try (RandomAccessFile f = new RandomAccessFile(file, "r")) {
            long at = (long) index * SEALED;
            byte[] b = new byte[(int) Math.max(0, Math.min(SEALED, f.length() - at))];
            if (b.length <= 28) throw new IOException("missing piece");
            f.seek(at);
            f.readFully(b);
            return piece(Cipher.DECRYPT_MODE, name, index, b, 0).doFinal(b, 12, b.length - 12);
        } catch (GeneralSecurityException e) { throw new IOException(e); }
    }

    public void finishBlob(String name) throws IOException {
        try (RandomAccessFile f = new RandomAccessFile(blob(name), "rw")) { f.getFD().sync(); }
    }

    public void deleteBlob(String name) { blob(name).delete(); }

    public void keepBlobs(java.util.Set<String> names) {
        File[] all = blobs.listFiles();
        if (all != null) for (File f : all) if (!names.contains(f.getName())) f.delete();
    }

    // ---- the wallet's recovery phrase: a hardware key that only works for a minute after the screen lock was passed ----

    public void putPhrase(String words) throws Exception {
        KeyGenerator g = KeyGenerator.getInstance(KeyProperties.KEY_ALGORITHM_AES, "AndroidKeyStore");
        g.init(new KeyGenParameterSpec.Builder(phraseAlias, KeyProperties.PURPOSE_ENCRYPT | KeyProperties.PURPOSE_DECRYPT)
                .setBlockModes(KeyProperties.BLOCK_MODE_GCM).setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE).setKeySize(256)
                .setUserAuthenticationRequired(true).setUserAuthenticationValidityDurationSeconds(60).build());
        Cipher c = Cipher.getInstance("AES/GCM/NoPadding");
        c.init(Cipher.ENCRYPT_MODE, g.generateKey());
        write(phrase, join(c.getIV(), c.doFinal(Crypto.utf8(words))));
        if (!words.equals(getPhrase())) throw new IOException("the phrase did not come back");  // before any money depends on it
    }

    public String getPhrase() throws Exception {
        KeyStore ks = KeyStore.getInstance("AndroidKeyStore");
        ks.load(null);
        byte[] b = read(phrase);
        Cipher c = Cipher.getInstance("AES/GCM/NoPadding");
        c.init(Cipher.DECRYPT_MODE, (SecretKey) ks.getKey(phraseAlias, null), new GCMParameterSpec(128, b, 0, 12));
        return new String(c.doFinal(b, 12, b.length - 12), "UTF-8");
    }

    public void forgetPhrase() throws Exception {
        KeyStore ks = KeyStore.getInstance("AndroidKeyStore");
        ks.load(null);
        ks.deleteEntry(phraseAlias);
        if (!gone(phrase)) throw new IOException("not deleted");
    }

    private static byte[] join(byte[] a, byte[] b) {
        byte[] r = Arrays.copyOf(a, a.length + b.length);
        System.arraycopy(b, 0, r, a.length, b.length);
        return r;
    }

    private static byte[] read(File f) throws IOException {
        byte[] b = new byte[(int) f.length()];
        try (DataInputStream in = new DataInputStream(new FileInputStream(f))) { in.readFully(b); }
        return b;
    }

    /** The new contents or the old ones, never half of each, whatever fails. */
    private static void write(File f, byte[] b) throws IOException {
        File tmp = new File(f.getPath() + ".tmp");
        try {
            try (FileOutputStream o = new FileOutputStream(tmp)) { o.write(b); o.getFD().sync(); }
            if (!tmp.renameTo(f)) throw new IOException("rename failed");
        } catch (IOException e) { tmp.delete(); throw e; }
        syncFolder(f.getParentFile());
    }

    /** Makes the rename itself survive a power cut. Where a system will not open folders, there is nothing more to do. */
    private static void syncFolder(File dir) throws IOException {
        java.io.FileDescriptor d;
        try { d = android.system.Os.open(dir.getPath(), android.system.OsConstants.O_RDONLY, 0); }
        catch (android.system.ErrnoException | RuntimeException e) { return; }
        try { android.system.Os.fsync(d); }
        catch (android.system.ErrnoException e) { if (e.errno != android.system.OsConstants.EINVAL) throw new IOException(e); }
        finally { try { android.system.Os.close(d); } catch (android.system.ErrnoException e) { /* closed enough */ } }
    }
}
