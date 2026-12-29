package transport

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

func newApp(t *testing.T) (*app, fingerprint) {
	k, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tm := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "t"}, NotAfter: time.Unix(1<<32, 0)}
	der, err := x509.CreateCertificate(rand.Reader, tm, tm, &k.PublicKey, k)
	if err != nil {
		t.Fatal(err)
	}
	a := &app{allowed: map[fingerprint]bool{}, conns: map[uint64]*conn{}, signs: map[uint32]chan []byte{}}
	a.outCond = sync.NewCond(&a.outMu)
	a.cert = tls.Certificate{Certificate: [][]byte{der}, PrivateKey: k}
	spki, _ := x509.MarshalPKIXPublicKey(&k.PublicKey)
	return a, sha256.Sum256(spki)
}

func handshake(client, server *tls.Config) (cs tls.ConnectionState, cErr, sErr error) {
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	defer l.Close()
	done := make(chan error, 1)
	go func() {
		c, _ := l.Accept()
		s := tls.Server(c, server)
		done <- s.Handshake()
		time.Sleep(50 * time.Millisecond)
		c.Close()
	}()
	c, _ := net.Dial("tcp", l.Addr().String())
	t := tls.Client(c, client)
	cErr = t.Handshake()
	if cErr != nil {
		c.Close()
	}
	sErr = <-done
	return t.ConnectionState(), cErr, sErr
}

func TestHandshake(t *testing.T) {
	a, af := newApp(t)
	b, bf := newApp(t)
	_, ef := newApp(t)
	a.allowed[bf], b.allowed[af] = true, true
	cs, e1, e2 := handshake(a.tlsConfig(&bf), b.tlsConfig(nil))
	if e1 != nil || e2 != nil {
		t.Fatal(e1, e2)
	}
	t.Logf("negotiated %s, %s, %s", tls.VersionName(cs.Version), tls.CipherSuiteName(cs.CipherSuite), cs.CurveID)
	if cs.CipherSuite != tls.TLS_AES_256_GCM_SHA384 || cs.CurveID != tls.X25519MLKEM768 {
		t.Fatal("wrong parameters")
	}

	a.allowed[ef] = true
	if _, e, _ := handshake(a.tlsConfig(&ef), b.tlsConfig(nil)); e == nil {
		t.Fatal("client accepted the wrong peer")
	}
	delete(b.allowed, af)
	if _, e1, e2 := handshake(a.tlsConfig(&bf), b.tlsConfig(nil)); e1 != nil || e2 != nil {
		t.Fatal("a stranger should reach the guest stage")
	}
	b.allowed[af] = true

	// Downgrades must fail in both directions.
	for name, weaken := range map[string]func(*tls.Config){
		"no post-quantum": func(c *tls.Config) { c.CurvePreferences = []tls.CurveID{tls.X25519} },
		"TLS 1.2":         func(c *tls.Config) { c.MinVersion, c.MaxVersion = tls.VersionTLS12, tls.VersionTLS12 },
		"no certificate":  func(c *tls.Config) { c.Certificates = nil },
	} {
		c := a.tlsConfig(&bf)
		weaken(c)
		c.VerifyConnection = nil
		if _, _, e := handshake(c, b.tlsConfig(nil)); e == nil {
			t.Fatal("server accepted a client with", name)
		}
		s := b.tlsConfig(nil)
		weaken(s)
		s.VerifyConnection = nil
		if _, e, _ := handshake(a.tlsConfig(&bf), s); e == nil {
			t.Fatal("client accepted a server with", name)
		}
	}
	// A peer offering only AES-128 must be refused.
	suitesTLS13, suitesTLS13NoAES = []uint16{tls.TLS_AES_128_GCM_SHA256}, []uint16{tls.TLS_AES_128_GCM_SHA256}
	_, e, _ := handshake(a.tlsConfig(&bf), b.tlsConfig(nil))
	suitesTLS13, suitesTLS13NoAES = []uint16{tls.TLS_AES_256_GCM_SHA384}, []uint16{tls.TLS_AES_256_GCM_SHA384}
	if e == nil {
		t.Fatal("AES-128 accepted")
	}
}

// A stranger gets a guest connection only, and removing a contact cuts them off.
func TestGuests(t *testing.T) {
	a, af := newApp(t)
	b, bf := newApp(t)
	a.allowed[bf] = true
	link := func() (*conn, *conn) {
		x, y := net.Pipe()
		ta, tb := tls.Client(x, a.tlsConfig(&bf)), tls.Server(y, b.tlsConfig(nil))
		done := make(chan error)
		go func() { done <- ta.Handshake() }()
		if err := tb.Handshake(); err != nil {
			t.Fatal(err)
		}
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		go a.run(ta, true)
		go b.run(tb, false)
		time.Sleep(100 * time.Millisecond)
		return newest(a), newest(b)
	}
	count := func() int { b.mu.Lock(); defer b.mu.Unlock(); return len(b.conns) + b.guests }
	ca, cb := link()
	if !cb.isGuest() {
		t.Fatal("stranger treated as a contact")
	}
	ca.sendRecord(make([]byte, 100))
	time.Sleep(100 * time.Millisecond)
	if count() != 2 {
		t.Fatal("small guest record should be allowed")
	}
	ca.sendRecord(make([]byte, maxGuestRecord+1))
	time.Sleep(100 * time.Millisecond)
	if count() != 0 {
		t.Fatal("oversized guest record accepted")
	}
	ca, _ = link()
	for range mediaBatch {
		ca.sendMedia(make([]byte, 100))
	}
	time.Sleep(100 * time.Millisecond)
	if count() != 0 {
		t.Fatal("guest audio accepted")
	}
	b.mu.Lock()
	b.allowed[af] = true
	b.mu.Unlock()
	_, cb = link()
	if cb.isGuest() {
		t.Fatal("contact treated as a guest")
	}
	b.command(cmdAllow, &parser{b: []byte{0, 0, 0, 0}})
	time.Sleep(100 * time.Millisecond)
	if count() != 0 {
		t.Fatal("removed contact still connected")
	}
}

func newest(a *app) *conn {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.conns[a.nextID]
}

// The wallet reaches listed servers only, by name through Tor, and never shares a circuit between them.
func TestWalletHTTP(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/away" {
			http.Redirect(w, r, "https://evil.example/", 302)
			return
		}
		b, _ := io.ReadAll(r.Body)
		w.Write([]byte(r.Host + " " + r.Method + " " + string(b)))
	}))
	defer srv.Close()
	path := t.TempDir() + "/s"
	l, _ := net.Listen("unix", path)
	var mu sync.Mutex
	var asked []string
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				b := make([]byte, 600)
				io.ReadFull(c, b[:3])
				c.Write([]byte{5, 2})
				io.ReadFull(c, b[:2])
				user := make([]byte, b[1])
				io.ReadFull(c, user)
				io.ReadFull(c, b[:1])
				io.ReadFull(c, b[1:1+b[0]])
				c.Write([]byte{1, 0})
				io.ReadFull(c, b[:5])
				host := make([]byte, b[4])
				io.ReadFull(c, host)
				io.ReadFull(c, b[:2])
				mu.Lock()
				asked = append(asked, string(host)+"|"+string(user))
				mu.Unlock()
				c.Write([]byte{5, 0, 0, 1, 0, 0, 0, 0, 0, 0})
				d, _ := net.Dial("tcp", srv.Listener.Addr().String())
				go io.Copy(d, c)
				io.Copy(c, d)
			}()
		}
	}()
	a := &app{socks: path}
	a.http = a.client(&tls.Config{InsecureSkipVerify: true})
	if s, b := a.fetch("POST", "https://blockstream.info/api/tx", "{hello"); s != 200 || string(b) != "blockstream.info POST {hello" {
		t.Fatal(s, string(b))
	}
	a.fetch("GET", "https://api.kraken.com/x", "")
	if s, _ := a.fetch("GET", "https://eth.drpc.org/away", ""); s != 302 {
		t.Fatal("followed a redirect")
	}
	for _, bad := range []string{"https://evil.example/", "http://blockstream.info/", "https://blockstream.info.evil.example/", "https://blockstream.info:8443/", "https://x@blockstream.info/", "https://evil.example/@blockstream.info", "http://evil.onion/", "https://mempool.space/", "file:///etc/passwd"} {
		if s, _ := a.fetch("GET", bad, ""); s != 0 {
			t.Fatal("reached", bad)
		}
	}
	if len(asked) != 3 || strings.Split(asked[0], "|")[1] == strings.Split(asked[1], "|")[1] {
		t.Fatal(asked)
	}
	// The real client insists on a genuine certificate.
	b := &app{socks: path}
	if s, _ := b.fetch("GET", "https://blockstream.info/", ""); s != 0 {
		t.Fatal("accepted a fake certificate")
	}
}

// Asks each of the wallet's servers one question through a real Tor (STRATA_LIVE is its SOCKS port). For ci/live.sh.
func TestLive(t *testing.T) {
	socks := os.Getenv("STRATA_LIVE")
	if socks == "" {
		t.Skip("needs the internet")
	}
	eth, sol := `{"jsonrpc":"2.0","id":1,"method":"eth_chainId","params":[]}`, `{"jsonrpc":"2.0","id":1,"method":"getGenesisHash","params":[]}`
	var wait sync.WaitGroup
	for _, q := range [][3]string{
		{"GET", "http://mempoolhqx4isw62xs7abwphsq7ldayuidyx2v2oethdhhj6mlo2r6ad.onion/api/v1/fees/recommended", ""}, {"GET", "http://explorerzydxu5ecjrkwceayqybizmpjjznk5izmitf2modhcusuqlid.onion/api/blocks/tip/height", ""}, {"GET", "https://blockstream.info/api/blocks/tip/height", ""},
		{"POST", "https://ethereum-rpc.publicnode.com", eth}, {"POST", "https://eth.drpc.org", eth},
		{"POST", "https://api.mainnet-beta.solana.com", sol}, {"POST", "https://solana-rpc.publicnode.com", sol},
		{"GET", "https://api.coinbase.com/v2/prices/BTC-USD/spot", ""}, {"GET", "https://api.kraken.com/0/public/Ticker?pair=XBTUSD", ""}, {"GET", "https://api.coingecko.com/api/v3/simple/price?ids=bitcoin&vs_currencies=usd", ""},
	} {
		wait.Add(1)
		go func() {
			defer wait.Done()
			for try := range 3 { // each try leaves Tor somewhere else
				a := &app{socks: "tcp:" + socks, circuits: rand.Text()}
				began := time.Now()
				status, body := a.fetch(q[0], q[1], q[2])
				t.Logf("%s try %d: %d in %.1fs %.90q", q[1], try, status, time.Since(began).Seconds(), body)
			}
		}()
	}
	wait.Wait()
}

// Strict TLS for peers must not come at the price of the wallet's HTTPS, which uses the same library: it has to reach
// ordinary servers, and refuse old versions and certificates that nobody vouches for. Runs on each processor we ship for.
func TestWalletTLS(t *testing.T) {
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	srv.TLS = &tls.Config{MinVersion: tls.VersionTLS12}
	srv.StartTLS()
	defer srv.Close()
	pool := x509.NewCertPool()
	pool.AddCert(srv.Certificate())
	try := func(name string, server, client func(*tls.Config)) (tls.ConnectionState, error) {
		s := &tls.Config{Certificates: srv.TLS.Certificates}
		c := &tls.Config{RootCAs: pool, ServerName: name}
		server(s)
		client(c)
		cs, err, _ := handshake(c, s)
		return cs, err
	}
	same := func(*tls.Config) {}
	cs, err := try("example.com", same, same)
	if err != nil || cs.Version != tls.VersionTLS13 || cs.CipherSuite != tls.TLS_AES_256_GCM_SHA384 {
		t.Fatal(err, tls.VersionName(cs.Version), tls.CipherSuiteName(cs.CipherSuite))
	}
	if cs, err = try("example.com", func(c *tls.Config) { c.MaxVersion = tls.VersionTLS12 }, same); err != nil || cs.Version != tls.VersionTLS12 {
		t.Fatal("a server without TLS 1.3", err)
	}
	if _, err = try("example.com", func(c *tls.Config) { c.CurvePreferences = []tls.CurveID{tls.X25519} }, same); err != nil {
		t.Fatal("a server without post-quantum keys", err)
	}
	for what, change := range map[string]func(*tls.Config){
		"another name":        func(c *tls.Config) { c.ServerName = "other.example" },
		"an unknown issuer":   func(c *tls.Config) { c.RootCAs = x509.NewCertPool() },
		"our own list of CAs": func(c *tls.Config) { p := x509.NewCertPool(); p.AppendCertsFromPEM(mozilla); c.RootCAs = p },
	} {
		if _, err := try("example.com", same, change); err == nil {
			t.Fatal("accepted", what)
		}
	}
	if _, err := try("example.com", func(c *tls.Config) { c.MinVersion, c.MaxVersion = tls.VersionTLS10, tls.VersionTLS11 }, same); err == nil {
		t.Fatal("accepted TLS 1.1")
	}
}
