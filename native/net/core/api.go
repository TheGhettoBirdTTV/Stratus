package core

import (
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

func regexpMust(s string) *regexp.Regexp { return regexp.MustCompile(s) }

type obj = map[string]any

// platform is what only the device can do.
type platform interface {
	withMic(then func())
	setSpeaker(on bool)
	speaker() bool
	tell(name string, details obj) // small requests with no answer: share, copy, icon, look, camera, mic, save, shareApp
	// detail is what will happen, in full, for a payment. It comes from the engine that signs, not from the screens.
	confirm(who *profile, why, detail string, fresh bool, done func(secret, problem string))
	engine(who *profile, job, op, args, phrase string)
	push(script string)
	radioState() string
}

// api is everything the screens can see or do, as JSON.
type api struct {
	p       *profiles
	phone   platform
	audio   *phoneAudio
	device  string
	ai      *assistant
	updates *updates

	locked atomic.Bool // by a password for the app: only calls can be seen and answered

	mu     sync.Mutex
	jobs   map[string]*job
	quoted quotedPayment
}

// quotedPayment is the last payment the engine worked out, which is the only one it will sign.
type quotedPayment struct {
	who        *profile
	id, prompt string
}

var tuneName = regexpMust(`^(tone|ring)-[a-z]{1,20}$`)

var whileLocked = []string{"state", "levels", "answer", "hangup", "mute", "speaker", "look"}

type job struct {
	who    *profile
	op     string
	secret string
}

func text(v any) string { b, _ := json.Marshal(v); return string(b) }

var looks = []string{"garnet", "agate", "sulfur"}

func number(s string) int {
	n, err := strconv.Atoi(s)
	if err != nil {
		fail("That did not work. Try again.")
	}
	return n
}

func unbase64(s string) []byte {
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		fail("That could not be read.")
	}
	return b
}

func (a *api) call(method, x, y string) (answer string) {
	defer func() {
		switch e := recover().(type) {
		case nil:
		case failure:
			answer = text(obj{"error": string(e)})
		default:
			answer = text(obj{"error": "That did not work. Try again."})
		}
	}()
	if a.locked.Load() && !slices.Contains(whileLocked, method) {
		return "{}"
	}
	r := a.do(method, x, y)
	if r == nil {
		return "{}"
	}
	return text(r)
}

func (n *Node) setName(s string) {
	if s = clip(strings.TrimSpace(s), 40); s != "" {
		n.name = s
		n.save()
	}
}

func (n *Node) set(key, value string) { n.settings[key] = value; n.save() }

func (n *Node) setting(key string) (v string) { n.with(func() { v = n.settings[key] }); return }

func (a *api) do(method, x, y string) (out obj) {
	who := a.p.current()
	n := who.node
	switch method { // what does not simply act on the current identity
	case "state":
		return a.state()
	case "levels":
		return a.levels()
	case "startCall":
		if a.p.onCall() != nil {
			fail("Finish your other call first.")
		}
		n.with(func() { n.canCall(x) })
		a.phone.withMic(func() {
			defer func() { recover() }() // a call came in first
			n.with(func() { n.startCall(x) })
		})
		return nil
	case "answer":
		if p := a.p.onCall(); p != nil {
			full := false
			p.node.with(func() { full = p.node.callFull() })
			if full {
				fail("This call is full. Up to 16 people can talk at once.")
			}
		}
		a.phone.withMic(func() {
			if p := a.p.onCall(); p != nil {
				p.node.with(p.node.answer)
			}
		})
		return nil
	case "hangup":
		if p := a.p.onCall(); p != nil {
			p.node.with(p.node.hangUp)
		}
		return nil
	case "switch":
		a.p.switchTo(x)
		return nil
	case "newIdentity":
		icon, tone, ring, count := n.setting("icon"), n.setting("tone"), n.setting("ring"), len(a.p.all())
		p := a.p.add(x)
		// A different look by default, so it is obvious who you are being.
		p.node.with(func() {
			p.node.set("look", looks[count%len(looks)])
			p.node.set("icon", icon)
			p.node.set("tone", tone)
			p.node.set("ring", ring)
		})
		return nil
	case "update": // look for a new version and fetch it, or put it in place
		if x == "install" {
			a.updates.install()
		} else {
			a.updates.look()
		}
		return nil
	case "ai": // the AI assistant of the identity on screen: nothing to look, or what to change and to what
		if a.device != "desktop" {
			return nil
		}
		if x == "takeOver" {
			a.phone.withMic(a.ai.takeOver)
		} else if x != "" {
			a.ai.set(n, x, y)
		}
		return a.ai.view(n)
	case "erase":
		a.p.erase(x)
		return nil
	case "mute":
		a.audio.mu.Lock()
		a.audio.muted = x == "1"
		a.audio.mu.Unlock()
		return nil
	case "speaker":
		a.phone.setSpeaker(x == "1")
		return nil
	case "share", "copy":
		a.phone.tell(method, obj{"text": x})
		return nil
	case "look":
		a.phone.tell("look", obj{"color": x, "light": y == "1"})
		return nil
	case "camera", "shareApp":
		a.phone.tell(method, obj{})
		return nil
	case "mic":
		if a.p.onCall() != nil {
			fail("Finish your call first.")
		}
		a.phone.tell("mic", obj{})
		return nil
	case "set":
		if x == "wallet" || privateSetting(x) {
			return nil
		}
		if x == "bluetooth" {
			// There is no switch: everyone helps carry. This only asks the system to allow it.
			if s := a.phone.radioState(); s == "denied" || s == "off" {
				a.phone.tell("askBluetooth", obj{"state": s})
			}
			return nil
		}
		if x == "icon" || x == "tone" || x == "ring" {
			if x != "icon" && y != "" && y != "none" && !tuneName.MatchString(y) {
				fail("Unknown sound")
			}
			for _, p := range a.p.all() {
				must(p.node.with(func() { p.node.set(x, y) }))
			}
			if x == "icon" {
				a.phone.tell("icon", obj{"name": y})
			}
			return nil
		}
	case "wallet":
		a.wallet(who, x, y)
		return nil
	}
	err := n.with(func() {
		switch method {
		case "chat":
			out = a.chat(n, x)
		case "name":
			n.setName(x)
		case "send":
			if t := strings.TrimSpace(y); t != "" {
				n.post(x, t, nil)
			}
		case "read":
			n.markRead(x)
		case "invite":
			out = obj{"text": n.invite()}
		case "resetInvite":
			n.inviteSecret = random(16)
			n.save()
			n.updateMesh()
			out = obj{"text": n.invite()}
		case "readInvite":
			c := n.readInvite(x)
			out = obj{"fp": c.FP, "name": c.Name}
		case "add":
			out = obj{"id": n.addContact(x).FP}
		case "accept":
			n.acceptRequest(x)
		case "decline":
			n.declineRequest(x)
		case "group":
			out = obj{"id": n.createGroup(x, strings.Split(y, ",")).ID}
		case "remove":
			n.remove(x, y == "fresh")
		case "saveAgain":
			n.saveAgain()
		case "verify":
			if c := n.contacts.get(x); c != nil {
				c.Verified = y == "1"
				n.save()
			}
		case "set":
			n.set(x, y)
		case "get":
			if privateSetting(x) {
				fail("Unknown action")
			}
			out = obj{"value": n.settings[x]}
		case "begin":
			out = obj{"blob": n.beginFile()}
		case "bytes":
			n.addToFile(x, unbase64(y))
		case "discard":
			n.discardFile(x)
		case "sendFile": // blob, kind, name, type, width, height, milliseconds, waveform, thumbnail, caption
			f := strings.SplitN(y, "\n", 10)
			if len(f) < 10 {
				fail("That file cannot be sent.")
			}
			wave, _ := hex.DecodeString(f[7])
			n.sendFile(x, f[0], f[1], f[2], f[3], number(f[4]), number(f[5]), number(f[6]), wave, unbase64(f[8]), strings.TrimSpace(f[9]))
		case "download":
			n.download(x, y == "1")
		case "join":
			n.join(x)
		case "groupAdd":
			n.addToGroup(x, strings.Split(y, ","))
		case "groupRemove":
			n.removeFromGroup(x, y)
		case "groupAdmin":
			n.setAdmin(x, y, true)
		case "groupMember":
			n.setAdmin(x, y, false)
		case "groupOwner":
			n.makeOwner(x, y)
		case "picture":
			if x == "" {
				n.setFace(nil)
			} else {
				n.setFace(unbase64(x))
			}
		case "plans":
			out = obj{"plans": a.plans(n, pick(x == "", "*", x))}
		case "plan": // chat, then: id or nothing, "meeting" or "task", time, minutes, title, notes
			f := strings.SplitN(y, "\n", 6)
			if len(f) < 6 {
				fail("That did not work. Try again.")
			}
			at, err := strconv.ParseInt(f[2], 10, 64)
			if err != nil {
				fail("Choose a date and time.")
			}
			out = obj{"id": n.savePlan(f[0], x, f[1] == "meeting", f[4], f[5], at, number(f[3]))}
		case "planMark":
			n.markPlan(x, number(y))
		case "planDelete":
			n.deletePlan(x)
		case "deleteChat":
			n.deleteChat(x)
		case "delete":
			n.deleteMessage(x, y)
		case "save":
			f := n.attachment(x)
			if f == nil || !f.done() {
				fail("That file is not here yet.")
			}
			a.phone.tell("save", obj{"blob": x, "name": saveName(f), "type": f.Mime, "who": who.id})
		case "sound":
			f := n.attachment(x)
			if f == nil || f.Kind != "voice" || f.Size > 8<<20 || !f.done() {
				fail("That message is not here yet.")
			}
			out = obj{"data": base64.StdEncoding.EncodeToString(n.whole(f))}
		default:
			fail("Unknown action")
		}
	})
	if err != nil {
		fail(map[string]string{
			"resetInvite": "That did not work: the change could not be saved, so your old invite still works. Try again.",
			"remove":      pick(n.isBlocked(x), stillBlocked, errNotSaved.Error()),
			"decline":     stillBlocked,
			"send":        "That could not be saved, so it was not sent. This device may be full.",
			"sendFile":    "That could not be saved, so it was not sent. This device may be full.",
			"saveAgain":   "It still cannot be saved. Make some space on this device and try again.",
			"verify":      "That could not be saved, so they are still shown as before. Try again.",
			"accept":      "That could not be saved, so they are not a contact yet. Try again.",
		}[method], errNotSaved.Error())
	}
	return
}

func (n *Node) isBlocked(fp string) (yes bool) { n.with(func() { yes = n.blocked[fp] }); return }

// whole is an attachment's decrypted contents.
func (n *Node) whole(f *attachment) []byte {
	b := make([]byte, 0, f.Size)
	for i := range f.pieces() {
		p, err := n.vault.getPiece(f.Blob, i)
		if err != nil {
			fail("That could not be read.")
		}
		b = append(b, p...)
	}
	return b
}

func saveName(f *attachment) string {
	if f.Name != "" {
		return f.Name
	}
	end := ".jpg"
	if f.Kind == "voice" {
		end = pick(f.Mime == "audio/mp4", ".m4a", ".webm")
	}
	return pick(f.Kind == "voice", "Voice message ", "Photo ") + time.Now().Format("2006-01-02 15.04.05") + end
}

// ---- the wallet. The page asks; the phrase never reaches it except to be shown on request. ----

var openOps = []string{"overview", "address", "check", "price", "quote", "broadcast", "status", "support"}

func (a *api) wallet(who *profile, id, request string) {
	op, args, found := strings.Cut(request, "\n")
	if !found {
		args = "{}"
	}
	j := &job{who: who, op: op}
	start := func() {
		a.mu.Lock()
		a.jobs[id] = j
		a.mu.Unlock()
	}
	if slices.Contains(openOps, op) {
		start()
		a.phone.engine(who, id, op, args, "")
		return
	}
	fresh, have := op == "create" || op == "restore", who.node.setting("wallet") != ""
	if !fresh && !slices.Contains([]string{"sign", "reveal", "forget"}, op) {
		fail("Unknown action")
	}
	if fresh && have {
		fail("This identity already has a wallet.")
	}
	if !fresh && !have {
		fail("This identity has no wallet yet.")
	}
	start()
	detail := ""
	if op == "sign" {
		var q struct{ ID string }
		json.Unmarshal([]byte(args), &q)
		a.mu.Lock()
		if a.quoted.who == who && a.quoted.id == q.ID && q.ID != "" {
			detail = a.quoted.prompt
		}
		a.mu.Unlock()
		if detail == "" { // never ask for a password without saying what for
			a.finish(id, obj{"error": "That took a while and the numbers may have changed. Start the payment again."})
			return
		}
	}
	why := map[string]string{"sign": "Confirm this payment", "reveal": "Show the recovery phrase", "forget": "Remove this wallet"}[op]
	a.phone.confirm(who, pick(fresh, "Protect your wallet", why), detail, fresh, func(secret, problem string) {
		if problem != "" {
			a.finish(id, obj{"error": problem})
			return
		}
		if fresh {
			j.secret = secret
			a.phone.engine(who, id, op, args, "")
			return
		}
		if op == "forget" {
			if err := who.node.with(func() {
				for _, k := range []string{"wallet", "walletBtc", "walletLog", "walletSafe"} {
					who.node.set(k, "")
				}
			}); err != nil {
				a.finish(id, obj{"error": errNotSaved.Error()})
				return
			}
			if err := who.disk.forgetPhrase(); err != nil {
				a.finish(id, obj{"error": "The wallet is gone from Strata, but its file could not be deleted from this device."})
				return
			}
			a.finish(id, obj{})
			return
		}
		phrase, err := who.disk.getPhrase(secret)
		if err != nil {
			a.finish(id, obj{"error": "That did not unlock the wallet. Try again, or restore it from its recovery phrase."})
		} else if op == "sign" {
			a.phone.engine(who, id, op, args, phrase)
		} else {
			a.finish(id, obj{"phrase": phrase})
		}
	})
}

// walletDone is called by the engine. phrase is only set when one was just made or restored.
func (a *api) walletDone(id, result, phrase string) {
	a.mu.Lock()
	j := a.jobs[id]
	a.mu.Unlock()
	if j == nil {
		return
	}
	if j.op == "quote" {
		var q struct{ ID, Prompt string }
		json.Unmarshal([]byte(result), &q)
		a.mu.Lock()
		a.quoted = quotedPayment{j.who, q.ID, q.Prompt}
		a.mu.Unlock()
	}
	if phrase != "" {
		if j.op != "create" && j.op != "restore" {
			return
		}
		back := ""
		if err := j.who.disk.putPhrase(phrase, j.secret); err == nil {
			back, _ = j.who.disk.getPhrase(j.secret)
		}
		if back != phrase { // before any money depends on it
			result = text(obj{"error": "The wallet could not be stored safely, so it was not created."})
		} else if j.who.node.with(func() {
			j.who.node.set("wallet", result)
			if j.op == "restore" {
				j.who.node.set("walletSafe", "1")
			}
		}) != nil {
			j.who.disk.forgetPhrase()
			result = text(obj{"error": "The wallet could not be stored safely, so it was not created."})
		}
	}
	a.finish(id, json.RawMessage(result))
}

func (a *api) finish(id string, result any) {
	a.mu.Lock()
	j := a.jobs[id]
	delete(a.jobs, id)
	a.mu.Unlock()
	// Never into the screen of another identity that has been switched to meanwhile.
	if j != nil && j.who == a.p.current() {
		a.phone.push("app.wallet(" + text(id) + "," + text(text(result)) + ")")
	}
}

// ---- what the screens show ----

func preview(m *message) string {
	if m == nil {
		return ""
	}
	t := clip(m.Text, 120)
	if m.File == nil {
		return t
	}
	if t != "" {
		return pick(m.File.Kind == "image", "Photo: "+t, t)
	}
	switch m.File.Kind {
	case "voice":
		return "Voice message"
	case "image":
		return "Photo"
	}
	return m.File.Name
}

func (a *api) state() obj {
	everyone, on := a.p.all(), a.p.onCall()
	var now any
	if on != nil {
		on.node.with(func() {
			n, k := on.node, on.node.call
			if k == nil {
				return
			}
			joined := []obj{}
			for _, f := range k.joined {
				joined = append(joined, obj{"fp": f, "pic": n.faceOf(f), "name": n.title(f), "online": n.conn(f) != nil})
			}
			a.audio.mu.Lock()
			muted := a.audio.muted
			a.audio.mu.Unlock()
			now = obj{"id": k.id, "chat": k.chat, "pic": n.faceOf(k.chat), "name": n.title(k.chat), "group": n.groups.has(k.chat), "ringing": k.ringing, "connected": k.connected,
				"since": k.since, "joined": joined, "muted": muted, "speaker": a.phone.speaker(), "as": pick(len(everyone) > 1, n.name, ""), "robot": a.ai != nil && a.ai.onPhone()}
		})
	}
	if a.locked.Load() { // the call itself, without pictures or which identity it is for
		if c, ok := now.(obj); ok {
			c["pic"], c["as"] = "", ""
			for _, j := range c["joined"].([]obj) {
				j["pic"] = ""
			}
		}
		return obj{"locked": true, "device": a.device, "call": now, "look": a.p.current().node.setting("look")}
	}
	cur := a.p.current()
	people, chats, requests := []obj{}, []obj{}, []obj{}
	for _, p := range everyone {
		p.node.with(func() {
			people = append(people, obj{"id": p.id, "name": p.node.name, "fp": p.node.fp, "pic": p.node.face, "unread": p.node.unreadTotal(), "current": p == cur})
		})
	}
	n := cur.node
	var out obj
	n.with(func() {
		last := map[string]*message{}
		for _, m := range n.messages {
			last[m.Chat] = m
		}
		for _, g := range n.groups.all() {
			chats = append(chats, n.summary(g.ID, g.Name, g, nil, last[g.ID]))
		}
		for _, c := range n.contacts.all() {
			if c.Direct {
				chats = append(chats, n.summary(c.FP, c.Name, nil, c, last[c.FP]))
			}
		}
		for _, c := range n.requests.all() {
			requests = append(requests, obj{"fp": c.FP, "name": c.Name})
		}
		out = obj{"locked": false, "device": a.device, "name": n.name, "fp": n.fp, "pic": n.face, "tor": n.torPercent, "ready": n.isReady(), "look": n.settings["look"], "tone": n.settings["tone"], "ring": n.settings["ring"], "wallet": n.settings["wallet"] != "",
			"icon": n.settings["icon"], "internet": n.hasNetwork(), "unsaved": n.journal.problem, "bluetooth": obj{"state": a.phone.radioState(), "near": len(n.near)}, "chats": chats, "requests": requests, "identities": people, "identity": cur.id, "call": now, "ai": n.aiSettings().On, "update": a.updates.show()}
	})
	return out
}

func (n *Node) summary(id, name string, g *group, c *contact, m *message) obj {
	s := obj{"id": id, "by": "", "pic": n.faceOf(id), "name": name, "group": g != nil, "out": g != nil && g.Out, "admin": g != nil && g.Admin == n.fp && len(g.Members) > 1, "size": 0,
		"online": g == nil && n.conn(id) != nil, "nearby": n.isNearby(id), "accepted": c == nil || c.Accepted, "verified": c != nil && c.Verified, "unread": n.unread[id], "hidden": n.hidden[id],
		"text": preview(m), "time": 0, "mine": false, "note": false, "from": ""}
	if g != nil {
		s["size"] = len(g.Members)
	}
	if n.invited(id) {
		s["by"] = n.title(n.settings["ask:"+id])
		s["text"] = "Invited by " + n.title(n.settings["ask:"+id])
		m = nil
	}
	if m != nil {
		s["time"], s["mine"], s["note"], s["from"] = m.Time, m.From == n.fp, m.Note, n.title(m.From)
	}
	return s
}

func (a *api) chat(n *Node, id string) obj {
	g, c := n.groups.get(id), n.contacts.get(id)
	if g == nil && (c == nil || !c.Direct) {
		fail("This chat is gone.")
	}
	messages, members := []obj{}, []obj{}
	for _, m := range n.history(id) {
		mine := m.From == n.fp
		messages = append(messages, obj{"id": m.ID, "note": m.Note, "pic": n.faceOf(m.From), "text": m.Text, "time": m.Time, "mine": mine, "from": m.From, "name": pick(mine, "", n.title(m.From)),
			"waiting": len(m.Waiting), "file": n.fileView(m)})
	}
	if g != nil {
		for _, f := range g.Members {
			me := f == n.fp
			members = append(members, obj{"fp": f, "pic": n.faceOf(f), "admin": g.admin(f), "owner": f == g.Admin, "name": pick(me, n.name, n.title(f)), "me": me, "known": me || n.contacts.has(f) && n.contacts.get(f).Direct, "online": me || n.conn(f) != nil})
		}
	}
	by := ""
	if n.invited(id) {
		by = n.title(n.settings["ask:"+id])
	}
	return obj{"id": id, "by": by, "pic": n.faceOf(id), "name": n.title(id), "group": g != nil, "out": g != nil && g.Out, "admin": g != nil && !g.Out && g.admin(n.fp), "owner": g != nil && g.Admin == n.fp, "members": members,
		"online": g == nil && n.conn(id) != nil, "nearby": n.isNearby(id), "accepted": c == nil || c.Accepted, "verified": c != nil && c.Verified, "plans": a.plans(n, id), "messages": messages}
}

func (a *api) plans(n *Node, chat string) []obj {
	r := []obj{}
	you := func(fp string) string { return pick(fp == n.fp, "You", n.title(fp)) }
	for _, p := range n.plansIn(chat) {
		g := n.groups.get(p.Chat)
		yes, no, quiet, done, doneAt, me := []string{}, []string{}, []string{}, "", int64(0), 0
		if p.Meeting {
			me = p.coming(n.fp)
			who := []string{n.fp, p.Chat}
			if g != nil {
				who = g.Members
			}
			for _, f := range who {
				if p.Chat == "" {
					break
				}
				switch p.coming(f) {
				case 1:
					yes = append(yes, you(f))
				case -1:
					no = append(no, you(f))
				default:
					quiet = append(quiet, you(f))
				}
			}
		} else if by := p.doneBy(); by != "" {
			done, doneAt = you(by), p.doneAt()
		}
		r = append(r, obj{"id": p.ID, "chat": p.Chat, "where": pick(p.Chat == "", "", n.title(p.Chat)), "group": g != nil, "meeting": p.Meeting, "title": p.Title, "notes": p.Notes, "at": p.At,
			"mins": p.Mins, "created": p.Created, "owner": you(p.Owner), "change": n.canChange(p), "done": done, "doneAt": doneAt, "coming": yes, "away": no, "unsaid": quiet, "me": me})
	}
	return r
}

func (a *api) levels() obj {
	l := []obj{}
	if on := a.p.onCall(); on != nil {
		var joined []string
		on.node.with(func() {
			if on.node.call != nil {
				joined = slices.Clone(on.node.call.joined)
			}
		})
		for _, f := range joined {
			l = append(l, obj{"fp": f, "level": a.audio.level(f)})
		}
	}
	return obj{"me": a.audio.level(""), "peers": l}
}

// picture answers the page's picture requests: "blob/NAME", "thumb/NAME" and "face/NAME". Nil means refuse.
func (a *api) picture(path string) (kind string, b []byte) {
	defer func() {
		if recover() != nil {
			kind, b = "", nil
		}
	}()
	if a.locked.Load() {
		return "", nil
	}
	what, name, _ := strings.Cut(path, "/")
	if what == "face" {
		for _, p := range a.p.all() {
			p.node.with(func() {
				if b == nil {
					b = p.node.faceData(name)
				}
			})
		}
		if b == nil {
			return "", nil
		}
		return "image/jpeg", b
	}
	n := a.p.current().node
	n.with(func() {
		f := n.attachment(name)
		if f == nil || f.Kind != "image" {
			return
		}
		if what == "thumb" {
			b = f.Thumb
		} else if what == "blob" && f.done() {
			b = n.whole(f)
		}
	})
	if kind = imageType(b); kind == "" {
		return "", nil
	}
	return kind, b
}

func (n *Node) fileView(m *message) any {
	f := m.File
	if f == nil {
		return nil
	}
	part := 100 * f.Got / f.pieces()
	if m.From == n.fp {
		sum, started := 0, 0
		for _, p := range f.Missing {
			if s := f.sent[p]; s > 0 {
				sum += s * 100 / f.pieces()
				started++
			}
		}
		part = sum / max(1, started)
	}
	return obj{"blob": f.Blob, "kind": f.Kind, "name": f.Name, "size": f.Size, "w": f.W, "h": f.H, "ms": f.Ms, "wave": hex.EncodeToString(f.Wave), "thumb": imageType(f.Thumb) != "",
		"done": f.done(), "wanted": f.Wanted, "held": m.From != n.fp && n.held(m.From, f), "gone": f.Gone, "part": part, "missing": len(f.Missing)}
}
