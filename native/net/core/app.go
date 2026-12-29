package core

import (
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

// App connects the core to the program around it: Electron on Mac and Windows, Swift on iPhone. Both sides send small
// JSON messages, described by the cases in Handle and the calls to emit.
type App struct {
	Dir       string // where everything is kept
	Master    []byte // 32 bytes that the system's own key store keeps for us
	Tor       string // the tor program; or RunTor, where there cannot be one
	RunTor    func(settings string) (io.ReadCloser, func(), error)
	TorConfig string // tests only
	Version   string // of this app, to know what is newer; empty where updates come from elsewhere
	Update    string // the file of a release that is for this device; empty if it cannot install one by itself
	Device    string // "desktop" or "ios", for wording
	Ahead     bool   // reminders are handed over in advance, because we may not be running when they are due
	Emit      func(message []byte)

	api     *api
	ai      *assistant
	updates *updates
	told    string // the update that was last announced; u.mu held
	sound   *phoneAudio
	loud    bool
	mu      sync.Mutex
	count   int
	waiting map[string]func(a, b string)
	planned string
	quit    chan struct{}
	pulse   *time.Timer
	radioOn string // what the radio last said: on, off, denied, none, or nothing yet
}

func (a *App) emit(kind string, m obj) { m["t"] = kind; b, _ := json.Marshal(m); a.Emit(b) }

func (a *App) Start() error {
	a.waiting, a.quit = map[string]func(a, b string){}, make(chan struct{})
	if a.RunTor == nil {
		a.RunTor = torProgram(a.Tor)
	}
	p := &profiles{dir: a.Dir, master: a.Master, events: a}
	p.tor = newTor(a.Dir+string(os.PathSeparator)+"tor", a.TorConfig, a.RunTor)
	a.sound = &phoneAudio{send: func(b []byte) {
		if x := p.onCall(); x != nil {
			x.node.sendAudio(b)
		}
	}, play: func(pcm []int16, loudest string) {
		b := make([]byte, 0, 2*len(pcm))
		for _, s := range pcm {
			b = binary.LittleEndian.AppendUint16(b, uint16(s))
		}
		a.emit("play", obj{"a": base64.StdEncoding.EncodeToString(b), "who": loudest})
	}}
	a.updates = &updates{app: a, kind: a.Update}
	a.api = &api{p: p, phone: a, updates: a.updates, audio: a.sound, device: a.Device, jobs: map[string]*job{}}
	if err := p.start(); err != nil {
		return err
	}
	a.bluetooth()
	a.ai = newAssistant(a)
	a.api.ai = a.ai
	if a.Device == "desktop" {
		go a.ai.watch(a.quit)
	}
	go func() {
		for {
			select {
			case <-a.quit:
				return
			case <-time.After(5 * time.Second):
				a.remind()
				a.updates.due()
			}
		}
	}()
	return nil
}

func (a *App) Stop() { close(a.quit); a.ai.stop(); a.sound.stop(); a.api.p.stop() }

// ask waits for an answer from the program around us.
func (a *App) ask(kind string, m obj, answer func(a, b string)) {
	a.mu.Lock()
	a.count++
	id := strconv.Itoa(a.count)
	a.waiting[id] = answer
	a.mu.Unlock()
	m["id"] = id
	a.emit(kind, m)
}

type request struct{ T, ID, M, A, B, Who string }

// Handle takes one message. It never blocks for long, and may be called from anywhere.
func (a *App) Handle(message []byte) {
	var q request
	if json.Unmarshal(message, &q) != nil {
		return
	}
	reply := func(m obj) { m["id"] = q.ID; a.emit("reply", m) }
	switch q.T {
	case "call": // the page's Native.call
		go func() { reply(obj{"a": a.api.call(q.M, q.A, q.B)}) }()
	case "picture":
		go func() {
			kind, b := a.api.picture(q.A)
			reply(obj{"kind": kind, "a": base64.StdEncoding.EncodeToString(b)})
		}()
	case "http": // for the wallet engine of the identity named in Who
		x := a.find(q.Who)
		if x == nil {
			reply(obj{"status": 0, "a": ""})
			return
		}
		x.node.http(q.M, q.A, q.B, func(status int, body string) { reply(obj{"status": status, "a": body}) })
	case "engineDone":
		go a.api.walletDone(q.ID, q.A, q.B)
	case "answer":
		a.mu.Lock()
		f := a.waiting[q.ID]
		delete(a.waiting, q.ID)
		a.mu.Unlock()
		if f != nil {
			go f(q.A, q.B)
		}
	case "mic":
		b, _ := base64.StdEncoding.DecodeString(q.A)
		pcm := make([]int16, len(b)/2)
		for i := range pcm {
			pcm[i] = int16(binary.LittleEndian.Uint16(b[2*i:]))
		}
		a.sound.mic(pcm)
	case "speech": // what someone said in a call that the AI takes, in writing
		go a.ai.overheard(q.Who, q.A)
	case "speechFailed":
		a.ai.report(errors.New("This computer could not write down what people say, so the assistant hears nothing in calls."))
	case "save": // writes a decrypted copy where the user chose
		go func() { reply(obj{"ok": a.saveTo(q.Who, q.A, q.B)}) }()
	case "online": // whether there is any network at all
		go func() {
			for i, x := range a.api.p.all() {
				x.node.setOnline(q.A == "1", i == 0)
			}
		}()
	case "radio": // what the Bluetooth radio reports: "up LINK SIZE", "data LINK HEX", "down LINK", "state WORD"
		a.radioSaid(q.A)
	case "network":
		go func() {
			for i, x := range a.api.p.all() {
				x.node.networkChanged(i == 0)
			}
		}()
	case "lock": // by the program around us: until it says otherwise, only calls can be seen and answered
		a.api.locked.Store(q.A == "1")
		a.changed()
	case "wake": // the system may have closed our sockets while we were suspended
		go func() {
			for i, x := range a.api.p.all() {
				x.node.relaunch()
				time.AfterFunc(4*time.Second, func() { x.node.networkChanged(i == 0) })
			}
		}()
	}
}

func (a *App) find(id string) *profile {
	for _, x := range a.api.p.all() {
		if x.id == id {
			return x
		}
	}
	return nil
}

func (a *App) saveTo(who, blob, path string) (ok bool) {
	defer func() { ok = recover() == nil && ok }()
	x := a.find(who)
	if x == nil {
		return false
	}
	var f *attachment
	mine := false
	x.node.with(func() {
		for _, m := range x.node.messages {
			if m.File != nil && m.File.Blob == blob {
				f, mine = m.File, m.From == x.node.fp
			}
		}
	})
	if f == nil {
		return false
	}
	out, err := os.OpenFile(path, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0600)
	if err != nil {
		return false
	}
	defer func() {
		if out.Close() != nil || ok && !mine && markForeign(path) != nil {
			ok = false
		}
		if !ok {
			os.Remove(path) // half a file, or one without its warning
		}
	}()
	for i := range f.pieces() {
		b, err := x.disk.getPiece(blob, i)
		if err != nil {
			return false
		}
		if _, err := out.Write(b); err != nil {
			return false
		}
	}
	return true
}

// ---- listener: news from the identities. Notifications never say who or what. ----

func (a *App) changed() {
	// Many changes at once become one redraw.
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.pulse == nil {
		a.pulse = time.AfterFunc(30*time.Millisecond, func() {
			a.mu.Lock()
			a.pulse = nil
			a.mu.Unlock()
			unread := 0
			for _, x := range a.api.p.all() {
				x.node.with(func() { unread += x.node.unreadTotal() })
			}
			a.emit("changed", obj{"unread": unread})
			if a.ai != nil {
				a.ai.nudge()
			}
			a.handOver()
		})
	}
}

// tone is the sound someone chose for news: a name, "none", or nothing for the system's own.
func (a *App) tone() string { return a.api.p.current().node.setting("tone") }

func (a *App) message() {
	a.emit("news", obj{"title": "New message", "text": "Open Strata to read it", "sound": a.tone()})
}
func (a *App) request() {
	a.emit("news", obj{"title": "Someone wants to connect", "text": "Open Strata to see who", "sound": a.tone()})
}
func (a *App) plan(news string) {
	a.emit("news", obj{"title": news, "text": "Open Strata to see it", "calendar": true, "sound": a.tone()})
}

func (a *App) callChanged() {
	ringing, talking, robot := false, false, false
	var on *Node
	id := ""
	if x := a.api.p.onCall(); x != nil {
		x.node.with(func() {
			if c := x.node.call; c != nil {
				on, id, ringing, talking = x.node, c.id, c.ringing, !c.ringing && c.connected
			}
		})
	}
	if a.ai != nil {
		robot = a.ai.callChanged(on, id, talking)
	}
	a.sound.robot(robot)
	if talking {
		a.sound.start()
	} else {
		a.sound.stop()
	}
	a.emit("line", obj{"ringing": ringing, "talking": talking, "robot": robot, "ring": a.api.p.current().node.setting("ring")})
	a.changed()
}

func (a *App) audio(from *Node, peer string, seq int, frame []byte) {
	if a.api.p.line.Load() == from {
		a.sound.receive(peer, seq, frame)
	}
}

func (a *App) remind() {
	if a.Ahead {
		return
	}
	cur := a.api.p.current()
	for _, x := range a.api.p.all() {
		var due []string
		x.node.with(func() { due = x.node.remind(now()) })
		for _, s := range due {
			a.emit("news", obj{"title": s + pick(x == cur, "", ", for another identity"), "text": "Open Strata to see it", "calendar": true, "always": true, "sound": a.tone()})
		}
	}
}

// handOver gives the system all coming reminders, whenever they have changed.
func (a *App) handOver() {
	if !a.Ahead {
		return
	}
	l := []reminder{}
	for _, x := range a.api.p.all() {
		x.node.with(func() { l = append(l, x.node.upcoming()...) })
	}
	sound := a.tone()
	s := text(l) + sound
	a.mu.Lock()
	same := s == a.planned
	a.planned = s
	a.mu.Unlock()
	if !same {
		a.emit("reminders", obj{"list": l, "sound": sound})
	}
}

// ---- the Bluetooth radio, which is outside: we say "on", "off", "send LINK HEX" and "close LINK" ----

func (a *App) radioSaid(line string) {
	f := strings.Fields(line)
	if len(f) < 2 {
		return
	}
	if line == "state restart" { // the radio program stopped by itself
		a.api.p.useMesh(false)
		a.bluetooth()
		return
	}
	if f[0] == "state" {
		a.mu.Lock()
		a.radioOn = f[1]
		a.mu.Unlock()
		a.changed()
		return
	}
	n := a.api.p.current().node
	id, _ := strconv.Atoi(f[1])
	switch {
	case f[0] == "up" && len(f) == 3:
		mtu, _ := strconv.Atoi(f[2])
		n.radio(1, id, mtu, nil)
	case f[0] == "data" && len(f) == 3:
		b, _ := hex.DecodeString(f[2])
		n.radio(2, id, 0, b)
	case f[0] == "down":
		n.radio(3, id, 0, nil)
	}
}

func (a *App) radio(from *Node, link int, data []byte) {
	if from != a.api.p.current().node {
		return
	}
	if len(data) == 0 {
		a.emit("radio", obj{"a": "close " + strconv.Itoa(link)})
	} else {
		a.emit("radio", obj{"a": "send " + strconv.Itoa(link) + " " + hex.EncodeToString(data)})
	}
}

func (a *App) radioReset(from *Node) {
	if from == a.api.p.current().node {
		a.emit("radio", obj{"a": "off"})
		a.emit("radio", obj{"a": "on"})
	}
}

// bluetooth is always on: a network that is there in an emergency needs every device to help carry.
func (a *App) bluetooth() { a.api.p.useMesh(true) }

func (a *App) radioState() string { a.mu.Lock(); defer a.mu.Unlock(); return a.radioOn }

// ---- platform ----

func (a *App) withMic(then func()) {
	a.ask("withMic", obj{}, func(yes, _ string) {
		if yes == "1" {
			then()
		}
	})
}

func (a *App) setSpeaker(on bool) {
	a.mu.Lock()
	a.loud = on
	a.mu.Unlock()
	a.emit("speaker", obj{"on": on})
	a.changed()
}

func (a *App) speaker() bool { a.mu.Lock(); defer a.mu.Unlock(); return a.loud }

func (a *App) tell(name string, details obj) { a.emit(name, details) }

func (a *App) confirm(who *profile, why, detail string, fresh bool, done func(secret, problem string)) {
	a.ask("confirm", obj{"who": who.id, "why": why, "detail": detail, "fresh": fresh}, done)
}

func (a *App) engine(who *profile, id, op, args, phrase string) {
	a.emit("engine", obj{"who": who.id, "id": id, "op": op, "args": args, "phrase": phrase})
}

func (a *App) push(script string) { a.emit("push", obj{"script": script}) }
