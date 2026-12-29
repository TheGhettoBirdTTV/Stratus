package core

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

type shell struct {
	platform
	detail  string
	asked   int
	pushed  []string
	engines []string
}

func (s *shell) confirm(_ *profile, _, detail string, _ bool, done func(string, string)) {
	s.asked++
	s.detail = detail
	done("", "Not confirmed, so nothing was done.")
}
func (s *shell) engine(_ *profile, id, op, _, _ string) { s.engines = append(s.engines, op) }
func (s *shell) push(x string)                          { s.pushed = append(s.pushed, x) }
func (s *shell) tell(string, obj)                       {}
func (s *shell) radioState() string                     { return "" }

// What the password window says comes from the engine's own sum, and nothing is asked without it.
func TestPaymentIsNamed(t *testing.T) {
	r := newRig(t)
	s := &shell{}
	p := &profile{node: r.n, disk: r.d.disk}
	a := &api{p: &profiles{cur: p, list: []*profile{p}}, phone: s, jobs: map[string]*job{}}
	r.n.with(func() { r.n.set("wallet", "{}") })
	a.call("wallet", "j1", "sign\n{\"id\":\"abc\"}")
	r.check(s.asked == 0 && len(s.pushed) == 1 && strings.Contains(s.pushed[0], "Start the payment again"), "no quote, no question")
	a.call("wallet", "j2", "quote\n{}")
	a.walletDone("j2", `{"id":"abc","prompt":"Pay 1 BTC to bc1x."}`, "")
	a.call("wallet", "j3", "sign\n{\"id\":\"other\",\"prompt\":\"Pay nothing\"}")
	r.check(s.asked == 0, "nor for another payment than the one worked out")
	a.call("wallet", "j4", "sign\n{\"id\":\"abc\"}")
	r.check(s.asked == 1 && s.detail == "Pay 1 BTC to bc1x.", "amount and recipient are shown: "+s.detail)
}

func TestLocked(t *testing.T) {
	r := newRig(t)
	p := &profile{node: r.n, disk: r.d.disk}
	a := &api{p: &profiles{cur: p, list: []*profile{p}}, phone: &shell{}, device: "desktop"}
	a.locked.Store(true)
	var m map[string]any
	json.Unmarshal([]byte(a.call("state", "", "")), &m)
	r.check(m["locked"] == true && m["chats"] == nil && m["fp"] == nil && m["name"] == nil, "a locked app shows nothing")
	for _, x := range []string{"chat", "invite", "send", "remove", "get", "wallet", "erase", "readInvite"} {
		r.check(a.call(x, them, "x") == "{}", x+" does nothing")
	}
	a.locked.Store(false)
	r.check(strings.Contains(a.call("state", "", ""), "chats") && len(r.n.history(them)) == 0, "and all is back afterwards")
}

func TestSounds(t *testing.T) {
	r := newRig(t)
	p := &profile{node: r.n}
	a := &api{p: &profiles{cur: p, list: []*profile{p}}, phone: &shell{}}
	for v, good := range map[string]bool{"tone-pebble": true, "none": true, "": true, "../../x": false, "tone-pebble.wav": false} {
		r.check((answer(a.call("set", "tone", v))["error"] == nil) == good, "sound "+v)
	}
	files, _ := filepath.Glob("../../../assets/ui/*.wav")
	r.check(len(files) == 16, "the sounds are there")
	for _, f := range files {
		r.check(tuneName.MatchString(strings.TrimSuffix(filepath.Base(f), ".wav")), f)
	}
}

// A saved copy of what someone else sent is marked as such, where the system has a way to.
func TestSavedFilesAreMarked(t *testing.T) {
	r := newRig(t)
	p := &profile{id: "x", node: r.n, disk: r.d.disk}
	a := &App{api: &api{p: &profiles{cur: p, list: []*profile{p}}}}
	w := new(writer).str("").i64(now()).str("")
	(&attachment{Kind: "file", Name: "run.exe", Mime: "x", Size: 5}).write(w)
	r.handle(reliable(tFile, "m1", w.b))
	r.n.with(func() { r.n.download(r.n.history(them)[0].File.Blob, true) })
	r.handle(reliable(tPart, "m1", new(writer).i32(0).put([]byte("12345")).b))
	to := filepath.Join(t.TempDir(), "run.exe")
	r.check(a.saveTo("x", r.n.history(them)[0].File.Blob, to), "saved")
	b, _ := os.ReadFile(to)
	r.check(string(b) == "12345", "whole")
	if runtime.GOOS == "windows" {
		m, err := os.ReadFile(to + ":Zone.Identifier")
		r.check(err == nil && strings.Contains(string(m), "ZoneId=3"), "Windows is told where it came from")
	}
	if i, err := os.Stat(to); runtime.GOOS == "linux" {
		r.check(err == nil && i.Mode().Perm()&0111 == 0, "it cannot be run")
	}
	r.check(!a.saveTo("x", "nothing", to+"2"), "nothing else can be saved")
}
