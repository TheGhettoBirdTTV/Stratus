package transport

import (
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"io"
	"net"
	"sync"
	"testing"
	"time"
)

// A stranger who connects over Bluetooth is turned away before our certificate, however they go about it.
func TestHiddenIdentity(t *testing.T) {
	a, _ := newApp(t)
	b, bf := newApp(t)
	a.allowed[bf] = true
	contact, invite := []byte("contact key"), []byte("invite key")
	server := b.hiddenServer([][]byte{contact, invite})
	for _, k := range [][]byte{contact, invite} {
		c, err := a.hiddenClient(&bf, k)
		if err != nil {
			t.Fatal(err)
		}
		cs, e1, e2 := handshake(c, server)
		if e1 != nil || e2 != nil || !cs.ECHAccepted || cs.CurveID != tls.X25519MLKEM768 || cs.CipherSuite != tls.TLS_AES_256_GCM_SHA384 {
			t.Fatal(e1, e2, cs.ECHAccepted, cs.CurveID)
		}
	}

	known, _ := a.hiddenClient(&bf, contact)
	word := known.ServerName
	seen := false
	stranger := func(change func(*tls.Config)) *tls.Config {
		c := a.tlsConfig(&bf)
		c.VerifyConnection = nil
		c.VerifyPeerCertificate = func(raw [][]byte, _ [][]*x509.Certificate) error { seen = seen || len(raw) > 0; return nil }
		change(c)
		return c
	}
	for name, c := range map[string]*tls.Config{
		"plain TLS":      stranger(func(*tls.Config) {}),
		"the outer name": stranger(func(c *tls.Config) { c.ServerName = "strata.invalid" }),
		"a guessed key": stranger(func(c *tls.Config) {
			g, _ := a.hiddenClient(&bf, []byte("guess"))
			c.ServerName, c.EncryptedClientHelloConfigList = g.ServerName, g.EncryptedClientHelloConfigList
			c.EncryptedClientHelloRejectionVerify = func(cs tls.ConnectionState) error { seen = seen || len(cs.PeerCertificates) > 0; return nil }
		}),
	} {
		if _, _, e := handshake(c, server); e == nil || seen {
			t.Fatalf("%s: answered (%v), saw a certificate: %v", name, e == nil, seen)
		}
	}
	// Even the secret word is no use outside a sealed greeting.
	if _, e, s := handshake(stranger(func(c *tls.Config) { c.ServerName = word }), server); e == nil && s == nil {
		t.Fatal("let in without a sealed greeting")
	}

	// Neither the word nor either identity may be readable on the air.
	x, y := net.Pipe()
	tx, ty := &tap{Conn: x}, &tap{Conn: y}
	done := make(chan error, 1)
	go func() { done <- tls.Server(ty, server).Handshake() }()
	if err := tls.Client(tx, known).Handshake(); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	air := append(tx.sent(), ty.sent()...)
	for _, secret := range [][]byte{[]byte(word), a.cert.Certificate[0][100:140], b.cert.Certificate[0][100:140]} {
		if bytes.Contains(air, secret) {
			t.Fatal("readable on the air")
		}
	}
	// Someone plays back a greeting they overheard: what comes back is sealed to the first caller, and nothing follows.
	x, y = net.Pipe()
	go func() { done <- tls.Server(y, server).Handshake(); y.Close() }()
	go x.Write(tx.first)
	x.SetReadDeadline(time.Now().Add(time.Second))
	got, _ := io.ReadAll(x)
	x.Close()
	if <-done == nil || bytes.Contains(got, b.cert.Certificate[0][100:140]) {
		t.Fatal("a repeated greeting was let in")
	}
}

type tap struct {
	net.Conn
	mu    sync.Mutex
	first []byte
	out   []byte
}

func (c *tap) Write(b []byte) (int, error) {
	c.mu.Lock()
	if c.first == nil {
		c.first = bytes.Clone(b)
	}
	c.out = append(c.out, b...)
	c.mu.Unlock()
	return c.Conn.Write(b)
}

func (c *tap) sent() []byte { c.mu.Lock(); defer c.mu.Unlock(); return bytes.Clone(c.out) }

// Many connections that say nothing must not keep a contact out.
func TestIdleConnections(t *testing.T) {
	a, _ := newApp(t)
	b, bf := newApp(t)
	a.allowed[bf] = true
	path := t.TempDir() + "/l"
	l, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	b.listener = l
	go b.serve(l, time.Minute)
	t.Cleanup(func() { b.outMu.Lock(); b.over = true; b.outMu.Unlock(); l.Close() })
	var idle []net.Conn
	hold := func(n int) {
		for range n {
			if c, err := net.Dial("unix", path); err == nil {
				idle = append(idle, c)
			}
		}
	}
	// Macs refuse at once while many are waiting to be picked up, where Linux waits a moment.
	reach := func(n int) net.Conn {
		for end := time.Now().Add(3 * time.Second); ; time.Sleep(10 * time.Millisecond) {
			if c, err := net.Dial("unix", path); err == nil {
				return c
			} else if time.Now().After(end) {
				t.Fatal("after ", n, " more: ", err)
			}
		}
	}
	for _, n := range []int{16, 40, 200} {
		hold(n)
		c := reach(n)
		c.SetDeadline(time.Now().Add(5 * time.Second))
		if err := tls.Client(c, a.tlsConfig(&bf)).Handshake(); err != nil {
			t.Fatalf("kept out by %d idle connections: %v", len(idle), err)
		}
		c.Close()
	}
	// Someone in the middle of a real, slow greeting is not the one to make room.
	c := reach(0)
	defer c.Close()
	slow := &halting{Conn: c, resume: make(chan struct{})}
	done := make(chan error, 1)
	c.SetDeadline(time.Now().Add(10 * time.Second))
	go func() { done <- tls.Client(slow, a.tlsConfig(&bf)).Handshake() }()
	time.Sleep(100 * time.Millisecond)
	hold(300)
	close(slow.resume)
	if err := <-done; err != nil {
		t.Fatal("a slow but honest caller was dropped: ", err)
	}
	for _, c := range idle {
		c.Close()
	}
}

// halting sends the first half of its greeting, and the rest only when told.
type halting struct {
	net.Conn
	resume chan struct{}
	once   sync.Once
}

func (h *halting) Write(b []byte) (int, error) {
	n := 0
	h.once.Do(func() { n, _ = h.Conn.Write(b[:len(b)/2]); <-h.resume })
	m, err := h.Conn.Write(b[n:])
	return n + m, err
}
