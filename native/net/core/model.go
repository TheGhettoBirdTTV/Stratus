package core

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

// Exported fields are what gets stored.

type contact struct {
	Key      []byte
	FP, Name string
	Onion    string
	Secret   []byte
	Direct   bool // false when we only know this person through a group
	Accepted bool // they have added us too, so messages can flow
	Verified bool // the user compared safety codes
	Face     string
	FaceHash []byte
	eager    int64 // until then we are trying hard to reach them
	nextDial int64
	nextNear int64
	delay    int64
}

type group struct {
	ID, Name, Admin string
	Version         int  // above that of every change we know of, so a new change can say that it came later
	Out             bool // we were removed: the history stays, nothing more can be said
	Members         []string
	Admins          []string       // whom the owner (Admin) has made admins as well
	Roles           int            // the version in which the owner last decided who is what
	Proof           []*decision    // the owners' decisions, signed: every change of owner, and the last one
	Byes            []*bye         // from those who left lately, signed
	Marks           map[string]int // the version in which each person came or went; those who went stay in here
}

func (g *group) has(fp string) bool   { return contains(g.Members, fp) }
func (g *group) admin(fp string) bool { return g.has(fp) && (g.Admin == fp || contains(g.Admins, fp)) }
func (g *group) mark(fp string, version int) {
	if g.Marks == nil {
		g.Marks = map[string]int{}
	}
	g.Marks[fp] = version
}

type message struct {
	ID, Chat, From, Text string
	Time                 int64
	Note                 bool // not something anyone said, but what happened
	Waiting              []string
	File                 *attachment
}

// attachment is a photo, voice message or file. The bytes live in the vault under a random local name.
type attachment struct {
	Blob, Kind, Name, Mime string
	Size                   int64
	W, H, Ms               int
	Wave, Thumb            []byte
	Got                    int
	Wanted, Gone           bool
	Missing                []string
	sent                   map[string]int
}

func (a *attachment) pieces() int { return int((a.Size + Piece - 1) / Piece) }
func (a *attachment) done() bool  { return a.Got >= a.pieces() }
func (a *attachment) write(w *writer) {
	w.str(a.Kind).str(a.Name).str(a.Mime).i64(a.Size).i32(a.W).i32(a.H).i32(a.Ms).put(a.Wave).put(a.Thumb)
}

var mimeType = regexp.MustCompile(`^[a-z0-9]+/[a-z0-9.+-]+$`)

func readAttachment(r *reader) *attachment {
	a := &attachment{Kind: r.str(16), Name: cleanName(r.str(1024)), Mime: r.str(128), Size: r.i64(), W: r.i32(), H: r.i32(), Ms: r.i32()}
	a.Wave, a.Thumb = r.get(64), r.get(maxThumb)
	if a.Size < 1 || a.Size > maxFile || a.W < 0 || a.H < 0 || a.Ms < 0 {
		panic(errMalformed)
	}
	if !mimeType.MatchString(a.Mime) {
		a.Mime = "application/octet-stream"
	}
	if a.Kind != "image" && a.Kind != "voice" {
		a.Kind = "file"
	}
	return a
}

var badInName = regexp.MustCompile(`[\p{Cc}\p{Cf}\x{2028}\x{2029}/\\:*?"<>|]`)

// cleanName: no folders, control characters or text-direction tricks that could disguise a name.
func cleanName(n string) string {
	n = strings.TrimSpace(badInName.ReplaceAllString(n, "_"))
	n = strings.TrimLeft(n, ".")
	if utf8.RuneCountInString(n) <= 100 {
		return n
	}
	end := ""
	if dot := strings.LastIndex(n, "."); dot > 0 && len(n)-dot <= 12 {
		end = n[dot:]
	}
	return clip(n, 100-len(end)) + end
}

// imageType is what a picture really is, judged by its content and never by what the sender claims.
func imageType(b []byte) string {
	s := string(b[:min(len(b), 12)])
	switch {
	case len(s) < 12:
		return ""
	case s[:2] == "\xff\xd8":
		return "image/jpeg"
	case s[:4] == "\x89PNG":
		return "image/png"
	case s[:4] == "GIF8":
		return "image/gif"
	case s[:4] == "RIFF" && s[8:] == "WEBP":
		return "image/webp"
	}
	return ""
}

// pending is a reliable item still to be acknowledged by one peer.
type pending struct {
	ID, Peer string
	Record   []byte
}

type fetch struct {
	blob string
	next int
	at   int64
}

type conn struct {
	id       uint64
	born     int64
	fp       string
	outgoing bool
	guest    bool
	hello    bool
	nearby   bool // over Bluetooth
}

type call struct {
	id, chat                     string
	ringing, outgoing, connected bool
	joined                       []string
	since, started               int64
	tag                          []byte
	seq                          int
}

// plan is a task or a meeting. Chat is empty for one that nobody else knows of.
type plan struct {
	ID, Chat, Owner, Title, Notes string
	Meeting, Gone                 bool
	At, Created                   int64 // At: the deadline (0 for none) or the start
	Mins                          int
	Version                       int   // 0: we have only heard someone's answer so far, not what it is about
	Told                          int64 // reminders up to this moment have been given
	Marks                         map[string]*mark
}

// mark says whether a task is done (kept under ""), or who is coming to a meeting (kept by person).
type mark struct {
	By    string
	N     int // counts up, so that everyone ends up with the same last word whatever order things arrive in
	Value int // 1: done or coming. -1: not coming. 0: not done.
	Time  int64
	About int64 // the start time the answer was about; if the meeting moves, people are asked again
}

func (m *mark) beats(old *mark) bool {
	return old == nil || m.N > old.N || m.N == old.N && m.By > old.By
}

func contains(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}

func without(l []string, s string) []string {
	r := make([]string, 0, len(l))
	for _, x := range l {
		if x != s {
			r = append(r, x)
		}
	}
	return r
}
