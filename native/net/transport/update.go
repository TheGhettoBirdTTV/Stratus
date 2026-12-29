package transport

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	_ "embed"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// New versions of Strata. Each release has a small list, update.txt, with the size and SHA-256 of every file in it. The list is
// signed with the key that has always signed the Android app, and that key is not on GitHub. So neither GitHub, nor whoever
// takes over the account there, nor anyone on the way can hand out something else. Without a valid list there is no update.
//
// Like everything else this goes through Tor, and it has its own circuits, apart from those of any identity. The pages
// cannot reach any of it: they can only ask for a check.

const updateHome = "https://github.com/TheGhettoBirdTTV/Stratus/releases/"

// GitHub sends everyone on to one of these for the file itself.
var updateHosts = map[string]bool{"github.com": true, "release-assets.githubusercontent.com": true, "objects.githubusercontent.com": true}

//go:embed update.pem
var updateKeyPEM []byte

const (
	updateNone, updateNew, updateLoading, updateReady, updateFailed = 0, 1, 2, 3, 4

	updateHeader = "Strata update 1\n" // what is signed starts with this, so that no other signature by this key can be used here
	maxList      = 64 << 10
	maxUpdate    = 1 << 30
)

func updateKey() *rsa.PublicKey {
	b, _ := pem.Decode(updateKeyPEM)
	k, _ := x509.ParsePKIXPublicKey(b.Bytes)
	return k.(*rsa.PublicKey)
}

type updateFile struct {
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

type updateList struct {
	Version string                `json:"version"`
	Notes   string                `json:"notes"`
	Files   map[string]updateFile `json:"files"`
}

var versionForm = regexp.MustCompile(`^(\d{1,5})\.(\d{1,5})\.(\d{1,5})$`)

// newer reports whether version a is higher than b. Anything that is not a version is never higher.
func newer(a, b string) bool {
	x, y := versionForm.FindStringSubmatch(a), versionForm.FindStringSubmatch(b)
	if x == nil || y == nil {
		return false
	}
	for i := 1; i < 4; i++ {
		m, _ := strconv.Atoi(x[i])
		n, _ := strconv.Atoi(y[i])
		if m != n {
			return m > n
		}
	}
	return false
}

// readList checks the signature (RSA-PSS with SHA-256, on the first line) before it looks at anything else.
func readList(b []byte, key *rsa.PublicKey) (*updateList, error) {
	first, signed, ok := bytes.Cut(b, []byte("\n"))
	sig, err := base64.StdEncoding.DecodeString(string(first))
	if !ok || err != nil {
		return nil, errors.New("not an update list")
	}
	sum := sha256.Sum256(signed)
	if err := rsa.VerifyPSS(key, crypto.SHA256, sum[:], sig, &rsa.PSSOptions{SaltLength: 32}); err != nil {
		return nil, err
	}
	body, ok := bytes.CutPrefix(signed, []byte(updateHeader))
	l := &updateList{}
	if !ok || json.Unmarshal(body, l) != nil || !versionForm.MatchString(l.Version) {
		return nil, errors.New("not an update list")
	}
	return l, nil
}

type updater struct {
	client func() *http.Client // a fresh one leaves Tor somewhere else
	key    *rsa.PublicKey
	report func(state byte, version string, percent int, notes, path string)
	pause  time.Duration
	quiet  time.Duration // how long a server may say nothing
}

func (a *app) newUpdater() *updater {
	return &updater{key: updateKey(), pause: 5 * time.Second, quiet: 90 * time.Second,
		client: func() *http.Client {
			c := (&app{socks: a.socks, circuits: rand.Text()}).client(roots())
			c.Timeout = 0
			c.CheckRedirect = updateRedirect
			return c
		},
		report: func(state byte, version string, percent int, notes, path string) {
			a.emit(evUpdate, new(msg).u8(state).put([]byte(version)).u32(uint32(percent)).put([]byte(notes)).put([]byte(path)))
		}}
}

func updateRedirect(r *http.Request, via []*http.Request) error {
	if len(via) > 5 || r.URL.Scheme != "https" || r.URL.User != nil || r.URL.Port() != "" || !updateHosts[r.URL.Host] {
		return errors.New("not one of our servers")
	}
	r.Header.Del("Referer")
	return nil
}

// get asks for an address, from a position on, and gives what arrives to take. It gives up when nothing arrives for a while.
func (u *updater) get(address string, from int64, take func(from int64, r io.Reader) error) error {
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	watch := time.AfterFunc(u.quiet, stop)
	defer watch.Stop()
	req, err := http.NewRequestWithContext(ctx, "GET", address, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0")
	req.Header.Set("Accept-Encoding", "identity")
	if from > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", from))
	}
	c := u.client()
	defer c.CloseIdleConnections()
	r, err := c.Do(req)
	if err != nil {
		return err
	}
	defer r.Body.Close()
	switch {
	case r.StatusCode == 206 && from > 0 && strings.HasPrefix(r.Header.Get("Content-Range"), fmt.Sprintf("bytes %d-", from)):
	case r.StatusCode == 200:
		from = 0
	default:
		return fmt.Errorf("the server said %d", r.StatusCode)
	}
	return take(from, readerFunc(func(b []byte) (int, error) {
		n, err := r.Body.Read(b)
		watch.Reset(u.quiet)
		return n, err
	}))
}

type readerFunc func([]byte) (int, error)

func (f readerFunc) Read(b []byte) (int, error) { return f(b) }

// run looks for a version above have. With fetch it also downloads file into dir, going on where an earlier attempt
// stopped. An empty file name means that this device can only be told about the new version.
func (u *updater) run(dir, file, have string, fetch bool) {
	var raw []byte
	err := errors.New("not tried")
	for try := 0; try < 3 && err != nil; try++ {
		if try > 0 {
			time.Sleep(u.pause)
		}
		err = u.get(updateHome+"latest/download/update.txt", 0, func(_ int64, r io.Reader) (err error) {
			raw, err = io.ReadAll(io.LimitReader(r, maxList+1))
			return
		})
	}
	var l *updateList
	if err == nil {
		l, err = readList(raw, u.key)
	}
	if err != nil {
		u.report(updateFailed, "", 0, "", "")
		return
	}
	if !newer(l.Version, have) {
		os.RemoveAll(dir)
		u.report(updateNone, "", 0, "", "")
		return
	}
	f, ok := l.Files[file]
	if sum, err := hex.DecodeString(f.SHA256); file == "" || !ok || err != nil || len(sum) != 32 || f.Size <= 0 || f.Size > maxUpdate {
		if file != "" { // nothing for this system in that release
			u.report(updateNone, "", 0, "", "")
			return
		}
		u.report(updateNew, l.Version, 0, l.Notes, "")
		return
	}
	// The folder's name is the file's hash, so what is left of another version can never be mixed in.
	home := filepath.Join(dir, strings.ToLower(f.SHA256))
	done, part := filepath.Join(home, file), filepath.Join(home, "part")
	if all, err := os.ReadDir(dir); err == nil {
		for _, e := range all {
			if e.Name() != filepath.Base(home) {
				os.RemoveAll(filepath.Join(dir, e.Name()))
			}
		}
	}
	if sameFile(done, f) {
		u.report(updateReady, l.Version, 100, l.Notes, done)
		return
	}
	os.Remove(done)
	if !fetch {
		u.report(updateNew, l.Version, 0, l.Notes, "")
		return
	}
	u.report(updateLoading, l.Version, 0, l.Notes, "")
	if os.MkdirAll(home, 0700) == nil {
		for idle := 0; idle < 6; idle++ {
			before := sizeOf(part)
			if before < f.Size {
				u.get(updateHome+"download/v"+l.Version+"/"+file, before, func(from int64, r io.Reader) error { return u.store(part, from, r, l, f) })
			}
			switch now := sizeOf(part); {
			case now >= f.Size:
				if sameFile(part, f) && os.Rename(part, done) == nil {
					u.report(updateReady, l.Version, 100, l.Notes, done)
					return
				}
				os.Remove(part) // not what was signed: start again, a few times at most
			case now > before:
				idle = -1
			}
			time.Sleep(u.pause)
		}
	}
	u.report(updateFailed, l.Version, 0, l.Notes, "")
}

func (u *updater) store(part string, from int64, r io.Reader, l *updateList, f updateFile) error {
	o, err := os.OpenFile(part, os.O_CREATE|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer o.Close()
	if err := o.Truncate(from); err != nil {
		return err
	}
	if _, err := o.Seek(from, io.SeekStart); err != nil {
		return err
	}
	shown := -1
	r = io.LimitReader(r, f.Size-from+1) // never more than was announced
	b := make([]byte, 64<<10)
	for {
		n, err := r.Read(b)
		if _, bad := o.Write(b[:n]); bad != nil {
			return bad
		}
		from += int64(n)
		if p := int(min(from, f.Size) * 100 / f.Size); p != shown {
			shown = p
			u.report(updateLoading, l.Version, min(p, 99), l.Notes, "")
		}
		if err == io.EOF {
			return o.Sync()
		}
		if err != nil {
			return err
		}
	}
}

func sizeOf(path string) int64 {
	s, err := os.Stat(path)
	if err != nil {
		return 0
	}
	return s.Size()
}

func sameFile(path string, f updateFile) bool {
	o, err := os.Open(path)
	if err != nil {
		return false
	}
	defer o.Close()
	h := sha256.New()
	n, err := io.Copy(h, io.LimitReader(o, f.Size+1))
	return err == nil && n == f.Size && hex.EncodeToString(h.Sum(nil)) == strings.ToLower(f.SHA256)
}
