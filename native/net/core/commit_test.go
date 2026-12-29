package core

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

// flaky is a disk that can be told to fail.
type flaky struct {
	*disk
	full  bool
	saves int
}

func (f *flaky) save(b []byte) error {
	if f.full {
		return errors.New("full")
	}
	f.saves++
	return f.disk.save(b)
}

type counting struct {
	listener
	messages, requests, news int
}

func (c *counting) message()     { c.messages++ }
func (c *counting) request()     { c.requests++ }
func (c *counting) plan(string)  { c.news++ }
func (c *counting) changed()     {}
func (c *counting) lost()        {}
func (c *counting) callChanged() {}

type rig struct {
	t *testing.T
	d *flaky
	n *Node
	e *counting
}

const other = "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"

func newRig(t *testing.T) *rig {
	d, err := openDisk(random(32), t.TempDir(), "12345678")
	if err != nil {
		t.Fatal(err)
	}
	r := &rig{t: t, d: &flaky{disk: d}, e: &counting{}}
	r.reopen()
	r.n.with(func() {
		r.n.onion = strings.Repeat("a", 56) + ".onion"
		for _, fp := range []string{them, other} {
			r.n.contacts.set(fp, &contact{FP: fp, Name: fp[:3], Direct: true, Accepted: true})
		}
		r.n.save()
	})
	r.join(them, 1)
	return r
}

const them = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"

func (r *rig) reopen() { r.n = newNode(r.d, r.e, nil); r.n.line = new(atomic.Pointer[Node]) }
func (r *rig) join(fp string, id uint64) {
	r.n.conns.set(connKey(id), &conn{id: id, fp: fp, hello: true})
}

type sent struct {
	kind byte
	conn int64
	rec  []byte
}

// run does f as one change, and returns what left for the transport.
func (r *rig) run(f func()) (out []sent, err error) {
	in, w := io.Pipe()
	r.n.pipe = w
	done := make(chan []byte, 1)
	go func() { b, _ := io.ReadAll(in); done <- b }()
	err = r.n.with(f)
	w.Close()
	r.n.pipe = nil
	for p := (&reader{<-done}); len(p.b) > 0; {
		c := &reader{p.get(1 << 20)}
		s := sent{kind: c.u8()}
		if s.kind == 4 {
			s.conn = c.i64()
			s.rec = c.get(1 << 20)
		} else {
			s.rec = c.b
		}
		out = append(out, s)
	}
	return
}

func (r *rig) handle(rec []byte) ([]sent, error) { return r.run(func() { r.n.handle(them, rec) }) }

func has(out []sent, rec []byte) bool {
	for _, s := range out {
		if s.kind == 4 && bytes.Equal(s.rec, rec) {
			return true
		}
	}
	return false
}

func textRecord(id, s string) []byte {
	return reliable(tMsg, id, new(writer).str("").i64(now()).str(s).b)
}

func (r *rig) check(ok bool, what string) {
	r.t.Helper()
	if !ok {
		r.t.Error(what)
	}
}

// A receipt goes out if and only if the message is stored, whatever happens in between.
func TestReceipts(t *testing.T) {
	wave := make([]byte, 64)
	file := &attachment{Kind: "file", Name: "a.bin", Mime: "application/octet-stream", Size: 100000, Wave: wave}
	fw := new(writer).str("").i64(now()).str("look")
	file.write(fw)
	for name, rec := range map[string][]byte{"text": textRecord("m1", "hi"), "file": reliable(tFile, "m1", fw.b)} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			ack := reliable(tAck, "m1", nil)
			r.d.full = true
			for range 2 { // the repeat must not be taken for one we already have
				out, err := r.handle(rec)
				r.check(err != nil && !has(out, ack), "no receipt while it cannot be stored")
				r.check(len(r.n.history(them)) == 0 && r.n.unread[them] == 0 && r.e.messages == 0, "nothing shown, counted or announced")
			}
			r.check(r.n.journal.problem != "", "the user is told")
			r.d.full = false
			out, err := r.handle(rec)
			r.check(err == nil && has(out, ack), "a receipt once it is stored")
			r.check(r.n.journal.problem == "", "the warning goes")
			r.reopen() // the receipt was lost, and we restarted
			r.join(them, 2)
			out, _ = r.handle(rec)
			r.check(has(out, ack), "the repeat is confirmed again")
			r.check(len(r.n.history(them)) == 1 && r.n.unread[them] == 1 && r.e.messages == 1, "one message, one unread, one notification")
			if f := r.n.history(them)[0].File; name == "file" {
				r.check(f != nil && !f.done() && f.Got == 0, "a receipt for a file is for its description, not its contents")
			}
		})
	}
}

// The sender keeps what is not confirmed, also if noting the confirmation fails.
func TestSenderKeepsPending(t *testing.T) {
	r := newRig(t)
	r.d.full = true
	out, err := r.run(func() { r.n.post(them, "one", nil) })
	r.check(err != nil && len(out) == 0 && len(r.n.messages) == 0, "what cannot be stored is not sent")
	r.d.full = false
	out, _ = r.run(func() { r.n.post(them, "two", nil) })
	r.check(len(out) == 1 && len(r.n.pending) == 1, "stored, then sent")
	id := r.n.messages[0].ID
	r.handle(reliable(tAck, "m-other", nil))
	r.check(len(r.n.pending) == 1, "another receipt changes nothing")
	r.d.full = true
	r.handle(reliable(tAck, id, nil))
	r.check(len(r.n.pending) == 1 && len(r.n.messages[0].Waiting) == 1, "still waiting while that cannot be noted")
	r.d.full = false
	r.handle(reliable(tAck, id, nil))
	r.reopen()
	r.check(len(r.n.pending) == 0 && len(r.n.messages[0].Waiting) == 0, "delivered")
}

// A finished transfer is confirmed separately, and only once it is noted.
func TestFileTransferConfirmed(t *testing.T) {
	r := newRig(t)
	w := new(writer).str("").i64(now()).str("")
	(&attachment{Kind: "voice", Name: "v", Mime: "audio/webm", Size: 5}).write(w)
	r.handle(reliable(tFile, "m1", w.b))
	part := reliable(tPart, "m1", new(writer).i32(0).put([]byte("12345")).b)
	got := reliable(tGot, "m1", nil)
	r.d.full = true
	out, _ := r.handle(part)
	r.check(!has(out, got) && !r.n.history(them)[0].File.done(), "not confirmed")
	r.d.full = false
	out, _ = r.handle(part)
	r.check(has(out, got) && r.n.history(them)[0].File.done(), "confirmed")
}

// Groups and plans follow the same rule, and records we ignore on purpose are still confirmed.
func TestOtherReliableRecords(t *testing.T) {
	r := newRig(t)
	id := newID("p") + ".v1"
	w := new(writer).str("").flag(false).i32(1).str(them).flag(true).flag(false).i64(now() + 1e8).i64(now()).i32(60).str("Lunch").str("").i32(0)
	rec, ack := reliable(tPlan, id, w.b), reliable(tAck, id, nil)
	r.d.full = true
	out, _ := r.handle(rec)
	r.check(!has(out, ack) && r.n.plans.len() == 0 && r.e.news == 0, "no receipt, plan or news")
	r.d.full = false
	out, _ = r.handle(rec)
	r.check(has(out, ack) && r.n.plans.len() == 1 && r.e.news == 1, "all of them after")

	gid := newID("g")
	r.n.with(func() {
		r.n.groups.set(gid, &group{ID: gid, Name: "G", Admin: other, Version: 1, Members: []string{r.n.fp, them, other}})
		r.n.save()
	})
	left := reliable(tGroupLeft, "u1", new(writer).str(gid).b)
	r.d.full = true
	out, _ = r.handle(left)
	r.check(!has(out, reliable(tAck, "u1", nil)) && r.n.groups.get(gid).has(them), "a goodbye that is not stored is not confirmed")
	r.d.full = false
	out, _ = r.handle(left)
	r.check(has(out, reliable(tAck, "u1", nil)) && !r.n.groups.get(gid).has(them), "and then it is")

	r.n.with(func() { r.n.leftGroups["gone"] = 1; r.n.save() })
	r.d.full = true
	out, _ = r.handle(reliable(tMsg, "m9", new(writer).str("gone").i64(now()).str("x").b))
	r.check(has(out, reliable(tAck, "m9", nil)), "a message for a group we left is waved through")
}

func (r *rig) api() *api                 { return &api{p: &profiles{cur: &profile{node: r.n}}} }
func answer(s string) (m map[string]any) { json.Unmarshal([]byte(s), &m); return }

func TestSensitiveActions(t *testing.T) {
	r := newRig(t)
	key := r.n.invite()
	r.d.full = true
	a := answer(r.api().call("resetInvite", "", ""))
	r.check(strings.Contains(a["error"].(string), "old invite still works") && a["text"] == nil && r.n.invite() == key, "a failed reset says so and changes nothing")
	r.check(answer(r.api().call("verify", them, "1"))["error"] != nil && !r.n.contacts.get(them).Verified, "not shown as verified")

	// Someone asks, and is declined.
	q := strings.Repeat("d", 64)
	r.d.full = false
	r.n.with(func() { r.n.requests.set(q, &contact{FP: q, Name: "Q"}); r.n.save() })
	r.d.full = true
	r.check(answer(r.api().call("decline", q, ""))["error"] == stillBlocked && r.n.blocked[q] && !r.n.requests.has(q), "a decline holds although it is not stored")
	out, _ := r.handle(textRecord("m5", "x")) // another change fails and is undone
	r.check(len(out) == 0 && r.n.blocked[q] && !r.n.requests.has(q), "also after other failures")

	r.check(answer(r.api().call("remove", them, ""))["error"] == stillBlocked && r.n.blocked[them] && !r.n.contacts.get(them).Direct, "so does a block")
	mesh := r.n.settings["mesh"]
	r.check(answer(r.api().call("saveAgain", "", ""))["error"] != nil && r.n.journal.problem == stillBlocked, "trying again too early says so")
	r.d.full = false
	r.check(answer(r.api().call("saveAgain", "", ""))["error"] == nil && r.n.journal.problem == "" && len(r.n.journal.held) == 0, "trying again works")
	r.check(r.n.settings["mesh"] != "" && mesh != "", "key kept")
	r.reopen()
	r.check(r.n.blocked[them] && r.n.blocked[q] && !r.n.contacts.has(them) && !r.n.requests.has(q) && r.n.contacts.has(other), "and survives a restart, and nobody else is touched")
	before := r.n.invite()
	a = answer(r.api().call("resetInvite", "", ""))
	r.reopen()
	r.check(a["text"] == r.n.invite() && before != r.n.invite(), "a reset that works is the one that is kept")
}

func helloKey(rec []byte) ([]byte, bool) {
	p := &reader{rec}
	if p.u8() != tHello {
		return nil, false
	}
	p.str(64)
	p.flag()
	p.get(32)
	if len(p.b) == 0 {
		return nil, true
	}
	return p.get(64), true
}

// told is the discovery keys that went to each connection.
func told(out []sent) map[int64][]byte {
	m := map[int64][]byte{}
	for _, s := range out {
		if s.kind == 4 {
			if k, ok := helloKey(s.rec); ok && len(k) > 0 {
				m[s.conn] = k
			}
		}
	}
	return m
}

func TestBlockedPeopleLearnNothing(t *testing.T) {
	r := newRig(t)
	r.join(other, 2)
	gid := newID("g")
	r.n.with(func() {
		r.n.settings["mesh:"+them] = strings.Repeat("ab", 16)
		r.n.groups.set(gid, &group{ID: gid, Name: "G", Admin: r.n.fp, Version: 1, Members: []string{r.n.fp, them, other}})
		r.n.save()
	})
	secret := bytes.Clone(r.n.inviteSecret)
	out, _ := r.run(func() { r.n.remove(them) })
	k := told(out)
	r.check(k[1] == nil && bytes.Equal(k[2], r.n.meshKey()), "the others learn the new key, the blocked person does not")
	r.check(r.n.settings["mesh:"+them] == "" && bytes.Equal(secret, r.n.inviteSecret), "theirs is forgotten; the invite stays")

	silent := func(what string, f func()) {
		t.Helper()
		out, _ := r.run(f)
		for id, key := range told(out) {
			if c := r.n.conns.get(connKey(uint64(id))); c == nil || c.fp == them {
				t.Errorf("%s: told %x", what, key)
			}
		}
	}
	hello := func(accepted bool) []byte {
		return reliable(tHello, "h", new(writer).flag(accepted).put(nil).put(random(16)).b)
	}
	silent("their greeting", func() { r.n.introduce(r.n.conns.get(connKey(1)), hello(true)) })
	r.check(r.n.settings["mesh:"+them] == "", "we do not learn theirs either")
	silent("a reconnect", func() { r.n.up(3, them, false, false, false) })
	silent("a new picture", func() {
		r.n.setFace(append([]byte("\xff\xd8"), make([]byte, 20)...))
	})
	silent("a group change", func() { r.n.publish(r.n.groups.get(gid)) })
	silent("blocking someone else", func() { r.n.remove(other) })
	r.reopen()
	r.join(them, 4)
	silent("after a restart", func() { r.n.greet(r.n.conns.get(connKey(4)), r.n.contacts.get(them)) })

	// The mesh does not look for them either.
	out, _ = r.run(func() { r.n.mesh = true; r.n.updateMesh() })
	for _, s := range out {
		if s.kind == 13 {
			p := &reader{s.rec}
			p.flag()
			for range p.i32() {
				p.get(64)
			}
			for range p.i32() {
				p.get(64)
				r.check(p.i32() == 0, "no key to look for")
			}
		}
	}
	// What they may still do is talk in the group, and nothing else.
	out, _ = r.handle(textRecord("m7", "direct"))
	r.check(!has(out, reliable(tAck, "m7", nil)) && len(r.n.history(them)) == 0, "no direct messages")
	r.handle(reliable(tMsg, "m8", new(writer).str(gid).i64(now()).str("in the group").b))
	r.check(len(r.n.history(gid)) > 0, "the group goes on")
	r.run(func() { r.n.handle(them, callSignal(tCallInvite, "c1", "")) })
	r.check(r.n.call == nil, "no direct calls")
	out, _ = r.run(func() { r.n.handle(them, reliable(tFaceAsk, "f", nil)) })
	r.check(len(out) == 0, "no picture")
	r.run(func() { r.n.remove(gid) })
	r.check(r.n.blocked[them], "still blocked without the group")
	r.run(func() { r.n.pending = nil; r.n.prune(); r.n.save() })
	r.check(!r.n.contacts.has(them), "and then gone")
}

func TestBlockWithFreshInvite(t *testing.T) {
	r := newRig(t)
	old := r.n.invite()
	r.api().call("remove", them, "fresh")
	r.check(r.n.invite() != old, "the invite changes when asked to")
}

// Being added to a group is an invitation until it is accepted.
func TestInvitations(t *testing.T) {
	r := newRig(t)
	stranger := strings.Repeat("e", 64)
	gid := newID("g")
	r.n.with(func() {
		g := &group{ID: gid, Name: "G", Admin: them, Version: 1, Members: []string{r.n.fp, them, stranger}}
		r.n.contacts.set(stranger, &contact{FP: stranger, Name: "E", Accepted: true})
		r.n.groups.set(gid, g)
		r.n.askFirst(g, them)
		r.n.save()
	})
	allowed := func(out []sent) (r []string) {
		for _, s := range out {
			if s.kind == 2 {
				p := &reader{s.rec}
				for range p.i32() {
					r = append(r, hex.EncodeToString(p.get(32)))
				}
			}
		}
		return
	}
	r.check(r.e.messages == 1 && r.n.unread[gid] == 1, "announced once")
	out, _ := r.run(r.n.updateAllowed)
	r.check(!contains(allowed(out), stranger) && contains(allowed(out), them), "strangers are not let in yet")
	photo := func(id string) []byte {
		w := new(writer).str(gid).i64(now()).str("")
		(&attachment{Kind: "image", Name: "p", Mime: "image/jpeg", Size: 5}).write(w)
		return reliable(tFile, id, w.b)
	}
	r.handle(photo("m1"))
	r.run(func() { r.n.handle(them, callSignal(tCallInvite, "c1", gid)) })
	h := r.n.history(gid)
	r.check(len(h) == 1 && !h[0].File.Wanted && r.n.call == nil && r.e.messages == 1 && r.n.unread[gid] == 1, "it does not ring, notify or fetch")
	r.check(answer(r.api().call("send", gid, "hi"))["error"] == "Join this group first.", "nor can we speak in it")
	r.run(func() { r.n.up(7, stranger, false, true, false) })
	r.check(r.n.conns.get(connKey(7)).guest, "a stranger from it is only a guest")
	out, _ = r.run(func() { r.n.join(gid) })
	r.check(!r.n.invited(gid) && contains(allowed(out), stranger) && !r.n.conns.get(connKey(7)).guest, "joining lets them in")
	r.run(func() { r.n.handle(stranger, photo("m2")) })
	r.handle(photo("m3"))
	h = r.n.history(gid)
	r.check(!h[1].File.Wanted && h[2].File.Wanted, "photos arrive by themselves only from people we know")
}

// Before 0.9.2 a blocked person in a shared group was told the new key. It changes once more, once.
func TestRotatedOnceForThoseWhoKnow(t *testing.T) {
	r := newRig(t)
	r.n.with(func() { r.n.blocked[them] = true; delete(r.n.settings, "mesh2"); r.n.save() })
	old := r.n.settings["mesh"]
	r.reopen()
	key := r.n.settings["mesh"]
	r.reopen()
	r.check(old != key && r.n.settings["mesh"] == key, "changed once")
	r.join(them, 5)
	r.join(other, 6)
	out, _ := r.run(func() {
		for _, c := range r.n.conns.all() {
			r.n.greet(c, r.n.contacts.get(c.fp))
		}
	})
	k := told(out)
	r.check(k[5] == nil && k[6] != nil, "and told only to the others")
}

// An older app sends no key, or we send none: both sides read it the same way.
func TestGreetingWithoutKey(t *testing.T) {
	r := newRig(t)
	r.n.with(func() { r.n.settings["mesh:"+them] = strings.Repeat("ab", 16); r.n.save() })
	for _, w := range []*writer{new(writer).flag(true), new(writer).flag(true).put(nil), new(writer).flag(true).put(nil).put(nil)} {
		if _, err := r.run(func() { r.n.introduce(r.n.conns.get(connKey(1)), reliable(tHello, "h", w.b)) }); err != nil {
			t.Fatal(err)
		}
	}
	r.check(r.n.settings["mesh:"+them] != "", "kept")
}

// ---- the list of identities ----

func idle(string) (io.ReadCloser, func(), error) { return nil, nil, errors.New("no Tor in this test") }

func openProfiles(t *testing.T, dir string, master []byte) (*profiles, error) {
	p := &profiles{dir: dir, master: master, events: &counting{}}
	p.tor = newTor(filepath.Join(dir, "tor"), "", idle)
	err := p.start()
	t.Cleanup(p.stop)
	return p, err
}

func attempt(f func()) (said string) {
	defer func() {
		if e, ok := recover().(failure); ok {
			said = string(e)
		}
	}()
	f()
	return
}

func names(p *profiles) (s string) {
	for _, x := range p.list {
		s += x.node.name + " "
	}
	return
}

func TestIdentities(t *testing.T) {
	dir, err := os.MkdirTemp("", "st") // short: Unix sockets have a limit
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	master := random(32)
	p, err := openProfiles(t, dir, master)
	if err != nil {
		t.Fatal(err)
	}
	p.cur.node.with(func() { p.cur.node.setName("One") })
	two := p.add("Two")
	block := filepath.Join(dir, "identities.txt.tmp")
	os.Mkdir(block, 0700)
	if s := attempt(func() { p.add("Three") }); s == "" || names(p) != "One Two " || p.cur != two {
		t.Error("adding without room", s, names(p))
	}
	if s := attempt(func() { p.erase(two.id) }); s == "" || names(p) != "One Two " || p.cur != two {
		t.Error("erasing without being able to note it", s, names(p))
	}
	if s := attempt(func() { p.switchTo(p.list[0].id) }); s == "" || p.cur != two {
		t.Error("switching", s)
	}
	os.Remove(block)
	p.stop()
	p, err = openProfiles(t, dir, master)
	if err != nil || names(p) != "One Two " {
		t.Fatal("after a restart", err, names(p))
	}
	// Interrupted after the index was written: finished at the next start.
	id := p.list[1].id
	p.stop()
	index := filepath.Join(dir, "identities.txt")
	one := p.list[0].id
	os.WriteFile(filepath.Join(dir, "erasing.txt"), []byte(id), 0600)
	os.WriteFile(index, []byte(one+"\n"+one), 0600)
	stray := filepath.Join(dir, "0badc0de")
	os.MkdirAll(stray, 0700)
	p, err = openProfiles(t, dir, master)
	if err != nil || names(p) != "One " {
		t.Fatal(err, names(p))
	}
	if _, err := os.Stat(filepath.Join(dir, id)); !os.IsNotExist(err) {
		t.Error("the removal was not finished")
	}
	if _, err := os.Stat(stray); err != nil {
		t.Error("something nobody asked to delete was deleted")
	}
	p.add("Two")
	p.stop()
	// Damaged or missing: rebuilt from what is there, and nothing is deleted.
	for _, bad := range []string{"", "x\ny", one, one + "\n" + one + "\n" + one, "../../etc\n../../etc"} {
		os.WriteFile(index, []byte(bad), 0600)
		q, err := openProfiles(t, dir, master)
		if err != nil || len(q.list) != 2 || !strings.Contains(names(q), "One ") || !strings.Contains(names(q), "Two ") {
			t.Errorf("index %q: %v %s", bad, err, names(q))
		}
		q.stop()
	}
	// A key or store that cannot be read stops the start instead of being replaced.
	store := filepath.Join(dir, one, "store.bin")
	good, _ := os.ReadFile(store)
	os.WriteFile(store, []byte("not a store at all, but long enough to try"), 0600)
	if _, err := openProfiles(t, dir, master); err == nil {
		t.Error("an unreadable store was accepted")
	}
	os.WriteFile(store, good, 0600)
	os.Rename(filepath.Join(dir, one, "key.bin"), filepath.Join(dir, one, "k"))
	if _, err := openProfiles(t, dir, master); err == nil {
		t.Error("a missing key was replaced")
	}
	os.Rename(filepath.Join(dir, one, "k"), filepath.Join(dir, one, "key.bin"))
	q, err := openProfiles(t, dir, master)
	if err != nil || len(q.list) != 2 {
		t.Error("all is well again", err)
	}
	if s := attempt(func() { q.erase(q.list[0].id) }); s != "" || len(q.list) != 1 {
		t.Error("erase", s)
	}
}

// Fresh keys about every hour, but never in the middle of a call. If a connection does not close, it is asked again.
func TestHourlyReconnect(t *testing.T) {
	r := newRig(t)
	c := r.n.conns.get(connKey(1))
	c.outgoing = true
	closed := func() (n int) {
		out, _ := r.run(r.n.tick)
		for _, s := range out {
			if s.kind == 5 {
				n++
			}
		}
		return
	}
	c.born = now() - rekeyMs + 5000
	r.check(closed() == 0, "not before its time")
	r.run(func() { r.n.newCall("c1", them); r.n.connected(); r.n.call.joined = []string{them} })
	c.born = now() - rekeyMs - 60000
	r.check(closed() == 0, "a call that goes past the hour keeps its connection")
	r.run(r.n.hangUp)
	r.check(closed() == 1, "and once it is over, a new one takes its place")
	r.check(closed() == 1, "asked again as long as it is still there")
	r.run(func() { r.n.newCall("c2", them); r.n.connected(); r.n.call.joined = []string{them} })
	r.n.down(1)
	r.check(r.n.call != nil, "a call that begins just then survives the change")
	c.outgoing, c.born = false, 0
	r.join(them, 2)
	r.check(closed() == 0, "the other side's connections are for them to renew")
}
