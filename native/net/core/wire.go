// Package core is Strata's peer logic for iPhone, Mac and Windows: contacts, groups, messages, files, calls, tasks and
// identities. It speaks exactly the same protocol as the Android app's src/app/strata/core, and mirrors it function by
// function. Change both together; test/ui.sh runs them against each other.
package core

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"strings"
	"time"
)

// failure is a problem worth telling the user, in words meant for them. It is raised with panic(failure("...")) and
// turned into an answer in Api.Call.
type failure string

func (f failure) Error() string { return string(f) }

// fail stops with the first of these that says something.
func fail(texts ...string) {
	for _, t := range texts {
		if t != "" {
			panic(failure(t))
		}
	}
	panic(failure("That did not work. Try again."))
}

var errMalformed = errors.New("malformed")

// writer and reader match Java's DataOutputStream and DataInputStream, with length-prefixed fields. A reader panics
// with errMalformed on bad input; whoever feeds it data from a peer recovers and closes the connection.
type writer struct{ b []byte }

func (w *writer) u8(v byte) *writer { w.b = append(w.b, v); return w }
func (w *writer) flag(v bool) *writer {
	if v {
		return w.u8(1)
	}
	return w.u8(0)
}
func (w *writer) i32(v int) *writer {
	w.b = binary.BigEndian.AppendUint32(w.b, uint32(int32(v)))
	return w
}
func (w *writer) i64(v int64) *writer  { w.b = binary.BigEndian.AppendUint64(w.b, uint64(v)); return w }
func (w *writer) raw(v []byte) *writer { w.b = append(w.b, v...); return w }
func (w *writer) put(v []byte) *writer { return w.i32(len(v)).raw(v) }
func (w *writer) str(v string) *writer { return w.put([]byte(v)) }

type reader struct{ b []byte }

func (r *reader) raw(n int) []byte {
	if n < 0 || n > len(r.b) {
		panic(errMalformed)
	}
	v := r.b[:n:n]
	r.b = r.b[n:]
	return v
}
func (r *reader) u8() byte   { return r.raw(1)[0] }
func (r *reader) flag() bool { return r.u8() != 0 }
func (r *reader) i32() int   { return int(int32(binary.BigEndian.Uint32(r.raw(4)))) }
func (r *reader) i64() int64 { return int64(binary.BigEndian.Uint64(r.raw(8))) }
func (r *reader) get(limit int) []byte {
	n := r.i32()
	if n > limit {
		panic(errMalformed)
	}
	return r.raw(n)
}
func (r *reader) str(limit int) string { return strings.ToValidUTF8(string(r.get(limit)), "\uFFFD") }

func random(n int) []byte { b := make([]byte, n); rand.Read(b); return b }

func newID(prefix string) string { return prefix + hex.EncodeToString(random(16)) }

func fingerprintOf(key []byte) string { h := sha256.Sum256(key); return hex.EncodeToString(h[:]) }

func now() int64 { return time.Now().UnixMilli() }

func clip(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

// ordered is a map that remembers the order things were added in.
type ordered[V any] struct {
	keys []string
	m    map[string]V
}

func (o *ordered[V]) get(k string) V    { return o.m[k] }
func (o *ordered[V]) has(k string) bool { _, ok := o.m[k]; return ok }
func (o *ordered[V]) len() int          { return len(o.keys) }
func (o *ordered[V]) set(k string, v V) {
	if o.m == nil {
		o.m = map[string]V{}
	}
	if !o.has(k) {
		o.keys = append(o.keys, k)
	}
	o.m[k] = v
}
func (o *ordered[V]) del(k string) bool {
	if !o.has(k) {
		return false
	}
	delete(o.m, k)
	for i, x := range o.keys {
		if x == k {
			o.keys = append(o.keys[:i:i], o.keys[i+1:]...)
			break
		}
	}
	return true
}
func (o *ordered[V]) all() []V {
	r := make([]V, 0, len(o.keys))
	for _, k := range o.keys {
		r = append(r, o.m[k])
	}
	return r
}

// bounded is a set that forgets its oldest entries.
type bounded struct {
	ordered[bool]
	limit int
}

func (b *bounded) add(k string) bool {
	if b.has(k) {
		return false
	}
	b.set(k, true)
	if len(b.keys) > b.limit+b.limit/10 {
		for _, old := range b.keys[:len(b.keys)-b.limit] {
			delete(b.m, old)
		}
		b.keys = append([]string(nil), b.keys[len(b.keys)-b.limit:]...)
	}
	return true
}
