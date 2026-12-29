package core

import (
	"path/filepath"
	"sync"
	"time"
)

// updates keeps this app at the newest version. Looking for one, checking it and fetching it is done by the transport
// (transport/update.go); putting it in place is done by the program around us, which knows the system.
type updates struct {
	app  *App
	kind string // the file of a release that is for this device; empty where only a notice is possible

	mu               sync.Mutex
	state            string // "", asking, none, new, loading, ready, failed
	version          string
	percent          int
	notes, path      string
	looked, answered time.Time // when we last asked, and last got a proper answer
}

const (
	lookEvery = 6 * time.Hour
	lookAgain = 30 * time.Minute // after one that failed
)

func (u *updates) show() any {
	if u == nil || u.app.Version == "" {
		return nil
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	at := int64(0)
	if !u.answered.IsZero() {
		at = u.answered.UnixMilli()
	}
	return obj{"now": u.app.Version, "state": u.state, "version": u.version, "percent": u.percent, "notes": u.notes, "checked": at, "self": u.kind != ""}
}

// look asks the identity on screen, or rather its transport, whether there is something newer.
func (u *updates) look() {
	if u.app.Version == "" {
		return
	}
	n := u.app.api.p.current().node
	n.with(func() {
		u.mu.Lock()
		defer u.mu.Unlock()
		u.looked = time.Now()
		if u.state == "asking" || u.state == "loading" {
			return
		}
		if !n.ready || n.torPercent < 100 {
			u.fail()
			return
		}
		if u.state != "ready" {
			u.state = "asking"
		}
		n.send(17, new(writer).str(filepath.Join(u.app.Dir, "update")).str(u.kind).str(u.app.Version).u8(1))
	})
	u.app.changed()
}

// due is called every few seconds.
func (u *updates) due() {
	if u.app.Version == "" {
		return
	}
	n := u.app.api.p.current().node
	online := false
	n.with(func() { online = n.ready && n.torPercent == 100 && n.hasNetwork() })
	u.mu.Lock()
	wait := lookEvery
	if u.state == "failed" {
		wait = lookAgain
	}
	now := online && u.state != "asking" && u.state != "loading" && time.Since(u.looked) > wait
	u.mu.Unlock()
	if now {
		u.look()
	}
}

// fail keeps what is already here and checked. u.mu held.
func (u *updates) fail() {
	if u.state != "ready" {
		u.state = "failed"
	}
}

// update is what the transport found: 0 nothing, 1 something new, 2 on its way, 3 here and checked, 4 failed.
func (a *App) update(state int, version string, percent int, notes, path string) {
	u := a.updates
	if u == nil {
		return
	}
	u.mu.Lock()
	fresh := false
	if state == 4 {
		u.fail()
	} else if state >= 0 && state < 4 {
		was := u.state + u.version
		u.state, u.version, u.percent, u.notes, u.path = []string{"none", "new", "loading", "ready"}[state], version, percent, notes, path
		u.answered = time.Now()
		fresh = (state == 3 || state == 1 && u.kind == "") && was != u.state+u.version && u.version != u.app.told
		if fresh {
			u.app.told = u.version
		}
	}
	u.mu.Unlock()
	if fresh {
		a.emit("updateReady", obj{"version": version, "path": path})
	}
	a.changed()
}

// lost: the transport ended, and with it whatever it was fetching. It goes on from there next time.
func (a *App) lost() {
	u := a.updates
	if u == nil {
		return
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.state == "asking" || u.state == "loading" {
		u.fail()
	}
}

// install hands over to the program around us.
func (u *updates) install() {
	u.mu.Lock()
	state, version, path := u.state, u.version, u.path
	u.mu.Unlock()
	if state != "ready" && !(state == "new" && u.kind == "") {
		fail("There is nothing to install yet.")
	}
	if u.app.api.p.onCall() != nil {
		fail("Finish your call first.")
	}
	u.app.emit("install", obj{"version": version, "path": path})
}
