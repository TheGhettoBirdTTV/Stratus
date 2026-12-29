// Regression checks from the communications review of 2026-12-28 (at 9f4a0fb, where all three failed), as it supplied them.
// A directory where the temporary file should go makes a save fail without changing anything outside the test.
package core

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReviewInviteSave(t *testing.T) {
	for _, failWrite := range []bool{false, true} {
		dir := t.TempDir()
		master := random(32)
		open := func() *Node {
			d, err := openDisk(master, dir, "12345678")
			if err != nil {
				t.Fatal(err)
			}
			return newNode(d, nil, nil)
		}
		n := open()
		n.onion = strings.Repeat("a", 56) + ".onion"
		n.save()
		old := n.invite()
		if failWrite {
			if err := os.Mkdir(filepath.Join(dir, "12345678", "store.bin.tmp"), 0700); err != nil {
				t.Fatal(err)
			}
		}
		a := &api{p: &profiles{cur: &profile{node: n}}}
		var res map[string]string
		if err := json.Unmarshal([]byte(a.call("resetInvite", "", "")), &res); err != nil {
			t.Fatal(err)
		}
		fresh := open().invite()
		t.Logf("write failure simulated=%v, API returned new invite=%v, error reported=%v, old invite recovered after reload=%v", failWrite, res["text"] != "" && res["text"] != old, res["error"] != "", fresh == old)
		if !failWrite && (fresh == old || fresh != res["text"]) {
			t.Fatal("control failed")
		}
		if failWrite && (res["error"] == "" || res["text"] != "" || fresh != old || n.invite() != old) {
			t.Error("failed reset must report an error and preserve the prior invite consistently")
		}
	}
}

type reviewEvents struct{ listener }

func (reviewEvents) message()     {}
func (reviewEvents) changed()     {}
func (reviewEvents) callChanged() {}

func reviewNode(t *testing.T) (*Node, *disk, string) {
	d, err := openDisk(random(32), t.TempDir(), "12345678")
	if err != nil {
		t.Fatal(err)
	}
	n := newNode(d, reviewEvents{}, nil)
	fp := strings.Repeat("b", 64)
	n.contacts.set(fp, &contact{FP: fp, Direct: true, Accepted: true})
	n.conns.set(connKey(1), &conn{id: 1, fp: fp, hello: true})
	n.save()
	return n, d, fp
}

// Collect only the local Node-to-transport commands. No sockets or radio.
func reviewCommands(t *testing.T, n *Node, f func()) [][]byte {
	r, w := io.Pipe()
	n.pipe = w
	done := make(chan []byte, 1)
	go func() { b, _ := io.ReadAll(r); done <- b }()
	n.with(f)
	w.Close()
	n.pipe = nil
	p := &reader{<-done}
	var records [][]byte
	for len(p.b) > 0 {
		cmd := &reader{p.get(1 << 20)}
		if cmd.u8() == 4 && cmd.i64() == 1 {
			records = append(records, cmd.get(1<<20))
		}
	}
	return records
}

func TestReviewReceiptPersistence(t *testing.T) {
	for _, failWrite := range []bool{false, true} {
		n, d, fp := reviewNode(t)
		if failWrite {
			if err := os.Mkdir(filepath.Join(d.dir, "store.bin.tmp"), 0700); err != nil {
				t.Fatal(err)
			}
		}
		msg := reliable(tMsg, "m1", new(writer).str("").i64(now()).str("test").b)
		cmds := reviewCommands(t, n, func() { n.handle(fp, msg) })
		ack := false
		for _, cmd := range cmds {
			if bytes.Equal(cmd, reliable(tAck, "m1", nil)) {
				ack = true
			}
		}
		reopened := newNode(d, reviewEvents{}, nil)
		count := len(reopened.history(fp))
		t.Logf("write failure simulated=%v, ACK queued=%v, messages on reload=%d", failWrite, ack, count)
		if !failWrite && (!ack || count != 1) {
			t.Fatal("control failed")
		}
		if ack && count == 0 {
			t.Error("receipt queued without saved message")
		}
	}
}

func TestReviewSharedGroupPrivacy(t *testing.T) {
	n, _, fp := reviewNode(t)
	n.groups.set("g1", &group{ID: "g1", Members: []string{n.fp, fp}})
	old := n.meshKey()
	cmds := reviewCommands(t, n, func() { n.remove(fp) })
	if !n.blocked[fp] || bytes.Equal(old, n.meshKey()) {
		t.Fatal("expected block and rotation")
	}
	for _, cmd := range cmds {
		p := &reader{cmd}
		if p.u8() != tHello {
			continue
		}
		p.str(64)
		p.flag()
		p.get(32)
		if len(p.b) > 0 && bytes.Equal(p.get(64), n.meshKey()) {
			t.Error("new Bluetooth recognition key queued to blocked group contact")
		}
	}
}
