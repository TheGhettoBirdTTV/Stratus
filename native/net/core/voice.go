package core

import (
	"math"
	"sync"
	"time"
)

// Voice is IMA ADPCM, 4:1 and constant size, so frame sizes reveal nothing about speech.
const (
	Rate    = 16000
	Samples = 320 // 20 ms
	encoded = 4 + Samples/2
)

var stepIndex = [8]int{-1, -1, -1, -1, 2, 4, 6, 8}
var stepSize = [89]int{7, 8, 9, 10, 11, 12, 13, 14, 16, 17, 19, 21, 23, 25, 28, 31, 34, 37, 41, 45, 50, 55, 60, 66,
	73, 80, 88, 97, 107, 118, 130, 143, 157, 173, 190, 209, 230, 253, 279, 307, 337, 371, 408, 449, 494, 544, 598, 658, 724, 796,
	876, 963, 1060, 1166, 1282, 1411, 1552, 1707, 1878, 2066, 2272, 2499, 2749, 3024, 3327, 3660, 4026, 4428, 4871, 5358, 5894,
	6484, 7132, 7845, 8630, 9493, 10442, 11487, 12635, 13899, 15289, 16818, 18500, 20350, 22385, 24623, 27086, 29794, 32767}

type codec struct{ predictor, index int }

func (c *codec) step(code int) int {
	s := stepSize[c.index]
	d := s >> 3
	if code&4 != 0 {
		d += s
	}
	if code&2 != 0 {
		d += s >> 1
	}
	if code&1 != 0 {
		d += s >> 2
	}
	if code&8 != 0 {
		d = -d
	}
	c.predictor = max(-32768, min(32767, c.predictor+d))
	c.index = max(0, min(88, c.index+stepIndex[code&7]))
	return c.predictor
}

// encode: each frame carries the state it starts from, so a lost frame does not damage the next.
func (c *codec) encode(pcm []int16) []byte {
	out := make([]byte, encoded)
	out[0], out[1], out[2] = byte(c.predictor>>8), byte(c.predictor), byte(c.index)
	for i := range Samples {
		diff, code, s := int(pcm[i])-c.predictor, 0, stepSize[c.index]
		if diff < 0 {
			code, diff = 8, -diff
		}
		if diff >= s {
			code |= 4
			diff -= s
		}
		if diff >= s>>1 {
			code |= 2
			diff -= s >> 1
		}
		if diff >= s>>2 {
			code |= 1
		}
		c.step(code)
		if i%2 == 0 {
			code <<= 4
		}
		out[4+i/2] |= byte(code)
	}
	return out
}

func decode(in []byte) []int16 {
	if len(in) != encoded {
		return nil
	}
	c := codec{int(int16(uint16(in[0])<<8 | uint16(in[1]))), max(0, min(88, int(int8(in[2]))))}
	pcm := make([]int16, Samples)
	for i := range pcm {
		b := int(in[4+i/2])
		if i%2 == 0 {
			b >>= 4
		}
		pcm[i] = int16(c.step(b & 15))
	}
	return pcm
}

// jitter smooths uneven arrival. Delay starts low and grows only as far as the network needs, up to 1.2 s over Tor.
type jitter struct {
	frames             map[int][]byte
	next, target, good int
	flowing            bool
}

const jitterMin, jitterMax = 4, 60

func (j *jitter) first() int {
	f := math.MaxInt
	for k := range j.frames {
		f = min(f, k)
	}
	return f
}

func (j *jitter) push(seq int, frame []byte) {
	if j.flowing && seq < j.next {
		return
	}
	j.frames[seq] = frame
	if len(j.frames) > 2*j.target+10 { // too far behind: catch up
		for len(j.frames) > j.target {
			delete(j.frames, j.first())
		}
		j.next = j.first()
	}
}

func (j *jitter) poll() []byte {
	if !j.flowing {
		if len(j.frames) < j.target {
			return nil
		}
		j.flowing, j.next = true, j.first()
	}
	f := j.frames[j.next]
	delete(j.frames, j.next)
	j.next++
	if f != nil {
		if j.good++; j.good >= 500 {
			j.good, j.target = 0, max(jitterMin, j.target-1)
		}
	} else if len(j.frames) == 0 {
		j.flowing, j.good = false, 0
		j.target = min(jitterMax, j.target+max(2, j.target/2))
	}
	return f
}

// phoneAudio turns microphone frames into voice for the people in a call, and theirs into one stream to play.
type phoneAudio struct {
	send    func([]byte)                      // an encoded frame for everyone
	play    func(pcm []int16, loudest string) // 20 ms to play, every 20 ms, and who is the loudest in it
	mu      sync.Mutex
	from    map[string]*jitter
	levels  map[string]int
	mine    int
	muted   bool
	voice   codec
	stopped chan struct{}
	machine bool    // an AI speaks here instead of whoever is at the microphone
	words   []int16 // what it has yet to say
}

func (a *phoneAudio) robot(on bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.machine != on {
		a.machine, a.words = on, nil
	}
}

// speak takes 16-bit samples, least significant byte first.
func (a *phoneAudio) speak(b []byte) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for i := 0; a.machine && i+1 < len(b); i += 2 {
		a.words = append(a.words, int16(uint16(b[i])|uint16(b[i+1])<<8))
	}
}

func (a *phoneAudio) hush() { a.mu.Lock(); a.words = nil; a.mu.Unlock() }

// finish waits until it has said everything.
func (a *phoneAudio) finish(limit time.Duration) {
	for end := time.Now().Add(limit); time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
		a.mu.Lock()
		done := len(a.words) == 0
		a.mu.Unlock()
		if done {
			time.Sleep(700 * time.Millisecond) // the last of it is still on its way
			return
		}
	}
}

func (a *phoneAudio) start() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.stopped != nil {
		return
	}
	a.stopped, a.from, a.levels, a.muted, a.voice = make(chan struct{}), map[string]*jitter{}, map[string]int{}, false, codec{}
	go a.mix(a.stopped)
}

func (a *phoneAudio) stop() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.stopped != nil {
		close(a.stopped)
		a.stopped, a.mine = nil, 0
	}
}

func (a *phoneAudio) receive(peer string, seq int, frame []byte) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.stopped == nil {
		return
	}
	j := a.from[peer]
	if j == nil {
		j = &jitter{frames: map[int][]byte{}, target: jitterMin}
		a.from[peer] = j
	}
	j.push(seq, frame)
}

// mic takes exactly 20 ms.
func (a *phoneAudio) mic(pcm []int16) {
	a.mu.Lock()
	machine := a.machine
	a.mu.Unlock()
	if !machine {
		a.voiced(pcm)
	}
}

func (a *phoneAudio) voiced(pcm []int16) {
	if len(pcm) != Samples {
		return
	}
	a.mu.Lock()
	if a.stopped == nil {
		a.mu.Unlock()
		return
	}
	// Muted still sends silence: the path stays open and nobody watching the traffic can tell.
	if a.muted {
		pcm = make([]int16, Samples)
	}
	a.mine = loudness(pcm)
	b := a.voice.encode(pcm)
	a.mu.Unlock()
	a.send(b)
}

func (a *phoneAudio) level(peer string) int {
	a.mu.Lock()
	defer a.mu.Unlock()
	if peer == "" {
		return a.mine
	}
	return a.levels[peer]
}

func loudness(pcm []int16) int {
	sum := 0.0
	for _, s := range pcm {
		sum += float64(s) * float64(s)
	}
	db := 10 * math.Log10(sum/float64(len(pcm))/(32768*32768)+1e-9)
	return int(max(0, min(100, (db+55)*2.4)))
}

func (a *phoneAudio) mix(stopped chan struct{}) {
	next := time.Now()
	for {
		next = next.Add(20 * time.Millisecond)
		if d := time.Until(next); d > 0 {
			time.Sleep(d)
		} else if d < -time.Second {
			next = time.Now()
		}
		select {
		case <-stopped:
			return
		default:
		}
		sum := make([]int, Samples)
		loudest, most := "", 0
		a.mu.Lock()
		for peer, j := range a.from {
			pcm := decode(j.poll())
			a.levels[peer] = 0
			if pcm != nil {
				a.levels[peer] = loudness(pcm)
				if a.levels[peer] > most {
					loudest, most = peer, a.levels[peer]
				}
				for i, v := range pcm {
					sum[i] += int(v)
				}
			}
		}
		var said []int16
		if a.machine { // silence too: the others hear a line that is open
			said = make([]int16, Samples)
			a.words = a.words[copy(said, a.words):]
		}
		a.mu.Unlock()
		if said != nil {
			a.voiced(said)
		}
		out := make([]int16, Samples)
		for i, v := range sum {
			out[i] = int16(max(-32768, min(32767, v)))
		}
		a.play(out, loudest)
	}
}
