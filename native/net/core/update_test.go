package core

import (
	"encoding/json"
	"testing"
)

// What the screens and the program around us are told while an update comes in.
func TestUpdates(t *testing.T) {
	var said []string
	a := &App{Version: "0.10.0", Emit: func(b []byte) {
		var m struct{ T, Path string }
		json.Unmarshal(b, &m)
		if m.T == "updateReady" || m.T == "install" {
			said = append(said, m.T+" "+m.Path)
		}
	}}
	p := &profiles{dir: t.TempDir(), master: make([]byte, 32), events: a}
	a.updates = &updates{app: a, kind: "x.dmg"}
	a.api = &api{p: p, phone: a, updates: a.updates, jobs: map[string]*job{}}
	is := func(want string) {
		t.Helper()
		if s := a.updates.show().(obj)["state"]; s != want {
			t.Fatal(s, "instead of", want)
		}
	}
	refused := func() (r bool) { defer func() { r = recover() != nil }(); a.updates.install(); return }
	is("")
	a.update(1, "0.11.0", 0, "", "")
	is("new")
	if !refused() || len(said) != 0 {
		t.Fatal("something that is not here yet cannot be installed, and is no news", said)
	}
	a.update(2, "0.11.0", 50, "", "")
	a.lost()
	is("failed")
	a.update(3, "0.11.0", 100, "Better.", "/x.dmg")
	a.update(3, "0.11.0", 100, "Better.", "/x.dmg")
	a.update(4, "", 0, "", "")
	a.lost()
	is("ready")
	if refused() || len(said) != 2 || said[0] != "updateReady /x.dmg" || said[1] != "install /x.dmg" {
		t.Fatal(said)
	}
	a.update(0, "", 0, "", "")
	is("none")
	if !refused() {
		t.Fatal("installed nothing")
	}
	// An iPhone can only be told, and shows where to get it.
	a.updates.kind, said = "", nil
	a.update(1, "0.12.0", 0, "", "")
	if refused() || len(said) != 2 {
		t.Fatal(said)
	}
	// Without a version, as in the tests of everything else, nothing is looked for.
	a.Version = ""
	a.updates.due()
	if a.updates.show() != nil {
		t.Fatal("shown")
	}
}
