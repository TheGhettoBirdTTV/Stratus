package transport

import (
	"bufio"
	"encoding/hex"
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

// A Wi-Fi with nothing behind it looks connected to every phone and computer, and Tor can take very long to say otherwise.
// So when little has arrived for a while, we have Tor build a new path and see whether any relay answers. After two
// tries without an answer we call it quiet, and keep trying until one comes.

const (
	quietLook  = 20 * time.Second // how often to look, and how long a relay has to answer
	quietIdle  = 2 * time.Minute  // how often to try while all is well but nothing is happening
	quietBytes = 3000             // less than this in one look is only our own questions, which Tor counts too
)

type quiet struct {
	offline atomic.Bool // no network at all: known already, and Tor is told to rest
}

func (a *app) watchQuiet() {
	var last int64
	var good time.Time
	misses, told := 0, false
	say := func(yes bool) {
		if told != yes {
			told = yes
			a.emit(evQuiet, new(msg).u8(map[bool]byte{true: 1}[yes]))
		}
	}
	for ; !a.stopped(); time.Sleep(quietLook) {
		if a.quiet.offline.Load() {
			misses, good = 0, time.Now()
			say(false)
			continue
		}
		n := a.torReceived()
		busy := n-last > quietBytes
		if n < last {
			good, misses = time.Time{}, 0 // another Tor, which is only just starting
		}
		last = n
		if busy && !told {
			misses, good = 0, time.Now()
			continue
		}
		if misses == 0 && time.Since(good) < quietIdle {
			continue
		}
		answered, ok, refused := a.askRelay()
		// Tor does not even try when it knows of no relay to use. That is news only if there was one before.
		if !ok && !(refused && !good.IsZero()) || a.quiet.offline.Load() {
			continue // Tor is only just starting, or being restarted
		}
		if answered {
			misses, good = 0, time.Now()
			say(false)
		} else if misses++; misses >= 2 {
			say(true)
		}
	}
}

// torControl opens a control connection that has already said who we are.
func (a *app) torControl(patience time.Duration) (net.Conn, *bufio.Scanner) {
	cookie, err := os.ReadFile(a.cookie)
	if err != nil {
		return nil, nil
	}
	network, address := endpoint(a.control)
	c, err := net.DialTimeout(network, address, 3*time.Second)
	if err != nil {
		return nil, nil
	}
	c.SetDeadline(time.Now().Add(patience))
	in := bufio.NewScanner(c)
	fmt.Fprintf(c, "AUTHENTICATE %s\r\n", hex.EncodeToString(cookie))
	if !in.Scan() || !strings.HasPrefix(in.Text(), "250") {
		c.Close()
		return nil, nil
	}
	return c, in
}

func (a *app) torReceived() int64 {
	c, in := a.torControl(5 * time.Second)
	if c == nil {
		return 0
	}
	defer c.Close()
	fmt.Fprint(c, "GETINFO traffic/read\r\n")
	in.Scan()
	n, _ := strconv.ParseInt(strings.TrimPrefix(in.Text(), "250-traffic/read="), 10, 64)
	return n
}

// askRelay: whether any relay answered. Not ok when Tor could not be asked, or refused because it has no path to try.
func (a *app) askRelay() (answered, ok, refused bool) {
	c, in := a.torControl(quietLook)
	if c == nil {
		return false, false, false
	}
	defer c.Close()
	fmt.Fprint(c, "SETEVENTS CIRC\r\nEXTENDCIRCUIT 0\r\n")
	for in.Scan() {
		f := strings.Fields(in.Text())
		switch {
		case len(f) > 1 && f[0] == "250" && f[1] == "EXTENDED":
			ok = true
		case len(f) > 3 && f[0] == "650" && f[1] == "CIRC" && (f[3] == "EXTENDED" || f[3] == "BUILT"):
			return true, true, false
		case f == nil || strings.HasPrefix(f[0], "5"):
			return false, false, f != nil
		}
	}
	return false, ok, false
}
