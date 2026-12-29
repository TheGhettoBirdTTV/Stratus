package transport

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

func sealed(t *testing.T, key *rsa.PrivateKey, body string) []byte {
	sum := sha256.Sum256([]byte(body))
	sig, err := rsa.SignPSS(rand.Reader, key, crypto.SHA256, sum[:], &rsa.PSSOptions{SaltLength: 32})
	if err != nil {
		t.Fatal(err)
	}
	return []byte(base64.StdEncoding.EncodeToString(sig) + "\n" + body)
}

// A pretend GitHub, and everything it could do wrong.
func TestUpdate(t *testing.T) {
	ours, _ := rsa.GenerateKey(rand.Reader, 3072)
	other, _ := rsa.GenerateKey(rand.Reader, 3072)
	good := make([]byte, 3<<20+77)
	rand.Read(good)
	sum := sha256.Sum256(good)
	list := func(version string) string {
		b, _ := json.Marshal(updateList{version, "Better.", map[string]updateFile{"app": {int64(len(good)), hex.EncodeToString(sum[:])}}})
		return updateHeader + string(b)
	}
	var mu sync.Mutex
	var served []byte
	var file []byte
	var asked []string
	var cut int // each answer stops after this many bytes; 0 for never
	away := "https://release-assets.githubusercontent.com/x?sig=1"
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		list, file, cut, away := served, file, cut, away
		asked = append(asked, r.Host+r.URL.Path+" "+r.Header.Get("Range")+r.Header.Get("Referer"))
		mu.Unlock()
		switch {
		case r.URL.Path == "/TheGhettoBirdTTV/Stratus/releases/latest/download/update.txt":
			if list == nil {
				http.NotFound(w, r)
				return
			}
			w.Write(list)
		case r.Host == "github.com" && r.URL.Path == "/TheGhettoBirdTTV/Stratus/releases/download/v1.2.3/app":
			http.Redirect(w, r, away, 302)
		case r.Host == "release-assets.githubusercontent.com":
			from := 0
			fmt.Sscanf(r.Header.Get("Range"), "bytes=%d-", &from)
			w.Header().Set("Content-Length", fmt.Sprint(len(file)-from))
			if from > 0 {
				w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", from, len(file)-1, len(file)))
				w.WriteHeader(206)
			}
			b := file[from:]
			if cut > 0 && len(b) > cut {
				w.Write(b[:cut])
				panic(http.ErrAbortHandler)
			}
			w.Write(b)
		default:
			t.Error("asked for", r.Host, r.URL)
		}
	}))
	srv.Config.ErrorLog = nil
	defer srv.Close()

	var said []string
	u := &updater{key: &ours.PublicKey, pause: time.Millisecond, quiet: 5 * time.Second, report: func(state byte, version string, percent int, notes, path string) {
		if state != updateLoading {
			said = append(said, fmt.Sprintf("%d %s %s", state, version, path))
		}
	}, client: func() *http.Client {
		return &http.Client{CheckRedirect: updateRedirect, Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, Dial: func(string, string) (net.Conn, error) { return net.Dial("tcp", srv.Listener.Addr().String()) }}}
	}}
	dir := t.TempDir() + "/update"
	try := func(what, have string, fetch bool, l, f []byte, stop int, want string) string {
		t.Helper()
		mu.Lock()
		served, file, cut, asked = l, f, stop, nil
		mu.Unlock()
		said = nil
		u.run(dir, "app", have, fetch)
		if len(said) != 1 || !strings.HasPrefix(said[0], want) {
			t.Fatalf("%s: %q, wanted %q (asked %q)", what, said, want, asked)
		}
		return strings.TrimPrefix(said[0], want)
	}
	right := sealed(t, ours, list("1.2.3"))
	try("no list", "1.2.2", true, nil, good, 0, "4 ")
	try("signed by someone else", "1.2.2", true, sealed(t, other, list("1.2.3")), good, 0, "4 ")
	try("changed after signing", "1.2.2", true, []byte(strings.Replace(string(right), "1.2.3", "1.2.4", 1)), good, 0, "4 ")
	try("a signature made for something else", "1.2.2", true, sealed(t, ours, strings.TrimPrefix(list("1.2.3"), updateHeader)), good, 0, "4 ")
	try("the version we have", "1.2.3", true, right, good, 0, "0 ")
	try("an older version", "1.10.0", true, right, good, 0, "0 ")
	try("only looking", "1.2.2", false, right, good, 0, "1 1.2.3 ")
	if len(asked) != 1 {
		t.Fatal("downloaded unasked", asked)
	}
	bad := append([]byte(nil), good...)
	bad[len(bad)/2] ^= 1
	try("a changed file", "1.2.2", true, right, bad, 0, "4 1.2.3 ")
	try("a longer file", "1.2.2", true, right, append(append([]byte(nil), good...), 1), 0, "4 1.2.3 ")
	try("a shorter file", "1.2.2", true, right, good[:1000], 0, "4 1.2.3 ")
	os.RemoveAll(dir)
	path := try("a line that keeps breaking", "1.2.2", true, right, good, 1<<20, "3 1.2.3 ")
	if b, _ := os.ReadFile(path); string(b) != string(good) {
		t.Fatal("not the file")
	}
	if !strings.Contains(strings.Join(asked, "\n"), "bytes=") {
		t.Fatal("started over instead of going on", asked)
	}
	try("already here", "1.2.2", false, right, good, 0, "3 1.2.3 ")
	if len(asked) != 1 {
		t.Fatal("downloaded twice", asked)
	}
	os.WriteFile(path, bad, 0600)
	try("changed on the disk", "1.2.2", false, right, good, 0, "1 1.2.3 ")
	mu.Lock()
	away = "https://evil.example/x"
	mu.Unlock()
	try("sent somewhere else", "1.2.2", true, right, good, 0, "4 1.2.3 ")
	mu.Lock()
	away = "http://github.com/x"
	mu.Unlock()
	try("sent there without encryption", "1.2.2", true, right, good, 0, "4 1.2.3 ")
	try("installed", "1.2.3", true, right, good, 0, "0 ")
	if _, err := os.Stat(dir); err == nil {
		t.Fatal("left the old download")
	}
	said = nil
	u.run(dir, "", "1.2.2", true)
	if len(said) != 1 || said[0] != "1 1.2.3 " {
		t.Fatal("a phone that can only be told:", said)
	}
}

func TestVersions(t *testing.T) {
	for _, x := range []struct {
		a, b string
		want bool
	}{{"0.11.0", "0.10.9", true}, {"0.9.9", "0.10.0", false}, {"1.0.0", "0.99.99", true}, {"1.0.0", "1.0.0", false}, {"", "1.0.0", false}, {"2.0", "1.0.0", false}, {"2.0.0", "", false}, {"2.0.0-x", "1.0.0", false}} {
		if newer(x.a, x.b) != x.want {
			t.Fatal(x)
		}
	}
	if k := updateKey(); k.N.BitLen() != 3072 {
		t.Fatal(k.N.BitLen())
	}
}

// The real GitHub through the real Tor: whether it lets us in at all, and sends us where we expect. For ci/live.sh.
func TestLiveUpdate(t *testing.T) {
	socks := os.Getenv("STRATA_LIVE")
	if socks == "" {
		t.Skip("needs the internet")
	}
	u := (&app{socks: "tcp:" + socks}).newUpdater()
	for _, name := range []string{"latest/download/SHA256SUMS.txt", "latest/download/Strata-android.apk"} {
		var err error
		for range 4 {
			began, size := time.Now(), int64(0)
			err = u.get(updateHome+name, 0, func(_ int64, r io.Reader) (err error) { size, err = io.Copy(io.Discard, r); return })
			t.Log(name, size, "bytes in", time.Since(began), err)
			if err == nil {
				break
			}
		}
		if err != nil {
			t.Error(name, err)
		}
	}
	// What an old version would do. There is no list while a release is still being signed.
	last := ""
	u.report = func(state byte, version string, percent int, notes, path string) {
		last = fmt.Sprintln(state, version, percent, path)
	}
	u.run(t.TempDir(), "Strata-android.apk", "0.0.1", true)
	t.Log("an old version ends at:", last)
}

// The app's own reading of a list that was just signed. For ci/sign-update.sh.
func TestSignedList(t *testing.T) {
	b, err := os.ReadFile(os.Getenv("STRATA_LIST"))
	if err != nil {
		t.Skip("only for a release")
	}
	l, err := readList(b, updateKey())
	if err != nil || len(b) > maxList || l.Version != os.Getenv("STRATA_VERSION") || len(l.Files) != 8 {
		t.Fatal(err, l)
	}
}
