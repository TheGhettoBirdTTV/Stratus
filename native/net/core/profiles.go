package core

import (
	"encoding/hex"
	"errors"
	"fmt"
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

// erasing lists identities whose removal was begun. They are the only ones a start ever deletes: anything else that is on
// disk but not in the index stays untouched, because the index itself may be what went wrong.
func (p *profiles) erasing() string { return filepath.Join(p.dir, "erasing.txt") }

// readIndex returns the current identity and then all of them. A missing index is a first start only if there are no
// identities either. A damaged one is rebuilt from what is there, and a file that cannot be read stops the start.
func (p *profiles) readIndex() ([]string, error) {
	b, err := os.ReadFile(p.index())
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("the list of identities cannot be read: %w", err)
	}
	ids := strings.Fields(string(b))
	good := len(ids) > 1 && len(ids) <= 1+maxIdentities && slices.Contains(ids[1:], ids[0])
	for i, id := range ids {
		good = good && identityName.MatchString(id) && (i == 0 || !slices.Contains(ids[i+1:], id))
	}
	if good {
		return ids, nil
	}
	all, err := os.ReadDir(p.dir)
	if err != nil {
		return nil, err
	}
	var found []string
	for _, e := range all {
		if _, err := os.Stat(filepath.Join(p.dir, e.Name(), "key.bin")); err == nil && identityName.MatchString(e.Name()) && !slices.Contains(p.begun(), e.Name()) {
			found = append(found, e.Name())
		}
	}
	if len(found) == 0 && len(b) > 0 {
		return nil, errors.New("the list of identities is damaged")
	}
	if len(found) > maxIdentities {
		return nil, errors.New("the list of identities is damaged, and there are more of them than there can be")
	}
	if len(found) > 0 {
		return append([]string{found[0]}, found...), nil
	}
	id := hex.EncodeToString(random(4))
	return []string{id, id}, nil
}

func (p *profiles) begun() []string {
	b, _ := os.ReadFile(p.erasing())
	return strings.Fields(string(b))
}

// start opens every identity.
func (p *profiles) start() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := os.MkdirAll(p.dir, 0700); err != nil {
		return err
	}
	ids, err := p.readIndex()
	if err != nil {
		return err
	}
	_, err = os.Stat(p.index())
	known := err == nil
	for _, id := range ids[1:] {
		if _, err := os.Stat(filepath.Join(p.dir, id, "key.bin")); known && err != nil {
			return fmt.Errorf("an identity's key cannot be read: %w", err) // never quietly make a new one in its place
		}
		x, err := p.open(id)
		if err != nil {
			return err
		}
		if p.cur == nil || id == ids[0] {
			p.cur = x
		}
	}
	if err := p.saveIndex(); err != nil && !known {
		return err
	}
	// Finish what was interrupted, now that the index is known to be good.
	p.finishErasing()
	p.tor.start()
	return nil
}

// finishErasing deletes every identity whose removal was begun and is in the index. What fails is tried again next time.
func (p *profiles) finishErasing() error {
	var failed error
	left := ""
	for _, id := range p.begun() {
		if !identityName.MatchString(id) || slices.ContainsFunc(p.list, func(x *profile) bool { return x.id == id }) {
			continue // still in use: the removal never got as far as the index
		}
		if err := errors.Join(eraseDisk(p.dir, id), p.tor.erase(id)); err != nil {
			failed = errors.Join(failed, err)
			left += id + "\n"
		}
	}
	if left == "" {
		if err := os.Remove(p.erasing()); err != nil && !errors.Is(err, os.ErrNotExist) {
			failed = errors.Join(failed, err)
		}
		return failed
	}
	return errors.Join(failed, writeFile(p.erasing(), []byte(left)))
}

func (p *profiles) open(id string) (x *profile, err error) {
	defer func() { // stored data that cannot be read
		if e, bad := recover().(failure); bad {
			x, err = nil, e
		}
	}()
	d, err := openDisk(p.master, p.dir, id)
	if err != nil {
		return nil, err
	}
	x = &profile{id: id, node: newNode(d, p.events, &p.line), disk: d, paths: p.tor.pathsFor(id)}
	x.node.start(x.paths)
	p.tor.add(x.paths, x.node)
	p.list = append(p.list, x)
	return x, nil
}

// undo takes back an identity that was just opened and could not be recorded.
func (p *profiles) undo(x *profile) {
	p.list = filter(p.list, func(y *profile) bool { return y != x })
	p.tor.remove(x.paths)
	x.node.stop()
	eraseDisk(p.dir, x.id)
	p.tor.erase(x.id)
}

func (p *profiles) saveIndex() error {
	s := p.cur.id
	for _, x := range p.list {
		s += "\n" + x.id
	}
	return writeFile(p.index(), []byte(s))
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
	was := p.cur
	p.cur = p.find(id)
	if p.saveIndex() != nil {
		p.cur = was
		must(errNotSaved)
	}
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
	was := p.cur
	p.cur = x
	if x.node.with(func() { x.node.setName(name) }) != nil || p.saveIndex() != nil {
		p.cur = was
		p.undo(x)
		fail("That identity could not be saved, so it was not created. This device may be full.")
	}
	x.node.reloadTor()
	p.moveMesh()
	go p.events.changed()
	return x
}

// erase removes an identity. Erasing the only one leaves a blank one to start again with. First it is noted that this was
// begun, then the index forgets it, and only then is anything deleted, so that it can be finished after an interruption
// and no other identity is ever touched.
func (p *profiles) erase(id string) {
	for _, x := range p.all() {
		if x.id == id {
			x.node.with(x.node.hangUp)
		}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	const undone = "That could not be saved, so nothing was erased. Try again."
	x, was, list := p.find(id), p.cur, slices.Clone(p.list)
	if writeFile(p.erasing(), []byte(strings.Join(append(p.begun(), id), "\n"))) != nil {
		fail(undone)
	}
	var blank *profile
	if len(list) == 1 {
		y, err := p.open(hex.EncodeToString(random(4)))
		if err != nil {
			fail(undone)
		}
		blank = y
	}
	p.list = filter(p.list, func(y *profile) bool { return y != x })
	if p.cur == x {
		p.cur = p.list[0]
	}
	if p.saveIndex() != nil {
		p.cur = was
		if blank != nil {
			p.undo(blank)
		}
		p.list = list
		fail(undone)
	}
	p.tor.remove(x.paths)
	p.list[0].node.reloadTor()
	x.node.stop()
	p.moveMesh()
	err := p.finishErasing()
	os.Remove(x.paths.listen)
	go p.events.changed()
	go p.events.callChanged()
	if err != nil {
		fail("It is gone from Strata, but some of its files could not be deleted yet. Strata tries again the next time it starts.")
	}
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
