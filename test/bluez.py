#!/usr/bin/env python3
"""Two Linux radios (desktop/ble/linux) on two virtual Bluetooth adapters, through the real BlueZ and the real kernel.
Usage: bluez.py STRATA_BLE   with hci0 and hci1 present (modprobe hci_vhci; btvirt -l2) and bluetoothd running."""
import os, random, subprocess, sys, threading, time

class Radio:
    def __init__(s, hci):
        s.hci, s.lines, s.links, s.got, s.state = hci, [], {}, {}, ""
        s.p = subprocess.Popen([sys.argv[1]], stdin=subprocess.PIPE, stdout=subprocess.PIPE, text=True, bufsize=1, env={**os.environ, "STRATA_ADAPTER": hci})
        threading.Thread(target=s.read, daemon=True).start()
    def read(s):
        for l in s.p.stdout:
            f = l.split()
            if f[0] != "data": print(f"  {time.time() - T:6.1f} {s.hci}: {l.strip()}", flush=True)
            if f[0] == "up": s.links[int(f[1])] = int(f[2]); s.got[int(f[1])] = []
            elif f[0] == "down": s.links.pop(int(f[1]))
            elif f[0] == "data": s.got[int(f[1])].append(f[2])
            elif f[0] == "state": s.state = f[1]
    def say(s, l): s.p.stdin.write(l + "\n")

def wait(f, what, secs=90):
    end = time.time() + secs
    while not f():
        assert time.time() < end, "timed out: " + what
        time.sleep(.1)
passed = 0
def ok(c, what):
    global passed
    assert c, what
    passed += 1; print("ok  " + what, flush=True)

T = time.time()
a, b = Radio("hci0"), Radio("hci1")
a.say("on"); b.say("on")
wait(lambda: a.state == b.state == "on", "state"); ok(True, "both radios start")
wait(lambda: a.links and b.links, "link", 180); time.sleep(1); ok(True, "they find each other and connect")
def pair():
    """A link has an odd number on the side that reached out, and an even one on the other."""
    for x, y in ((a, b), (b, a)):
        o, e = [i for i in x.links if i % 2], [i for i in y.links if i % 2 == 0]
        if o and e: return x, o[0], y, e[0]
wait(pair, "both ends know it"); x, o, y, e = pair()
ok(x.links[o] > 100 and y.links[e] > 100, f"with room for {x.links[o]} and {y.links[e]} bytes in a piece")
n = min(x.links[o], y.links[e])
def exchange(count, size):
    x.got[o], y.got[e] = [], []
    sx, sy = ([random.randbytes(random.choice((2, 20, size))).hex() for _ in range(count)] for _ in range(2)); t = time.time()
    for i in range(count):
        x.say(f"send {o} {sx[i]}"); y.say(f"send {e} {sy[i]}")
    wait(lambda: len(x.got[o]) >= count and len(y.got[e]) >= count, f"pieces, {len(x.got[o])} and {len(y.got[e])} of {count}", 120)
    assert x.got[o] == sy and y.got[e] == sx, "pieces changed or out of order"
    return time.time() - t
s = exchange(300, n); ok(True, f"600 pieces both ways at once, all in order ({s:.1f} s)")
for closer, i, other, j in ((x, o, y, e), (y, e, x, o)):
    if not pair(): wait(pair, "again", 180)
    x, o, y, e = pair(); closer, i, other, j = (x, o, y, e) if closer is x else (y, e, x, o)
    was = (i, j); closer.say(f"close {i}"); wait(lambda: was[0] not in closer.links and was[1] not in other.links, "both see the end", 30)
    ok(True, "either side can end it" if closer is not x else "the side that reached out can end it")
    a.say("off"); b.say("off"); time.sleep(3); a.say("on"); b.say("on"); time.sleep(1); wait(pair, "connected again", 180)
x, o, y, e = pair(); ok(True, "off and on again connects them again"); exchange(20, n)
x.p.kill(); wait(lambda: e not in y.links, "other side notices", 60); ok(True, "a radio that dies is noticed")
def power(yes): subprocess.run(["dbus-send", "--system", "--print-reply", "--dest=org.bluez", "/org/bluez/" + y.hci, "org.freedesktop.DBus.Properties.Set", "string:org.bluez.Adapter1", "string:Powered", "variant:boolean:" + yes], check=True, capture_output=True)
power("false"); wait(lambda: y.state == "off", "off", 60); y.say("power"); wait(lambda: y.state == "on", "on", 60); ok(True, "it says when Bluetooth is off, and can switch it on")
y.p.stdin.close(); y.p.wait(10); ok(True, "it leaves when Strata does")
print(passed, "Bluetooth checks passed")
