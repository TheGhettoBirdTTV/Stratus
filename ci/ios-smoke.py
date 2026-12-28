#!/usr/bin/env python3
"""Runs the iPhone app in the Simulator against a peer on this Mac, over the real Tor network. Usage: ios-smoke.py APP CORE TOR OUTDIR"""
import base64, json, os, subprocess, sys, time
sys.path.insert(0, os.path.join(os.path.dirname(os.path.abspath(__file__)), "..", "test"))
import gopeer
app, core, tor, out = sys.argv[1:]; os.makedirs(out, exist_ok=True)
sim = lambda *a, **k: subprocess.run(["xcrun", "simctl", *a], check=True, text=True, capture_output=True, **k).stdout
devices = [d for r, l in json.loads(sim("list", "devices", "available", "-j"))["devices"].items() if "iOS" in r for d in l if d["name"].startswith("iPhone")]
phone = devices[-1]["udid"]; print("using", devices[-1]["name"], flush=True)
open("/tmp/empty.conf", "w").close()
p = gopeer.Peer(core, "/tmp/empty.conf", tor)
call = lambda m, a="", b="": json.loads(p.rpc(m, a, b))
def wait(f, what, secs=420):
    end = time.time() + secs
    while not f():
        if time.time() > end: shot("failed"); print(read()); tail(); raise SystemExit("timed out: " + what)
        time.sleep(.5)
    print("ok ", what, flush=True)
report = "/tmp/smoke.txt"
def tail():
    try: print("".join(open(sim("get_app_container", phone, "app.strata.ios", "data").strip() + "/Library/Application Support/strata/tor/log").readlines()[-25:]))
    except Exception as e: print("no Tor log:", e)
if os.path.exists(report): os.remove(report)
read = lambda: open(report).read() if os.path.exists(report) else ""
shot = lambda n: sim("io", phone, "screenshot", f"{out}/ios-{n}.png")
call("name", "Mac"); subprocess.run(["xcrun", "simctl", "boot", phone]); sim("bootstatus", phone, "-b"); sim("install", phone, app)
for s in ("microphone", "camera"): sim("privacy", phone, "grant", s, "app.strata.ios")
wait(lambda: call("state")["ready"], "the peer connects to Tor")
voice = base64.b64encode(open(os.path.join(os.path.dirname(os.path.abspath(__file__)), "voice.webm"), "rb").read()).decode()
script = """(async function () {
  var say = function (t) { webkit.messageHandlers.smoke.postMessage(t); }, call = function (m, a, b) { return JSON.parse(Native.call(m, a || '', b || '')); };
  var until = async function (f) { while (!f()) await new Promise(function (r) { setTimeout(r, 300); }); };
  var button = function (t) { return [].slice.call(document.querySelectorAll('button')).filter(function (b) { return b.textContent.trim() === t || b.getAttribute('aria-label') === t; }).pop(); };
  var tap = async function (t) { await until(function () { return button(t); }); button(t).click(); await new Promise(function (r) { setTimeout(r, 500); }); };
  window.onerror = function (m) { say('error ' + m); };
  try {
    say('page open'); say('microphone and camera ' + !!(navigator.mediaDevices && navigator.mediaDevices.getUserMedia)); say('recorder ' + (window.MediaRecorder ? ['audio/webm;codecs=opus', 'audio/webm', 'audio/mp4'].filter(function (t) { return MediaRecorder.isTypeSupported(t); }) : 'none'));
    var raw = atob('VOICE'), b = new Uint8Array(raw.length); for (var i = 0; i < raw.length; i++) b[i] = raw.charCodeAt(i);
    new AudioContext().decodeAudioData(b.buffer, function (s) { say('voice messages from Android play ' + s.duration.toFixed(1)); }, function (e) { say('voice messages from Android FAIL ' + e); });
    document.querySelector('.welcome .field').value = 'iPhone'; await tap('Start'); say('named');
    await until(function () { return call('state').ready; }); say('on Tor');
    var id = call('add', 'INVITE').id; app.changed(); await until(function () { var c = call('chat', id); return c.accepted && c.online; }); say('connected');
    call('send', id, 'hello from the iPhone'); await until(function () { return call('chat', id).messages.some(function (m) { return m.text === 'hello back'; }); }); say('message back');
    [].slice.call(document.querySelectorAll('.chat')).pop().click(); say('chat open');
    await tap('Answer'); await until(function () { var l = call('levels'); return l.peers.some(function (p) { return p.level > 5; }); }); say('hears the call'); await until(function () { return !call('state').call; }); say('call over');
    app.back(); await tap('You'); await tap('Wallet'); await tap('Create a wallet'); await until(function () { return document.querySelectorAll('.phrase li').length === 12; }); say('wallet made'); await tap('I have written them down');
    await until(function () { var r = [].slice.call(document.querySelectorAll('.chat.money .last')).map(function (e) { return e.textContent; }); return r.length === 3 && r.every(function (t) { return /^0 /.test(t); }); }); say('live balances');
  } catch (e) { say('error ' + e); }
})()""".replace("VOICE", voice).replace("INVITE", call("invite")["text"])
env = dict(os.environ, SIMCTL_CHILD_STRATA_SMOKE=script, SIMCTL_CHILD_STRATA_SMOKE_OUT=report)
sim("launch", phone, "app.strata.ios", env=env)
seen = lambda t: wait(lambda: t in read(), t)
seen("page open"); time.sleep(2); shot("1-first"); seen("microphone and camera true"); seen("voice messages from Android play"); seen("named"); seen("on Tor")
wait(lambda: call("state")["requests"], "the peer is asked"); fp = call("state")["requests"][0]["fp"]; call("accept", fp); seen("connected")
wait(lambda: any(m["text"] == "hello from the iPhone" for m in call("chat", fp)["messages"]), "its message arrives"); call("send", fp, "hello back"); seen("message back"); seen("chat open"); shot("2-chat")
call("startCall", fp); wait(lambda: (call("state")["call"] or {}).get("connected"), "it answers a call")
import math, struct, threading
stop = threading.Event()
def talk():
    n = 0
    while not stop.is_set():
        p.put(dict(t="mic", a=base64.b64encode(struct.pack("<320h", *(int(9000 * math.sin((n + i) * .17)) for i in range(320)))).decode())); n += 320; time.sleep(.02)
threading.Thread(target=talk, daemon=True).start(); seen("hears the call"); shot("3-call"); stop.set(); call("hangup"); seen("call over"); seen("wallet made"); seen("live balances"); time.sleep(1); shot("4-wallet")
print(read())
if "error" in read(): raise SystemExit("the page reported an error")
print("iPhone checks passed")
