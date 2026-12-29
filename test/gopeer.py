"""Runs native/net/desktop as one peer, behind the same calls as test/UiServer.java."""
import base64, json, os, queue, subprocess, tempfile, threading
class Peer:
    def __init__(s, exe, conf, tor=None):
        s.dir, s.version, s.log, s.todo, s.refuse, s.owner, s.n, s.wait, s.lock, s.radio = tempfile.mkdtemp("go"), 0, [], queue.Queue(), False, None, 0, {}, threading.Lock(), []
        s.p = subprocess.Popen([exe], stdin=subprocess.PIPE, stdout=subprocess.PIPE)
        s.put(dict(Dir=s.dir, Master="42" * 32, Tor=tor or subprocess.check_output(["which", "tor"], text=True).strip(), TorConfig=open(conf).read()))
        threading.Thread(target=s.read, daemon=True).start()
    def put(s, m):
        with s.lock: s.p.stdin.write(json.dumps(m).encode() + b"\n"); s.p.stdin.flush()
    def ask(s, **m):
        with s.lock: s.n += 1; i = str(s.n)
        q = s.wait[i] = queue.Queue(); s.put(dict(m, id=i)); r = q.get(timeout=90); del s.wait[i]; return r
    def read(s):
        for l in s.p.stdout:
            m = json.loads(l); t = m["t"]
            if t == "reply": s.wait[m["id"]].put(m)
            elif t in ("changed", "line"): s.version += 1
            elif t == "news": s.log.append("plan " + m["title"] if m.get("calendar") else "news " + m["title"]); s.version += 1
            elif t == "withMic": s.put(dict(t="answer", id=m["id"], a="1"))
            elif t == "confirm": s.log.append("confirm " + (m["detail"] or m["why"])); s.put(dict(t="answer", id=m["id"], a="hunter22", b="Not confirmed, so nothing was done." if s.refuse else ""))
            elif t == "engine": s.owner = m["who"]; s.todo.put("Vvault.run(%s)" % ",".join(json.dumps(m[k]) for k in ("id", "op", "args", "phrase")))
            elif t == "push": s.todo.put("M" + m["script"])
            elif t == "play": pass
            elif t == "radio": s.radio.append(m["a"])
            else: s.log.append({"shareApp": "shareapp"}.get(t, t) + "".join(" " + str(m[k]) for k in ("text", "name", "type") if k in m))
    def rpc(s, m, a, b):
        if m == "#version": return str(s.version)
        if m == "#log": return "\1".join(s.log)
        if m == "#todo":
            try: return s.todo.get_nowait()
            except queue.Empty: return ""
        if m == "#air": l, s.radio = s.radio, []; return "".join(x + "\n" for x in l)
        if m == "#radio": s.put(dict(t="radio", a=a)); return ""
        if m == "#online": s.put(dict(t="online", a=a)); return ""
        if m == "tune": return json.dumps({"data": base64.b64encode(open(os.path.join(os.path.dirname(os.path.abspath(__file__)), "../assets/ui", a + ".wav"), "rb").read()).decode()})
        if m == "lock": s.log.append("lock " + a); return json.dumps({"on": False, "needed": False, "after": 5})
        if m == "#lock": s.put(dict(t="lock", a=a)); return ""
        if m == "#full":  # a folder where the temporary file should go makes every save fail
            for d in [x for x in os.listdir(s.dir) if len(x) == 8] + ["."]:
                for f in ("store.bin.tmp", "identities.txt.tmp"):
                    p = os.path.join(s.dir, d, f); (os.makedirs(p, exist_ok=True) if a == "1" else os.path.isdir(p) and os.rmdir(p))
            return ""
        if m == "#refuse": s.refuse = a == "1"; return ""
        if m == "#done": r, p = b.split("\1"); s.put(dict(t="engineDone", id=a, a=r, b=p)); return ""
        if m == "#http": u, body = b.split("\1", 1); r = s.ask(t="http", who=s.owner, m=a, a=u, b=body); return str(r["status"]) + "\1" + r["a"]
        if m == "#attach":
            f = b.split("|", 8); data = open(f[7], "rb").read(); i = json.loads(s.rpc("begin", "", ""))["blob"]
            for at in range(0, len(data), 196608): s.rpc("bytes", i, base64.b64encode(data[at:at + 196608]).decode())
            th = base64.b64encode(open(f[8], "rb").read()).decode() if f[8] else ""
            return s.rpc("sendFile", a, "\n".join([i, f[0], f[1], f[2], f[3], f[4], f[5], f[6], th, ""]))
        return s.ask(t="call", m=m, a=a, b=b)["a"]
    def picture(s, path): return base64.b64decode(s.ask(t="picture", a=path)["a"])
