package core

import (
	"encoding/hex"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
)

type crowd struct {
	t     *testing.T
	nodes []*Node
	by    map[string]*Node
	rng   *rand.Rand
	seed  uint64
}

func newCrowd(t *testing.T, size int, seed uint64) *crowd {
	c := &crowd{t: t, by: map[string]*Node{}, rng: rand.New(rand.NewPCG(seed, 1)), seed: seed}
	for i := range size {
		d, err := openDisk(random(32), t.TempDir(), "12345678")
		if err != nil {
			t.Fatal(err)
		}
		n := newNode(d, &counting{}, nil)
		n.name, n.onion = fmt.Sprint("n", i), strings.Repeat("abcdefghijklmnopqrstuvwxyz234567"[i%32:i%32+1], 56)+".onion"
		c.nodes, c.by[n.fp] = append(c.nodes, n), n
	}
	for _, n := range c.nodes {
		for _, m := range c.nodes {
			if m != n {
				n.contacts.set(m.fp, &contact{FP: m.fp, Key: m.vault.publicKey(), Name: m.name, Onion: m.onion, Direct: true, Accepted: true})
			}
		}
	}
	return c
}

// step delivers one waiting record, any of them. It says whether there was one.
func (c *crowd) step() bool {
	start := c.rng.IntN(len(c.nodes))
	for i := range c.nodes {
		n := c.nodes[(start+i)%len(c.nodes)]
		if len(n.pending) == 0 {
			continue
		}
		p := n.pending[c.rng.IntN(len(n.pending))]
		to, r := c.by[p.Peer], &reader{p.Record}
		kind, id := r.u8(), r.str(64)
		from, ack := to.contacts.get(n.fp), true
		must(to.with(func() {
			switch kind {
			case tGroup:
				_, left := to.leftGroups[id]
				ack = left || to.acceptGroup(from, id, r)
			case tGroupSet:
				ack = to.acceptGroupSet(from, r)
			case tGroupLeft:
				to.goodbye(from, r)
			}
			delete(to.settings, "ask:"+id)
		}))
		if ack {
			n.pending = filter(n.pending, func(x *pending) bool { return x != p })
		}
		return true
	}
	return false
}

func (c *crowd) settle() {
	for range 60000 {
		if !c.step() {
			return
		}
	}
	for _, n := range c.nodes {
		for _, p := range n.pending[:min(3, len(n.pending))] {
			c.t.Log(n.name, "still owes", c.by[p.Peer].name, "kind", p.Record[0])
		}
	}
	c.t.Fatal("never settles: seed", c.seed)
}

func (c *crowd) names(fps []string) string {
	var l []string
	for _, f := range fps {
		l = append(l, c.by[f].name)
	}
	slices.Sort(l)
	return strings.Join(l, " ")
}

// everyone who thinks they are in the group has to agree on who else is, and on who may change it.
func (c *crowd) agree(id string) {
	c.t.Helper()
	want, in := "", 0
	for _, n := range c.nodes {
		g := n.groups.get(id)
		if g == nil || g.Out {
			continue
		}
		in++
		var admins []string
		for _, f := range g.Members {
			if g.admin(f) {
				admins = append(admins, f)
			}
		}
		if got := fmt.Sprintf("%s | %s | owner %s", c.names(g.Members), c.names(admins), c.by[g.Admin].name); want == "" {
			want = got
		} else if got != want {
			c.t.Fatalf("%s sees %s\nothers see %s", n.name, got, want)
		}
	}
	if members, _, _ := strings.Cut(want, " |"); in != len(strings.Fields(members)) {
		c.t.Fatalf("%d think they are in it, and it has %s", in, want)
	}
}

func try(n *Node, f func()) (problem string) {
	defer func() {
		if e, ok := recover().(failure); ok {
			problem = string(e)
		}
	}()
	must(n.with(f))
	return
}

// Admins act at the same moment, news arrives in any order, and still everyone ends up with the same group.
func TestGroupsAgree(t *testing.T) {
	for seed := range uint64(400) {
		c := newCrowd(t, 9, seed)
		var g *group
		must(c.nodes[0].with(func() {
			g = c.nodes[0].createGroup("Crew", []string{c.nodes[1].fp, c.nodes[2].fp, c.nodes[3].fp, c.nodes[4].fp})
		}))
		id := g.ID
		for i := range 1 + c.rng.IntN(3) { // several admins from the start
			must(c.nodes[0].with(func() { c.nodes[0].setAdmin(id, c.nodes[i+1].fp, true) }))
		}
		c.settle()
		for range 1 + c.rng.IntN(12) {
			n := c.nodes[c.rng.IntN(len(c.nodes))]
			g := n.groups.get(id)
			if g == nil || !g.admin(n.fp) && c.rng.IntN(5) > 0 {
				continue
			}
			for range max(0, c.rng.IntN(40)-25) {
				c.step()
			}
			if g == nil || g.Out || n.groups.get(id) == nil {
				continue
			}
			x := c.nodes[c.rng.IntN(len(c.nodes))]
			try(n, func() {
				switch c.rng.IntN(9) {
				case 0, 1, 2:
					n.addToGroup(id, []string{x.fp})
				case 3, 4:
					n.removeFromGroup(id, x.fp)
				case 5, 6:
					n.setAdmin(id, x.fp, true)
				case 7:
					n.setAdmin(id, x.fp, false)
				case 8:
					if c.rng.IntN(3) == 0 {
						n.makeOwner(id, x.fp)
					} else if c.rng.IntN(3) == 0 {
						n.leaveGroup(g)
					}
				}
			})
		}
		c.settle()
		t.Run(fmt.Sprint("seed", seed), func(t *testing.T) { c.t = t; c.agree(id) })
		if t.Failed() && false {
			return
		}
	}
}

func TestGroupRights(t *testing.T) {
	c := newCrowd(t, 6, 1)
	a, b, d, e := c.nodes[0], c.nodes[1], c.nodes[2], c.nodes[3]
	var id string
	must(a.with(func() { id = a.createGroup("Crew", []string{b.fp, d.fp}).ID }))
	c.settle()
	if try(b, func() { b.addToGroup(id, []string{e.fp}) }) == "" {
		t.Error("an ordinary member added someone")
	}
	must(a.with(func() { a.setAdmin(id, b.fp, true) }))
	c.settle()
	if p := try(b, func() { b.addToGroup(id, []string{e.fp}) }); p != "" {
		t.Error("an admin could not add someone:", p)
	}
	for _, f := range []func(){func() { b.removeFromGroup(id, a.fp) }, func() { b.setAdmin(id, d.fp, true) }, func() { b.makeOwner(id, b.fp) }} {
		if try(b, f) == "" {
			t.Error("an admin did what only the owner may")
		}
	}
	c.settle()
	c.agree(id)
	// A changed copy of the app does it all the same. Nobody believes it.
	g := b.groups.get(id)
	b.decide(g, b.fp, nil)
	g.Members = without(g.Members, a.fp)
	g.mark(a.fp, g.Version+1)
	b.publish(g)
	for range 200 {
		c.step()
	}
	for _, n := range []*Node{a, d, e} {
		if g := n.groups.get(id); g.Admin != a.fp || !g.has(a.fp) {
			t.Error(n.name, "believed someone who made themselves the owner")
		}
	}
	// Nor an ordinary member.
	b.pending = nil
	g = d.groups.get(id)
	g.Members = without(g.Members, e.fp)
	g.mark(e.fp, g.Version+1)
	d.publish(g)
	for range 200 {
		c.step()
	}
	if !a.groups.get(id).has(e.fp) || !e.groups.get(id).has(e.fp) || e.groups.get(id).Out {
		t.Error("an ordinary member removed someone")
	}
}

func TestGroupOfHundred(t *testing.T) {
	c := newCrowd(t, 102, 7)
	a := c.nodes[0]
	var id string
	var fps []string
	for _, n := range c.nodes[1:51] {
		fps = append(fps, n.fp)
	}
	must(a.with(func() { id = a.createGroup("Everyone", fps).ID }))
	c.settle()
	fps = nil
	for _, n := range c.nodes[51:100] {
		fps = append(fps, n.fp)
	}
	must(a.with(func() { a.setAdmin(id, c.nodes[1].fp, true); a.addToGroup(id, fps) }))
	for _, p := range a.pending {
		if len(p.Record) > 100<<10 {
			t.Fatal("a list too big to send:", len(p.Record))
		}
	}
	c.settle()
	c.agree(id)
	if n := len(a.groups.get(id).Members); n != 100 {
		t.Fatal("expected 100 people, not", n)
	}
	b := c.nodes[1]
	if p := try(b, func() { b.addToGroup(id, []string{c.nodes[100].fp}) }); !strings.Contains(p, "100") {
		t.Error("a hundred and first person got in:", p)
	}
	must(b.with(func() { b.post(id, "hello all", nil) }))
	if len(b.pending) != 99 {
		t.Error("a message goes to", len(b.pending))
	}
}

// What a 0.9 owner sends has no marks and no other admins.
func TestGroupFromBefore(t *testing.T) {
	c := newCrowd(t, 5, 3)
	a, b := c.nodes[0], c.nodes[1]
	var id string
	must(a.with(func() { id = a.createGroup("Crew", []string{b.fp, c.nodes[2].fp}).ID }))
	c.settle()
	g := &group{ID: id, Name: "Crew", Admin: a.fp, Members: []string{a.fp, b.fp, c.nodes[3].fp}}
	w := new(writer).str(id).i32(2).str("Crew").str(a.fp)
	a.writeMembers(w, g)
	ok := false
	must(b.with(func() { ok = b.acceptGroupSet(b.contacts.get(a.fp), &reader{w.b}) }))
	if x := b.groups.get(id); !ok || c.names(x.Members) != "n0 n1 n3" || x.Version != 2 {
		t.Error("the old list was not taken over", ok, c.names(x.Members))
	}
}

// The Java core signs the same bytes: see test/GroupsTest.java.
func TestDecisionText(t *testing.T) {
	d := &decision{Version: 7, Owner: "abc", Admins: []string{"d", "ef"}}
	if got := hex.EncodeToString(d.digest("g1")); got != "1e7084391ebfdf336182e07d3f6d88dd74bf03450b451c055c1cae8142624378" {
		t.Error(got)
	}
}
