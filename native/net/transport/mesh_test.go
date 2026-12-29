package transport

import (
	"bufio"
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/binary"
	"fmt"
	"io"
	mrand "math/rand/v2"
	"sync"
	"testing"
	"time"
)

// phone is a whole transport, as the apps run it, with a pretend radio.
type phone struct {
	name string
	t    *testing.T
	in   io.Writer
	mu   sync.Mutex
	key  *ecdsa.PrivateKey
	spki []byte
	fp   fingerprint
	mesh []byte // beacon key
	wire map[uint32]func([]byte)
	up   map[fingerprint]uint64
	near map[fingerprint]int
	got  [][]byte
	sent int // bytes on the air
	saw  bytes.Buffer
}

func (p *phone) cmd(kind byte, m *msg) {
	p.mu.Lock()
	defer p.mu.Unlock()
	b := binary.BigEndian.AppendUint32(nil, uint32(len(m.b)+1))
	p.in.Write(append(append(b, kind), m.b...))
}

func newPhone(t *testing.T, name string) *phone {
	p := &phone{t: t, name: name, wire: map[uint32]func([]byte){}, up: map[fingerprint]uint64{}, near: map[fingerprint]int{}, mesh: []byte("key of " + name)}
	p.key, _ = ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	p.spki, _ = x509.MarshalPKIXPublicKey(&p.key.PublicKey)
	p.fp = sha256.Sum256(p.spki)
	in, w := io.Pipe()
	r, out := io.Pipe()
	p.in = w
	go Run(in, out)
	t.Cleanup(func() { w.Close() })
	go func() {
		b := bufio.NewReader(r)
		for {
			var h [4]byte
			if _, err := io.ReadFull(b, h[:]); err != nil {
				return
			}
			d := make([]byte, binary.BigEndian.Uint32(h[:]))
			io.ReadFull(b, d)
			q := &parser{b: d[1:]}
			switch d[0] {
			case evSign:
				id, digest := q.u32(), q.get()
				sig, _ := ecdsa.SignASN1(rand.Reader, p.key, digest)
				go p.cmd(cmdSigned, new(msg).u32(id).put(sig))
			case evUp:
				id := q.u64()
				fp := fingerprint(q.get())
				q.u8()
				if q.u8() != 1 {
					t.Error("not marked as nearby")
				}
				p.mu.Lock()
				p.up[fp] = id
				p.mu.Unlock()
			case evDown:
				id := q.u64()
				p.mu.Lock()
				for k, v := range p.up {
					if v == id {
						delete(p.up, k)
					}
				}
				p.mu.Unlock()
			case evNear:
				fp := fingerprint(q.get())
				p.mu.Lock()
				p.near[fp] = int(q.u8())
				p.mu.Unlock()
			case evRecord:
				q.u64()
				p.mu.Lock()
				p.got = append(p.got, append([]byte(nil), q.get()...))
				p.mu.Unlock()
			case evRadio:
				id := q.u32()
				v := append([]byte(nil), q.get()...)
				p.mu.Lock()
				f := p.wire[id]
				p.sent += len(v)
				p.saw.Write(v)
				p.mu.Unlock()
				if f != nil {
					f(v)
				}
			}
		}
	}()
	p.cmd(cmdInit, new(msg).put(p.spki).put([]byte("/none/s")).put([]byte("/none/c")).put([]byte("/none/k")).put([]byte(t.TempDir()+"/l")))
	return p
}

func (p *phone) know(others ...*phone) {
	allow := new(msg).u32(uint32(len(others)))
	m := new(msg).u8(1).u32(1).put(p.mesh).u32(uint32(len(others)))
	for _, o := range others {
		allow.put(o.fp[:])
		m.put(o.fp[:]).u32(1).put(o.mesh)
	}
	p.cmd(cmdAllow, allow)
	p.cmd(cmdMesh, m)
}

var linkIDs uint32

// join puts two phones in range: a reaches out to b. lost is the share of pieces that go missing.
func join(a, b *phone, mtu int, lost float64) (part func()) {
	linkIDs += 2
	ai, bi := linkIDs+1, linkIDs
	lane := func(from, to *phone, id, tid uint32) func([]byte) {
		ch := make(chan []byte, 4096)
		go func() {
			for v := range ch {
				time.Sleep(time.Duration(len(v)) * time.Second / 60000)
				if len(v) == 0 {
					to.cmd(cmdRadio, new(msg).u8(3).u32(tid))
				} else if mrand.Float64() >= lost {
					to.cmd(cmdRadio, new(msg).u8(2).u32(tid).put(v))
				}
			}
		}()
		return func(v []byte) {
			select {
			case ch <- v:
			default:
			}
		}
	}
	a.mu.Lock()
	a.wire[ai] = lane(a, b, ai, bi)
	a.mu.Unlock()
	b.mu.Lock()
	b.wire[bi] = lane(b, a, bi, ai)
	b.mu.Unlock()
	a.cmd(cmdRadio, new(msg).u8(1).u32(ai).u32(uint32(mtu)))
	b.cmd(cmdRadio, new(msg).u8(1).u32(bi).u32(uint32(mtu)))
	return func() {
		for p, id := range map[*phone]uint32{a: ai, b: bi} {
			p.mu.Lock()
			delete(p.wire, id)
			p.mu.Unlock()
			p.cmd(cmdRadio, new(msg).u8(3).u32(id))
		}
	}
}

func (p *phone) wait(what string, limit time.Duration, f func() bool) time.Duration {
	p.t.Helper()
	began := time.Now()
	for time.Since(began) < limit {
		p.mu.Lock()
		ok := f()
		p.mu.Unlock()
		if ok {
			return time.Since(began)
		}
		time.Sleep(20 * time.Millisecond)
	}
	p.t.Fatalf("%s: never %s", p.name, what)
	return 0
}

func talk(t *testing.T, a, b *phone, size int) time.Duration {
	a.wait("sees "+b.name, 30*time.Second, func() bool { return a.near[b.fp] > 0 })
	a.cmd(cmdNear, new(msg).put(b.fp[:]))
	asked := time.Now()
	took := a.wait("connects to "+b.name, 180*time.Second, func() bool {
		if time.Since(asked) > time.Minute { // the app tries again too, whenever it still sees them
			asked = time.Now()
			go a.cmd(cmdNear, new(msg).put(b.fp[:]))
		}
		return a.up[b.fp] != 0
	})
	b.wait("is reached by "+a.name, 20*time.Second, func() bool { return b.up[a.fp] != 0 })
	text := make([]byte, size)
	rand.Read(text)
	began := time.Now()
	a.mu.Lock()
	id := a.up[b.fp]
	a.mu.Unlock()
	a.cmd(cmdSend, new(msg).u64(id).put(text))
	b.wait("hears "+a.name, 90*time.Second, func() bool {
		for _, g := range b.got {
			if bytes.Equal(g, text) {
				return true
			}
		}
		return false
	})
	a.mu.Lock()
	hops := a.near[b.fp]
	a.mu.Unlock()
	t.Logf("%s to %s: %d hops, connected in %.1fs, %d bytes in %.1fs", a.name, b.name, hops, took.Seconds(), size, time.Since(began).Seconds())
	return took
}

func TestMeshNeighbours(t *testing.T) {
	a, b := newPhone(t, "Ann"), newPhone(t, "Ben")
	a.know(b)
	b.know(a)
	join(a, b, 180, 0)
	join(b, a, 180, 0) // found each other both ways round
	talk(t, a, b, 20000)
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, secret := range [][]byte{a.fp[:8], b.fp[:8], a.mesh, a.spki[30:50]} {
		if bytes.Contains(a.saw.Bytes(), secret) {
			t.Fatal("something that identifies people is on the air")
		}
	}
}

// Five strangers in a row carry it, over a poor radio, with small pieces.
func TestMeshRelays(t *testing.T) {
	line := []*phone{newPhone(t, "Ann")}
	for i := range 5 {
		s := newPhone(t, fmt.Sprint("stranger", i))
		s.know()
		line = append(line, s)
	}
	b := newPhone(t, "Ben")
	line = append(line, b)
	a := line[0]
	a.know(b)
	b.know(a)
	for i := range len(line) - 1 {
		join(line[i], line[i+1], 100, .01)
	}
	talk(t, a, b, 8000)
	a.mu.Lock()
	hops := a.near[b.fp]
	a.mu.Unlock()
	if hops != 6 {
		t.Error("expected six hops, not", hops)
	}
	for _, s := range line[1:6] {
		s.mu.Lock()
		if len(s.up) > 0 || len(s.got) > 0 || len(s.near) > 0 {
			t.Error("a stranger learned something")
		}
		s.mu.Unlock()
	}
}

// When the device in the middle walks away, the next way round is found without starting again.
func TestMeshHeals(t *testing.T) {
	a, b, c, d := newPhone(t, "Ann"), newPhone(t, "Ben"), newPhone(t, "one"), newPhone(t, "two")
	a.know(b)
	b.know(a)
	c.know()
	d.know()
	p1, p2 := join(a, c, 180, 0), join(c, b, 180, 0)
	talk(t, a, b, 2000)
	first := a.up[b.fp]
	join(a, d, 180, 0)
	join(d, b, 180, 0)
	p1()
	p2()
	text := bytes.Repeat([]byte("still here "), 300)
	a.cmd(cmdSend, new(msg).u64(first).put(text))
	took := b.wait("hears it the other way round", 40*time.Second, func() bool { return len(b.got) > 0 && bytes.Equal(b.got[len(b.got)-1], text) })
	if a.up[b.fp] != first {
		t.Error("had to reconnect")
	}
	t.Logf("found another way in %.1fs", took.Seconds())
}

// A crowd where everyone hears everyone must not drown in its own relaying.
func TestMeshCrowd(t *testing.T) {
	var all []*phone
	for i := range 8 {
		p := newPhone(t, fmt.Sprint("p", i))
		all = append(all, p)
	}
	for i, p := range all {
		if i < 2 {
			p.know(all[1-i])
		} else {
			p.know()
		}
		for _, q := range all[:i] {
			join(p, q, 180, 0)
		}
	}
	talk(t, all[0], all[1], 20000)
	time.Sleep(3 * time.Second)
	sum := 0
	for _, p := range all[2:] {
		p.mu.Lock()
		sum += p.sent
		p.mu.Unlock()
	}
	t.Logf("six bystanders sent %d bytes between them", sum)
	if sum > 120000 {
		t.Error("too much relaying")
	}
}

// Someone who knows Ann's old key but is no longer her contact, and someone replaying her beacon, both get nowhere.
func TestMeshImpostor(t *testing.T) {
	a, b, eve := newPhone(t, "Ann"), newPhone(t, "Ben"), newPhone(t, "Eve")
	a.know(b)
	eve.mesh = b.mesh // Eve announces herself as Ben
	eve.know(a)
	join(a, eve, 180, 0)
	a.wait("sees a false Ben", 30*time.Second, func() bool { return a.near[b.fp] > 0 })
	a.cmd(cmdNear, new(msg).put(b.fp[:]))
	time.Sleep(4 * time.Second)
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.up[b.fp] != 0 {
		t.Fatal("connected to an impostor")
	}
}

// Forty strangers in a row: far beyond any limit there used to be.
func TestMeshFar(t *testing.T) {
	line := []*phone{newPhone(t, "Ann")}
	for i := range 40 {
		s := newPhone(t, fmt.Sprint("stranger", i))
		s.know()
		line = append(line, s)
	}
	b := newPhone(t, "Ben")
	line = append(line, b)
	a := line[0]
	a.know(b)
	b.know(a)
	for i := range len(line) - 1 {
		join(line[i], line[i+1], 180, .002)
	}
	talk(t, a, b, 6000)
	a.mu.Lock()
	hops := a.near[b.fp]
	a.mu.Unlock()
	if hops != 41 {
		t.Error("expected 41 hops, not", hops)
	}
	for _, s := range line[1:41] {
		s.mu.Lock()
		if len(s.up) > 0 || len(s.got) > 0 || len(s.near) > 0 || bytes.Contains(s.saw.Bytes(), a.fp[:8]) || bytes.Contains(s.saw.Bytes(), b.fp[:8]) {
			t.Error("a stranger learned something")
		}
		s.mu.Unlock()
	}
}

// With no limit to the hops, a ring of rings must still fall silent: every device passes each packet on once.
func TestMeshNoLoops(t *testing.T) {
	var all []*phone
	for i := range 12 {
		p := newPhone(t, fmt.Sprint("p", i))
		p.know()
		all = append(all, p)
	}
	for i := range all {
		join(all[i], all[(i+1)%12], 180, 0)
		join(all[i], all[(i+3)%12], 180, 0)
	}
	x := newPhone(t, "x") // someone who throws one packet in
	x.know()
	join(x, all[0], 180, 0)
	time.Sleep(3 * time.Second) // greetings
	packet := make([]byte, meshHeader+100)
	rand.Read(packet)
	packet[0], packet[1], packet[2] = meshVersion, pktStream, 255
	x.mu.Lock()
	for _, f := range x.wire {
		f(append([]byte{fragFirst | fragLast}, packet...))
	}
	x.mu.Unlock()
	time.Sleep(4 * time.Second)
	for _, p := range all { // once over each of its links, except where it came from
		p.mu.Lock()
		if n := bytes.Count(p.saw.Bytes(), packet[3:11]); n < 1 || n > len(p.wire)-1 {
			t.Errorf("%s sent the same packet %d times over %d links", p.name, n, len(p.wire))
		}
		p.mu.Unlock()
	}
}

func TestMeshLimits(t *testing.T) {
	m := &mesh{links: map[uint32]*link{}, routes: map[addr]route{}, seen: map[addr]bool{}, now: time.Now}
	m.turned = m.now()
	if m.pace() != announceSlow {
		t.Error("a small network should not slow down")
	}
	id := func(i int) (a addr) { binary.BigEndian.PutUint64(a[:], uint64(i)); return }
	for i := range 10000 {
		m.routes[id(i)] = route{}
	}
	if p := m.pace(); p != 200*time.Second {
		t.Error("ten thousand devices should announce every 200 s, not", p)
	}
	for i := range 3 * rememberMax {
		if !m.remember(id(i)) || i > 1000 && m.remember(id(i-1000)) {
			t.Fatal("forgot or invented a packet at", i)
		}
	}
	if len(m.seen)+len(m.older) > 2*rememberMax {
		t.Error("remembers too much")
	}
	// Announcements alone never use up what is kept for messages, and one neighbour not what is kept for the rest.
	l, o := &link{id: 1}, &link{id: 2}
	m.links[1], m.links[2] = l, o
	now := time.Now()
	for m.afford(l, pktAnnounce, 100, now) {
	}
	if !m.afford(l, pktStream, 400, now) {
		t.Error("announcements left no room")
	}
	for m.afford(l, pktStream, 400, now) {
	}
	if !m.afford(o, pktStream, 400, now) {
		t.Error("one neighbour used up everything")
	}
}
