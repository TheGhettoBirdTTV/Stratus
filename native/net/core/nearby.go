package core

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
)

// The Bluetooth backup, as one identity sees it (the mesh itself is in transport/mesh.go).
//
// We always help carry other people's packets. Our own traffic takes this way only when there is no internet, or when
// a contact without internet calls us. Only the identity on screen takes part, so that nobody nearby can tell that two
// identities share a device.

const maxNearbyFile = 1 << 20 // bigger ones wait for the internet

func inviteMeshKey(secret []byte) []byte {
	h := sha256.Sum256(append([]byte("strata mesh invite"), secret...))
	return h[:16]
}

// meshKey is what our contacts recognise us by. They get it in every hello.
func (n *Node) meshKey() []byte {
	if b, err := hex.DecodeString(n.settings["mesh"]); err == nil && len(b) == 16 {
		return b
	}
	return n.newMeshKey()
}

func (n *Node) newMeshKey() []byte {
	b := random(16)
	n.settings["mesh"] = hex.EncodeToString(b)
	return b
}

// recognisable: who may learn how to recognise us nearby, and whom we look for ourselves. Never someone we blocked, although
// a group we share keeps them in our list, nor the strangers in a group we have not joined.
func (n *Node) recognisable(fp string) bool {
	c := n.contacts.get(fp)
	return !n.blocked[fp] && c != nil && n.reachable(c)
}

// rotateOnce: until 0.9.2, blocking someone in a shared group told them the new key. Change it once more.
func (n *Node) rotateOnce() {
	if n.settings["mesh2"] != "" {
		return
	}
	n.settings["mesh2"] = "1"
	if len(n.blocked) > 0 {
		for fp := range n.blocked {
			delete(n.settings, "mesh:"+fp)
		}
		n.newMeshKey()
		n.save()
	}
}

func (n *Node) learnMeshKey(fp string, key []byte) {
	if !n.recognisable(fp) {
		return
	}
	if s := hex.EncodeToString(key); len(key) == 16 && n.settings["mesh:"+fp] != s {
		n.settings["mesh:"+fp] = s
		n.save()
		n.updateMesh()
	}
}

func (n *Node) updateMesh() {
	w := new(writer).flag(n.mesh)
	if !n.mesh {
		n.send(13, w)
		return
	}
	w.i32(2).put(n.meshKey()).put(inviteMeshKey(n.inviteSecret)).i32(n.contacts.len())
	for _, c := range n.contacts.all() {
		b, _ := hex.DecodeString(c.FP)
		var keys [][]byte
		if !n.recognisable(c.FP) {
			w.put(b).i32(0)
			continue
		}
		if k, err := hex.DecodeString(n.settings["mesh:"+c.FP]); err == nil && len(k) == 16 {
			keys = append(keys, k)
		}
		if len(c.Secret) == 16 && (len(keys) == 0 || !c.Accepted) {
			keys = append(keys, inviteMeshKey(c.Secret))
		}
		w.put(b).i32(len(keys))
		for _, k := range keys {
			w.put(k)
		}
	}
	n.send(13, w)
}

func (n *Node) setMesh(on bool) {
	n.with(func() {
		if n.mesh == on {
			return
		}
		n.mesh, n.near = on, map[string]int{}
		n.updateMesh()
		n.changed()
	})
}

// setOnline: whether this device has any network at all. first: one identity is enough to tell the shared Tor.
func (n *Node) setOnline(yes, first bool) {
	n.with(func() {
		if n.offline == !yes {
			return
		}
		n.offline = !yes
		if first {
			n.send(16, new(writer).flag(yes))
		}
		for _, c := range n.conns.all() {
			if !yes && !c.nearby {
				n.closeConn(c.id)
			}
		}
		for _, c := range n.contacts.all() {
			c.nextDial, c.delay = now()+3000, 0
			if !yes {
				c.nextDial = 0
			}
		}
		n.changed()
	})
}

// setQuiet: there is a network, but nothing comes through it.
func (n *Node) setQuiet(yes bool) {
	n.with(func() {
		n.quiet = yes
		for _, c := range n.conns.all() {
			if yes && !c.nearby {
				n.closeConn(c.id)
			}
		}
		for _, c := range n.contacts.all() {
			c.nextDial, c.delay = 0, 0
		}
		n.changed()
	})
}

func (n *Node) hasNetwork() bool { return !n.offline && !n.quiet }
func (n *Node) internet() bool   { return n.hasNetwork() && n.torPercent == 100 }

func (n *Node) sawNearby(fp string, hops int) {
	n.with(func() {
		c := n.contacts.get(fp)
		if c == nil || !n.recognisable(fp) {
			return
		}
		if _, was := n.near[fp]; was != (hops > 0) {
			n.changed()
		}
		if hops == 0 {
			delete(n.near, fp)
			return
		}
		n.near[fp] = hops
		n.dialNearby(c)
	})
}

func (n *Node) dialNearby(c *contact) {
	if n.near[c.FP] == 0 || n.internet() || n.anyConn(c.FP) != nil || n.dialing["near:"+c.FP] || now() < c.nextNear {
		return
	}
	n.dialing["near:"+c.FP] = true
	c.nextNear = now() + 20000
	b, _ := hex.DecodeString(c.FP)
	n.send(15, new(writer).put(b))
}

func (n *Node) isNearby(fp string) bool { c := n.conn(fp); return c != nil && c.nearby }

// held: this has to wait for the internet, because the only way to them right now is Bluetooth.
func (n *Node) held(peer string, a *attachment) bool {
	return a.Size > maxNearbyFile && n.isNearby(peer)
}

// radio passes what the radio reports to the mesh: 1 a link of this size, 2 bytes, 3 the end of a link.
func (n *Node) radio(what byte, id int, mtu int, b []byte) {
	n.with(func() {
		w := new(writer).u8(what).i32(id)
		if what == 1 {
			w.i32(mtu)
		} else if what == 2 {
			w.put(b)
		}
		n.send(14, w)
	})
}

// private settings are never shown to the screens.
func privateSetting(key string) bool {
	return strings.HasPrefix(key, "mesh") || strings.HasPrefix(key, "ask:") || strings.HasPrefix(key, "resigned:") || key == "ai"
}
