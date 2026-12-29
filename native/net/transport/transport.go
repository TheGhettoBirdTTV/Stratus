// Package transport carries Strata's connections. It holds no keys on disk and no contacts of its own. On Android it is
// a program the app talks to over stdin and stdout; elsewhere it runs inside the app, over an in-memory pipe.
//
// Peers authenticate each other with mutual TLS 1.3 from Go's standard library. Certificates carry the app's
// Keystore-held identity key and are pinned by SHA-256 of that key; certificate authorities play no part.
package transport

import (
	"bufio"
	"crypto"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"os"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	_ "unsafe" // for go:linkname
)

// Go does not expose TLS 1.3 cipher suite choice. We narrow the lists to AES-256-GCM, and checkState below
// refuses the connection if anything else was negotiated, so a toolchain change fails closed.
//
//go:linkname suitesTLS13 crypto/tls.defaultCipherSuitesTLS13
var suitesTLS13 []uint16

//go:linkname suitesTLS13NoAES crypto/tls.defaultCipherSuitesTLS13NoAES
var suitesTLS13NoAES []uint16

func init() {
	suitesTLS13 = []uint16{tls.TLS_AES_256_GCM_SHA384}
	suitesTLS13NoAES = []uint16{tls.TLS_AES_256_GCM_SHA384}
}

const (
	cmdInit, cmdAllow, cmdDial, cmdSend, cmdClose, cmdMedia, cmdSigned, cmdRenew, cmdReload, cmdHTTP, cmdMesh, cmdRadio, cmdNear, cmdOnline, cmdUpdate = 1, 2, 3, 4, 5, 6, 7, 10, 11, 12, 13, 14, 15, 16, 17
	evReady, evSign, evUp, evDown, evRecord, evMedia, evDialFail, evError, evHTTP, evRadio, evNear, evQuiet, evUpdate                                  = 1, 2, 3, 4, 5, 6, 8, 9, 10, 11, 12, 13, 14

	// A guest is someone we have not added, who may only ask to be. See conn.guest.
	maxGuests      = 8
	maxGuestRecord = 1 << 10
	guestTime      = 30 * time.Second

	maxRecord = 128 << 10
)

type fingerprint = [32]byte

type app struct {
	outMu   sync.Mutex
	outCond *sync.Cond
	outQ    [][]byte
	outSize int

	mu      sync.Mutex
	allowed map[fingerprint]bool
	conns   map[uint64]*conn
	nextID  uint64
	signs   map[uint32]chan []byte
	signID  uint32

	socks, control, cookie string
	cert                   tls.Certificate
	guests                 int
	http                   *http.Client
	httpOnce               sync.Once
	circuits               string // see dialSocks
	updating               atomic.Bool

	out      io.Writer
	over     bool // outMu held
	listener net.Listener
	quiet    quiet
	mesh     *mesh // a.mu held; nil while Bluetooth is off
}

// ---- pipe encoding ----

type msg struct{ b []byte }

func (m *msg) u8(v byte) *msg    { m.b = append(m.b, v); return m }
func (m *msg) u32(v uint32) *msg { m.b = binary.BigEndian.AppendUint32(m.b, v); return m }
func (m *msg) u64(v uint64) *msg { m.b = binary.BigEndian.AppendUint64(m.b, v); return m }
func (m *msg) put(v []byte) *msg { m.u32(uint32(len(v))); m.b = append(m.b, v...); return m }

type parser struct {
	b   []byte
	bad bool
}

func (p *parser) take(n int) []byte {
	if n < 0 || n > len(p.b) {
		p.bad = true
		return make([]byte, min(max(n, 0), 64))
	}
	r := p.b[:n]
	p.b = p.b[n:]
	return r
}
func (p *parser) u8() byte    { return p.take(1)[0] }
func (p *parser) u32() uint32 { return binary.BigEndian.Uint32(p.take(4)) }
func (p *parser) u64() uint64 { return binary.BigEndian.Uint64(p.take(8)) }
func (p *parser) get() []byte { return p.take(int(int32(p.u32()))) }
func (p *parser) str() string { return string(p.get()) }

// emit queues an event for the app. It never blocks, so the command loop can always make progress.
func (a *app) emit(kind byte, m *msg) {
	b := make([]byte, 5, 5+len(m.b))
	binary.BigEndian.PutUint32(b, uint32(len(m.b)+1))
	b[4] = kind
	b = append(b, m.b...)
	a.outMu.Lock()
	defer a.outMu.Unlock()
	if a.over || kind == evMedia && a.outSize > 1<<18 {
		return
	}
	a.outQ = append(a.outQ, b)
	a.outSize += len(b)
	a.outCond.Broadcast()
}

// throttle holds back reading from peers while the app is behind.
func (a *app) throttle() {
	a.outMu.Lock()
	for a.outSize > 4<<20 && !a.over {
		a.outCond.Wait()
	}
	a.outMu.Unlock()
}

func (a *app) writeEvents() {
	for {
		a.outMu.Lock()
		for len(a.outQ) == 0 && !a.over {
			a.outCond.Wait()
		}
		if a.over {
			a.outMu.Unlock()
			return
		}
		q := a.outQ
		a.outQ = nil
		a.outMu.Unlock()
		for _, b := range q {
			if _, err := a.out.Write(b); err != nil {
				a.stop()
				return
			}
			a.outMu.Lock()
			a.outSize -= len(b)
			a.outCond.Broadcast()
			a.outMu.Unlock()
		}
	}
}

// ---- identity ----

// signer asks the app to sign: the private key never leaves the Android Keystore.
type signer struct {
	a   *app
	pub crypto.PublicKey
}

func (s signer) Public() crypto.PublicKey { return s.pub }

func (s signer) Sign(_ io.Reader, digest []byte, o crypto.SignerOpts) ([]byte, error) {
	if o.HashFunc() != crypto.SHA256 {
		return nil, errors.New("only SHA-256 signatures are supported")
	}
	ch := make(chan []byte, 1)
	s.a.mu.Lock()
	s.a.signID++
	id := s.a.signID
	s.a.signs[id] = ch
	s.a.mu.Unlock()
	s.a.emit(evSign, new(msg).u32(id).put(digest))
	select {
	case sig := <-ch:
		if len(sig) == 0 {
			return nil, errors.New("signing failed")
		}
		return sig, nil
	case <-time.After(15 * time.Second):
		return nil, errors.New("signing timed out")
	}
}

func (a *app) makeCert(spki []byte) error {
	pub, err := x509.ParsePKIXPublicKey(spki)
	if err != nil {
		return err
	}
	t := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "strata"},
		NotBefore: time.Unix(0, 0), NotAfter: time.Unix(1<<32, 0),
	}
	s := signer{a, pub}
	der, err := x509.CreateCertificate(rand.Reader, t, t, pub, s)
	if err != nil {
		return err
	}
	a.cert = tls.Certificate{Certificate: [][]byte{der}, PrivateKey: s}
	return nil
}

func peerOf(cs tls.ConnectionState) (fp fingerprint, err error) {
	if len(cs.PeerCertificates) != 1 {
		return fp, errors.New("expected one certificate")
	}
	return sha256.Sum256(cs.PeerCertificates[0].RawSubjectPublicKeyInfo), nil
}

func (a *app) isAllowed(fp fingerprint) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.allowed[fp]
}

// tlsConfig pins the peer. want is nil when accepting: contacts get in, anyone else is a guest (see run).
func (a *app) tlsConfig(want *fingerprint) *tls.Config {
	return &tls.Config{
		Certificates:           []tls.Certificate{a.cert},
		MinVersion:             tls.VersionTLS13,
		CurvePreferences:       []tls.CurveID{tls.X25519MLKEM768}, // post-quantum hybrid, no fallback
		ClientAuth:             tls.RequireAnyClientCert,
		SessionTicketsDisabled: true,
		// Turns off CA and host name checks only. TLS still proves possession of the key; checkState pins it.
		InsecureSkipVerify: true,
		VerifyConnection:   func(cs tls.ConnectionState) error { return a.checkState(cs, want) },
	}
}

func (a *app) checkState(cs tls.ConnectionState, want *fingerprint) error {
	if cs.Version != tls.VersionTLS13 || cs.CipherSuite != tls.TLS_AES_256_GCM_SHA384 || cs.CurveID != tls.X25519MLKEM768 {
		return errors.New("unexpected cryptographic parameters")
	}
	fp, err := peerOf(cs)
	if err != nil {
		return err
	}
	if want != nil && fp != *want {
		return errors.New("peer identity mismatch")
	}
	if want != nil && !a.isAllowed(fp) {
		return errors.New("unknown peer")
	}
	return nil
}

// ---- connecting ----

// maxWaiting is how many connections may be in the middle of introducing themselves. When there are more, one makes room: the
// oldest of those that have not said anything yet, or else the oldest. So someone who opens many and says nothing cannot
// keep the others out.
const (
	maxWaiting = 128
	firstWord  = 15 * time.Second // from the moment Tor brings a connection until it has said anything at all
)

// serve accepts connections from our own Tor process. There is no network-facing listener.
func (a *app) serve(l net.Listener, limit time.Duration) {
	var mu sync.Mutex
	var waiting []*peeked
	leave := func(p *peeked) {
		mu.Lock()
		defer mu.Unlock()
		if i := slices.Index(waiting, p); i >= 0 {
			waiting = slices.Delete(waiting, i, i+1)
		}
	}
	for {
		c, err := l.Accept()
		if err != nil {
			if a.stopped() {
				return
			}
			time.Sleep(200 * time.Millisecond)
			continue
		}
		p := &peeked{Conn: c}
		mu.Lock()
		if waiting = append(waiting, p); len(waiting) > maxWaiting {
			i := max(0, slices.IndexFunc(waiting, func(x *peeked) bool { return !x.spoke }))
			waiting[i].Close()
			waiting = slices.Delete(waiting, i, i+1)
		}
		mu.Unlock()
		go func() {
			c.SetDeadline(time.Now().Add(min(limit, firstWord)))
			if _, err := io.ReadFull(c, p.first[:]); err == nil {
				mu.Lock()
				p.spoke = true
				mu.Unlock()
				c.SetDeadline(time.Now().Add(limit))
				t := tls.Server(p, a.tlsConfig(nil))
				if t.Handshake() == nil {
					leave(p)
					a.run(t, false)
					return
				}
			}
			leave(p)
			c.Close()
		}()
	}
}

// peeked gives back the first byte, which was read to see whether anything comes at all.
type peeked struct {
	net.Conn
	first [1]byte
	given bool
	spoke bool // serve's mu held
}

func (p *peeked) Read(b []byte) (int, error) {
	if p.given || len(b) == 0 {
		return p.Conn.Read(b)
	}
	p.given = true
	return copy(b, p.first[:]), nil
}

var onionName = regexp.MustCompile(`^[a-z2-7]{56}\.onion$`)

// dial only ever goes through Tor, so the other side never learns our IP address.
func (a *app) dial(fp fingerprint, onion string) {
	if !onionName.MatchString(onion) || !a.dialOnce(fp, onion) {
		a.emit(evDialFail, new(msg).put(fp[:]))
	}
}

func (a *app) dialOnce(fp fingerprint, onion string) bool {
	c, err := dialSocks(a.socks, onion, 80, a.circuits)
	if err != nil {
		return false
	}
	t := tls.Client(c, a.tlsConfig(&fp))
	c.SetDeadline(time.Now().Add(60 * time.Second))
	if t.Handshake() != nil {
		c.Close()
		return false
	}
	go a.run(t, true)
	return true
}

// endpoint tells apart the two kinds of local address: a file in the app's private folder, or a port on this computer
// alone ("tcp:127.0.0.1:1234") on systems where Tor cannot use such files.
func endpoint(s string) (network, address string) {
	if t, ok := strings.CutPrefix(s, "tcp:"); ok {
		return "tcp", t
	}
	return "unix", s
}

// dialSocks connects through Tor. Different credentials never share a circuit.
func dialSocks(path, host string, port uint16, circuits string) (net.Conn, error) {
	network, address := endpoint(path)
	c, err := net.DialTimeout(network, address, 5*time.Second)
	if err != nil {
		return nil, err
	}
	c.SetDeadline(time.Now().Add(120 * time.Second))
	fail := func(err error) (net.Conn, error) { c.Close(); return nil, err }
	// Each identity has its own helper and so its own random credentials. Tor never shares a circuit between
	// different credentials, so a contact of two identities cannot see them arrive together.
	auth := append([]byte{1, byte(len(circuits))}, circuits...)
	auth = append(append(auth, byte(len(circuits))), circuits...)
	c.Write([]byte{5, 1, 2})
	var r [10]byte
	if _, err := io.ReadFull(c, r[:2]); err != nil || r[1] != 2 {
		return fail(errors.New("socks greeting refused"))
	}
	c.Write(auth)
	if _, err := io.ReadFull(c, r[:2]); err != nil || r[1] != 0 {
		return fail(errors.New("socks login refused"))
	}
	req := append([]byte{5, 1, 0, 3, byte(len(host))}, host...)
	c.Write(binary.BigEndian.AppendUint16(req, port))
	if _, err := io.ReadFull(c, r[:5]); err != nil { // version, status, reserved, address type, first address byte
		return fail(err)
	}
	if r[1] != 0 {
		return fail(fmt.Errorf("socks error %d", r[1]))
	}
	rest := map[byte]int{1: 3, 4: 15, 3: int(r[4])}[r[3]] + 2 // remaining address bytes and the port
	if _, err := io.CopyN(io.Discard, c, int64(rest)); err != nil {
		return fail(err)
	}
	return c, nil
}

// renew makes Tor drop its old sockets and reconnect at once after the phone changes network.
func (a *app) renew() { a.controlTor("SETCONF DisableNetwork=1", "SETCONF DisableNetwork=0") }

// reload makes Tor read its settings again after an identity was added or erased. Tor may still be starting.
func (a *app) reload() {
	for range 20 {
		if a.controlTor("SIGNAL RELOAD") {
			return
		}
		time.Sleep(500 * time.Millisecond)
	}
}

// online tells Tor whether there is any network to use, which saves the battery it would spend on trying.
func (a *app) online(yes bool) {
	a.quiet.offline.Store(!yes)
	if yes {
		a.controlTor("SETCONF DisableNetwork=0")
	} else {
		a.controlTor("SETCONF DisableNetwork=1")
	}
}

func (a *app) controlTor(commands ...string) bool {
	cookie, err := os.ReadFile(a.cookie)
	if err != nil {
		return false
	}
	network, address := endpoint(a.control)
	c, err := net.DialTimeout(network, address, 3*time.Second)
	if err != nil {
		return false
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(10 * time.Second))
	r := bufio.NewReader(c)
	for _, cmd := range append([]string{"AUTHENTICATE " + hex.EncodeToString(cookie)}, commands...) {
		fmt.Fprintf(c, "%s\r\n", cmd)
		if line, err := r.ReadString('\n'); err != nil || !strings.HasPrefix(line, "250") {
			return false
		}
	}
	return true
}

// ---- main loop ----

func (a *app) conn(id uint64) *conn {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.conns[id]
}

func (a *app) start(p *parser) error {
	spki := p.get()
	a.socks, a.control, a.cookie = p.str(), p.str(), p.str()
	listen := p.str()
	if p.bad {
		return errors.New("bad init")
	}
	if err := a.makeCert(spki); err != nil {
		return err
	}
	network, address := endpoint(listen)
	if network == "unix" {
		os.Remove(listen)
	}
	u, err := net.Listen(network, address)
	if err != nil {
		return err
	}
	if network == "unix" {
		os.Chmod(listen, 0600)
	}
	a.mu.Lock()
	a.listener = u
	a.mu.Unlock()
	go a.serve(u, 60*time.Second)
	a.emit(evReady, new(msg))
	go a.watchQuiet()
	return nil
}

func (a *app) command(kind byte, p *parser) {
	switch kind {
	case cmdInit:
		go func() { // signing needs this loop to keep reading
			if err := a.start(p); err != nil {
				a.emit(evError, new(msg).put([]byte(err.Error())))
			}
		}()
	case cmdAllow:
		set := map[fingerprint]bool{}
		for n := p.u32(); n > 0 && !p.bad; n-- {
			if b := p.get(); len(b) == 32 {
				set[fingerprint(b)] = true
			}
		}
		a.mu.Lock()
		a.allowed = set
		var drop []*conn
		for _, c := range a.conns {
			c.guest = c.guest && !set[c.peer]
			if !set[c.peer] && !c.guest {
				drop = append(drop, c)
			}
		}
		a.mu.Unlock()
		for _, c := range drop {
			c.close()
		}
	case cmdDial:
		if b := p.get(); len(b) == 32 {
			go a.dial(fingerprint(b), p.str())
		}
	case cmdSigned:
		id := p.u32()
		sig := append([]byte(nil), p.get()...)
		a.mu.Lock()
		ch := a.signs[id]
		delete(a.signs, id)
		a.mu.Unlock()
		if ch != nil {
			ch <- sig
		}
	case cmdRenew:
		go a.renew()
	case cmdHTTP:
		id, method, url, body := p.u32(), p.str(), p.str(), p.str()
		go func() {
			status, reply := a.fetch(method, url, body)
			a.emit(evHTTP, new(msg).u32(id).u32(uint32(status)).put(reply))
		}()
	case cmdUpdate: // where to put it, which file, our own version, and whether to download it
		dir, file, have, fetch := p.str(), p.str(), p.str(), p.u8() == 1
		if !p.bad && a.updating.CompareAndSwap(false, true) {
			go func() {
				defer a.updating.Store(false)
				a.newUpdater().run(dir, file, have, fetch)
			}()
		}
	case cmdOnline:
		go a.online(p.u8() == 1)
	case cmdMesh: // on or off, our own beacon keys, and everyone we want to recognise
		on := p.u8() == 1
		var mine [][]byte
		for n := p.u32(); n > 0 && !p.bad; n-- {
			mine = append(mine, append([]byte(nil), p.get()...))
		}
		var people []person
		for n := p.u32(); n > 0 && !p.bad; n-- {
			x := person{}
			copy(x.fp[:], p.get())
			for k := p.u32(); k > 0 && !p.bad; k-- {
				x.keys = append(x.keys, append([]byte(nil), p.get()...))
			}
			people = append(people, x)
		}
		a.mu.Lock()
		m := a.mesh
		if on && m == nil {
			m = newMesh(a)
			a.mesh = m
		} else if !on {
			a.mesh = nil
		}
		a.mu.Unlock()
		if on {
			m.setPeople(mine, people)
		} else if m != nil {
			m.close()
		}
	case cmdRadio: // what happened, which link, and its size or bytes
		what, id := p.u8(), p.u32()
		a.mu.Lock()
		m := a.mesh
		a.mu.Unlock()
		if m == nil {
			return
		}
		switch what {
		case 1:
			m.up(id, int(p.u32()))
		case 2:
			m.data(id, append([]byte(nil), p.get()...))
		case 3:
			m.down(id)
		}
	case cmdNear:
		if b := p.get(); len(b) == 32 {
			fp := fingerprint(b)
			go func() {
				if !a.dialMesh(fp) {
					a.emit(evDialFail, new(msg).put(fp[:]).u8(1))
				}
			}()
		}
	case cmdReload:
		go a.reload()
	default:
		c := a.conn(p.u64())
		if c == nil {
			return
		}
		switch kind {
		case cmdSend:
			c.sendRecord(p.get())
		case cmdMedia:
			c.sendMedia(p.get())
		case cmdClose:
			c.close()
		}
	}
}

// Run serves one identity until in ends, then closes everything it opened.
func Run(in io.Reader, out io.Writer) {
	if runtime.GOOS == "android" {
		// Go does not look where Android keeps its certificates. These are the phone's own, not ones a user or an app added.
		os.Setenv("SSL_CERT_DIR", "/apex/com.android.conscrypt/cacerts:/system/etc/security/cacerts")
	}
	a := &app{
		allowed: map[fingerprint]bool{},
		conns:   map[uint64]*conn{}, signs: map[uint32]chan []byte{}, out: out, circuits: rand.Text(),
	}
	a.outCond = sync.NewCond(&a.outMu)
	defer a.stop()
	go a.writeEvents()
	r := bufio.NewReader(in)
	for {
		var h [4]byte
		if _, err := io.ReadFull(r, h[:]); err != nil {
			return
		}
		n := binary.BigEndian.Uint32(h[:])
		if n == 0 || n > 1<<20 {
			return
		}
		b := make([]byte, n)
		if _, err := io.ReadFull(r, b); err != nil {
			return
		}
		a.command(b[0], &parser{b: b[1:]})
	}
}

func (a *app) stopped() bool {
	a.outMu.Lock()
	defer a.outMu.Unlock()
	return a.over
}

func (a *app) stop() {
	a.outMu.Lock()
	a.over, a.outQ, a.outSize = true, nil, 0
	a.outCond.Broadcast()
	a.outMu.Unlock()
	a.mu.Lock()
	var all []*conn
	for _, c := range a.conns {
		all = append(all, c)
	}
	l, m := a.listener, a.mesh
	a.mesh = nil
	a.mu.Unlock()
	if m != nil {
		m.close()
	}
	if l != nil {
		l.Close()
	}
	for _, c := range all {
		c.close()
	}
}
