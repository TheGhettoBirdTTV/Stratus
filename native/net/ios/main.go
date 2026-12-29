//go:build ios

// Command ios is the core as a library inside the iPhone app, with Tor in the same process, because an iPhone app may
// not start other programs. The Swift side is ios/Strata/Core.swift.
package main

/*
#include <stdlib.h>
typedef void (*strata_emit)(const char *json, int length);
static void strata_call(strata_emit f, const char *json, int length) { f(json, length); }

// From Tor's own public interface, tor_api.h.
typedef struct tor_main_configuration_t tor_main_configuration_t;
tor_main_configuration_t *tor_main_configuration_new(void);
int tor_main_configuration_set_command_line(tor_main_configuration_t *cfg, int argc, char *argv[]);
void tor_main_configuration_free(tor_main_configuration_t *cfg);
int tor_run_main(const tor_main_configuration_t *);
*/
import "C"

import (
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"sync/atomic"
	"time"
	"unsafe"

	"strata/net/core"
)

var app *core.App

//export StrataStart
func StrataStart(dir, master, version *C.char, emit C.strata_emit) *C.char {
	key, _ := hex.DecodeString(C.GoString(master))
	app = &core.App{Dir: C.GoString(dir), Master: key, RunTor: runTor, Device: "ios", Version: C.GoString(version), Ahead: true, Emit: func(b []byte) {
		p := C.CBytes(b)
		C.strata_call(emit, (*C.char)(p), C.int(len(b)))
		C.free(p)
	}}
	if err := app.Start(); err != nil {
		return C.CString(err.Error())
	}
	return nil
}

//export StrataSend
func StrataSend(json *C.char, length C.int) {
	b := C.GoBytes(unsafe.Pointer(json), length)
	app.Handle(b)
}

var controlPort = regexp.MustCompile(`(?m)^ControlPort (\S+)$`)

func runTor(settings string) (io.ReadCloser, func(), error) {
	log := filepath.Join(filepath.Dir(settings), "log")
	os.Remove(log)
	var over atomic.Bool
	go func() {
		args := []string{"tor", "-f", settings, "--defaults-torrc", settings + ".none", "--ignore-missing-torrc"}
		argv := (*[8]*C.char)(C.calloc(8, C.size_t(unsafe.Sizeof(uintptr(0)))))
		for i, a := range args {
			argv[i] = C.CString(a)
		}
		cfg := C.tor_main_configuration_new()
		C.tor_main_configuration_set_command_line(cfg, C.int(len(args)), &argv[0])
		C.tor_run_main(cfg)
		C.tor_main_configuration_free(cfg)
		over.Store(true)
	}()
	r, w := io.Pipe()
	go func() { // follow the log
		at := int64(0)
		for {
			done := over.Load()
			if f, err := os.Open(log); err == nil {
				f.Seek(at, io.SeekStart)
				n, _ := io.Copy(w, f)
				at += n
				f.Close()
			}
			if done {
				w.Close()
				return
			}
			time.Sleep(250 * time.Millisecond)
		}
	}()
	return r, func() { halt(settings) }, nil
}

func halt(settings string) {
	b, _ := os.ReadFile(settings)
	m := controlPort.FindSubmatch(b)
	cookie, err := os.ReadFile(filepath.Join(filepath.Dir(settings), "cookie"))
	if m == nil || err != nil {
		return
	}
	c, err := net.DialTimeout("tcp", string(m[1]), 3*time.Second)
	if err != nil {
		return
	}
	defer c.Close()
	fmt.Fprintf(c, "AUTHENTICATE %x\r\nSIGNAL HALT\r\n", cookie)
	c.SetReadDeadline(time.Now().Add(3 * time.Second))
	io.Copy(io.Discard, c)
}

func main() {}
