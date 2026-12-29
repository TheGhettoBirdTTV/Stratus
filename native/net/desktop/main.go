// Command desktop is the core of the Mac and Windows apps. The Electron side (desktop/ at the top of the repository)
// starts it, sends one line of settings, and then exchanges one JSON message per line with it (see core.App).
package main

import (
	"bufio"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"sync"

	"strata/net/core"
	"strata/net/mcp"
)

func main() {
	// Started by Claude, ChatGPT or another program that speaks the Model Context Protocol, not by our own window.
	if len(os.Args) == 3 && os.Args[1] == "mcp" {
		mcp.Serve(os.Stdin, os.Stdout, os.Args[2])
		return
	}
	in := bufio.NewReaderSize(os.Stdin, 1<<20)
	line, err := in.ReadBytes('\n')
	var s struct{ Dir, Master, Tor, TorConfig, Version, Update string }
	if err != nil || json.Unmarshal(line, &s) != nil {
		os.Exit(1)
	}
	master, err := hex.DecodeString(s.Master)
	if err != nil || len(master) != 32 {
		os.Exit(1)
	}
	var mu sync.Mutex
	a := &core.App{Dir: s.Dir, Master: master, Device: "desktop", Version: s.Version, Update: s.Update, Tor: s.Tor, TorConfig: s.TorConfig, Emit: func(b []byte) {
		mu.Lock()
		defer mu.Unlock()
		os.Stdout.Write(append(b, '\n'))
	}}
	if err := a.Start(); err != nil {
		b, _ := json.Marshal(map[string]string{"t": "failed", "text": fmt.Sprint(err)})
		a.Emit(b)
		return
	}
	for {
		line, err := in.ReadBytes('\n')
		if err != nil { // the window side has gone
			a.Stop()
			return
		}
		a.Handle(line)
	}
}
