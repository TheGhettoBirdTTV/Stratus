// Command strata-ble is the Linux Bluetooth radio, as a program: lines in, lines out. It finds other copies of Strata,
// connects to them and carries bytes in order; what they mean is decided in native/net/transport/mesh.go. It is told "on",
// "off", "send LINK HEX", "close LINK" and "power" (switch Bluetooth on), and says "up LINK MTU", "data LINK HEX",
// "down LINK" and "state WORD".
//
// It asks BlueZ, the Bluetooth service of every common Linux, over D-Bus. Like every device it does both halves: others can
// find it and connect to it (even link numbers), and it looks for others and connects to them (odd). BlueZ sends a
// notification to everyone who is subscribed, not to one of them, so only one other device may connect to us at a time;
// we stop advertising while one is. A single byte means goodbye; the mesh never sends one that short.
package main

import (
	"bufio"
	"encoding/hex"
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/godbus/dbus/v5"
)

const (
	// The same in src/app/strata/android/Radio.java, ios/Strata/BLE.swift and desktop/ble/windows.cpp.
	service = "5b1e7a30-6c0f-4e0b-9d55-57a7a3e1c0de"
	pipe    = "5b1e7a31-6c0f-4e0b-9d55-57a7a3e1c0de"

	maxOut, maxQueue = 3, 512
	retry, duplicate = 30 * time.Second, 5 * time.Minute
	look, pause      = 6 * time.Second, 14 * time.Second

	bluez   = "org.bluez"
	root    = dbus.ObjectPath("/app/strata")
	svcPath = root + "/service"
	chrPath = svcPath + "/pipe"
	advPath = root + "/advertisement"
	props   = "org.freedesktop.DBus.Properties"
	objects = "org.freedesktop.DBus.ObjectManager"
	adapter = "org.bluez.Adapter1"
	device  = "org.bluez.Device1"
	gatt    = "org.bluez.GattCharacteristic1"
)

type tree = map[dbus.ObjectPath]map[string]map[string]dbus.Variant

type link struct {
	id       int
	out, up  bool
	dev      dbus.ObjectPath
	mtu      int
	rx, tx   *os.File // out: both. In: only tx, because what they write arrives as calls
	queue    chan []byte
	gone     chan struct{}
	finished bool
}

type radio struct {
	bus  *dbus.Conn
	life sync.Mutex // one change of what BlueZ knows about us at a time; taken before mu
	mu   sync.Mutex // guards everything below, and the links

	wanted     bool
	told       string
	hci        dbus.ObjectPath // the adapter in use, "" while there is none
	owner      string          // which run of BlueZ we are registered with
	advertised bool
	round      int // counts every start, so that work from before is ignored
	nextID     int
	out        map[dbus.ObjectPath]*link
	in         *link
	rest       map[dbus.ObjectPath]time.Time
	wake       chan struct{}
}

var sayLock sync.Mutex

func say(format string, a ...any) {
	sayLock.Lock()
	defer sayLock.Unlock()
	fmt.Printf(format+"\n", a...)
}
func note(format string, a ...any) { fmt.Fprintf(os.Stderr, "strata-ble: "+format+"\n", a...) }

func (r *radio) state(s string) { // with mu
	if r.wanted && r.told != s {
		r.told = s
		say("state %s", s)
	}
}

func (r *radio) call(at dbus.ObjectPath, method string, patience time.Duration, args ...any) *dbus.Call {
	done := r.bus.Object(bluez, at).Go(method, 0, make(chan *dbus.Call, 1), args...)
	select {
	case c := <-done.Done:
		return c
	case <-time.After(patience):
		return &dbus.Call{Err: fmt.Errorf("%s: no answer", method)}
	}
}

func (r *radio) tree() (tree, error) {
	t := tree{}
	return t, r.call("/", objects+".GetManagedObjects", 10*time.Second).Store(&t)
}

func value[T any](p map[string]dbus.Variant, name string) (v T) {
	v, _ = p[name].Value().(T)
	return
}
func has(p map[string]dbus.Variant) bool {
	for _, u := range value[[]string](p, "UUIDs") {
		if strings.EqualFold(u, service) {
			return true
		}
	}
	return false
}

// ---- on and off ----

// ready makes sure we are registered with a working adapter, and says how things stand.
func (r *radio) ready() bool {
	r.life.Lock()
	defer r.life.Unlock()
	r.mu.Lock()
	wanted := r.wanted
	r.mu.Unlock()
	if !wanted {
		return false
	}
	var owner string
	if r.bus.BusObject().Call("org.freedesktop.DBus.GetNameOwner", 0, bluez).Store(&owner) != nil {
		// Not running. It may only be asleep: asking for it starts it where that is allowed.
		r.bus.BusObject().Call("org.freedesktop.DBus.StartServiceByName", 0, bluez, uint32(0))
		if r.bus.BusObject().Call("org.freedesktop.DBus.GetNameOwner", 0, bluez).Store(&owner) != nil {
			r.lost("none")
			return false
		}
	}
	t, err := r.tree()
	if err != nil {
		if e, ok := err.(dbus.Error); ok && strings.HasSuffix(e.Name, "AccessDenied") {
			r.lost("denied")
		} else {
			r.lost("none")
		}
		return false
	}
	best, powered := dbus.ObjectPath(""), false
	for path, i := range t {
		a, ok := i[adapter]
		if !ok || i["org.bluez.GattManager1"] == nil {
			continue
		}
		if only := os.Getenv("STRATA_ADAPTER"); only != "" && !strings.HasSuffix(string(path), "/"+only) {
			continue
		}
		on := value[bool](a, "Powered")
		if best == "" || on && !powered || on == powered && path < best {
			best, powered = path, on
		}
	}
	switch {
	case best == "":
		r.lost("none")
		return false
	case !powered:
		r.lost("off")
		return false
	}
	r.mu.Lock()
	same := r.hci == best && r.owner == owner
	r.mu.Unlock()
	if same {
		return true
	}
	r.halt()
	if c := r.call(best, "org.bluez.GattManager1.RegisterApplication", 10*time.Second, root, map[string]dbus.Variant{}); c.Err != nil {
		note("others cannot connect to us: %v", c.Err) // we can still look for them
	}
	r.mu.Lock()
	r.hci, r.owner = best, owner
	r.round++
	r.state("on")
	r.mu.Unlock()
	return true
}

func (r *radio) lost(why string) {
	r.halt()
	r.mu.Lock()
	r.state(why)
	r.mu.Unlock()
}

// halt is called with life held.
func (r *radio) halt() {
	r.mu.Lock()
	hci, advertised := r.hci, r.advertised
	r.hci, r.owner, r.advertised = "", "", false
	for _, l := range r.out {
		r.drop(l, 0)
	}
	if r.in != nil {
		r.drop(r.in, 0)
	}
	r.rest = map[dbus.ObjectPath]time.Time{}
	r.mu.Unlock()
	if hci == "" {
		return
	}
	if advertised {
		r.call(hci, "org.bluez.LEAdvertisingManager1.UnregisterAdvertisement", 3*time.Second, advPath)
	}
	r.call(hci, "org.bluez.GattManager1.UnregisterApplication", 3*time.Second, root)
}

// advertise lets others find us, except while one of them is connected.
func (r *radio) advertise() {
	r.life.Lock()
	defer r.life.Unlock()
	r.mu.Lock()
	want, hci, now := r.in == nil && r.hci != "", r.hci, r.advertised
	r.mu.Unlock()
	if hci == "" || want == now {
		return
	}
	var err error
	if want {
		err = r.call(hci, "org.bluez.LEAdvertisingManager1.RegisterAdvertisement", 10*time.Second, advPath, map[string]dbus.Variant{}).Err
	} else {
		err = r.call(hci, "org.bluez.LEAdvertisingManager1.UnregisterAdvertisement", 5*time.Second, advPath).Err
	}
	if err != nil && want {
		note("others cannot find us: %v", err)
		return // tried again on the next round
	}
	r.mu.Lock()
	r.advertised = want
	r.mu.Unlock()
}

func (r *radio) run() {
	for {
		r.mu.Lock()
		wanted := r.wanted
		r.mu.Unlock()
		if wanted && r.ready() {
			r.advertise()
			r.search()
			r.advertise()
		}
		select {
		case <-r.wake:
		case <-time.After(pause):
		}
	}
}

func (r *radio) nudge() {
	select {
	case r.wake <- struct{}{}:
	default:
	}
}

// ---- links we make ----

// search listens for a few seconds, and then connects to whom it heard. BlueZ does neither well during the other.
func (r *radio) search() {
	r.mu.Lock()
	hci, room, round := r.hci, maxOut-len(r.out), r.round
	r.mu.Unlock()
	if hci == "" || room <= 0 {
		return
	}
	if err := r.call(hci, adapter+".SetDiscoveryFilter", 5*time.Second, map[string]dbus.Variant{"UUIDs": dbus.MakeVariant([]string{service}), "Transport": dbus.MakeVariant("le")}).Err; err != nil {
		note("filter: %v", err)
	}
	if err := r.call(hci, adapter+".StartDiscovery", 10*time.Second).Err; err != nil {
		note("search: %v", err)
		return
	}
	time.Sleep(look)
	t, err := r.tree()
	r.call(hci, adapter+".StopDiscovery", 5*time.Second)
	if err != nil {
		return
	}
	for path, i := range t {
		d := i[device]
		if d == nil || !strings.HasPrefix(string(path), string(hci)+"/") || !has(d) {
			continue
		}
		if _, heard := d["RSSI"]; !heard && !value[bool](d, "Connected") {
			continue // remembered from before, not here now
		}
		r.mu.Lock()
		until, resting := r.rest[path]
		if resting && time.Now().After(until) {
			delete(r.rest, path)
			resting = false
		}
		skip := resting || r.out[path] != nil || r.in != nil && r.in.dev == path || len(r.out) >= maxOut || r.round != round || r.hci != hci
		var l *link
		if !skip {
			l = r.newLink(path, true)
			r.out[path] = l
		}
		r.mu.Unlock()
		if l == nil {
			continue
		}
		if err := r.reach(l); err != nil {
			note("connecting: %v", err)
			r.mu.Lock()
			r.drop(l, retry)
			r.mu.Unlock()
		}
	}
}

func (r *radio) newLink(dev dbus.ObjectPath, out bool) *link {
	return &link{dev: dev, out: out, mtu: 20, queue: make(chan []byte, maxQueue), gone: make(chan struct{})}
}

func (r *radio) reach(l *link) error {
	if err := r.call(l.dev, device+".Connect", 20*time.Second).Err; err != nil {
		return err
	}
	var chr dbus.ObjectPath
	for end := time.Now().Add(20 * time.Second); chr == ""; time.Sleep(300 * time.Millisecond) {
		t, err := r.tree()
		if err != nil {
			return err
		}
		d := t[l.dev][device]
		if d == nil || !value[bool](d, "Connected") {
			return fmt.Errorf("it went away")
		}
		if value[bool](d, "ServicesResolved") {
			for path, i := range t {
				if strings.HasPrefix(string(path), string(l.dev)+"/") && strings.EqualFold(value[string](i[gatt], "UUID"), pipe) {
					chr = path
				}
			}
			if chr == "" {
				return fmt.Errorf("it no longer has the service")
			}
		}
		if time.Now().After(end) {
			return fmt.Errorf("it does not say what it offers")
		}
	}
	none := map[string]dbus.Variant{}
	var tx, rx dbus.UnixFD
	var mtu, ignored uint16
	if err := r.call(chr, gatt+".AcquireWrite", 10*time.Second, none).Store(&tx, &mtu); err != nil {
		return err
	}
	w := os.NewFile(uintptr(tx), "tx")
	if err := r.call(chr, gatt+".AcquireNotify", 10*time.Second, none).Store(&rx, &ignored); err != nil {
		w.Close()
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	l.tx, l.rx, l.mtu = w, os.NewFile(uintptr(rx), "rx"), int(mtu)-3
	if l.finished {
		l.tx.Close()
		l.rx.Close()
		return nil
	}
	r.rise(l)
	go r.listen(l)
	return nil
}

func (r *radio) listen(l *link) {
	b := make([]byte, 1024)
	for {
		n, err := l.rx.Read(b)
		if err != nil || n == 0 {
			r.end(l, retry)
			return
		}
		if n == 1 {
			r.end(l, duplicate)
			return
		}
		r.heard(l, b[:n])
	}
}

func (r *radio) heard(l *link, b []byte) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if l.up && !l.finished {
		say("data %d %s", l.id, hex.EncodeToString(b))
	}
}

func (r *radio) rise(l *link) { // with mu
	l.up = true
	r.nextID += 2
	l.id = r.nextID
	if l.out {
		l.id--
	}
	say("up %d %d", l.id, max(20, min(l.mtu, 509)))
	go r.sender(l)
}

func (r *radio) sender(l *link) {
	for {
		select {
		case <-l.gone:
			return
		case b := <-l.queue:
			if _, err := l.tx.Write(b); err != nil {
				r.end(l, retry)
				return
			}
		}
	}
}

func (r *radio) end(l *link, pause time.Duration) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.drop(l, pause)
}

// drop ends a link, or an attempt at one, and leaves that device alone for a while. With mu.
func (r *radio) drop(l *link, pause time.Duration) {
	if l.finished {
		return
	}
	l.finished = true
	close(l.gone)
	if l.out {
		delete(r.out, l.dev)
	} else {
		r.in = nil
	}
	// A second link to the same device was refused because this one existed. It may be needed now.
	if l.up && pause != duplicate {
		r.rest = map[dbus.ObjectPath]time.Time{}
	}
	if pause > 0 {
		r.rest[l.dev] = time.Now().Add(pause)
	}
	if l.up {
		say("down %d", l.id)
	}
	go func() {
		if !l.out && l.tx != nil {
			l.tx.Write([]byte{0}) // goodbye
			time.Sleep(300 * time.Millisecond)
		}
		if l.tx != nil {
			l.tx.Close()
		}
		if l.rx != nil {
			l.rx.Close()
		}
		r.hangUp(l.dev)
	}()
	r.nudge()
}

// hangUp ends the connection itself and has BlueZ forget the device, because it would go on believing what it once learned
// about it, even that it has no Strata. Not if the device is paired, and so used for something else, or has another link of ours.
func (r *radio) hangUp(dev dbus.ObjectPath) {
	r.mu.Lock()
	used := r.out[dev] != nil || r.in != nil && r.in.dev == dev
	r.mu.Unlock()
	var d map[string]dbus.Variant
	if used || r.call(dev, props+".GetAll", 5*time.Second, device).Store(&d) != nil || value[bool](d, "Paired") || value[bool](d, "Trusted") {
		return
	}
	r.call(value[dbus.ObjectPath](d, "Adapter"), adapter+".RemoveDevice", 5*time.Second, dev)
}

// ---- links others make: what BlueZ calls on us ----

// written is called for every message on the bus, in order. The library answers calls each in their own time, which would
// mix up the pieces, so their contents are taken here and the answer below has nothing left to do.
func (r *radio) written(m *dbus.Message) {
	if m.Type != dbus.TypeMethodCall || len(m.Body) != 2 {
		return
	}
	if p, _ := m.Headers[dbus.FieldPath].Value().(dbus.ObjectPath); p != chrPath {
		return
	}
	if n, _ := m.Headers[dbus.FieldMember].Value().(string); n != "WriteValue" {
		return
	}
	b, _ := m.Body[0].([]byte)
	o, _ := m.Body[1].(map[string]dbus.Variant)
	dev := value[dbus.ObjectPath](o, "device")
	r.mu.Lock()
	defer r.mu.Unlock()
	if l := r.in; l != nil && l.dev == dev && l.up {
		if len(b) == 1 {
			r.drop(l, 0)
		} else if len(b) > 1 {
			say("data %d %s", l.id, hex.EncodeToString(b))
		}
	} else if dev != "" && r.out[dev] == nil {
		go r.hangUp(dev) // it has not noticed that this link is over
	}
}

type characteristic struct{ r *radio }

func (c characteristic) WriteValue([]byte, map[string]dbus.Variant) *dbus.Error { return nil }
func (c characteristic) ReadValue(map[string]dbus.Variant) ([]byte, *dbus.Error) {
	return nil, dbus.NewError("org.bluez.Error.NotSupported", nil)
}

// AcquireNotify: someone subscribed. BlueZ gets one end of a pair of sockets, and sends on what we write into the other.
func (c characteristic) AcquireNotify(o map[string]dbus.Variant) (dbus.UnixFD, uint16, *dbus.Error) {
	r := c.r
	refused := dbus.NewError("org.bluez.Error.NotPermitted", nil)
	dev, mtu := value[dbus.ObjectPath](o, "device"), value[uint16](o, "mtu")
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.in != nil || r.hci == "" || dev == "" {
		return 0, 0, refused
	}
	s, err := syscall.Socketpair(syscall.AF_UNIX, syscall.SOCK_SEQPACKET|syscall.SOCK_NONBLOCK|syscall.SOCK_CLOEXEC, 0)
	if err != nil {
		return 0, 0, refused
	}
	l := r.newLink(dev, false)
	l.tx, l.mtu = os.NewFile(uintptr(s[0]), "in"), int(mtu)-3
	r.in = l
	go func() { // after BlueZ has its answer
		time.Sleep(200 * time.Millisecond)
		syscall.Close(s[1]) // it has its own copy by now
		r.mu.Lock()
		if !l.finished {
			r.rise(l)
		}
		r.mu.Unlock()
		r.advertise()
		l.tx.Read(make([]byte, 8)) // ends when they unsubscribe or go away
		r.end(l, 0)
	}()
	return dbus.UnixFD(s[1]), mtu, nil
}

type manager struct{}

func (manager) GetManagedObjects() (tree, *dbus.Error) {
	v := dbus.MakeVariant
	return tree{
		svcPath: {"org.bluez.GattService1": {"UUID": v(service), "Primary": v(true)}},
		chrPath: {gatt: {"UUID": v(pipe), "Service": v(svcPath), "Flags": v([]string{"write", "write-without-response", "notify"}), "NotifyAcquired": v(false)}},
	}, nil
}

type advertisement struct{ r *radio }

func (a advertisement) Release() *dbus.Error {
	a.r.mu.Lock()
	a.r.advertised = false
	a.r.mu.Unlock()
	return nil
}

// properties answers for the advertisement, and for the characteristic where BlueZ asks again.
type properties map[string]map[string]dbus.Variant

func (p properties) GetAll(i string) (map[string]dbus.Variant, *dbus.Error) { return p[i], nil }
func (p properties) Get(i, name string) (dbus.Variant, *dbus.Error) {
	if v, ok := p[i][name]; ok {
		return v, nil
	}
	return dbus.Variant{}, dbus.NewError("org.freedesktop.DBus.Error.UnknownProperty", nil)
}

func (r *radio) export() {
	r.bus.Export(manager{}, root, objects)
	r.bus.Export(characteristic{r}, chrPath, gatt)
	r.bus.Export(advertisement{r}, advPath, "org.bluez.LEAdvertisement1")
	r.bus.Export(properties{"org.bluez.LEAdvertisement1": {"Type": dbus.MakeVariant("peripheral"), "ServiceUUIDs": dbus.MakeVariant([]string{service})}}, advPath, props)
	t, _ := manager{}.GetManagedObjects()
	r.bus.Export(properties(t[chrPath]), chrPath, props)
	r.bus.Export(properties(t[svcPath]), svcPath, props)
}

// ---- lines ----

func main() {
	r := &radio{out: map[dbus.ObjectPath]*link{}, rest: map[dbus.ObjectPath]time.Time{}, wake: make(chan struct{}, 1)}
	in := bufio.NewScanner(os.Stdin)
	in.Buffer(nil, 1<<20)
	bus, err := dbus.ConnectSystemBus(dbus.WithIncomingInterceptor(r.written))
	if err != nil {
		note("no system bus: %v", err)
		for in.Scan() {
			if in.Text() == "on" {
				say("state none")
			}
		}
		return
	}
	r.bus = bus
	r.export()
	go r.run()
	go func() {
		<-bus.Context().Done() // the bus has gone; Strata starts us again
		os.Exit(1)
	}()
	for in.Scan() {
		f := strings.Fields(in.Text())
		if len(f) == 0 {
			continue
		}
		switch f[0] {
		case "on", "off":
			r.life.Lock()
			r.halt()
			r.mu.Lock()
			r.wanted, r.told = f[0] == "on", ""
			r.mu.Unlock()
			r.life.Unlock()
			r.nudge()
		case "power":
			go r.power()
		case "send", "close":
			if len(f) < 2 {
				continue
			}
			id, _ := strconv.Atoi(f[1])
			r.mu.Lock()
			l := r.in
			if id%2 == 1 {
				l = nil
				for _, x := range r.out {
					if x.id == id {
						l = x
					}
				}
			}
			if l == nil || !l.up || l.id != id {
				r.mu.Unlock()
				continue
			}
			if f[0] == "close" {
				r.drop(l, duplicate)
			} else if b, err := hex.DecodeString(f[len(f)-1]); err == nil && len(f) == 3 {
				select {
				case l.queue <- b:
				default:
					r.drop(l, retry) // it has stopped listening
				}
			}
			r.mu.Unlock()
		}
	}
	r.life.Lock()
	r.halt() // Strata has quit
	time.Sleep(400 * time.Millisecond)
}

func (r *radio) power() {
	t, err := r.tree()
	if err != nil {
		return
	}
	for path, i := range t {
		if a, ok := i[adapter]; ok && !value[bool](a, "Powered") {
			if err := r.call(path, props+".Set", 10*time.Second, adapter, "Powered", dbus.MakeVariant(true)).Err; err != nil {
				note("power: %v", err)
			}
		}
	}
	r.nudge()
}
