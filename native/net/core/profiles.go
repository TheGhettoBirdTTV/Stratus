package core

import (
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
)

const maxIdentities = 5

// profile is one identity here. Each is a complete, separate person: its own keys, address, contacts, chats and files.
// They share only the Tor client and the microphone. All of them stay reachable; one is on screen.
type profile struct {
	id    string
	node  *Node
	disk  *disk
	paths torPaths
}

type profiles struct {
	dir    string
	master []byte
	events listener
	tor    *tor
	line   atomic.Pointer[Node]

	mu   sync.Mutex
	list []*profile
	cur  *profile
	mesh bool // Bluetooth is wanted and allowed
}

var identityName = regexpMust(`^[0-9a-f]{8}$`)

func (p *profiles) index() string { return filepath.Join(p.dir, "identities.txt") }

// start opens every identity. The index names the current one, then all of them.
func (p *profiles) start() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := os.MkdirAll(p.dir, 0700); err != nil {
		return err
	}
	b, err := os.ReadFile(p.index())
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	ids := strings.Fields(string(b))
	if len(ids) < 2 {
		id := hex.EncodeToString(random(4))
		ids = []string{id, id}
	}
	for _, id := range ids[1:] {
		x, err := p.open(id)
		if err != nil {
			return err
		}
		if p.cur == nil || id == ids[0] {
			p.cur = x
		}
	}
	// Anything not listed is left over from an interrupted erase.
	if all, err := os.ReadDir(p.dir); err == nil && len(b) > 0 {
		for _, e := range all {
			if identityName.MatchString(e.Name()) && !slices.Contains(ids, e.Name()) {
				eraseDisk(p.dir, e.Name())
			}
		}
	}
	p.saveIndex()
	p.tor.start()
	return nil
}

func (p *profiles) open(id string) (*profile, error) {
	d, err := openDisk(p.master, p.dir, id)
	if err != nil {
		return nil, err
	}
	x := &profile{id: id, node: newNode(d, p.events, &p.line), disk: d, paths: p.tor.pathsFor(id)}
	x.node.start(x.paths)
	p.tor.add(x.paths, x.node)
	p.list = append(p.list, x)
	return x, nil
}

func (p *profiles) saveIndex() {
	s := p.cur.id
	for _, x := range p.list {
		s += "\n" + x.id
	}
	writeFile(p.index(), []byte(s))
}

func (p *profiles) all() []*profile   { p.mu.Lock(); defer p.mu.Unlock(); return slices.Clone(p.list) }
func (p *profiles) current() *profile { p.mu.Lock(); defer p.mu.Unlock(); return p.cur }

func (p *profiles) find(id string) *profile {
	for _, x := range p.list {
		if x.id == id {
			return x
		}
	}
	fail("That identity is gone.")
	return nil
}

func (p *profiles) switchTo(id string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.cur = p.find(id)
	p.saveIndex()
	p.moveMesh()
	go p.events.changed()
}

// add creates another identity and switches to it.
func (p *profiles) add(name string) *profile {
	p.mu.Lock()
	defer p.mu.Unlock()
	if strings.TrimSpace(name) == "" {
		fail("Give it a name first.")
	}
	if len(p.list) >= maxIdentities {
		fail("You can have " + strconv.Itoa(maxIdentities) + " identities on one device.")
	}
	x, err := p.open(hex.EncodeToString(random(4)))
	if err != nil {
		fail("That identity could not be created.")
	}
	x.node.with(func() { x.node.setName(name) })
	x.node.reloadTor()
	p.cur = x
	p.saveIndex()
	p.moveMesh()
	go p.events.changed()
	return x
}

// erase destroys an identity for good. Erasing the only one leaves a blank one to start again with.
func (p *profiles) erase(id string) {
	for _, x := range p.all() {
		if x.id == id {
			x.node.with(x.node.hangUp)
		}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	x := p.find(id)
	p.list = filter(p.list, func(y *profile) bool { return y != x })
	p.tor.remove(x.paths)
	if len(p.list) == 0 {
		y, err := p.open(hex.EncodeToString(random(4)))
		if err != nil {
			p.list = append(p.list, x)
			fail("That did not work. Try again.")
		}
		p.cur = y
	} else if p.cur == x {
		p.cur = p.list[0]
	}
	// Forget it in the index before destroying anything, so a crash half way cannot leave a broken identity behind.
	p.saveIndex()
	p.list[0].node.reloadTor()
	x.node.stop()
	p.moveMesh()
	eraseDisk(p.dir, id)
	os.RemoveAll(x.paths.service)
	os.Remove(x.paths.listen)
	go p.events.changed()
	go p.events.callChanged()
}

// moveMesh lets only the identity on screen take part. The others' links are dropped, so nothing connects the two.
func (p *profiles) moveMesh() {
	for _, x := range p.list {
		if x != p.cur {
			x.node.setMesh(false)
		}
	}
	p.cur.node.setMesh(p.mesh)
	if p.mesh {
		go p.events.radioReset(p.cur.node)
	}
}

func (p *profiles) useMesh(on bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.mesh != on {
		p.mesh = on
		p.moveMesh()
	}
}

func (p *profiles) onCall() *profile {
	n := p.line.Load()
	for _, x := range p.all() {
		if x.node == n {
			return x
		}
	}
	return nil
}

func (p *profiles) stop() {
	p.tor.stop()
	for _, x := range p.all() {
		x.node.stop()
	}
}
