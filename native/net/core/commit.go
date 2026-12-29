package core

import (
	"encoding/json"
	"errors"
	"slices"
)

// Every change is made in full or not at all. While with runs, nothing leaves: records for others, deletions and news wait.
// If something has to be stored it is stored first, and only then do they go. If storing fails, everything stored about us
// goes back to how it was last saved, and the waiting is thrown away. So a receipt never outlives its message, and nobody
// is told of a change that a restart would undo.
//
// Blocking is the exception: it stays in force although it could not be saved, and is tried again until it is.

var errNotSaved = errors.New("That could not be saved, so nothing was changed. This device may be full.")

const (
	stillBlocked = "They are blocked for now, but that could not be saved. If Strata restarts first, the block may be gone. Strata keeps trying."
	notStored    = "Strata cannot save anything at the moment. This device may be full. New messages wait with their senders."
	retryMs      = 15000
)

type outgoing struct {
	kind byte
	b    []byte
}

type journal struct {
	open    bool // inside with
	dirty   bool // something has to be stored
	out     []outgoing
	saved   []func() // once it is stored, still holding the lock
	news    []func() // the same, without the lock
	fresh   []string // what this change added to seen
	enforce []string // people this change blocks

	last     []byte          // what was last stored
	held     map[string]bool // blocked, but not stored yet
	heldMesh string          // the Bluetooth key since then
	problem  string          // what the user should know
	retryAt  int64
}

// with runs f holding the lock, stores what it changed, and then lets out whatever f sent or announced.
func (n *Node) with(f func()) (err error) {
	n.mu.Lock()
	j := &n.journal
	j.open = true
	fine := false
	var after []func()
	defer func() {
		if !fine { // f gave up half way
			if j.dirty {
				n.rollback()
			}
			n.release(false)
			n.after = nil
		}
		j.open, j.dirty, j.saved, j.news, j.fresh, j.enforce = false, false, nil, nil, nil, nil
		after = n.after
		n.after, n.told = nil, false
		n.mu.Unlock()
		for _, g := range after {
			g()
		}
	}()
	f()
	if j.dirty {
		err = n.commit()
	}
	if err == nil {
		for _, g := range j.saved {
			g()
		}
		n.after = append(n.after, j.news...)
		n.release(true)
	} else {
		n.failed()
	}
	fine = true
	return
}

// release sends what was waiting. After a failure, nothing goes that tells others of the change or acts on it.
func (n *Node) release(all bool) {
	for _, o := range n.journal.out {
		if all || o.kind != 2 && o.kind != 4 && o.kind != 13 {
			n.write(o.kind, o.b)
		}
	}
	n.journal.out = nil
}

func (n *Node) write(kind byte, b []byte) {
	if n.pipe != nil {
		n.pipe.Write(append(new(writer).i32(len(b)+1).u8(kind).b, b...))
	}
}

// save marks that something has to be stored, or stores it now outside with.
func (n *Node) save() {
	if n.journal.open {
		n.journal.dirty = true
	} else if n.commit() != nil {
		n.rollback()
	}
}

func (n *Node) commit() error {
	if n.stopped {
		return nil // late events must not bring back an erased identity's files
	}
	b, err := json.Marshal(n.snapshot())
	if err == nil {
		err = n.vault.save(b)
	}
	if err != nil {
		return errors.Join(errNotSaved, err)
	}
	n.journal.last = b
	if len(n.journal.held) == 0 && n.journal.problem != "" {
		n.journal.problem = ""
		n.changed()
	}
	return nil
}

func (n *Node) rollback() {
	for _, k := range n.journal.fresh {
		n.seen.del(k)
	}
	old, plans := n.contacts, n.plans
	n.forgetAll()
	n.restoreFrom(n.journal.last)
	for _, c := range n.contacts.all() { // how hard we are trying to reach someone is not part of it
		if o := old.get(c.FP); o != nil {
			c.eager, c.nextDial, c.nextNear, c.delay = o.eager, o.nextDial, o.nextNear, o.delay
		}
	}
	for _, p := range n.plans.all() { // and nobody wants the same reminder over and over
		if o := plans.get(p.ID); o != nil && o.At == p.At {
			p.Told = max(p.Told, o.Told)
		}
	}
	if n.torOnion != "" {
		n.onion = n.torOnion // Tor says so, saved or not
	}
	n.fetches = map[string]*fetch{}
	n.restrict()
}

// failed: the change is undone, except that anyone it blocked stays blocked.
func (n *Node) failed() {
	j := &n.journal
	for _, fp := range j.enforce {
		if j.held == nil {
			j.held = map[string]bool{}
		}
		j.held[fp] = true
		j.heldMesh = n.settings["mesh"]
	}
	n.rollback()
	n.release(false)
	j.problem = notStored
	if len(j.held) > 0 {
		j.problem = stillBlocked
	}
	if len(j.enforce) > 0 {
		n.updateAllowed()
		for _, fp := range j.enforce {
			c := n.contacts.get(fp)
			for _, k := range n.conns.all() {
				if k.fp == fp && k.guest {
					n.closeConn(k.id)
				} else if k.fp == fp && c != nil {
					n.greet(k, c)
				}
			}
		}
		n.release(true)
	}
	j.retryAt = now() + retryMs
	n.changed()
}

// restrict puts blocks that could not be stored back in force.
func (n *Node) restrict() {
	for fp := range n.journal.held {
		n.blocked[fp] = true
		n.requests.del(fp)
		delete(n.settings, "mesh:"+fp)
		if c := n.contacts.get(fp); c != nil {
			c.Direct, c.Verified = false, false
		}
		n.settings["mesh"] = n.journal.heldMesh
	}
}

// saveAgain finishes what could not be stored before. Called now and then, and when the user asks.
func (n *Node) saveAgain() {
	for _, fp := range sortedKeys(n.journal.held) {
		n.block(fp)
	}
	n.onSaved(func() { n.journal.held = nil; n.journal.problem = ""; n.changed() })
	n.save()
}

func sortedKeys(m map[string]bool) []string { k := keysOf(m); slices.Sort(k); return k }

// onSaved runs f once this change is stored, and never if it is not.
func (n *Node) onSaved(f func()) {
	if n.journal.open {
		n.journal.saved = append(n.journal.saved, f)
	} else {
		f()
	}
}

func (n *Node) dropBlob(name string) { n.onSaved(func() { n.vault.deleteBlob(name) }) }

// announceNews tells the user of something new, once it is stored.
func (n *Node) announceNews(f func()) { n.journal.news = append(n.journal.news, f) }

// must turns a failure to store into the answer the user gets.
func must(err error) {
	if err != nil {
		fail(errNotSaved.Error())
	}
}
