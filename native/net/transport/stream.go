package transport

import (
	"crypto/rand"
	"encoding/binary"
	"io"
	"net"
	"os"
	"sync"
	"time"
)

// stream is a reliable connection across the mesh, where packets get lost, doubled and reordered. It is a plain
// net.Conn, so TLS runs over it as it does over Tor. Each segment: stream id, flags, sequence number,
// acknowledgement of everything before a number, and one bit for each of the 32 after it that arrived early.

const (
	segHeader = 4 + 1 + 4 + 4 + 4
	segData   = meshPayload - segHeader
	segSyn    = 1
	segFin    = 2
	segRst    = 4
	segAnswer = 8 // from the side that was called, so that both sides may pick the same id
	maxWindow = 16
	maxAhead  = 64
	giveUp    = 75 * time.Second
)

type streamKey struct {
	peer   addr
	id     uint32
	answer bool // we were called
}

type sent struct {
	seq   uint32
	flags byte
	data  []byte
	at    time.Time
	first time.Time
	tries int
	here  bool // it has arrived, though something before it has not
}

type stream struct {
	m   *mesh
	key streamKey

	mu       sync.Mutex
	cond     *sync.Cond
	out      []*sent // not yet acknowledged, oldest first
	next     uint32  // to give the next segment
	window   float64
	rtt      time.Duration
	timed    bool // rtt has been measured
	lastGood time.Time
	in       []byte
	want     uint32
	early    map[uint32]*sent
	ended    bool // the other side has finished
	closed   bool
	err      error
	readBy   time.Time
	writeBy  time.Time
	ackDue   *time.Timer
}

func (m *mesh) newStream(k streamKey) *stream {
	// Until the first answer, guess by the distance.
	far := time.Duration(m.routes[k.peer].hops) * 200 * time.Millisecond
	s := &stream{m: m, key: k, window: 4, rtt: 1500*time.Millisecond + far, early: map[uint32]*sent{}, lastGood: time.Now()}
	s.cond = sync.NewCond(&s.mu)
	m.streams[k] = s
	go s.clock()
	return s
}

func (m *mesh) dial(to addr) *stream {
	var id [4]byte
	rand.Read(id[:])
	m.mu.Lock()
	s := m.newStream(streamKey{to, binary.BigEndian.Uint32(id[:]), false})
	m.mu.Unlock()
	s.mu.Lock()
	s.push(segSyn, nil)
	s.mu.Unlock()
	return s
}

// streamFor finds the stream a segment belongs to, making one if someone is calling. m.mu is held.
func (m *mesh) streamFor(from addr, b []byte) (s, fresh *stream) {
	if len(b) < segHeader {
		return nil, nil
	}
	k := streamKey{from, binary.BigEndian.Uint32(b), b[4]&segAnswer == 0}
	if s = m.streams[k]; s != nil {
		return s, nil
	}
	count := 0
	for _, x := range m.streams {
		if x.key.answer {
			count++
		}
	}
	if !k.answer || b[4]&segSyn == 0 || b[4]&segRst != 0 || count >= 24 {
		return nil, nil
	}
	s = m.newStream(k)
	return s, s
}

// push queues one segment and sends it. s.mu is held.
func (s *stream) push(flags byte, data []byte) {
	t := time.Now()
	x := &sent{seq: s.next, flags: flags, data: data, at: t, first: t}
	s.next++
	s.out = append(s.out, x)
	s.transmit(x, false)
}

func (s *stream) transmit(x *sent, flood bool) {
	b := make([]byte, segHeader, segHeader+len(x.data))
	binary.BigEndian.PutUint32(b, s.key.id)
	b[4] = x.flags
	if s.key.answer {
		b[4] |= segAnswer
	}
	binary.BigEndian.PutUint32(b[5:], x.seq)
	binary.BigEndian.PutUint32(b[9:], s.want)
	for i := range uint32(32) {
		if s.early[s.want+1+i] != nil {
			b[13+i/8] |= 1 << (i % 8)
		}
	}
	b = append(b, x.data...)
	kind := byte(pktStream)
	if flood {
		kind |= flagFlood
	}
	s.m.mu.Lock() // always after s.mu, never before it
	defer s.m.mu.Unlock()
	s.m.send(kind, s.key.peer, b)
}

const onlyAck = ^uint32(0) // as a sequence number: nothing here but the acknowledgement

func (s *stream) ack() { s.transmit(&sent{seq: onlyAck}, false) }

func (s *stream) segment(b []byte) {
	flags, seq, ack, data := b[4], binary.BigEndian.Uint32(b[5:]), binary.BigEndian.Uint32(b[9:]), b[segHeader:]
	s.mu.Lock()
	defer s.mu.Unlock()
	if flags&segRst != 0 {
		s.fail(io.ErrUnexpectedEOF)
		return
	}
	s.lastGood = time.Now()
	n := 0
	for n < len(s.out) && s.out[n].seq < ack && ack <= s.next {
		s.measure(s.out[n])
		s.window = min(maxWindow, s.window+1/s.window)
		n++
	}
	if n > 0 {
		s.out = s.out[n:]
		s.cond.Broadcast()
	}
	// Whatever is missing while later ones have arrived was lost: send it again now, but not twice in one round trip.
	last := -1
	for i, x := range s.out {
		if k := x.seq - ack - 1; x.seq > ack && k < 32 && b[13+k/8]&(1<<(k%8)) != 0 {
			s.measure(x)
			x.here, last = true, i
		}
	}
	for i, x := range s.out {
		if i+2 <= last && !x.here && time.Since(x.at) > s.rtt {
			x.tries++
			x.at = time.Now()
			s.window = max(3, s.window*.8)
			s.transmit(x, false)
		}
	}
	if seq == onlyAck {
		return
	}
	if seq >= s.want && seq < s.want+maxAhead && s.early[seq] == nil {
		s.early[seq] = &sent{seq: seq, flags: flags, data: append([]byte(nil), data...)}
	}
	for x := s.early[s.want]; x != nil; x = s.early[s.want] {
		delete(s.early, s.want)
		s.want++
		s.in = append(s.in, x.data...)
		if x.flags&segFin != 0 {
			s.ended = true
		}
	}
	s.cond.Broadcast()
	// Anything out of order is answered at once, so that the sender learns of the gap; otherwise acknowledgements share a packet.
	if seq != s.want-1 {
		s.ack()
	} else if s.ackDue == nil {
		s.ackDue = time.AfterFunc(60*time.Millisecond, func() {
			s.mu.Lock()
			defer s.mu.Unlock()
			s.ackDue = nil
			s.ack()
		})
	}
}

// measure takes the round trip time from a segment that has just been reported. One that was already known to be there
// says nothing: it was only waiting for something before it to be sent again.
func (s *stream) measure(x *sent) {
	if x.here {
		return
	}
	if x.tries > 0 {
		// Which of the copies was answered? The first at the earliest. If we know nothing yet, that beats sending everything
		// twice for ever because the way is longer than we thought.
		if !s.timed {
			s.rtt = min(20*time.Second, time.Since(x.first))
		}
		return
	}
	if took := time.Since(x.at); !s.timed {
		s.rtt, s.timed = took, true
	} else {
		s.rtt = (s.rtt*7 + took) / 8
	}
}

// clock sends again whatever has gone unanswered, and gives up when nothing has come back for long.
func (s *stream) clock() {
	for range time.Tick(200 * time.Millisecond) {
		s.mu.Lock()
		done := s.closed && len(s.out) == 0 || s.err != nil
		if !done && len(s.out) > 0 {
			late := false
			for _, x := range s.out {
				wait := min(30*time.Second, max(700*time.Millisecond, s.rtt*2+300*time.Millisecond)<<min(x.tries, 2))
				if x.here || time.Since(x.at) <= wait {
					continue
				}
				x.tries++
				x.at = time.Now()
				s.transmit(x, x.tries > 1)
				if late {
					break // no more than two at a time, or a slow way only gets slower
				}
				late = true
			}
			if late {
				s.window = max(2, s.window/2)
			}
			if time.Since(s.lastGood) > giveUp {
				s.fail(os.ErrDeadlineExceeded)
				done = true
			}
		}
		if !s.readBy.IsZero() || !s.writeBy.IsZero() {
			s.cond.Broadcast()
		}
		s.mu.Unlock()
		if done {
			break
		}
	}
	time.Sleep(2 * time.Second) // late copies still find us
	s.m.mu.Lock()
	if s.m.streams[s.key] == s {
		delete(s.m.streams, s.key)
	}
	s.m.mu.Unlock()
}

func (s *stream) fail(err error) {
	if s.err == nil {
		s.err = err
	}
	s.out = nil
	s.cond.Broadcast()
}

func (s *stream) Read(b []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for len(s.in) == 0 {
		switch {
		case s.closed:
			return 0, net.ErrClosed
		case s.ended:
			return 0, io.EOF
		case s.err != nil:
			return 0, s.err
		case !s.readBy.IsZero() && time.Now().After(s.readBy):
			return 0, os.ErrDeadlineExceeded
		}
		s.cond.Wait()
	}
	n := copy(b, s.in)
	s.in = s.in[n:]
	return n, nil
}

func (s *stream) Write(b []byte) (n int, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for len(b) > 0 {
		switch {
		case s.closed:
			return n, net.ErrClosed
		case s.err != nil:
			return n, s.err
		case !s.writeBy.IsZero() && time.Now().After(s.writeBy):
			return n, os.ErrDeadlineExceeded
		}
		if len(s.out) >= int(s.window) {
			s.cond.Wait()
			continue
		}
		k := min(len(b), segData)
		s.push(0, append([]byte(nil), b[:k]...))
		b, n = b[k:], n+k
	}
	return n, nil
}

func (s *stream) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil
	}
	if s.err == nil {
		s.push(segFin, nil)
	}
	s.closed = true
	s.cond.Broadcast()
	time.AfterFunc(20*time.Second, func() { s.mu.Lock(); s.fail(net.ErrClosed); s.mu.Unlock() })
	return nil
}

type meshAddr struct{}

func (meshAddr) Network() string { return "mesh" }
func (meshAddr) String() string  { return "nearby" }

func (s *stream) LocalAddr() net.Addr  { return meshAddr{} }
func (s *stream) RemoteAddr() net.Addr { return meshAddr{} }
func (s *stream) SetDeadline(t time.Time) error {
	s.SetReadDeadline(t)
	return s.SetWriteDeadline(t)
}
func (s *stream) SetReadDeadline(t time.Time) error {
	s.mu.Lock()
	s.readBy = t
	s.cond.Broadcast()
	s.mu.Unlock()
	return nil
}
func (s *stream) SetWriteDeadline(t time.Time) error {
	s.mu.Lock()
	s.writeBy = t
	s.cond.Broadcast()
	s.mu.Unlock()
	return nil
}
