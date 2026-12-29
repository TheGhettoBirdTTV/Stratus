package transport

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"encoding/binary"
	mrand "math/rand/v2"
	"sync"
	"time"
)

// The Bluetooth network. Every device is a relay: it passes sealed packets along for others, whether or not it knows
// either end, and however far they have come. On top of that runs the same mutually authenticated TLS as over Tor
// (stream.go), so relays see only random addresses and ciphertext.
//
// There is no limit to the number of hops. What ends a packet's journey is that every device passes each one on only once
// (remember). What keeps a big network from drowning in its own announcements is that everyone makes fewer of them the
// more devices they hear (pace), and that announcements never take the half of the air that is kept for messages (afford).
//
// The radio itself is outside (Android, Swift, Windows). It gives us links to devices in range and carries bytes, in
// order, over each.
//
// Finding people: a device announces a beacon, an HMAC of the current ten minutes under a random key that only its
// contacts have. They recognise it; to anyone else it is noise that keeps changing. A connection is only answered if the
// caller has that key too (hidden.go), so that nobody learns who we are by trying.

const (
	meshVersion   = 2 // 1 had a limit of 7 hops
	meshHeader    = 1 + 1 + 1 + 8 + 8 + 8
	meshPayload   = 420
	beaconPeriod  = 10 * time.Minute
	longWay       = 3 * time.Minute // a long way takes long
	linkQueue     = 96              // packets waiting for one neighbour
	rememberFor   = 3 * time.Minute // at least this long, and at most twice that
	rememberMax   = 60000
	routesMax     = 20000
	maxLinks      = 12
	relayPerSec   = 12 << 10 // bytes a second we carry for others, so nobody can wear us out
	pktHello      = 0        // between neighbours only: who is at the other end of this link
	pktAnnounce   = 1
	pktStream     = 2
	flagFlood     = 0x80 // in the type byte: the known way seems to have failed, so try every way
	fragFirst     = 0x80
	fragLast      = 0x40
	announceQuick = 5 * time.Second
	announceSlow  = 40 * time.Second
	announceEach  = 20 * time.Millisecond // for every device within hearing, however far
)

type addr = [8]byte

type link struct {
	id    uint32
	mtu   int
	node  addr // who is at the other end, once they have said
	known bool
	queue [][]byte
	wake  chan struct{}
	gone  chan struct{}
	part  []byte
	piece int    // of part, the next one expected; -1 if one went missing
	share bucket // what we carry on for this neighbour
}

// bucket is how many bytes may still go now. It fills at a steady rate.
type bucket struct {
	left float64
	at   time.Time
}

func (b *bucket) fill(rate float64, t time.Time) {
	if b.at.IsZero() {
		b.left = rate * 4
	}
	b.left, b.at = min(rate*4, b.left+t.Sub(b.at).Seconds()*rate), t
}

type route struct {
	link *link
	at   time.Time
	hops int
}

// person is a contact we would recognise nearby.
type person struct {
	fp   fingerprint
	keys [][]byte
}

type nearby struct {
	at   addr
	seen time.Time
	hops int
	key  []byte // the one we recognised them by
}

type known struct {
	fp  fingerprint
	key []byte
}

type mesh struct {
	a       *app
	mu      sync.Mutex
	me      addr
	born    time.Time
	links   map[uint32]*link
	seen    map[addr]bool // packets we have passed on lately
	older   map[addr]bool // and the ones before those
	turned  time.Time     // when seen became older
	routes  map[addr]route
	mine    [][]byte
	people  []person
	beacons map[addr]known // everyone we would recognise in this period
	period  int64
	near    map[fingerprint]nearby
	streams map[streamKey]*stream
	accept  func(*stream)
	all     bucket
	stop    chan struct{}
	nudge   chan struct{}
	now     func() time.Time
	quick   int // announcements still to make in quick succession
}

func newMesh(a *app) *mesh {
	m := &mesh{a: a, links: map[uint32]*link{}, seen: map[addr]bool{}, routes: map[addr]route{}, near: map[fingerprint]nearby{},
		streams: map[streamKey]*stream{}, stop: make(chan struct{}), nudge: make(chan struct{}, 1), now: time.Now, quick: 3}
	m.rename()
	m.turned = m.now()
	m.accept = func(s *stream) {
		m.mu.Lock()
		mine := m.mine
		m.mu.Unlock()
		t := tls.Server(s, a.hiddenServer(mine))
		s.SetDeadline(time.Now().Add(longWay))
		if t.Handshake() != nil {
			s.Close()
			return
		}
		a.run(t, false)
	}
	go m.announce()
	return m
}

func (m *mesh) rename() { rand.Read(m.me[:]); m.born = m.now() }

func (m *mesh) close() {
	m.mu.Lock()
	select {
	case <-m.stop:
		m.mu.Unlock()
		return
	default:
	}
	close(m.stop)
	var all []*stream
	for _, s := range m.streams {
		all = append(all, s)
	}
	for _, l := range m.links {
		close(l.gone)
	}
	m.links = map[uint32]*link{}
	m.mu.Unlock()
	for _, s := range all {
		s.Close()
	}
}

// ---- beacons ----

func periodOf(t time.Time) int64 { return t.Unix() / int64(beaconPeriod/time.Second) }

func beacon(key []byte, at time.Time) (b addr) {
	h := hmac.New(sha256.New, key)
	h.Write([]byte("strata mesh"))
	h.Write(binary.BigEndian.AppendUint64(nil, uint64(periodOf(at))))
	copy(b[:], h.Sum(nil))
	return
}

func (m *mesh) setPeople(mine [][]byte, people []person) {
	m.mu.Lock()
	m.mine, m.people, m.beacons = mine, people, nil
	known := map[fingerprint]bool{}
	for _, p := range people {
		known[p.fp] = true
	}
	for fp := range m.near {
		if !known[fp] {
			delete(m.near, fp)
		}
	}
	m.quick = max(m.quick, 2)
	m.mu.Unlock()
	m.hurry()
}

func (m *mesh) hurry() {
	select {
	case m.nudge <- struct{}{}:
	default:
	}
}

func (m *mesh) announce() {
	for {
		m.mu.Lock()
		if len(m.streams) == 0 && m.now().Sub(m.born) > beaconPeriod {
			m.rename() // so that nobody can follow a device around by its address
			for _, l := range m.links {
				m.hello(l)
			}
		}
		if len(m.links) > 0 && len(m.mine) > 0 {
			var b []byte
			for _, k := range m.mine {
				x := beacon(k, m.now())
				b = append(b, x[:]...)
			}
			m.send(pktAnnounce, addr{}, b)
		}
		t := m.now()
		wait := m.pace()
		nearFor := wait * 15 / 4
		for k, r := range m.routes {
			if t.Sub(r.at) > wait*9/4 {
				delete(m.routes, k)
			}
		}
		if m.quick > 0 && len(m.links) > 0 {
			m.quick--
			if wait == announceSlow { // in a small network, that is
				wait = announceQuick
			}
		}
		var lost []fingerprint
		for fp, n := range m.near {
			if t.Sub(n.seen) > nearFor {
				delete(m.near, fp)
				lost = append(lost, fp)
			}
		}
		m.mu.Unlock()
		for _, fp := range lost {
			m.a.emit(evNear, new(msg).put(fp[:]).u8(0))
		}
		select {
		case <-m.stop:
			return
		case <-m.nudge:
			time.Sleep(300 * time.Millisecond)
		case <-time.After(wait + time.Duration(mrand.Int64N(int64(wait/3)))):
		}
	}
}

// pace is the time between two of our announcements: longer when many others make them too.
func (m *mesh) pace() time.Duration {
	return max(announceSlow, time.Duration(len(m.routes))*announceEach)
}

// remember says whether this packet is new to us. We never forget all of them at once, or some would go round again.
func (m *mesh) remember(id addr) bool {
	if m.seen[id] || m.older[id] {
		return false
	}
	if t := m.now(); len(m.seen) >= rememberMax || t.Sub(m.turned) > rememberFor {
		m.older, m.seen, m.turned = m.seen, map[addr]bool{}, t
	}
	m.seen[id] = true
	return true
}

func (m *mesh) announced(p []byte, from addr, hops int) (found []fingerprint) {
	t := m.now()
	if m.beacons == nil || m.period != periodOf(t) {
		m.beacons, m.period = map[addr]known{}, periodOf(t)
		for _, x := range m.people {
			for _, k := range x.keys {
				for _, at := range []time.Time{t.Add(-beaconPeriod), t, t.Add(beaconPeriod)} {
					m.beacons[beacon(k, at)] = known{x.fp, k}
				}
			}
		}
	}
	for ; len(p) >= 8; p = p[8:] {
		if x, ok := m.beacons[addr(p)]; ok {
			m.near[x.fp] = nearby{from, t, hops, x.key}
			found = append(found, x.fp)
		}
	}
	return
}

// ---- links ----

func (m *mesh) up(id uint32, mtu int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if old := m.links[id]; old != nil {
		old.mtu = min(max(mtu, 20), 512)
		return
	}
	if len(m.links) >= maxLinks {
		m.a.emit(evRadio, new(msg).u32(id).put(nil))
		return
	}
	l := &link{id: id, mtu: min(max(mtu, 20), 512), wake: make(chan struct{}, 1), gone: make(chan struct{})}
	m.links[id] = l
	go m.pump(l)
	m.hello(l)
	m.quick = max(m.quick, 2)
	m.hurry()
}

func (m *mesh) down(id uint32) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.drop(m.links[id])
}

func (m *mesh) drop(l *link) {
	if l == nil || m.links[l.id] != l {
		return
	}
	delete(m.links, l.id)
	close(l.gone)
	for k, r := range m.routes {
		if r.link == l {
			delete(m.routes, k)
		}
	}
}

func (m *mesh) hello(l *link) { m.queue(l, m.packet(pktHello, addr{}, nil), true) }

// pump cuts packets to what the radio can carry at once, and paces them.
func (m *mesh) pump(l *link) {
	for {
		m.mu.Lock()
		var p []byte
		if len(l.queue) > 0 {
			p = l.queue[0]
			l.queue = l.queue[1:]
		}
		size := l.mtu - 1
		m.mu.Unlock()
		if p == nil {
			select {
			case <-l.wake:
				continue
			case <-l.gone:
				return
			}
		}
		for at := 0; at < len(p); at += size {
			end := min(len(p), at+size)
			head := byte(at/size) & 0x3f // its number, so that a gap is noticed
			if at == 0 {
				head |= fragFirst
			}
			if end == len(p) {
				head |= fragLast
			}
			m.a.emit(evRadio, new(msg).u32(l.id).put(append([]byte{head}, p[at:end]...)))
		}
		// About what Bluetooth manages between two phones; the radio's own queue takes up the unevenness.
		select {
		case <-time.After(time.Duration(len(p)) * time.Second / (24 << 10)):
		case <-l.gone:
			return
		}
	}
}

func (m *mesh) queue(l *link, p []byte, first bool) {
	if len(l.queue) >= linkQueue {
		return // the ends notice, slow down and send it again
	}
	if first {
		l.queue = append([][]byte{p}, l.queue...)
	} else {
		l.queue = append(l.queue, p)
	}
	select {
	case l.wake <- struct{}{}:
	default:
	}
}

// data is one piece from a neighbour.
func (m *mesh) data(id uint32, b []byte) {
	m.mu.Lock()
	l := m.links[id]
	if l == nil || len(b) < 2 {
		m.mu.Unlock()
		return
	}
	if b[0]&fragFirst != 0 {
		l.part, l.piece = nil, 0
	}
	if l.piece < 0 || int(b[0]&0x3f) != l.piece&0x3f {
		l.piece = -1
		m.mu.Unlock()
		return
	}
	l.piece++
	l.part = append(l.part, b[1:]...)
	if len(l.part) > meshHeader+meshPayload+64 {
		l.part, l.piece = nil, -1
		m.mu.Unlock()
		return
	}
	if b[0]&fragLast == 0 {
		m.mu.Unlock()
		return
	}
	p := l.part
	l.part, l.piece = nil, -1
	m.mu.Unlock()
	m.packetIn(l, p)
}

// ---- packets: version, type, hops so far, random id, from, to, payload ----

func (m *mesh) packet(kind byte, to addr, payload []byte) []byte {
	p := make([]byte, meshHeader, meshHeader+len(payload))
	p[0], p[1] = meshVersion, kind
	rand.Read(p[3:11])
	copy(p[11:19], m.me[:])
	copy(p[19:27], to[:])
	return append(p, payload...)
}

// send is called with m.mu held.
func (m *mesh) send(kind byte, to addr, payload []byte) {
	p := m.packet(kind, to, payload)
	m.remember(addr(p[3:11]))
	m.forward(nil, p)
}

func (m *mesh) forward(from *link, p []byte) {
	to := addr(p[19:27])
	if to != (addr{}) && p[1]&flagFlood == 0 {
		if r, ok := m.routes[to]; ok && r.link != from && m.now().Sub(r.at) < m.pace()*9/4 {
			m.queue(r.link, p, false)
			return
		}
	}
	for _, l := range m.links {
		if l != from {
			m.queue(l, p, false)
		}
	}
}

func (m *mesh) packetIn(l *link, p []byte) {
	if len(p) < meshHeader || len(p) > meshHeader+meshPayload || p[0] != meshVersion {
		return
	}
	kind, id, from, to, body := p[1]&^flagFlood, addr(p[3:11]), addr(p[11:19]), addr(p[19:27]), p[meshHeader:]
	hops := min(255, int(p[2])+1) // counted for as far as a byte goes; it stops nothing
	m.mu.Lock()
	if m.links[l.id] != l {
		m.mu.Unlock()
		return
	}
	t := m.now()
	if kind == pktHello {
		l.node, l.known = from, true
		m.routes[from] = route{l, t, 1}
		// Two devices often find each other both ways round. One link is enough; both ends drop the same one.
		for _, o := range m.links {
			if o != l && o.known && o.node == from && o.id%2 != l.id%2 { // odd: we reached out, even: they did
				ours, theirs := o, l
				if l.id%2 == 1 {
					ours, theirs = l, o
				}
				worse := ours // the link that the lower address made is kept
				if string(m.me[:]) < string(from[:]) {
					worse = theirs
				}
				m.drop(worse)
				m.a.emit(evRadio, new(msg).u32(worse.id).put(nil))
				break
			}
		}
		m.mu.Unlock()
		return
	}
	if from == m.me || !m.remember(id) {
		m.mu.Unlock()
		return
	}
	// The first copy to arrive came the quickest way, so that is the way back.
	if r, ok := m.routes[from]; !ok || r.link != l || t.Sub(r.at) > time.Second {
		if len(m.routes) >= routesMax {
			k := 0
			for x := range m.routes { // in no order at all
				if delete(m.routes, x); k >= routesMax/8 {
					break
				}
				k++
			}
		}
		m.routes[from] = route{l, t, hops}
	}
	var found []fingerprint
	var s *stream
	var fresh *stream
	switch {
	case kind == pktAnnounce:
		found = m.announced(body, from, hops)
	case kind == pktStream && to == m.me:
		s, fresh = m.streamFor(from, body)
	}
	if to != m.me && m.afford(l, kind, len(p), t) {
		q := append([]byte(nil), p...)
		q[2] = byte(hops)
		// A moment's wait, different everywhere, keeps neighbours from all talking at once.
		if kind == pktStream && q[1]&flagFlood == 0 {
			m.forward(l, q)
		} else {
			time.AfterFunc(time.Duration(10+mrand.IntN(90))*time.Millisecond, func() {
				m.mu.Lock()
				defer m.mu.Unlock()
				m.forward(l, q)
			})
		}
	}
	m.mu.Unlock()
	for _, fp := range found {
		m.a.emit(evNear, new(msg).put(fp[:]).u8(byte(hops)))
	}
	if s != nil {
		s.segment(body)
	}
	if fresh != nil {
		go m.accept(fresh)
	}
}

// afford: how much we carry for others is limited, so nobody can wear us out. No neighbour gets more than two thirds of
// it while others may need it, and announcements leave half of it to messages.
func (m *mesh) afford(l *link, kind byte, n int, t time.Time) bool {
	m.all.fill(relayPerSec, t)
	l.share.fill(relayPerSec*2/3, t)
	need, keep := float64(n), 0.0
	if kind == pktAnnounce {
		keep = .5
	}
	if len(m.links) > 1 && l.share.left < need+keep*relayPerSec*8/3 || m.all.left < need+keep*relayPerSec*4 {
		return false
	}
	m.all.left -= need
	l.share.left -= need
	return true
}

// dialMesh connects to a contact seen nearby.
func (a *app) dialMesh(fp fingerprint) bool {
	a.mu.Lock()
	m := a.mesh
	a.mu.Unlock()
	if m == nil {
		return false
	}
	m.mu.Lock()
	n, ok := m.near[fp]
	m.mu.Unlock()
	if !ok {
		return false
	}
	s := m.dial(n.at)
	s.SetDeadline(time.Now().Add(longWay))
	conf, err := a.hiddenClient(&fp, n.key)
	if err != nil {
		s.Close()
		return false
	}
	t := tls.Client(s, conf)
	if t.Handshake() != nil {
		s.Close()
		return false
	}
	go a.run(t, true)
	return true
}
