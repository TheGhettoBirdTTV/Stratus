package core

import (
	"regexp"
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
	if count < 1 || count > maxMembers {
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
	if old := n.groups.get(id); old != nil {
		return old.Admin == from.FP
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

// publish sends the admin's current list to everyone in it, and to others it concerns.
func (n *Node) publish(g *group, others ...string) {
	g.Version++
	w := new(writer).str(g.ID).i32(g.Version).str(g.Name).str(g.Admin)
	n.writeMembers(w, g)
	for _, f := range append(without(g.Members, n.fp), others...) {
		if n.contacts.has(f) {
			n.sendReliable(f, newID("u"), tGroupSet, w.b)
		}
	}
}

func (n *Node) mine(id string) *group {
	g := n.groups.get(id)
	if g == nil || g.Out || g.Admin != n.fp {
		fail("Only the group's admin can do that.")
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
	n.note(id, "You removed "+n.title(fp))
	n.dropMember(g, fp)
	n.publish(g, fp)
	n.save()
	n.changed()
	n.later(n.events.callChanged)
}

func (n *Node) makeAdmin(id, fp string) {
	g := n.mine(id)
	if fp == n.fp || !g.has(fp) {
		return
	}
	g.Admin = fp
	n.note(id, n.title(fp)+" is now the admin")
	n.dropTasks(g, fp)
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

// leaveGroup: an admin who leaves passes the role to whoever has been there longest.
func (n *Node) leaveGroup(g *group) {
	if !g.Out && len(g.Members) > 1 {
		g.Members = without(g.Members, n.fp)
		admin := g.Admin == n.fp
		body := new(writer).str(g.ID).b
		// Only the admin has to hear it for certain, and passes it on. The rest are told if they are connected.
		for _, f := range g.Members {
			if !admin && f == g.Admin {
				n.sendReliable(f, newID("u"), tGroupLeft, body)
			} else {
				n.reply(f, reliable(tGroupLeft, "u", body))
			}
		}
		if admin { // after the goodbye, so it reads in that order
			g.Admin = g.Members[0]
			n.publish(g)
		}
	}
	n.groups.del(g.ID)
	delete(n.settings, "ask:"+g.ID)
	n.leftGroups[g.ID] = g.Version
}

func (n *Node) acceptGroupSet(sender *contact, r *reader) bool {
	id, version, name, admin := r.str(64), r.i32(), clip(r.str(256), 40), r.str(64)
	if !groupID.MatchString(id) {
		return false
	}
	l := readMembers(r)
	if l == nil || !l.has(admin) {
		return false
	}
	here := l.has(n.fp)
	learn := func(g *group) {
		n.meet(l)
		g.Members, g.Name, g.Admin, g.Version = append([]string(nil), l.keys...), name, admin, version
	}
	g := n.groups.get(id)
	if g == nil {
		if left, ok := n.leftGroups[id]; !here || ok && version <= left {
			return true
		}
		// Only someone we know ourselves can put us in a group.
		if !sender.Direct || admin != sender.FP {
			return false
		}
		delete(n.leftGroups, id)
		g = &group{ID: id}
		n.groups.set(id, g)
		learn(g)
		n.note(id, n.title(sender.FP)+" added you")
		n.askFirst(g, sender.FP)
	} else {
		if version <= g.Version {
			return true
		}
		if g.Admin != sender.FP {
			return false // perhaps the news of a new admin has yet to arrive; it is resent
		}
		who := n.title(sender.FP)
		if !here {
			n.note(id, who+" removed you")
			if n.call != nil && n.call.chat == id {
				n.endCall()
			}
			for _, f := range without(g.Members, n.fp) {
				n.dropMember(g, f)
			}
			g.Out, g.Version = true, version
			delete(n.settings, "ask:"+id)
		} else {
			if g.Out {
				g.Out = false
				n.note(id, who+" added you")
				n.askFirst(g, sender.FP)
			} else {
				for _, c := range l.all() {
					if !g.has(c.FP) {
						n.note(id, who+" added "+c.Name)
					}
				}
			}
			for _, f := range append([]string(nil), g.Members...) {
				if !l.has(f) {
					n.note(id, n.title(f)+" is no longer in the group") // removed, or left and we have yet to hear it from them
					n.dropMember(g, f)
				}
			}
			promoted := admin != g.Admin && admin == n.fp
			if promoted {
				n.note(id, "You are now the admin")
			} else if admin != g.Admin {
				n.note(id, l.get(admin).Name+" is now the admin")
			}
			learn(g)
			if promoted {
				for _, f := range without(g.Members, n.fp) {
					n.relayPlans(g, f) // whatever the last admin had not got round to delivering
				}
			}
		}
	}
	n.pruneSoon()
	n.save()
	n.updateAllowed()
	return true
}
