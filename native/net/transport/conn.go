package transport

import (
	"bufio"
	"crypto/tls"
	"encoding/binary"
	"io"
	"sync"
	"time"
)

// Frame types inside the TLS stream. Each frame is zero-padded to a multiple of padTo so that sizes say
// little about message lengths.
const (
	framePing, frameRecord, frameMedia, frameMediaAck = 0, 1, 2, 3

	padTo       = 256
	mediaBatch  = 3  // 20 ms frames per TLS frame
	mediaFlight = 40 // unacknowledged batches (2.4 s) before we drop audio instead of building up delay
)

type frame struct {
	kind byte
	data []byte
}

type conn struct {
	a       *app
	id      uint64
	t       *tls.Conn
	peer    fingerprint
	records chan frame
	media   chan frame
	done    chan struct{}
	closing sync.Once
	guest   bool // a.mu held; not one of our contacts: time and size limited, no audio

	mu     sync.Mutex
	batch  []byte
	count  int
	flight int
}

func (a *app) run(t *tls.Conn, outgoing bool) {
	fp, _ := peerOf(t.ConnectionState())
	c := &conn{a: a, t: t, peer: fp, records: make(chan frame, 512), media: make(chan frame, 8), done: make(chan struct{})}
	a.mu.Lock()
	c.guest = !a.allowed[fp]
	if c.guest && (outgoing || a.guests >= maxGuests) {
		a.mu.Unlock()
		t.Close()
		return
	}
	guest := c.guest
	if guest {
		a.guests++
	}
	a.nextID++
	c.id = a.nextID
	a.conns[c.id] = c
	a.mu.Unlock()
	out := byte(0)
	if outgoing {
		out = 1
	} else if guest {
		out = 2
		time.AfterFunc(guestTime, func() {
			if c.isGuest() {
				c.close()
			}
		})
	}
	a.emit(evUp, new(msg).u64(c.id).put(fp[:]).u8(out).u8(c.nearby()))
	go c.write()
	c.read()
	c.close()
	a.mu.Lock()
	delete(a.conns, c.id)
	if guest {
		a.guests--
	}
	a.mu.Unlock()
	a.emit(evDown, new(msg).u64(c.id))
}

// nearby is 1 for a connection over the Bluetooth mesh.
func (c *conn) nearby() byte {
	if _, ok := c.t.NetConn().(*stream); ok {
		return 1
	}
	return 0
}

func (c *conn) isGuest() bool {
	c.a.mu.Lock()
	defer c.a.mu.Unlock()
	return c.guest
}

func (c *conn) close() {
	c.closing.Do(func() {
		close(c.done)
		c.t.NetConn().Close()
	})
}

func (c *conn) write() {
	defer c.close()
	tick := time.NewTicker(25 * time.Second)
	defer tick.Stop()
	for {
		var f frame
		select {
		case <-c.done:
			return
		case f = <-c.records:
		case f = <-c.media:
		case <-tick.C:
		}
		total := (4 + len(f.data) + padTo - 1) / padTo * padTo
		b := make([]byte, total)
		binary.BigEndian.PutUint32(b, uint32(f.kind)<<24|uint32(len(f.data)))
		copy(b[4:], f.data)
		c.t.SetWriteDeadline(time.Now().Add(60 * time.Second))
		if _, err := c.t.Write(b); err != nil {
			return
		}
	}
}

func (c *conn) read() {
	r := bufio.NewReader(c.t)
	for {
		c.a.throttle()
		c.t.SetReadDeadline(time.Now().Add(75 * time.Second))
		var h [4]byte
		if _, err := io.ReadFull(r, h[:]); err != nil {
			return
		}
		v := binary.BigEndian.Uint32(h[:])
		kind, n := byte(v>>24), int(v&0xffffff)
		if n > maxRecord || c.isGuest() && (n > maxGuestRecord || kind == frameMedia) {
			return
		}
		b := make([]byte, (4+n+padTo-1)/padTo*padTo-4)
		if _, err := io.ReadFull(r, b); err != nil {
			return
		}
		b = b[:n]
		switch kind {
		case frameRecord:
			c.a.emit(evRecord, new(msg).u64(c.id).put(b))
		case frameMedia:
			c.queue(frame{kind: frameMediaAck})
			p := &parser{b: b}
			for len(p.b) > 0 {
				f := p.get()
				if p.bad {
					return
				}
				c.a.emit(evMedia, new(msg).u64(c.id).put(f))
			}
		case frameMediaAck:
			c.mu.Lock()
			c.flight = max(0, c.flight-1)
			c.mu.Unlock()
		}
	}
}

func (c *conn) queue(f frame) {
	select {
	case c.records <- f:
	default:
		c.close() // hopelessly stuck; the app reconnects and resends what was not acknowledged
	}
}

func (c *conn) sendRecord(b []byte) {
	if len(b) <= maxRecord {
		c.queue(frame{frameRecord, append([]byte(nil), b...)})
	}
}

// sendMedia bundles audio frames into the same Tor stream as everything else.
func (c *conn) sendMedia(b []byte) {
	if len(b) > 1100 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.batch = (&msg{c.batch}).put(b).b
	if c.count++; c.count < mediaBatch {
		return
	}
	f := frame{frameMedia, c.batch}
	c.batch, c.count = nil, 0
	if c.flight >= mediaFlight {
		return
	}
	select {
	case c.media <- f:
		c.flight++
	default:
	}
}
