package transport

import (
	"crypto/ecdh"
	"crypto/hkdf"
	"crypto/sha256"
	"crypto/tls"
	"encoding/base32"
	"encoding/binary"
	"errors"
	"strings"
)

// Over Bluetooth anyone in range can try to connect, and a TLS server shows its certificate before it knows who is
// asking. Ours says who we are. So a caller must first show that it knows us, with TLS's own Encrypted Client Hello
// (RFC 9849): the greeting is sealed to a key that only people who have our beacon key can work out, and names a word
// only they know. Anyone else is turned away before any certificate. Someone who overheard a greeting cannot use it
// again, as the answer is sealed to the caller's fresh key inside. Everything else is the same TLS as over Tor.

var errStranger = errors.New("a stranger")

type hidden struct {
	word string // the server name inside the sealed greeting
	key  tls.EncryptedClientHelloKey
}

func hide(beacon []byte) (h hidden, err error) {
	seed, err := hkdf.Key(sha256.New, beacon, nil, "strata mesh hello key", 32)
	if err != nil {
		return
	}
	word, err := hkdf.Key(sha256.New, beacon, nil, "strata mesh hello word", 32)
	if err != nil {
		return
	}
	k, err := ecdh.X25519().NewPrivateKey(seed)
	if err != nil {
		return
	}
	h.word = strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(word)) + ".invalid"
	const public = "strata.invalid"
	field := func(b []byte) []byte { return append(binary.BigEndian.AppendUint16(nil, uint16(len(b))), b...) }
	c := []byte{0}         // config id: the same for everyone, so that it tells nobody apart
	c = append(c, 0, 0x20) // DHKEM(X25519, HKDF-SHA256)
	c = append(c, field(k.PublicKey().Bytes())...)
	c = append(c, field([]byte{0, 1, 0, 2})...) // HKDF-SHA256, AES-256-GCM
	c = append(c, 64, byte(len(public)))
	c = append(append(c, public...), 0, 0)
	h.key = tls.EncryptedClientHelloKey{Config: append([]byte{0xfe, 0x0d}, field(c)...), PrivateKey: seed}
	return
}

// hiddenServer answers only callers who know one of our beacon keys.
func (a *app) hiddenServer(mine [][]byte) *tls.Config {
	c := a.tlsConfig(nil)
	words := map[string]bool{}
	for _, k := range mine {
		if h, err := hide(k); err == nil {
			words[h.word] = true
			c.EncryptedClientHelloKeys = append(c.EncryptedClientHelloKeys, h.key)
		}
	}
	c.GetConfigForClient = func(hello *tls.ClientHelloInfo) (*tls.Config, error) {
		if !words[hello.ServerName] {
			return nil, errStranger
		}
		return nil, nil
	}
	pin := c.VerifyConnection
	c.VerifyConnection = func(cs tls.ConnectionState) error {
		if !cs.ECHAccepted {
			return errStranger
		}
		return pin(cs)
	}
	return c
}

// hiddenClient calls someone we recognised by this beacon key.
func (a *app) hiddenClient(want *fingerprint, beacon []byte) (*tls.Config, error) {
	h, err := hide(beacon)
	if err != nil {
		return nil, err
	}
	c := a.tlsConfig(want)
	c.ServerName = h.word
	c.EncryptedClientHelloConfigList = append(binary.BigEndian.AppendUint16(nil, uint16(len(h.key.Config))), h.key.Config...)
	c.EncryptedClientHelloRejectionVerify = func(tls.ConnectionState) error { return errStranger }
	pin := c.VerifyConnection
	c.VerifyConnection = func(cs tls.ConnectionState) error {
		if !cs.ECHAccepted {
			return errStranger
		}
		return pin(cs)
	}
	return c, nil
}
