package transport

import (
	"bufio"
	"fmt"
	"net"
	"os"
	"strings"
	"testing"
)

// What Tor may say when asked for a new path, and what we make of it.
func TestAskRelay(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(dir+"/k", []byte("cookie"), 0600)
	l, err := net.Listen("unix", dir+"/c")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	reply := make(chan string, 1)
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			in := bufio.NewScanner(c)
			in.Scan()
			fmt.Fprint(c, "250 OK\r\n")
			in.Scan()
			in.Scan()
			fmt.Fprint(c, "250 OK\r\n"+<-reply)
			c.Close()
		}
	}()
	a := &app{control: dir + "/c", cookie: dir + "/k"}
	for said, want := range map[string]string{
		"250 EXTENDED 5\r\n650 CIRC 5 LAUNCHED\r\n650 CIRC 5 EXTENDED $A\r\n": "true true false",   // a relay answered
		"250 EXTENDED 5\r\n650 CIRC 5 LAUNCHED\r\n":                           "false true false",  // none did
		"551 Couldn't start circuit\r\n":                                      "false false true",  // Tor did not try
		"":                                                                    "false false false", // Tor went away
	} {
		reply <- said
		if got := fmt.Sprintln(a.askRelay()); strings.TrimSpace(got) != want {
			t.Errorf("%q: %s, not %s", said, strings.TrimSpace(got), want)
		}
	}
}
