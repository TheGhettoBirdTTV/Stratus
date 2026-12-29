package app.strata.core;

import java.nio.charset.StandardCharsets;
import java.security.*;
import java.security.spec.X509EncodedKeySpec;

/** Hashing and random helpers. Connection encryption is TLS 1.3, in native/net. */
public final class Crypto {
    public static final SecureRandom RNG = new SecureRandom();

    public static byte[] random(int n) { byte[] b = new byte[n]; RNG.nextBytes(b); return b; }

    public static byte[] utf8(String s) { return s.getBytes(StandardCharsets.UTF_8); }

    public static byte[] sha256(byte[]... parts) {
        try {
            MessageDigest d = MessageDigest.getInstance("SHA-256");
            for (byte[] p : parts) d.update(p);
            return d.digest();
        } catch (GeneralSecurityException e) { throw new IllegalStateException(e); }
    }

    /** Throws unless this is a well-formed P-256 public key. */
    public static void checkPublicKey(byte[] x509) throws GeneralSecurityException {
        java.security.interfaces.ECPublicKey k = (java.security.interfaces.ECPublicKey)
                KeyFactory.getInstance("EC").generatePublic(new X509EncodedKeySpec(x509));
        if (k.getParams().getCurve().getField().getFieldSize() != 256) throw new GeneralSecurityException("not a P-256 key");
    }

    /** Whether this P-256 key signed this text, as ECDSA with SHA-256. */
    static boolean verify(byte[] key, byte[] text, byte[] sig) {
        try {
            checkPublicKey(key);
            Signature s = Signature.getInstance("SHA256withECDSA");
            s.initVerify(KeyFactory.getInstance("EC").generatePublic(new X509EncodedKeySpec(key)));
            s.update(text);
            return s.verify(sig);
        } catch (GeneralSecurityException | RuntimeException e) { return false; }
    }

    public static String hex(byte[] b) {
        StringBuilder s = new StringBuilder(b.length * 2);
        for (byte x : b) s.append(Character.forDigit((x >> 4) & 15, 16)).append(Character.forDigit(x & 15, 16));
        return s.toString();
    }

    public static byte[] unhex(String s) {
        byte[] b = new byte[s.length() / 2];
        for (int i = 0; i < b.length; i++) b[i] = (byte) Integer.parseInt(s.substring(2 * i, 2 * i + 2), 16);
        return b;
    }

    public static String fingerprint(byte[] identityPublicKey) { return hex(sha256(identityPublicKey)); }
}
