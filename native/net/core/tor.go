package core

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

// torPaths are one identity's view of the shared Tor client. socks, control and listen are files in our private folder,
// or on Windows and iPhone, where Tor cannot use those, ports that only this device can reach.
type torPaths struct{ socks, control, cookie, listen, service string }

type service struct {
	torPaths
	node *Node
	told bool
}

// tor runs the Tor client with one onion service per identity: its address. Onion services work behind any NAT or
// carrier network because both ends connect outward.
type tor struct {
	dir, extra string
	// run starts Tor with this settings file and returns its log. Closing the log means it has ended.
	run func(settings string) (log io.ReadCloser, kill func(), err error)

	mu       sync.Mutex
	paths    torPaths
	services []*service
	percent  int
	webOnly  bool
	stopped  bool
	kill     func()
}

const torPatience = 2 * time.Minute

var bootstrapped = regexp.MustCompile(`Bootstrapped (\d+)%`)

func onPorts() bool {
	return runtime.GOOS == "windows" || runtime.GOOS == "ios" || os.Getenv("STRATA_PORTS") != ""
}

func freePort() string {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "tcp:127.0.0.1:0"
	}
	defer l.Close()
	return "tcp:" + l.Addr().String()
}

func newTor(dir, extra string, run func(string) (io.ReadCloser, func(), error)) *tor {
	t := &tor{dir: dir, extra: extra, run: run}
	t.paths = torPaths{socks: filepath.Join(dir, "s"), control: filepath.Join(dir, "c"), cookie: filepath.Join(dir, "cookie")}
	if onPorts() {
		t.paths.socks, t.paths.control = freePort(), freePort()
	}
	os.MkdirAll(filepath.Join(dir, "data"), 0700)
	return t
}

func (t *tor) pathsFor(id string) torPaths {
	p := t.paths
	p.service, p.listen = filepath.Join(t.dir, "onion-"+id), filepath.Join(t.dir, "l-"+id)
	if onPorts() {
		p.listen = freePort()
	}
	return p
}

// add works before start, or followed by a reload.
func (t *tor) add(p torPaths, n *Node) {
	t.mu.Lock()
	t.services = append(t.services, &service{torPaths: p, node: n})
	t.configure()
	percent := t.percent
	t.mu.Unlock()
	n.torProgress(percent)
}

// erase deletes the files Tor keeps for one identity: its onion address and the key to it. They are Tor's own, not encrypted.
func (t *tor) erase(id string) error { return os.RemoveAll(t.pathsFor(id).service) }

func (t *tor) remove(p torPaths) {
	t.mu.Lock()
	t.services = filter(t.services, func(s *service) bool { return s.service != p.service })
	t.configure()
	t.mu.Unlock()
}

func (t *tor) progress(percent int) {
	t.mu.Lock()
	t.percent = percent
	l := append([]*service(nil), t.services...)
	t.mu.Unlock()
	for _, s := range l {
		s.node.torProgress(percent)
	}
}

func (t *tor) start() { go t.supervise(); go t.watchAddresses() }

func (t *tor) stop() {
	t.mu.Lock()
	t.stopped = true
	kill := t.kill
	t.mu.Unlock()
	if kill != nil {
		kill()
	}
}

func (t *tor) over() bool { t.mu.Lock(); defer t.mu.Unlock(); return t.stopped }

// watchAddresses: Tor writes each address to a file once it has made the keys.
func (t *tor) watchAddresses() {
	for !t.over() {
		t.mu.Lock()
		l := append([]*service(nil), t.services...)
		t.mu.Unlock()
		for _, s := range l {
			if s.told {
				continue
			}
			b, err := os.ReadFile(filepath.Join(s.service, "hostname"))
			if a := strings.TrimSpace(string(b)); err == nil && onionName.MatchString(a) {
				s.told = true
				s.node.torAddress(a)
			}
		}
		time.Sleep(300 * time.Millisecond)
	}
}

func (t *tor) supervise() {
	for !t.over() {
		t.once()
		// If it never got through, alternate with a mode that only uses ports 80 and 443 (strict firewalls).
		t.mu.Lock()
		t.webOnly = t.percent < 100 && !t.webOnly
		t.mu.Unlock()
		t.progress(0)
		time.Sleep(3 * time.Second)
	}
}

// quoted writes a path the way Tor's settings want it, whatever characters it has.
func quoted(prefix, path string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(prefix+path) + `"`
}

// local writes an endpoint as Tor's settings want it.
func local(s string) string {
	if a, ok := strings.CutPrefix(s, "tcp:"); ok {
		return a
	}
	return "unix:" + quoted("", s)
}

// configure is called with t.mu held.
func (t *tor) configure() string {
	var c strings.Builder
	line := func(format string, a ...any) { fmt.Fprintf(&c, format+"\n", a...) }
	line("DataDirectory %s", quoted("", filepath.Join(t.dir, "data")))
	line("SocksPort %s", local(t.paths.socks))
	line("ControlPort %s", local(t.paths.control))
	line("CookieAuthentication 1\nCookieAuthFile %s", quoted("", t.paths.cookie))
	line("ClientOnly 1\nAvoidDiskWrites 1\nDormantCanceledByStartup 1")
	if runtime.GOOS != "ios" {
		line("Log notice stdout\n__OwningControllerProcess %d", os.Getpid())
	} else {
		line("Log notice file %s", filepath.Join(t.dir, "log")) // the one setting that must not be quoted
	}
	if t.webOnly {
		line("FascistFirewall 1")
	}
	c.WriteString(t.extra + "\n")
	for _, s := range t.services {
		os.MkdirAll(s.service, 0700)
		line("HiddenServiceDir %s\nHiddenServicePort 80 %s", quoted("", s.service), local(s.listen))
	}
	file := filepath.Join(t.dir, "torrc")
	writeFile(file, []byte(c.String()))
	return file
}

func (t *tor) once() {
	t.mu.Lock()
	settings := t.configure()
	t.mu.Unlock()
	log, kill, err := t.run(settings)
	if err != nil {
		return
	}
	defer log.Close()
	t.mu.Lock()
	t.kill = kill
	stopped := t.stopped
	t.mu.Unlock()
	if stopped {
		kill()
	}
	dog := time.AfterFunc(torPatience, func() {
		t.mu.Lock()
		stuck := t.percent < 100
		t.mu.Unlock()
		if stuck {
			kill()
		}
	})
	defer dog.Stop()
	defer kill()
	for in := bufio.NewScanner(log); in.Scan(); {
		if m := bootstrapped.FindStringSubmatch(in.Text()); m != nil {
			p, _ := strconv.Atoi(m[1])
			t.progress(p)
		}
	}
}

// torProgram runs a separate tor program.
func torProgram(exe string) func(string) (io.ReadCloser, func(), error) {
	return func(settings string) (io.ReadCloser, func(), error) {
		c := exec.Command(exe, "-f", settings, "--defaults-torrc", filepath.Join(filepath.Dir(settings), "none"), "--ignore-missing-torrc")
		c.Env = append(os.Environ(), "HOME="+filepath.Dir(settings))
		if libs, _ := filepath.Glob(filepath.Join(filepath.Dir(exe), "libevent*.so*")); runtime.GOOS == "linux" && len(libs) > 0 {
			c.Env = append(c.Env, "LD_LIBRARY_PATH="+filepath.Dir(exe)) // the Tor Project's build brings its own
		}
		quietly(c)
		out, err := c.StdoutPipe()
		if err != nil {
			return nil, nil, err
		}
		c.Stderr = c.Stdout
		if err := c.Start(); err != nil {
			return nil, nil, err
		}
		go c.Wait()
		return out, func() { c.Process.Kill() }, nil
	}
}
