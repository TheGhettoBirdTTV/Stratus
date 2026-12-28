"""Pretend Bluetooth between test phones: who is in range of whom, and nothing else."""
import threading, time
class Air:
    def __init__(s, rpc, phones):
        s.rpc, s.on, s.range, s.links, s.n, s.carried, s.lock, s.stop = rpc, {p: False for p in phones}, set(), {}, 0, {p: 0 for p in phones}, threading.RLock(), False
        threading.Thread(target=s.run, daemon=True).start()
    def near(s, *pairs):  # everyone else is out of range
        with s.lock:
            s.range = {frozenset(p) for p in pairs}
            for (p, i), (q, j) in list(s.links.items()):
                if frozenset((p, q)) not in s.range: s.cut(p, i)
            for p in s.on: s.meet(p)
    def cut(s, p, i):
        other = s.links.pop((p, i), None)
        if other: s.links.pop(other, None); s.rpc(p, "#radio", "down %d" % i); s.rpc(other[0], "#radio", "down %d" % other[1])
    def meet(s, p):
        for q in s.on:
            if p != q and s.on[p] and s.on[q] and frozenset((p, q)) in s.range and not any(a[0] == p and b[0] == q for a, b in s.links.items()):
                s.n += 2; a, b = (p, s.n + 1), (q, s.n); s.links[a], s.links[b] = b, a
                for x, i in (a, b): s.rpc(x, "#radio", "up %d 180" % i)
    def run(s):
        while not s.stop:
            for p in s.on:
                try: lines = s.rpc(p, "#air").split("\n")
                except Exception: continue
                with s.lock:
                    for l in lines:
                        f = l.split()
                        if not f: continue
                        if f[0] in ("on", "off"):
                            for (x, i) in [k for k in s.links if k[0] == p]: s.cut(x, i)
                            s.on[p] = f[0] == "on"; s.rpc(p, "#radio", "state " + f[0])
                            if s.on[p]: s.meet(p)
                        elif f[0] == "close": s.cut(p, int(f[1]))
                        elif f[0] == "send" and (p, int(f[1])) in s.links:
                            q, j = s.links[(p, int(f[1]))]; s.carried[p] += len(f[2]) // 2; s.rpc(q, "#radio", "data %d %s" % (j, f[2]))
            time.sleep(.02)
