package core

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"math/rand/v2"
	"regexp"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"strata/net/transport"
)

const (
	tMsg, tAck, tGroup, tCallInvite, tCallAccept, tCallLeave, tPair, tHello       = 1, 2, 3, 4, 5, 6, 7, 8
	tFile, tGet, tPart, tGone, tGot, tGroupSet, tGroupLeft, tFaceAsk, tFace       = 9, 10, 11, 12, 13, 14, 15, 16, 17
	tPlan, tMark                                                                  = 18, 19
	maxChars, maxText, maxMembers, historySize, maxRequests                       = 4000, 16000, 100, 500, 20
	Piece, maxThumb, maxFace                                                      = 32 * 1024, 6 * 1024, 32 * 1024
	maxInCall, maxDialing                                                         = 16, 24
	maxFile                                                                 int64 = 100 << 20
	window                                                                        = 6
	autoImage, autoVoice, stallMs                                           int64 = 8 << 20, 4 << 20, 20000
	ringMs, signalMs, rekeyMs, maxBackoffMs                                 int64 = 60000, 60000, 3600000, 300000
	invitePrefix                                                                  = "strata:3"
)

var onionName = regexp.MustCompile(`^[a-z2-7]{56}\.onion$`)

// vault holds one identity's key and everything it stores.
type vault interface {
	publicKey() []byte
	sign(digest []byte) ([]byte, error)
	load() []byte
	save([]byte) error
	putPiece(blob string, index int, data []byte) error
	getPiece(blob string, index int) ([]byte, error)
	finishBlob(blob string) error // makes sure all of it is really on the device
	deleteBlob(blob string)
	keepBlobs(names map[string]bool)
}

type listener interface {
	changed()
	message()
	request()
	callChanged()
	plan(news string)
	audio(from *Node, peer string, seq int, frame []byte)
	update(state int, version string, percent int, notes, path string)
	lost()
	radio(from *Node, link int, data []byte) // for the radio to send; nothing means end this link
	radioReset(from *Node)                   // the mesh has started afresh and knows no links
}

// Node is one identity's peer: contacts, groups, reliable messages and calls, on top of the encrypted transport.
type Node struct {
	mu      sync.Mutex
	after   []func()
	journal journal
	told    bool // a "changed" is already waiting in after
	vault   vault
	events  listener
	fp      string

	name, onion  string
	torOnion     string // our address as Tor last told us
	inviteSecret []byte
	contacts     ordered[*contact]
	requests     ordered[*contact]
	groups       ordered[*group]
	blocked      map[string]bool
	unread       map[string]int
	settings     map[string]string
	hidden       map[string]bool // deleted chats: out of the list until something new is said
	deleted      bounded         // received messages we deleted, so a late repeat does not bring them back after a restart
	leftGroups   map[string]int  // id -> version when we left
	face         string
	faceHash     []byte
	messages     []*message
	plans        ordered[*plan]
	pending      []*pending
	seen         bounded
	fetches      map[string]*fetch
	uploads      map[string]*upload
	conns        ordered[*conn]
	dialing      map[string]bool
	signals      []signal
	call         *call
	line         *atomic.Pointer[Node] // whoever is on a call holds the phone line, shared by all identities
	missing      map[string]int64
	mesh         bool           // we take part in the Bluetooth mesh
	near         map[string]int // contacts seen there, and how many hops away
	offline      bool
	quiet        bool
	pruneAt      int64
	ticks        int

	paths      torPaths
	pipe       *io.PipeWriter // to the transport
	ready      bool
	torPercent int
	running    bool
	stopped    bool
	asks       map[int]func(int, string)
	askCount   int
}

type upload struct {
	pieces int
	bytes  int64
	closed bool
}

type signal struct {
	peer   string
	record []byte
	expiry int64
}

func newNode(v vault, l listener, line *atomic.Pointer[Node]) *Node {
	n := &Node{vault: v, events: l, line: line, fp: fingerprintOf(v.publicKey()), inviteSecret: random(16),
		blocked: map[string]bool{}, unread: map[string]int{}, settings: map[string]string{}, hidden: map[string]bool{}, leftGroups: map[string]int{},
		fetches: map[string]*fetch{}, uploads: map[string]*upload{}, dialing: map[string]bool{}, missing: map[string]int64{}, near: map[string]int{}, asks: map[int]func(int, string){}}
	n.seen.limit, n.deleted.limit = 20000, 2000
	n.restoreFrom(v.load())
	if n.settings["mesh"] == "" {
		n.newMeshKey()
	}
	n.journal.last, _ = json.Marshal(n.snapshot())
	n.rotateOnce()
	used := map[string]bool{n.face: true}
	for _, m := range n.messages {
		if m.File != nil {
			used[m.File.Blob] = true
		}
	}
	for _, c := range n.contacts.all() {
		used[c.Face] = true
	}
	v.keepBlobs(used)
	return n
}

func (n *Node) later(f func()) { n.after = append(n.after, f) }
func (n *Node) changed() {
	if !n.told && n.events != nil {
		n.told = true
		n.later(n.events.changed)
	}
}

// ---- the transport ----

func (n *Node) start(p torPaths) {
	n.with(func() {
		n.paths, n.running = p, true
		n.launch()
	})
	go func() {
		for {
			time.Sleep(time.Second)
			over := false
			n.with(func() {
				if over = !n.running; !over {
					n.tick()
				}
			})
			if over {
				return
			}
		}
	}()
}

func (n *Node) launch() {
	n.ready = false
	in, toNet := io.Pipe()
	fromNet, out := io.Pipe()
	n.pipe = toNet
	go func() { transport.Run(in, out); in.Close(); out.Close() }()
	go n.listen(fromNet, toNet)
	n.send(1, new(writer).put(n.vault.publicKey()).str(n.paths.socks).str(n.paths.control).str(n.paths.cookie).str(n.paths.listen))
	n.updateAllowed()
	if n.mesh {
		n.later(func() { n.events.radioReset(n) })
	}
}

// relaunch starts the transport afresh, for when the system has taken its sockets away.
func (n *Node) relaunch() {
	n.with(func() {
		if n.running && n.pipe != nil {
			n.pipe.Close() // listen notices and launches a new one
		}
	})
}

func (n *Node) stop() {
	n.with(func() {
		n.running = false
		if n.call != nil {
			n.endCall()
		}
		n.stopped = true
		if n.pipe != nil {
			n.pipe.Close()
		}
		n.conns = ordered[*conn]{}
	})
}

func (n *Node) send(kind byte, w *writer) {
	if n.journal.open {
		n.journal.out = append(n.journal.out, outgoing{kind, w.b})
	} else {
		n.write(kind, w.b)
	}
}

func (n *Node) allow(fps []string) {
	w := new(writer).i32(len(fps))
	for _, f := range fps {
		b, _ := hex.DecodeString(f)
		w.put(b)
	}
	n.send(2, w)
}
func (n *Node) record(id uint64, b []byte)    { n.send(4, new(writer).i64(int64(id)).put(b)) }
func (n *Node) sendMedia(id uint64, b []byte) { n.send(6, new(writer).i64(int64(id)).put(b)) }
func (n *Node) closeConn(id uint64)           { n.send(5, new(writer).i64(int64(id))) }
func (n *Node) updateAllowed() {
	var fps []string
	for _, c := range n.contacts.all() {
		if n.reachable(c) {
			fps = append(fps, c.FP)
		}
	}
	n.allow(fps)
	n.updateMesh()
}

func (n *Node) reloadTor() { n.with(func() { n.send(11, new(writer)) }) }

// listen handles the transport's events until it ends, then starts another.
func (n *Node) listen(in *io.PipeReader, own *io.PipeWriter) {
	defer func() {
		recover() // only our own transport talks here, so this means it is broken; start again
		in.Close()
		own.Close()
		n.exited()
	}()
	for {
		var h [4]byte
		if _, err := io.ReadFull(in, h[:]); err != nil {
			return
		}
		b := make([]byte, (&reader{h[:]}).i32())
		if _, err := io.ReadFull(in, b); err != nil {
			return
		}
		r := &reader{b}
		switch r.u8() {
		case 1:
			n.with(func() { n.ready = true; n.changed() })
		case 2:
			id, digest := r.i32(), r.get(64)
			sig, _ := n.vault.sign(digest)
			n.with(func() { n.send(7, new(writer).i32(id).put(sig)) })
		case 3:
			id, fp, kind, nearby := uint64(r.i64()), hex.EncodeToString(r.get(32)), r.u8(), r.u8() == 1
			n.with(func() { n.up(id, fp, kind == 1, kind == 2, nearby) })
		case 4:
			n.down(uint64(r.i64()))
		case 5:
			n.received(uint64(r.i64()), r.get(1<<20))
		case 6:
			n.media(uint64(r.i64()), r.get(1<<20))
		case 8:
			fp := hex.EncodeToString(r.get(32))
			if len(r.b) > 0 { // over Bluetooth; tried again when they are next seen
				n.with(func() { delete(n.dialing, "near:"+fp) })
				break
			}
			n.with(func() {
				delete(n.dialing, fp)
				if c := n.contacts.get(fp); c != nil {
					backOff(c)
				}
			})
		case 9:
			return
		case 11:
			id, b := r.i32(), r.get(1<<16)
			n.events.radio(n, id, b)
		case 13:
			n.setQuiet(r.u8() == 1)
		case 14:
			state, version, percent, notes, path := int(r.u8()), r.str(20), r.i32(), r.str(1<<16), r.str(1<<12)
			n.events.update(state, version, percent, notes, path)
		case 12:
			fp, hops := hex.EncodeToString(r.get(32)), int(r.u8())
			n.sawNearby(fp, hops)
		case 10:
			id, status, body := r.i32(), r.i32(), r.get(1<<20)
			n.with(func() {
				if f := n.asks[id]; f != nil {
					delete(n.asks, id)
					n.later(func() { f(status, string(body)) })
				}
			})
		}
	}
}

func (n *Node) exited() {
	n.events.lost()
	n.with(func() {
		n.conns, n.dialing, n.near, n.ready = ordered[*conn]{}, map[string]bool{}, map[string]int{}, false
		for _, f := range n.asks {
			n.later(func() { f(0, "") })
		}
		n.asks = map[int]func(int, string){}
		if n.running {
			time.AfterFunc(3*time.Second, func() {
				n.with(func() {
					if n.running {
						n.launch()
					}
				})
			})
		}
		n.changed()
	})
}

// networkChanged: rebuild connections now instead of waiting for timeouts. Once is enough to tell Tor.
func (n *Node) networkChanged(restartTor bool) {
	n.with(func() {
		for _, c := range n.conns.all() {
			n.closeConn(c.id)
		}
		for _, c := range n.contacts.all() {
			c.nextDial, c.delay = now()+4000, 0
		}
		if restartTor {
			n.send(10, new(writer))
		}
	})
}

func (n *Node) torProgress(percent int) {
	n.with(func() {
		n.torPercent = percent
		if percent == 100 {
			for _, c := range n.contacts.all() {
				c.nextDial, c.delay = 0, 0
			}
		}
		n.changed()
	})
}

func (n *Node) torAddress(onion string) {
	n.with(func() {
		if onionName.MatchString(onion) {
			n.torOnion = onion
			if onion != n.onion {
				n.onion = onion
				n.save()
			}
		}
		n.changed()
	})
}

func (n *Node) isReady() bool { return n.torPercent == 100 && n.onion != "" }

// http goes through this identity's own Tor circuits, to the servers listed in transport/http.go only. Status 0: not reached.
func (n *Node) http(method, url, body string, reply func(int, string)) {
	n.with(func() {
		if !n.ready || n.torPercent < 100 {
			n.later(func() { reply(0, "") })
			return
		}
		n.askCount++
		n.asks[n.askCount] = reply
		n.send(12, new(writer).i32(n.askCount).str(method).str(url).str(body))
	})
}

// ---- contacts and invites ----

func (n *Node) invite() string {
	if n.onion == "" {
		fail(pick(!n.hasNetwork(), "Strata needs the internet once, to make your address. After that, invites work without it.", "Still getting an address from Tor. Try again in a moment."))
	}
	b := new(writer).str(n.name).put(n.vault.publicKey()).str(n.onion).raw(n.inviteSecret).b
	return invitePrefix + base64.RawURLEncoding.EncodeToString(b)
}

func validKey(key []byte) bool {
	k, err := x509.ParsePKIXPublicKey(key)
	e, ok := k.(*ecdsa.PublicKey)
	return err == nil && ok && e.Curve == elliptic.P256()
}

var notInvite = regexp.MustCompile(`[^A-Za-z0-9_-]`)

// readInvite reads an invite without acting on it.
func (n *Node) readInvite(text string) *contact {
	_, t, found := strings.Cut(text, invitePrefix)
	if !found {
		fail("That is not a Strata invite.")
	}
	c := func() (c *contact) {
		defer func() {
			if recover() != nil {
				c = nil
			}
		}()
		b, err := base64.RawURLEncoding.DecodeString(notInvite.Split(t, 2)[0])
		if err != nil {
			return nil
		}
		r := &reader{b}
		c = &contact{Name: clip(strings.TrimSpace(r.str(256)), 40), Key: r.get(200), Onion: r.str(100), Secret: r.raw(16), Accepted: true}
		c.FP = fingerprintOf(c.Key)
		if !validKey(c.Key) || !onionName.MatchString(c.Onion) {
			return nil
		}
		return c
	}()
	if c == nil {
		fail("This invite is damaged or incomplete. Ask for it again.")
	}
	if c.FP == n.fp {
		fail("That is your own invite.")
	}
	return c
}

// addContact adds whoever sent this invite and asks them to accept us.
func (n *Node) addContact(invite string) *contact {
	x := n.readInvite(invite)
	c := n.contacts.get(x.FP)
	if c == nil {
		c = x
		n.contacts.set(c.FP, c)
	}
	asked := n.requests.del(c.FP)
	if !c.Direct || !c.Accepted {
		c.Accepted = asked
	}
	c.Name, c.Onion, c.Secret, c.Direct = x.Name, x.Onion, x.Secret, true
	delete(n.blocked, c.FP)
	delete(n.hidden, c.FP)
	n.save()
	n.admit(c)
	n.changed()
	return c
}

func (n *Node) acceptRequest(fp string) {
	r := n.requests.get(fp)
	if r == nil {
		return
	}
	n.requests.del(fp)
	c := n.contacts.get(fp)
	if c == nil {
		c = r
		n.contacts.set(fp, c)
	}
	c.Name, c.Onion, c.Direct, c.Accepted = r.Name, r.Onion, true, true
	n.save()
	n.admit(c)
	n.changed()
}

// declineRequest: they are not told, and cannot ask again unless we add them.
func (n *Node) declineRequest(fp string) {
	if !n.requests.del(fp) {
		return
	}
	n.blocked[fp] = true
	n.journal.enforce = append(n.journal.enforce, fp)
	for _, c := range n.conns.all() {
		if c.guest && c.fp == fp {
			n.closeConn(c.id)
		}
	}
	n.save()
	n.changed()
}

// admit: someone has just become a contact. Use the connection they asked on, if it is still open, or call them.
func (n *Node) admit(c *contact) {
	n.updateAllowed()
	open := false
	for _, k := range n.conns.all() {
		if k.fp == c.FP {
			k.guest, open = false, true
			n.greet(k, c)
		}
	}
	if !open {
		n.dial(c, true)
	}
}

func (n *Node) unreadTotal() int {
	t := n.requests.len()
	for _, k := range n.unread {
		t += k
	}
	return t
}

func (n *Node) markRead(chat string) {
	if _, ok := n.unread[chat]; ok {
		delete(n.unread, chat)
		n.save()
	}
}

func (n *Node) title(chat string) string {
	if g := n.groups.get(chat); g != nil {
		return g.Name
	}
	if c := n.contacts.get(chat); c != nil {
		return c.Name
	}
	return "Unknown"
}

// remove blocks and forgets a contact, or leaves a group. Its history and unsent messages go too. With freshInvite, the
// invite they may still hold stops working as well, for everyone who has it.
func (n *Node) remove(chat string, freshInvite ...bool) {
	if n.call != nil && n.call.chat == chat {
		n.endCall()
	}
	if g := n.groups.get(chat); g != nil {
		n.leaveGroup(g)
	}
	if len(freshInvite) > 0 && freshInvite[0] {
		n.inviteSecret = random(16)
	}
	n.block(chat)
}

// block does the rest of remove. It can be done again, for when it could not be stored at first.
func (n *Node) block(chat string) {
	c := n.contacts.get(chat)
	if c != nil {
		c.Direct, c.Verified = false, false
		n.blocked[chat] = true
		n.journal.enforce = append(n.journal.enforce, chat)
		delete(n.settings, "mesh:"+chat)
		n.newMeshKey() // so that they no longer recognise us nearby; everyone else learns the new one
		for _, k := range n.conns.all() {
			if x := n.contacts.get(k.fp); x != nil && !k.guest && k.fp != chat {
				n.greet(k, x)
			}
		}
	}
	delete(n.unread, chat)
	delete(n.hidden, chat)
	for _, p := range n.plans.all() {
		if p.Chat == chat {
			n.plans.del(p.ID)
		}
	}
	live := map[string]bool{}
	n.messages = filter(n.messages, func(m *message) bool {
		if m.Chat == chat {
			n.forget(m)
			return false
		}
		live[m.ID] = true
		return true
	})
	n.prune()
	n.pending = filter(n.pending, func(p *pending) bool {
		return n.contacts.has(p.Peer) && (live[p.ID] || n.groups.has(p.ID) || strings.HasPrefix(p.ID, "u") || n.plans.has(planID(p.ID)))
	})
	n.save()
	n.updateAllowed()
	// Still in a group together: the connection stays, so tell their phone we are no longer a contact.
	if k := n.anyConn(chat); k != nil && n.contacts.has(chat) {
		n.greet(k, c)
	}
	n.changed()
	if n.events != nil {
		n.later(n.events.callChanged)
	}
}

func filter[T any](l []T, keep func(T) bool) []T {
	r := make([]T, 0, len(l))
	for _, x := range l {
		if keep(x) {
			r = append(r, x)
		}
	}
	return r
}

// prune: people known only through groups are dropped, and lose access, once no shared group is left and nothing is owed to them.
func (n *Node) prune() {
	for _, k := range n.contacts.all() {
		keep := k.Direct
		for _, g := range n.groups.all() {
			keep = keep || !g.Out && g.has(k.FP)
		}
		for _, p := range n.pending {
			keep = keep || p.Peer == k.FP && strings.HasPrefix(p.ID, "u")
		}
		if keep {
			continue
		}
		if k.Face != "" {
			n.dropBlob(k.Face)
		}
		n.contacts.del(k.FP)
		delete(n.settings, "mesh:"+k.FP)
	}
}

// pruneSoon: not at once, because they are still owed a confirmation and dropping them closes the connection it travels on.
func (n *Node) pruneSoon() { n.pruneAt = now() + 5000 }

func (n *Node) history(chat string) []*message {
	return filter(n.messages, func(m *message) bool { return m.Chat == chat })
}

// peers is everyone else in a chat.
func (n *Node) peers(chat string) []string {
	if g := n.groups.get(chat); g != nil {
		if g.Out {
			return nil
		}
		return without(g.Members, n.fp)
	}
	if n.contacts.has(chat) {
		return []string{chat}
	}
	return nil
}

// ---- messages ----

func reliable(kind byte, id string, body []byte) []byte {
	return new(writer).u8(kind).str(id).raw(body).b
}

func (n *Node) post(chat, text string, file *attachment) {
	n.mustJoin(chat)
	gid := ""
	if n.groups.has(chat) {
		gid = chat
	}
	m := &message{ID: newID("m"), Chat: chat, From: n.fp, Text: clip(text, maxChars), Time: now(), File: file}
	w := new(writer).str(gid).i64(m.Time).str(m.Text)
	kind := byte(tMsg)
	if file != nil {
		kind = tFile
		file.write(w)
	}
	for _, f := range n.peers(chat) {
		m.Waiting = append(m.Waiting, f)
		if file != nil {
			file.Missing = append(file.Missing, f)
		}
		n.sendReliable(f, m.ID, kind, w.b)
	}
	n.addMessage(m)
	n.save()
	n.changed()
}

func (n *Node) sendReliable(peer, id string, kind byte, body []byte) {
	rec := reliable(kind, id, body)
	n.pending = append(n.pending, &pending{id, peer, rec})
	if c := n.conn(peer); c != nil {
		n.record(c.id, rec)
	} else {
		n.dial(n.contacts.get(peer), true)
	}
}

func (n *Node) addMessage(m *message) {
	delete(n.hidden, m.Chat)
	n.messages = append(n.messages, m)
	count := 0
	for i := len(n.messages) - 1; i >= 0; i-- {
		if n.messages[i].Chat != m.Chat {
			continue
		}
		if count++; count > historySize {
			n.forget(n.messages[i])
			n.messages = append(n.messages[:i:i], n.messages[i+1:]...)
		}
	}
}

func (n *Node) forget(m *message) {
	if m.File != nil {
		n.dropBlob(m.File.Blob)
	}
	if m.From != n.fp && !m.Note {
		n.deleted.add(m.From + m.ID)
	}
}

// ---- photos, voice messages and files ----

func (n *Node) beginFile() string {
	blob := hex.EncodeToString(random(16))
	n.uploads[blob] = &upload{}
	return blob
}

// addToFile: every call except the last must bring a multiple of Piece bytes.
func (n *Node) addToFile(blob string, data []byte) {
	u := n.uploads[blob]
	if u == nil || u.closed {
		fail("That file is no longer being prepared.")
	}
	if u.bytes+int64(len(data)) > maxFile {
		n.discardFile(blob)
		fail("Files can be up to 100 MB.")
	}
	for at := 0; at < len(data); at += Piece {
		if n.vault.putPiece(blob, u.pieces, data[at:min(len(data), at+Piece)]) != nil {
			n.discardFile(blob)
			fail("There is not enough space on this device.")
		}
		u.pieces++
	}
	u.bytes += int64(len(data))
	u.closed = len(data)%Piece != 0
}

func (n *Node) discardFile(blob string) {
	if n.uploads[blob] != nil {
		delete(n.uploads, blob)
		n.vault.deleteBlob(blob)
	}
}

func (n *Node) sendFile(chat, blob, kind, name, mime string, w, h, ms int, wave, thumb []byte, caption string) {
	if len(n.peers(chat)) == 0 {
		fail("This chat is gone.")
	}
	u := n.uploads[blob]
	if u == nil || u.bytes == 0 {
		fail("That file is empty.")
	}
	a := &attachment{Kind: kind, Name: cleanName(name), Mime: mime, Size: u.bytes, W: w, H: h, Ms: ms, Wave: wave[:min(64, len(wave))]}
	if len(thumb) <= maxThumb {
		a.Thumb = thumb
	}
	b := new(writer)
	a.write(b)
	a = func() (r *attachment) { // the receiver applies these same rules, so apply them here first
		defer func() { recover() }()
		return readAttachment(&reader{b.b})
	}()
	if a == nil {
		fail("That file cannot be sent.")
	}
	a.Blob, a.Got = blob, a.pieces()
	n.onSaved(func() { delete(n.uploads, blob) }) // if it cannot be sent now, it can be tried again
	n.post(chat, caption, a)
}

func (n *Node) attachment(blob string) *attachment {
	for _, m := range n.messages {
		if m.File != nil && m.File.Blob == blob {
			return m.File
		}
	}
	return nil
}

func (n *Node) download(blob string, on bool) {
	a := n.attachment(blob)
	if a == nil || a.done() {
		return
	}
	a.Wanted = on
	if on {
		a.Gone = false
	}
	n.save()
	n.pump()
	n.changed()
}

// deleteMessage removes a message from here only. If it was still on its way out, it stops.
func (n *Node) deleteMessage(chat, id string) {
	n.messages = filter(n.messages, func(m *message) bool {
		if m.Chat != chat || m.ID != id {
			return true
		}
		n.forget(m)
		if m.From == n.fp {
			n.pending = filter(n.pending, func(p *pending) bool { return p.ID != id })
		}
		return false
	})
	n.save()
	n.changed()
}

// deleteChat empties a chat here and takes it off the list. Anything still waiting to be sent in it is dropped.
func (n *Node) deleteChat(chat string) {
	mine := map[string]bool{}
	n.messages = filter(n.messages, func(m *message) bool {
		if m.Chat != chat {
			return true
		}
		if m.From == n.fp {
			mine[m.ID] = true
		}
		n.forget(m)
		return false
	})
	n.pending = filter(n.pending, func(p *pending) bool { return !mine[p.ID] })
	delete(n.unread, chat)
	if n.groups.has(chat) || n.contacts.has(chat) {
		n.hidden[chat] = true
	}
	n.save()
	n.changed()
}

// pump asks each connected peer for the next pieces of the smallest thing we want from them. Calls come first.
func (n *Node) pump() {
	if n.line.Load() != nil {
		n.fetches = map[string]*fetch{}
		return
	}
	t := now()
	want := map[string]*message{}
	for _, m := range n.messages {
		if m.File == nil || !m.File.Wanted || m.File.Gone || m.File.done() || n.conn(m.From) == nil || n.held(m.From, m.File) {
			continue
		}
		if best := want[m.From]; best == nil || m.File.Size < best.File.Size {
			want[m.From] = m
		}
	}
	for k := range n.fetches {
		if want[k] == nil {
			delete(n.fetches, k)
		}
	}
	for from, m := range want {
		f := n.fetches[from]
		ahead, patience := window, stallMs
		if n.isNearby(from) {
			ahead, patience = 1, 6*stallMs
		}
		if f == nil || f.blob != m.File.Blob || t-f.at > patience {
			f = &fetch{m.File.Blob, m.File.Got, t}
			n.fetches[from] = f
		}
		for f.next < m.File.pieces() && f.next < m.File.Got+ahead {
			n.reply(from, reliable(tGet, m.ID, new(writer).i32(f.next).b))
			f.next++
		}
	}
}

// serve: a recipient asks for a piece of something we sent them.
func (n *Node) serve(from, id string, index int) {
	if n.line.Load() != nil {
		return // on a call; they ask again shortly
	}
	for _, m := range n.messages {
		if m.ID != id || m.From != n.fp || m.File == nil || !contains(n.peers(m.Chat), from) {
			continue
		}
		if index < 0 || index >= m.File.pieces() {
			return
		}
		data, err := n.vault.getPiece(m.File.Blob, index)
		if err != nil {
			return
		}
		if m.File.sent == nil {
			m.File.sent = map[string]int{}
		}
		m.File.sent[from] = index + 1
		n.reply(from, reliable(tPart, id, new(writer).i32(index).put(data).b))
		return
	}
	n.reply(from, reliable(tGone, id, nil))
}

func (n *Node) part(from, id string, index int, data []byte) {
	for _, m := range n.messages {
		if m.ID != id || m.From != from || m.File == nil {
			continue
		}
		a := m.File
		if !a.Wanted || a.done() || index != a.Got || int64(len(data)) != min(Piece, a.Size-int64(index)*Piece) {
			return
		}
		if n.vault.putPiece(a.Blob, index, data) != nil { // out of space: back to offering a download
			a.Wanted = false
			n.save()
			return
		}
		a.Got++
		if a.done() && n.vault.finishBlob(a.Blob) != nil {
			a.Got, a.Wanted = 0, false
			n.save()
			return
		}
		if f := n.fetches[from]; f != nil {
			f.at = now()
		}
		if a.done() {
			n.sendReliable(from, id, tGot, nil)
		}
		if a.done() || a.Got%32 == 0 {
			n.save()
		}
		n.pump()
		return
	}
}

// ---- connections ----

// conn is the connection to use for sending: only once the other side has said hello as a contact. The newest wins.
func (n *Node) conn(fp string) (best *conn) {
	for _, c := range n.conns.all() {
		if c.fp == fp && c.hello && !c.guest {
			best = c
		}
	}
	return
}

func (n *Node) anyConn(fp string) (best *conn) {
	for _, c := range n.conns.all() {
		if c.fp == fp {
			best = c
		}
	}
	return
}

func connKey(id uint64) string { return hex.EncodeToString(new(writer).i64(int64(id)).b) }

// greet is the first thing sent on a connection: whether we count them as a contact and, if they may not have us yet, a request.
func (n *Node) greet(c *conn, k *contact) {
	w := new(writer).flag(k.Direct)
	if k.Direct && k.Accepted {
		w.put(n.faceHash)
	} else {
		w.put(nil)
	}
	if n.recognisable(k.FP) {
		w.put(n.meshKey())
	}
	n.record(c.id, reliable(tHello, "h", w.b))
	if k.Direct && !k.Accepted && len(k.Secret) == 16 {
		n.record(c.id, reliable(tPair, "p", new(writer).raw(k.Secret).str(n.name).put(n.vault.publicKey()).str(n.onion).b))
	}
	if c.hello {
		n.sendWaiting(c)
	}
}

func (n *Node) sendWaiting(c *conn) {
	n.signals = filter(n.signals, func(s signal) bool {
		if s.peer != c.fp {
			return true
		}
		n.record(c.id, s.record)
		return false
	})
	for _, p := range n.pending {
		if p.Peer == c.fp {
			n.record(c.id, p.Record)
		}
	}
}

func (n *Node) dial(c *contact, at_once bool) {
	t := now()
	if c != nil && at_once {
		c.eager = t + 10*60*1000
	}
	if c == nil || !n.ready || !n.reachable(c) {
		return
	}
	n.dialNearby(c)
	// The internet is the better way, so look for it even while Bluetooth connects us.
	if open := n.anyConn(c.FP); !n.internet() || open != nil && !open.nearby {
		return
	}
	if at_once {
		c.delay = 0
	} else if t < c.nextDial {
		return
	}
	// In a big group most people are away, and Tor copes badly with a hundred attempts at once.
	if n.dialing[c.FP] || len(n.dialing) >= pickInt(at_once, 2*maxDialing, maxDialing) {
		return
	}
	n.dialing[c.FP] = true
	b, _ := hex.DecodeString(c.FP)
	n.send(3, new(writer).put(b).str(c.Onion))
}

func pickInt(yes bool, a, b int) int {
	if yes {
		return a
	}
	return b
}

func (n *Node) up(id uint64, fp string, outgoing, guest, nearby bool) {
	k := n.contacts.get(fp)
	if k != nil && !n.reachable(k) {
		k = nil
	}
	c := &conn{id: id, fp: fp, outgoing: outgoing, born: now(), guest: k == nil, nearby: nearby}
	if outgoing {
		delete(n.dialing, pick(nearby, "near:"+fp, fp))
	}
	if k == nil && (n.blocked[fp] || !guest) {
		n.closeConn(id)
		return
	}
	if old := n.anyConn(fp); old != nil {
		// Both sides dialled at once: both keep the one started by the lower key. Otherwise the newest wins.
		race := old.outgoing != outgoing && old.nearby == nearby && c.born-old.born < 30000
		if race && outgoing != (n.fp < fp) {
			n.closeConn(id)
			return
		}
		n.closeConn(old.id)
		n.conns.del(connKey(old.id))
	}
	n.conns.set(connKey(id), c)
	if k != nil {
		n.greet(c, k)
	}
}

func (n *Node) down(id uint64) {
	n.with(func() {
		c := n.conns.get(connKey(id))
		if c == nil {
			return
		}
		n.conns.del(connKey(id))
		if k := n.contacts.get(c.fp); k != nil && c.hello {
			k.nextDial = now() + 1000
		} else if k != nil {
			backOff(k)
		}
		// A call survives a short interruption; tick drops the peer if it does not come back.
		n.changed()
	})
}

// backOff: quick at first, because a phone that has only just connected needs a few seconds before its address can be found.
func backOff(c *contact) {
	limit := maxBackoffMs
	if now() < c.eager {
		limit = 30000
	}
	c.delay = min(limit, max(2500, c.delay*8/5))
	c.nextDial = now() + c.delay + rand.Int64N(1000)
}

// received handles one record from a peer. Malformed data closes the connection.
func (n *Node) received(id uint64, data []byte) {
	defer func() {
		if recover() != nil {
			n.with(func() { n.closeConn(id) })
		}
	}()
	intro := len(data) > 0 && (data[0] == tPair || data[0] == tHello)
	err := n.with(func() {
		c := n.conns.get(connKey(id))
		if c == nil {
			return
		}
		if intro {
			n.introduce(c, data)
		} else if !c.guest {
			n.handle(c.fp, data)
		}
	})
	if err != nil && intro { // it is only said once per connection, so start a new one, but not at once
		time.AfterFunc(30*time.Second, func() { n.with(func() { n.closeConn(id) }) })
	}
}

// introduce handles hello and requests: the only records a guest can send.
func (n *Node) introduce(c *conn, data []byte) {
	r := &reader{data}
	kind := r.u8()
	r.str(64)
	k := n.contacts.get(c.fp)
	n.changed()
	if kind == tHello {
		first := !c.hello
		c.hello = true
		if k == nil || !n.reachable(k) {
			return
		}
		if yes := r.flag(); k.Direct && k.Accepted != yes {
			k.Accepted = yes
			n.save()
			if yes && !c.guest { // from now on they may see our picture and recognise us over Bluetooth
				n.greet(c, k)
			}
		}
		k.delay = 0
		if first && !c.guest {
			n.sendWaiting(c)
			delete(n.fetches, c.fp)
			n.pump()
		}
		if k.Direct && !c.guest && len(r.b) >= 4 {
			n.faceNews(k, r.get(32))
		} else if len(r.b) >= 4 {
			r.get(32)
		}
		if len(r.b) >= 4 && !c.guest {
			n.learnMeshKey(c.fp, r.get(64))
		}
		return
	}
	secret := r.raw(16)
	q := &contact{Name: clip(strings.TrimSpace(r.str(256)), 40), Key: r.get(200), Onion: r.str(100), FP: c.fp, Accepted: true}
	// The key must be the one this connection was authenticated with.
	if subtle.ConstantTimeCompare(secret, n.inviteSecret) != 1 || fingerprintOf(q.Key) != c.fp || !onionName.MatchString(q.Onion) {
		if c.guest {
			n.closeConn(c.id)
		}
		return
	}
	if k != nil && k.Direct || n.blocked[c.fp] || n.requests.has(c.fp) || n.requests.len() >= maxRequests {
		return
	}
	if q.Name == "" {
		q.Name = "Someone"
	}
	n.requests.set(c.fp, q)
	n.save()
	n.announceNews(n.events.request)
}

func (n *Node) reply(fp string, record []byte) {
	if c := n.conn(fp); c != nil {
		n.record(c.id, record)
	}
}

func (n *Node) handle(from string, data []byte) {
	r := &reader{data}
	kind, id := r.u8(), r.str(64)
	sender := n.contacts.get(from)
	if sender == nil {
		return
	}
	ack := false
	switch kind {
	case tAck:
		n.pending = filter(n.pending, func(p *pending) bool { return p.Peer != from || p.ID != id })
		if strings.HasPrefix(id, "u") {
			n.pruneSoon()
		}
		for _, m := range n.messages {
			if m.ID == id {
				m.Waiting = without(m.Waiting, from)
			}
		}
		n.save()
	case tGet:
		n.serve(from, id, r.i32())
	case tPart:
		n.part(from, id, r.i32(), r.get(Piece))
	case tGone:
		for _, m := range n.messages {
			if m.ID == id && m.From == from && m.File != nil && !m.File.done() {
				m.File.Gone = true
			}
		}
		n.save()
		n.pump()
	case tGot:
		ack = true
		for _, m := range n.messages {
			if m.ID == id && m.From == n.fp && m.File != nil {
				m.File.Missing = without(m.File.Missing, from)
			}
		}
		n.save()
	case tMsg, tFile:
		gid, t, text := r.str(64), r.i64(), r.str(maxText)
		var file *attachment
		if kind == tFile {
			file = readAttachment(r)
		}
		fine := n.permitted(sender, gid)
		// A group message can arrive before the group itself: leave it unacknowledged and it is resent.
		ack = fine || n.leftBehind(gid)
		if !fine || !n.seen.add(from+id) {
			break
		}
		n.journal.fresh = append(n.journal.fresh, from+id)
		m := &message{ID: id, Chat: gid, From: from, Text: clip(text, maxChars), Time: t, File: file}
		if gid == "" {
			m.Chat = from
		}
		if file != nil {
			file.Blob = hex.EncodeToString(random(16))
			// Photos and voice messages arrive by themselves; anything bigger or stranger waits for a tap.
			// So does anything from someone we do not know ourselves, or from a group we have not joined.
			file.Wanted = sender.Direct && !n.invited(gid) && (file.Kind == "image" && file.Size <= autoImage || file.Kind == "voice" && file.Size <= autoVoice)
		}
		n.addMessage(m)
		n.save()
		if !n.invited(gid) {
			n.unread[m.Chat]++
			n.announceNews(n.events.message)
		}
	case tGroup:
		_, left := n.leftGroups[id]
		ack = left || n.acceptGroup(sender, id, r)
	case tGroupSet:
		ack = n.acceptGroupSet(sender, r)
		n.later(n.events.callChanged)
	case tGroupLeft:
		ack = true
		n.goodbye(sender, r)
	case tPlan:
		ack = n.acceptPlan(sender, id, r)
	case tMark:
		ack = n.acceptMark(sender, id, r)
	case tFaceAsk:
		if sender.Direct && sender.Accepted && n.face != "" {
			if b, err := n.vault.getPiece(n.face, 0); err == nil {
				n.reply(from, reliable(tFace, "f", b))
			}
		}
	case tFace:
		n.acceptFace(sender, r.b)
	case tCallInvite:
		gid := r.str(64)
		if !n.permitted(sender, gid) || n.invited(gid) {
			break
		}
		if n.call == nil && n.line.CompareAndSwap(nil, n) {
			chat := gid
			if gid == "" {
				chat = from
			}
			n.newCall(id, chat)
			n.call.ringing = true
			n.call.joined = []string{from}
			n.later(n.events.callChanged)
		} else if n.call == nil || n.call.id != id {
			n.reply(from, callSignal(tCallLeave, id, "")) // busy
		}
	case tCallAccept, tCallLeave:
		if n.call == nil || n.call.id != id || !contains(n.peers(n.call.chat), from) {
			break
		}
		if kind == tCallLeave {
			n.leftCall(from)
		} else if !contains(n.call.joined, from) && !n.callFull() {
			n.call.joined = append(n.call.joined, from)
			if !n.call.ringing {
				n.connected()
				n.reply(from, callSignal(tCallAccept, id, ""))
			}
		}
		n.later(n.events.callChanged)
	}
	if ack {
		n.reply(from, reliable(tAck, id, nil))
	}
	if kind == tFile || kind == tCallLeave {
		n.pump()
	}
	if kind == tAck || kind == tMsg || kind == tGroup || kind >= tFile {
		n.changed()
	}
}

func (n *Node) leftBehind(gid string) bool {
	_, left := n.leftGroups[gid]
	g := n.groups.get(gid)
	return left || g != nil && g.Out
}

func (n *Node) permitted(from *contact, gid string) bool {
	if gid == "" {
		return from.Direct
	}
	g := n.groups.get(gid)
	return g != nil && !g.Out && g.has(from.FP)
}

// ---- pictures ----

// setFace takes a small JPEG, or nil for none. Only accepted contacts ever get it.
func (n *Node) setFace(jpeg []byte) {
	if jpeg != nil && (len(jpeg) > maxFace || imageType(jpeg) != "image/jpeg") {
		fail("That picture cannot be used.")
	}
	old := n.face
	n.face, n.faceHash = "", nil
	if jpeg != nil {
		blob := hex.EncodeToString(random(16))
		if n.vault.putPiece(blob, 0, jpeg) != nil {
			fail("There is not enough space on this device.")
		}
		h := sha256.Sum256(jpeg)
		n.face, n.faceHash = blob, h[:]
	}
	if old != "" {
		n.dropBlob(old)
	}
	n.save()
	for _, c := range n.conns.all() {
		if k := n.contacts.get(c.fp); k != nil && !c.guest {
			n.greet(c, k)
		}
	}
	n.changed()
}

func (n *Node) faceNews(k *contact, hash []byte) {
	if bytes.Equal(hash, k.FaceHash) && (len(hash) == 0 || k.Face != "") {
		return
	}
	k.FaceHash = hash
	if len(hash) == 0 {
		if k.Face != "" {
			n.dropBlob(k.Face)
		}
		k.Face = ""
	} else {
		n.reply(k.FP, reliable(tFaceAsk, "f", nil))
	}
	n.save()
}

func (n *Node) acceptFace(k *contact, b []byte) {
	if h := sha256.Sum256(b); !k.Direct || len(b) > maxFace || !bytes.Equal(h[:], k.FaceHash) || imageType(b) != "image/jpeg" {
		return
	}
	blob := hex.EncodeToString(random(16))
	if n.vault.putPiece(blob, 0, b) != nil {
		return
	}
	if k.Face != "" {
		n.dropBlob(k.Face)
	}
	k.Face = blob
	n.save()
}

func (n *Node) faceData(blob string) []byte {
	known := blob == n.face
	for _, c := range n.contacts.all() {
		known = known || blob == c.Face
	}
	if blob == "" || !known {
		return nil
	}
	b, _ := n.vault.getPiece(blob, 0)
	return b
}

func (n *Node) faceOf(fp string) string {
	if fp == n.fp {
		return n.face
	}
	if c := n.contacts.get(fp); c != nil && c.Direct {
		return c.Face
	}
	return ""
}

// ---- calls ----

func (n *Node) newCall(id, chat string) {
	h := sha256.Sum256([]byte(id))
	n.call = &call{id: id, chat: chat, started: now(), tag: h[:8]}
}

func (n *Node) clearCall() { n.call = nil; n.line.CompareAndSwap(n, nil) }

func (n *Node) connected() {
	if !n.call.connected {
		n.call.connected, n.call.since = true, now()
	}
}

func callSignal(kind byte, id, gid string) []byte {
	w := new(writer).u8(kind).str(id)
	if kind == tCallInvite {
		w.str(gid)
	}
	return w.b
}

// sendSignal: call signals are only meaningful now, so they wait in memory briefly and are never stored.
func (n *Node) sendSignal(fp string, record []byte) {
	if c := n.conn(fp); c != nil {
		n.record(c.id, record)
		return
	}
	n.signals = append(n.signals, signal{fp, record, now() + signalMs})
	n.dial(n.contacts.get(fp), true)
}

// canCall says why not, before anyone is asked for the microphone.
func (n *Node) canCall(chat string) {
	reach := false
	for _, f := range n.peers(chat) {
		c := n.conn(f)
		reach = reach || c != nil && !c.nearby
	}
	if !reach && !n.internet() {
		fail("Calls need the internet. Messages still work over Bluetooth.")
	}
}

// callFull: everyone in a call sends their voice to everyone else, and more than this is too much for a phone over Tor.
func (n *Node) callFull() bool { return n.call != nil && len(n.call.joined) >= maxInCall-1 }

func (n *Node) startCall(chat string) {
	if n.call != nil || len(n.peers(chat)) == 0 {
		return
	}
	n.mustJoin(chat)
	n.canCall(chat)
	if !n.line.CompareAndSwap(nil, n) {
		fail("Finish your other call first.")
	}
	n.newCall(newID("c"), chat)
	n.call.outgoing = true
	gid := ""
	if n.groups.has(chat) {
		gid = chat
	}
	for _, f := range n.peers(chat) {
		n.sendSignal(f, callSignal(tCallInvite, n.call.id, gid))
	}
	n.later(n.events.callChanged)
}

func (n *Node) answer() {
	if n.call == nil || !n.call.ringing {
		return
	}
	n.call.ringing = false
	n.connected()
	for _, f := range n.peers(n.call.chat) {
		n.sendSignal(f, callSignal(tCallAccept, n.call.id, ""))
	}
	n.later(n.events.callChanged)
}

func (n *Node) hangUp() {
	if n.call != nil {
		n.endCall()
		n.later(n.events.callChanged)
	}
}

func (n *Node) endCall() {
	n.signals = nil
	for _, f := range n.peers(n.call.chat) {
		if c := n.conn(f); c != nil {
			n.record(c.id, callSignal(tCallLeave, n.call.id, ""))
		}
	}
	n.clearCall()
}

func (n *Node) leftCall(fp string) {
	was := contains(n.call.joined, fp)
	n.call.joined = without(n.call.joined, fp)
	if !n.groups.has(n.call.chat) || was && len(n.call.joined) == 0 {
		n.signals = nil
		n.clearCall()
	}
}

// sendAudio sends one voice frame to everyone who has joined.
func (n *Node) sendAudio(frame []byte) {
	n.with(func() {
		if n.call == nil || n.call.ringing {
			return
		}
		b := new(writer).raw(n.call.tag).i32(n.call.seq).raw(frame).b
		for _, f := range n.call.joined {
			if c := n.conn(f); c != nil && !c.nearby {
				n.sendMedia(c.id, b)
			}
		}
		n.call.seq++
	})
}

func (n *Node) media(id uint64, data []byte) {
	n.with(func() {
		c := n.conns.get(connKey(id))
		if c == nil || n.call == nil || n.call.ringing || len(data) != 12+encoded || !contains(n.call.joined, c.fp) || !bytes.Equal(data[:8], n.call.tag) {
			return
		}
		fp := c.fp
		n.later(func() { n.events.audio(n, fp, (&reader{data[8:]}).i32(), data[12:]) })
	})
}

func (n *Node) tick() {
	t := now()
	n.signals = filter(n.signals, func(s signal) bool { return s.expiry >= t })
	if n.call != nil && !n.call.connected && t-n.call.started > ringMs {
		n.endCall()
		n.later(n.events.callChanged)
	}
	if n.call == nil {
		n.missing = map[string]int64{}
	} else {
		for _, f := range append([]string(nil), n.call.joined...) {
			if n.conn(f) != nil {
				delete(n.missing, f)
				continue
			}
			n.dial(n.contacts.get(f), false)
			if since, ok := n.missing[f]; !ok {
				n.missing[f] = t
			} else if t-since > 45000 {
				delete(n.missing, f)
				n.leftCall(f)
				n.later(n.events.callChanged)
				if n.call == nil {
					break
				}
			}
		}
	}
	if n.pruneAt != 0 && t > n.pruneAt {
		n.pruneAt = 0
		n.prune()
		n.save()
		n.updateAllowed()
	}
	for _, c := range n.contacts.all() {
		n.dial(c, false)
	}
	// Fresh keys every hour: a new handshake replaces the connection. Unacknowledged items are resent.
	if n.call == nil {
		for _, c := range n.conns.all() {
			if c.outgoing && t-c.born > rekeyMs {
				n.closeConn(c.id)
			}
		}
	}
	if n.ticks++; n.ticks%20 == 0 { // resend everything unacknowledged to whoever is connected; receivers ignore duplicates
		for _, p := range n.pending {
			if c := n.conn(p.Peer); c != nil {
				n.record(c.id, p.Record)
			}
		}
	}
	if n.journal.problem != "" && t > n.journal.retryAt {
		n.journal.retryAt = t + retryMs
		n.saveAgain()
	}
	n.pump()
}

// ---- persistence ----

type stored struct {
	Version            int
	Name, Onion        string
	InviteSecret       []byte
	Contacts, Requests []*contact
	Groups             []*group
	Blocked, Hidden    []string
	Unread, LeftGroups map[string]int
	Settings           map[string]string
	Deleted            []string
	Face               string
	FaceHash           []byte
	Messages           []*message
	Plans              []*plan
	Pending            []*pending
}

func keysOf(m map[string]bool) []string {
	r := make([]string, 0, len(m))
	for k := range m {
		r = append(r, k)
	}
	sort.Strings(r)
	return r
}

func (n *Node) snapshot() stored {
	return stored{1, n.name, n.onion, n.inviteSecret, n.contacts.all(), n.requests.all(), n.groups.all(), keysOf(n.blocked), keysOf(n.hidden),
		n.unread, n.leftGroups, n.settings, n.deleted.keys, n.face, n.faceHash, n.messages, n.plans.all(), n.pending}
}

// forgetAll empties everything that is stored, before it is read again.
func (n *Node) forgetAll() {
	n.contacts, n.requests, n.groups, n.plans = ordered[*contact]{}, ordered[*contact]{}, ordered[*group]{}, ordered[*plan]{}
	n.blocked, n.hidden, n.unread, n.leftGroups, n.settings = map[string]bool{}, map[string]bool{}, map[string]int{}, map[string]int{}, map[string]string{}
	n.deleted = bounded{limit: n.deleted.limit}
}

func (n *Node) restoreFrom(b []byte) {
	if b == nil {
		return
	}
	var s stored
	if err := json.Unmarshal(b, &s); err != nil || s.Version != 1 {
		panic(failure("Stored data is unreadable."))
	}
	n.name, n.onion, n.inviteSecret, n.face, n.faceHash, n.messages, n.pending = s.Name, s.Onion, s.InviteSecret, s.Face, s.FaceHash, s.Messages, s.Pending
	for _, c := range s.Contacts {
		n.contacts.set(c.FP, c)
	}
	for _, c := range s.Requests {
		n.requests.set(c.FP, c)
	}
	for _, g := range s.Groups {
		n.groups.set(g.ID, g)
	}
	for _, p := range s.Plans {
		if p.Marks == nil {
			p.Marks = map[string]*mark{}
		}
		n.plans.set(p.ID, p)
	}
	for _, x := range s.Blocked {
		n.blocked[x] = true
	}
	for _, x := range s.Hidden {
		n.hidden[x] = true
	}
	for k, v := range s.Unread {
		n.unread[k] = v
	}
	for k, v := range s.LeftGroups {
		n.leftGroups[k] = v
	}
	for k, v := range s.Settings {
		n.settings[k] = v
	}
	for _, m := range n.messages {
		n.seen.add(m.From + m.ID)
	}
	for _, x := range s.Deleted {
		n.deleted.add(x)
		n.seen.add(x)
	}
}
