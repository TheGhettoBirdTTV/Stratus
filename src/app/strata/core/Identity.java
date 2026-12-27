package app.strata.core;

/** The long-term signing key. On Android the private half stays inside the Keystore. */
public interface Identity {
    /** P-256 public key in X.509 form. */
    byte[] publicKey();
    /** ECDSA signature over an already computed SHA-256 digest. */
    byte[] signDigest(byte[] digest) throws Exception;
}
