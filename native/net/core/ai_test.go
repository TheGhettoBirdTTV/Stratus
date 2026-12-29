package core

import (
	"bytes"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func newAIRig(t *testing.T) (*rig, *assistant) {
	r := newRig(t)
	a := &App{Dir: t.TempDir(), Device: "desktop", Emit: func([]byte) {}, waiting: map[string]func(a, b string){}, sound: &phoneAudio{}}
	p := &profile{id: "x", node: r.n}
	a.api = &api{p: &profiles{list: []*profile{p}, cur: p}, phone: a, device: "desktop"}
	a.ai = newAssistant(a)
	a.api.ai = a.ai
	t.Cleanup(a.ai.stop)
	return r, a.ai
}

func (r *rig) say(chat, from, id, words string) {
	must(r.n.with(func() { r.n.addMessage(&message{ID: id, Chat: chat, From: from, Text: words, Time: now()}) }))
}

func TestAIRights(t *testing.T) {
	r, x := newAIRig(t)
	s := &aiSession{x: x, seen: map[string]bool{}}
	use := func(tool, chat, words string) aiAnswer {
		q := aiRequest{Tool: tool}
		q.Args.Chat, q.Args.Text, q.Args.Seconds = chat, words, 1
		return s.do(q)
	}
	r.say(them, them, "m1", "for your eyes only")
	if !use("list_chats", "", "").Error {
		t.Error("it answered while switched off")
	}
	x.set(r.n, "on", "1")
	if a := use("read_messages", short(them), ""); !a.Error || strings.Contains(a.Text, "eyes") {
		t.Error("it read a chat it may not see")
	}
	if a := use("wait_for_news", "", ""); strings.Contains(a.Text, "eyes") {
		t.Error("news from a chat it may not see")
	}
	x.set(r.n, "chat", them+" read")
	if a := use("read_messages", short(them), ""); a.Error || !strings.Contains(a.Text, "eyes") || !strings.HasPrefix(a.Text, untrusted) {
		t.Error("it cannot read what it may, or is not told whose words they are:", a.Text)
	}
	if !use("send_message", short(them), "hi").Error || !use("start_call", short(them), "").Error {
		t.Error("it wrote or called where it may only read")
	}
	x.set(r.n, "chat", them+" reply")
	if a := use("send_message", short(them), "[AI] hi"); a.Error {
		t.Error(a.Text)
	}
	if h := r.n.history(them); h[len(h)-1].Text != "[AI] hi" {
		t.Error("not marked, or twice:", h[len(h)-1].Text)
	}
	if !use("start_call", short(them), "").Error {
		t.Error("it called without leave to")
	}
	for range 40 {
		use("send_message", short(them), "spam")
	}
	if k := len(r.n.history(them)); k > 23 {
		t.Error("it sent", k, "messages in a moment")
	}
	if !use("read_messages", short(other), "").Error {
		t.Error("leave for one chat opened another")
	}
	// Blocking someone ends it too.
	must(r.n.with(func() { r.n.remove(them) }))
	if !use("read_messages", short(them), "").Error {
		t.Error("it still reads someone who was blocked")
	}
	// The setting cannot be reached the ordinary way.
	if r.n.with(func() {}); !privateSetting("ai") {
		t.Error("the screens could write the setting past its rules")
	}
}

func TestAIAnswersByItself(t *testing.T) {
	r, x := newAIRig(t)
	asked := make(chan string, 9)
	x.run = func(_, words string) (string, error) { asked <- words; return "on my way", nil }
	r.say(them, them, "old", "from yesterday")
	x.set(r.n, "on", "1")
	x.set(r.n, "chat", them+" reply")
	x.set(r.n, "engine", "claude")
	x.look()
	quiet := func(what string) {
		t.Helper()
		select {
		case <-asked:
			t.Error("it answered", what)
		case <-time.After(3500 * time.Millisecond):
		}
	}
	quiet("what was there before")
	r.say(them, them, "ai", "[AI] hello, I am an AI too")
	x.look()
	quiet("another AI")
	r.say(them, them, "new", "where are you?")
	x.look()
	select {
	case w := <-asked:
		if !strings.Contains(w, "where are you?") || !strings.HasPrefix(w, engineRules) {
			t.Error("asked the wrong thing:", w)
		}
	case <-time.After(6 * time.Second):
		t.Fatal("it did not answer")
	}
	time.Sleep(200 * time.Millisecond)
	must(r.n.with(func() {
		if h := r.n.history(them); h[len(h)-1].Text != "[AI] on my way" {
			t.Error("the answer was not sent:", h[len(h)-1].Text)
		}
		r.n.name = "Bird"
	}))
	for words, want := range map[string]bool{"anyone free?": false, "@bird you?": true, "hey @AI": true, "bird is nice": false} {
		if r.n.addressed(words) != want {
			t.Error("in a group:", words)
		}
	}
}

func TestMachineVoice(t *testing.T) {
	var sent, real atomic.Int32
	silence := (&codec{}).encode(make([]int16, Samples))
	a := &phoneAudio{send: func(b []byte) {
		if sent.Add(1); !bytes.Equal(b, silence) {
			real.Add(1)
		}
	}, play: func([]int16, string) {}}
	a.robot(true)
	a.start()
	a.speak(make([]byte, 6400))
	loud := make([]int16, Samples)
	for i := range loud {
		loud[i] = 20000
	}
	a.mic(loud) // the real microphone is not heard
	a.finish(2 * time.Second)
	a.stop()
	if sent.Load() < 10 || real.Load() != 0 {
		t.Error("it said nothing, or the microphone got through:", sent.Load(), real.Load())
	}
}
