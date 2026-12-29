package core

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/sha256"
	"crypto/x509"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

var groupID = regexp.MustCompile(`^g[0-9a-f]{32}$`)

func (n *Node) createGroup(name string, fps []string) *group {
	if n.onion == "" {
		fail("Still getting an address from Tor. Try again in a moment.")
	}
	g := &group{ID: newID("g"), Name: clip(name, 40), Admin: n.fp, Version: 1, Members: []string{n.fp}}
	for _, f := range fps {
		if n.contacts.has(f) && !g.has(f) {
			g.Members = append(g.Members, f)
		}
	}
	if len(g.Members) > maxMembers {
		fail("Groups are limited to " + strconv.Itoa(maxMembers))
	}
	n.groups.set(g.ID, g)
	w := new(writer).str(g.Name)
	n.writeMembers(w, g)
	for _, f := range without(g.Members, n.fp) {
		n.sendReliable(f, g.ID, tGroup, w.b)
	}
	n.save()
	n.changed()
	return g
}

func (n *Node) self() *contact {
	return &contact{FP: n.fp, Key: n.vault.publicKey(), Name: n.name, Onion: n.onion}
}

func (n *Node) writeMembers(w *writer, g *group) {
	w.i32(len(g.Members))
	for _, f := range g.Members {
		c := n.contacts.get(f)
		if f == n.fp {
			c = n.self()
		}
		w.put(c.Key).str(c.Name).str(c.Onion)
	}
}

// readMembers returns nil if the list is not a proper one.
func readMembers(r *reader) *ordered[*contact] {
	count := r.i32()
	if count < 1 || count > maxMembers+50 { // two admins can add people at the same moment
		return nil
	}
	l := &ordered[*contact]{}
	for range count {
		c := &contact{Key: r.get(200), Name: clip(r.str(256), 40), Onion: r.str(100), Accepted: true}
		c.FP = fingerprintOf(c.Key)
		if !validKey(c.Key) || !onionName.MatchString(c.Onion) || l.has(c.FP) {
			return nil
		}
		l.set(c.FP, c)
	}
	return l
}

func (n *Node) meet(l *ordered[*contact]) {
	for _, c := range l.all() {
		if c.FP != n.fp && !n.contacts.has(c.FP) {
			n.contacts.set(c.FP, c)
		}
	}
}

// acceptGroup: only a direct contact can put us in a group.
func (n *Node) acceptGroup(from *contact, id string, r *reader) bool {
	if !from.Direct || !groupID.MatchString(id) {
		return false
	}
	if n.groups.has(id) {
		return true // later news got here first
	}
	name := clip(r.str(256), 40)
	l := readMembers(r)
	if l == nil || l.len() < 2 || !l.has(n.fp) || !l.has(from.FP) {
		return false
	}
	n.meet(l)
	g := &group{ID: id, Name: name, Admin: from.FP, Version: 1, Members: append([]string(nil), l.keys...)}
	n.groups.set(id, g)
	n.askFirst(g, from.FP)
	n.save()
	n.updateAllowed()
	return true
}

// ---- being asked ----
// Someone we know can put us in a group, but until we have said yes it is only an invitation: it does not ring, remind or
// notify, fetches nothing, and we neither call nor answer the people in it whom we do not know ourselves.

func (n *Node) invited(gid string) bool { return n.settings["ask:"+gid] != "" }

func (n *Node) askFirst(g *group, by string) {
	n.settings["ask:"+g.ID] = by
	n.unread[g.ID] = 1
	n.announceNews(n.events.message)
}

func (n *Node) mustJoin(chat string) {
	if n.invited(chat) {
		fail("Join this group first.")
	}
}

func (n *Node) join(gid string) {
	if !n.invited(gid) {
		return
	}
	var fresh []*contact
	for _, f := range n.peers(gid) {
		if c := n.contacts.get(f); c != nil && !n.reachable(c) {
			fresh = append(fresh, c)
		}
	}
	delete(n.settings, "ask:"+gid)
	delete(n.unread, gid)
	n.save()
	n.updateAllowed()
	for _, c := range fresh {
		n.admit(c)
	}
	n.changed()
}

// reachable: whether we call them and let them in. People we know, those in a group we joined, and whoever is still owed
// the news that we left one.
func (n *Node) reachable(c *contact) bool {
	if c.Direct {
		return true
	}
	for _, g := range n.groups.all() {
		if !g.Out && !n.invited(g.ID) && g.has(c.FP) {
			return true
		}
	}
	for _, p := range n.pending {
		if p.Peer == c.FP && strings.HasPrefix(p.ID, "u") {
			return true
		}
	}
	return false
}

func (n *Node) note(chat, text string) {
	n.addMessage(&message{ID: newID("n"), Chat: chat, Text: text, Time: now(), Note: true})
}

// ---- who is in it ----
// The owner says who the admins are, and every admin can add and remove people. Each change to a person carries a version
// above all that its author knew of, and of two changes to the same person the later one counts. So lists are merged, not
// replaced: admins who act at the same moment do not undo each other, and everyone ends up with the same people in
// whatever order the news arrives.

const maxGone = 200 // how many of those who went we remember, so that an older list does not bring them back

// publish sends our list to everyone in it, and to others it concerns. Changes are marked with g.Version+1 beforehand.
func (n *Node) publish(g *group, others ...string) {
	g.Version++
	n.sendGroup(g, append(without(g.Members, n.fp), filter(others, func(f string) bool { return !g.has(f) })...)...)
}

func (n *Node) sendGroup(g *group, to ...string) {
	w := new(writer).str(g.ID).i32(g.Version).str(g.Name).str(g.Admin)
	n.writeMembers(w, g)
	g.tidy()
	w.i32(len(g.Proof))
	for _, d := range g.Proof {
		d.write(w)
	}
	w.i32(len(g.Marks))
	for f, v := range g.Marks {
		w.str(f).i32(v)
	}
	w.i32(len(g.Byes))
	for _, b := range g.Byes {
		b.write(w)
	}
	for _, f := range to {
		if n.contacts.has(f) {
			n.sendReliable(f, newID("u"), tGroupSet, w.b)
		}
	}
}

// decision is an owner saying who the owner and the admins are from now on. It is signed with their identity key, so it can
// reach people through anyone, and nobody else can make one up.
type decision struct {
	Version  int
	Owner    string
	Admins   []string
	Key, Sig []byte // of whoever was the owner before
}

// bye is someone saying that they left, as of the version they knew. Signed for the same reason.
type bye struct {
	Version  int
	Key, Sig []byte
}

const maxByes = 30

func (b *bye) write(w *writer) { w.i32(b.Version).put(b.Key).put(b.Sig) }
func readBye(r *reader) *bye   { return &bye{r.i32(), r.get(200), r.get(200)} }

func (b *bye) digest(gid string) []byte {
	h := sha256.Sum256(new(writer).str("strata group goodbye").str(gid).i32(b.Version).b)
	return h[:]
}

func signedBy(key, digest, sig []byte) bool {
	k, err := x509.ParsePKIXPublicKey(key)
	e, ok := k.(*ecdsa.PublicKey)
	return err == nil && ok && e.Curve == elliptic.P256() && ecdsa.VerifyASN1(e, digest, sig)
}

const maxDecisions = 60

func (d *decision) write(w *writer) {
	w.i32(d.Version).str(d.Owner).i32(len(d.Admins))
	for _, f := range d.Admins {
		w.str(f)
	}
	w.put(d.Key).put(d.Sig)
}

func readDecision(r *reader) *decision {
	d := &decision{Version: r.i32(), Owner: r.str(64)}
	for range max(0, min(r.i32(), maxMembers+50)) {
		d.Admins = append(d.Admins, r.str(64))
	}
	d.Key, d.Sig = r.get(200), r.get(200)
	return d
}

func (d *decision) digest(gid string) []byte {
	w := new(writer).str("strata group decision").str(gid).i32(d.Version).str(d.Owner).i32(len(d.Admins))
	for _, f := range d.Admins {
		w.str(f)
	}
	h := sha256.Sum256(w.b)
	return h[:]
}

// decide makes and signs one. Only the owner's own device can.
func (n *Node) decide(g *group, owner string, admins []string) {
	d := &decision{Version: g.Version + 1, Owner: owner, Admins: admins, Key: n.vault.publicKey()}
	sig, err := n.vault.sign(d.digest(g.ID))
	if err != nil {
		fail("That did not work. Try again.")
	}
	d.Sig = sig
	g.take(d)
}

func (g *group) take(d *decision) {
	// Of those that left the owner as it was, only the last is needed to follow the chain.
	if k := len(g.Proof); k > 0 && fingerprintOf(g.Proof[k-1].Key) == g.Proof[k-1].Owner {
		g.Proof = g.Proof[:k-1]
	}
	g.Proof = append(g.Proof, d)
	if len(g.Proof) > maxDecisions {
		g.Proof = g.Proof[1:]
	}
	g.Admin, g.Admins, g.Roles = d.Owner, d.Admins, d.Version
}

// follow goes from the owner we know, by what each of them signed, to the present one. It stops at anything that does not fit.
func (g *group) follow(chain []*decision) (news bool) {
	for _, d := range chain {
		if d.Version <= g.Roles {
			continue
		}
		if fingerprintOf(d.Key) != g.Admin || !signedBy(d.Key, d.digest(g.ID), d.Sig) {
			return
		}
		g.take(d)
		g.Version = max(g.Version, d.Version)
		news = true
	}
	return
}

func (g *group) tidy() {
	var gone []string
	for f := range g.Marks {
		if !g.has(f) {
			gone = append(gone, f)
		}
	}
	slices.SortFunc(gone, func(a, b string) int { return g.Marks[a] - g.Marks[b] })
	for len(gone) > maxGone {
		delete(g.Marks, gone[0])
		gone = gone[1:]
	}
}

func (n *Node) mine(id string) *group {
	g := n.groups.get(id)
	if g == nil || g.Out || !g.admin(n.fp) {
		fail("Only the group's admins can do that.")
	}
	return g
}

func (n *Node) owned(id string) *group {
	g := n.mine(id)
	if g.Admin != n.fp {
		fail("Only the group's owner can do that.")
	}
	return g
}

// addToGroup: new people see what is said from now on.
func (n *Node) addToGroup(id string, fps []string) {
	g := n.mine(id)
	if n.onion == "" {
		fail("Still connecting. Try again in a moment.")
	}
	var added []string
	for _, f := range fps {
		if c := n.contacts.get(f); c != nil && c.Direct && c.Accepted && !g.has(f) && !contains(added, f) {
			added = append(added, f)
		}
	}
	if len(added) == 0 {
		return
	}
	if len(g.Members)+len(added) > maxMembers {
		fail("A group can have " + strconv.Itoa(maxMembers) + " people at most.")
	}
	g.Members = append(g.Members, added...)
	for _, f := range added {
		g.mark(f, g.Version+1)
		n.note(id, "You added "+n.title(f))
	}
	n.publish(g)
	for _, f := range added {
		n.relayPlans(g, f)
	}
	n.save()
	n.changed()
}

func (n *Node) removeFromGroup(id, fp string) {
	g := n.mine(id)
	if fp == n.fp || !g.has(fp) {
		return
	}
	if g.admin(fp) && g.Admin != n.fp {
		fail("Only the group's owner can remove another admin.")
	}
	n.note(id, "You removed "+n.title(fp))
	n.dropMember(g, fp)
	g.mark(fp, g.Version+1)
	if contains(g.Admins, fp) {
		n.decide(g, n.fp, without(g.Admins, fp))
	}
	n.publish(g, fp)
	n.save()
	n.changed()
	n.later(n.events.callChanged)
}

// setAdmin makes someone an admin as well, or an ordinary member again.
func (n *Node) setAdmin(id, fp string, yes bool) {
	g := n.owned(id)
	if fp == n.fp || !g.has(fp) || contains(g.Admins, fp) == yes {
		return
	}
	admins := without(g.Admins, fp)
	if yes {
		admins = append(admins, fp)
	}
	n.decide(g, n.fp, admins)
	n.note(id, n.title(fp)+pick(yes, " is now an admin", " is no longer an admin"))
	n.publish(g)
	if !yes { // their own tasks are refused from now on, so whatever they had not got round to delivering comes from us
		for _, f := range without(g.Members, n.fp) {
			n.relayPlans(g, f)
		}
	}
	n.save()
	n.changed()
}

// makeOwner hands the group over. We stay an admin.
func (n *Node) makeOwner(id, fp string) {
	g := n.owned(id)
	if fp == n.fp || !g.has(fp) {
		return
	}
	n.decide(g, fp, append(without(g.Admins, fp), n.fp))
	n.note(id, n.title(fp)+" is now the owner")
	n.publish(g)
	n.save()
	n.changed()
}

// dropMember takes someone out of our copy: nothing more goes to them, and if they are in its call they drop out.
func (n *Node) dropMember(g *group, fp string) {
	g.Members = without(g.Members, fp)
	ids := map[string]bool{}
	for _, m := range n.messages {
		if m.Chat != g.ID {
			continue
		}
		ids[m.ID] = true
		m.Waiting = without(m.Waiting, fp)
		if m.File != nil {
			m.File.Missing = without(m.File.Missing, fp)
		}
	}
	n.pending = filter(n.pending, func(p *pending) bool {
		w := n.plans.get(planID(p.ID))
		return p.Peer != fp || !ids[p.ID] && (w == nil || w.Chat != g.ID)
	})
	if n.call != nil && n.call.chat == g.ID && contains(n.call.joined, fp) {
		n.leftCall(fp)
	}
}

// leaveGroup: an owner who leaves passes that on, to an admin if there is one, or else to whoever has been there longest.
func (n *Node) leaveGroup(g *group) {
	if !g.Out && len(g.Members) > 1 {
		owner := g.Admin == n.fp
		g.Members = without(g.Members, n.fp)
		b := &bye{Version: g.Version, Key: n.vault.publicKey()}
		b.Sig, _ = n.vault.sign(b.digest(g.ID))
		w := new(writer).str(g.ID)
		b.write(w)
		body := w.b
		// The owner has to hear it for certain, and passes it on. The rest are told if they are connected: once they know it
		// from the owner they no longer let us in, so a goodbye still waiting for them would wait for ever.
		for _, f := range g.Members {
			if f == g.Admin {
				n.sendReliable(f, newID("u"), tGroupLeft, body)
			} else {
				n.reply(f, reliable(tGroupLeft, "u", body))
			}
		}
		if owner { // after the goodbye, so it reads in that order
			n.resign(g)
		}
	}
	n.groups.del(g.ID)
	delete(n.settings, "ask:"+g.ID)
	n.leftGroups[g.ID] = g.Version
}

// heir is who becomes the owner when the owner has gone.
func (g *group) heir() string {
	for _, f := range g.Admins {
		if g.has(f) {
			return f
		}
	}
	return g.Members[0]
}

// resign: we are the owner and not in it any more.
func (n *Node) resign(g *group) {
	heir := g.heir()
	n.decide(g, heir, without(g.Admins, heir))
	g.mark(n.fp, g.Version+1)
	n.publish(g)
	n.settings["resigned:"+g.ID] = strconv.Itoa(g.Version)
}

// goodbye: someone left by themselves.
func (n *Node) goodbye(from *contact, r *reader) {
	g := n.groups.get(r.str(64))
	if g == nil || g.Out || !g.has(from.FP) {
		return
	}
	b := &bye{Version: g.Version, Key: from.Key}
	if len(r.b) > 0 { // nothing more before 0.10
		b = readBye(r)
		if fingerprintOf(b.Key) != from.FP {
			return
		}
	}
	if !n.gone(g, from.FP, b) {
		return
	}
	if g.Admin == n.fp {
		n.publish(g) // so that nobody puts them back from an older list
	} else if len(b.Sig) > 0 {
		n.sendGroup(g, g.Admin) // they may have thought that we are the owner
	}
	n.pruneSoon()
	n.save()
	n.later(n.events.callChanged)
}

// gone takes someone out who has said that they left. It returns false if that is not so, or no news.
func (n *Node) gone(g *group, fp string, b *bye) bool {
	at := b.Version + 1
	if !g.has(fp) || fp == n.fp || at <= g.Marks[fp] || at > g.Version+maxLeap || len(b.Sig) > 0 && !signedBy(b.Key, b.digest(g.ID), b.Sig) {
		return false // or they have been added back since
	}
	n.note(g.ID, n.title(fp)+" left")
	wasAdmin := contains(g.Admins, fp)
	n.dropMember(g, fp)
	g.mark(fp, at)
	g.Version = max(g.Version, at)
	if len(b.Sig) > 0 {
		if g.Byes = append(g.Byes, b); len(g.Byes) > maxByes {
			g.Byes = g.Byes[1:]
		}
	}
	if wasAdmin && g.Admin == n.fp {
		n.decide(g, n.fp, without(g.Admins, fp))
		for _, f := range without(g.Members, n.fp) {
			n.relayPlans(g, f)
		}
	}
	return true
}

const maxLeap = 1 << 20 // no honest version is this far ahead of ours

// groupNews is a list as it arrived.
type groupNews struct {
	id, name, owner string
	version         int
	people          *ordered[*contact]
	chain           []*decision
	admins          []string // by the last of them
	marks           map[string]int
	byes            []*bye
	old             bool // from before 0.10: only the owner sends one, and it is the whole truth
}

func (s *groupNews) roles() int {
	if len(s.chain) == 0 {
		return 0
	}
	return s.chain[len(s.chain)-1].Version
}

func readGroup(r *reader) *groupNews {
	s := &groupNews{id: r.str(64), version: r.i32(), name: clip(r.str(256), 40), owner: r.str(64), marks: map[string]int{}}
	if s.people = readMembers(r); s.people == nil || !groupID.MatchString(s.id) || s.version < 0 || s.version > 1<<30 {
		return nil
	}
	if s.old = len(r.b) == 0; s.old {
		return s
	}
	count := r.i32()
	if count < 0 || count > maxDecisions {
		return nil
	}
	for range count {
		d := readDecision(r)
		s.chain, s.admins = append(s.chain, d), d.Admins
		if s.owner = d.Owner; d.Version > s.version || !validKey(d.Key) {
			return nil
		}
	}
	if count = r.i32(); count < 0 || count > maxMembers+50+maxGone {
		return nil
	}
	for range count {
		f := r.str(64)
		if s.marks[f] = r.i32(); s.marks[f] < 0 || s.marks[f] > s.version {
			return nil
		}
	}
	if count = r.i32(); count < 0 || count > maxByes {
		return nil
	}
	for range count {
		s.byes = append(s.byes, readBye(r))
	}
	return s
}

// acceptGroupSet returns whether to confirm it; without that it is sent again, for when other news has to come first.
func (n *Node) acceptGroupSet(sender *contact, r *reader) bool {
	s := readGroup(r)
	if s == nil {
		return false
	}
	here, claims := s.people.has(n.fp), s.owner == sender.FP || contains(s.admins, sender.FP)
	if k := len(s.chain); k > 0 && fingerprintOf(s.chain[k-1].Key) == sender.FP {
		claims = true // an owner's last word as they hand it over and leave
	}
	g := n.groups.get(s.id)
	who := n.title(sender.FP)
	if g == nil || g.Out {
		// Only what was decided about us since we went counts. The list itself may be newer, from someone yet to hear it.
		left, went := n.leftGroups[s.id]
		if g != nil {
			left, went = g.Version, true
			if v, ok := g.Marks[n.fp]; ok && !s.old {
				left = v
			}
		}
		if v := s.marks[n.fp]; !here && g == nil && sender.Direct && v > left {
			n.leftGroups[s.id] = v // we were taken out before we had even heard that someone put us in
			n.save()
		}
		if !here || went && s.owner == n.fp && !s.old && g == nil && s.marks[n.fp] <= left {
			// They made us the owner while we were leaving. But never hand the same group over twice, or it would split.
			if done, _ := strconv.Atoi(n.settings["resigned:"+s.id]); here && s.version <= left+maxLeap && s.roles() > done {
				g = &group{ID: s.id, Name: s.name, Admin: n.fp, Version: s.version, Members: without(s.people.keys, n.fp), Admins: s.admins, Roles: s.roles(), Proof: s.chain, Marks: s.marks}
				if len(g.Members) > 0 {
					n.meet(s.people)
					n.resign(g)
					n.leftGroups[g.ID] = g.Version
					n.save()
					n.updateAllowed()
				}
			}
			return true
		}
		if here && g != nil && !s.old && g.Admin != n.fp && g.follow(s.chain) && g.Admin == n.fp { // or while someone else was removing us
			n.meet(s.people)
			g.Out, g.Name, g.Members, g.Marks, g.Version = false, s.name, append([]string(nil), s.people.keys...), s.marks, max(g.Version, s.version)
			g.mark(n.fp, g.Version+1)
			n.note(g.ID, "You are now the owner")
			n.publish(g)
			n.save()
			n.updateAllowed()
			return true
		}
		if went && pickInt(s.old, s.version, s.marks[n.fp]) <= left {
			return true
		}
		// Only someone we know ourselves can put us in a group.
		if !claims {
			return true
		}
		if !sender.Direct {
			return false
		}
		delete(n.leftGroups, s.id)
		n.meet(s.people)
		n.groups.set(s.id, &group{ID: s.id, Name: s.name, Admin: s.owner, Version: s.version, Members: append([]string(nil), s.people.keys...),
			Admins: s.admins, Roles: s.roles(), Proof: s.chain, Marks: s.marks, Byes: s.byes})
		n.note(s.id, who+" added you")
		n.askFirst(n.groups.get(s.id), sender.FP)
	} else if done := n.merge(g, s, sender, who); done != nil {
		return *done
	}
	n.pruneSoon()
	n.save()
	n.updateAllowed()
	return true
}

func verdict(yes bool) *bool { return &yes }

// merge takes in what an admin's list knows and ours does not. It returns an answer if there was nothing to take.
func (n *Node) merge(g *group, s *groupNews, sender *contact, who string) *bool {
	if s.version > g.Version+maxLeap || s.old && s.version <= g.Version {
		return verdict(true)
	}
	was, wasBoss := *g, g.Admin == sender.FP
	if s.old && wasBoss && s.owner != g.Admin { // from before decisions were signed, but from the owner's own mouth
		g.Admin, g.Admins = s.owner, nil
		n.tellRoles(&was, g, s)
	} else if g.follow(s.chain) {
		n.tellRoles(&was, g, s)
	}
	boss := wasBoss || g.Admin == sender.FP
	if k := len(s.chain); k > 0 && s.chain[k-1].Version == s.version && s.version == g.Roles && fingerprintOf(s.chain[k-1].Key) == sender.FP {
		boss = true // what an owner sends along with handing it over is still theirs to say
	}
	left := false
	for _, b := range s.byes {
		if len(b.Sig) > 0 && n.gone(g, fingerprintOf(b.Key), b) {
			left = true
		}
	}
	if left && g.Admin == n.fp {
		n.publish(g)
	}
	// What an admin did before leaving counts, though the goodbye got here first.
	parting := contains(g.Admins, sender.FP) && !g.has(sender.FP) && s.version < g.Marks[sender.FP]
	if !boss && !g.admin(sender.FP) && !parting {
		if g.Admin != n.fp {
			// Perhaps they were one when they made this change, and have stopped since. The owner knows, and answers.
			if g.differs(s) {
				n.sendGroup(g, g.Admin)
			}
			n.save()
			return verdict(true)
		}
		// They were an admin until we said otherwise, and may have changed something without knowing. Others may have
		// believed them, so say it once more, with a version above theirs.
		again := false
		for f, v := range s.marks {
			if v > 0 && v >= g.Marks[f] && s.people.has(f) != g.has(f) {
				again = true
				g.mark(f, max(s.version, g.Version)+1)
			}
		}
		if again {
			g.Version = max(s.version, g.Version)
			n.meet(s.people) // for as long as it takes to tell them
			n.publish(g, append(without(s.people.keys, n.fp), sender.FP)...)
			n.save()
		} else if g.differs(s) {
			n.sendGroup(g, sender.FP)
			n.save()
		}
		return verdict(true)
	}
	if s.old { // the whole truth, from someone who knows no marks
		for _, f := range s.people.keys {
			if !g.has(f) {
				s.marks[f] = s.version
			}
		}
		for _, f := range g.Members {
			if !s.people.has(f) {
				s.marks[f] = s.version
			}
		}
	}
	var came []string
	insist := false
	news := false // whether we know something they do not
	for f, v := range g.Marks {
		news = news || v > s.marks[f]
	}
	everyone := append(append([]string(nil), g.Members...), without(s.people.keys, "")...)
	for f := range s.marks {
		everyone = append(everyone, f)
	}
	for _, f := range everyone {
		v, mine, was, is := s.marks[f], g.Marks[f], g.has(f), s.people.has(f)
		// Of two changes with the same version, going wins. With none at all it is from before 0.10, which only the owner knows.
		if v < mine || v == mine && (was == is || is && v > 0 || v == 0 && !boss) {
			continue
		}
		if was && !is && !boss && f != sender.FP && g.admin(f) {
			insist = insist || g.Admin == n.fp
			if g.Admin == n.fp {
				g.mark(f, max(g.Version, s.version)+1)
			}
			continue // only the owner can do that, and if that is us we say so
		}
		g.mark(f, v)
		switch {
		case is && !was:
			came = append(came, f)
			g.Members = append(g.Members, f)
			if f != n.fp {
				n.note(g.ID, who+" added "+s.people.get(f).Name)
			}
		case was && !is && f == n.fp:
			n.putOut(g, s, who)
			return nil
		case was && !is:
			n.note(g.ID, n.title(f)+" is no longer in the group") // removed, or left and we have yet to hear it from them
			n.dropMember(g, f)
		}
	}
	n.meet(s.people)
	g.Version = max(g.Version, s.version)
	if boss {
		g.Name = s.name
	}
	// Another admin's newcomers have only that admin's list: if ours knows more, they need it from us. And whoever the
	// sender did not know of has not had theirs.
	if insist {
		n.publish(g, sender.FP)
	} else if g.admin(n.fp) {
		var to []string
		if news || g.Admin == n.fp { // from the owner in any case, so that they know who that is
			to = came
		}
		for _, f := range g.Members {
			if f != n.fp && !s.people.has(f) {
				to = append(to, f)
			}
		}
		if len(to) > 0 {
			n.sendGroup(g, to...)
		}
	}
	return nil
}

func (g *group) differs(s *groupNews) bool {
	if len(g.Members) != s.people.len() {
		return true
	}
	for _, f := range g.Members {
		if !s.people.has(f) {
			return true
		}
	}
	return false
}

// tellRoles says in the chat what has changed about who is what.
func (n *Node) tellRoles(was, g *group, s *groupNews) {
	say := func(f, you, they string) {
		if f == n.fp {
			n.note(g.ID, "You are "+you)
		} else if c := s.people.get(f); c != nil {
			n.note(g.ID, c.Name+" is "+they)
		} else if n.contacts.has(f) {
			n.note(g.ID, n.title(f)+" is "+they)
		}
	}
	if g.Admin != was.Admin {
		say(g.Admin, "now the owner", "now the owner")
	}
	for _, f := range g.Admins {
		if f != was.Admin && !contains(was.Admins, f) {
			say(f, "now an admin", "now an admin")
		}
	}
	for _, f := range was.Admins {
		if f != g.Admin && !contains(g.Admins, f) && s.people.has(f) {
			say(f, "no longer an admin", "no longer an admin")
			if f == n.fp {
				n.dropTasks(g)
			}
		}
	}
	if g.Admin == n.fp && !contains(g.Admins, was.Admin) {
		for _, f := range without(g.Members, n.fp) {
			if s.people.has(f) {
				n.relayPlans(g, f) // whatever the last owner had not got round to delivering
			}
		}
	}
}

// putOut: we were removed.
func (n *Node) putOut(g *group, s *groupNews, who string) {
	n.note(g.ID, who+" removed you")
	if n.call != nil && n.call.chat == g.ID {
		n.endCall()
	}
	for _, f := range without(g.Members, n.fp) {
		n.dropMember(g, f)
	}
	g.Out, g.Version = true, max(g.Version, s.version)
	delete(n.settings, "ask:"+g.ID)
}
