#!/usr/bin/env python3
"""A private Tor network on this machine, for tests. Usage: tornet.py DIR TOR  -> writes DIR/client.conf, runs until killed."""
import os, re, signal, subprocess, sys, time
signal.signal(signal.SIGTERM, lambda *_: sys.exit(0))
d, tor = os.path.abspath(sys.argv[1]), sys.argv[2]
common = """TestingTorNetwork 1
AssumeReachable 1
PathsNeededToBuildCircuits 0.67
TestingDirAuthVoteExit *
TestingDirAuthVoteHSDir *
TestingDirAuthVoteGuard *
"""
nodes, auths = [], []
for i in range(8):
    n = f"{d}/n{i}"; os.makedirs(n + "/keys", mode=0o700, exist_ok=True); os.chmod(n, 0o700)
    orp, dirp = 15000 + i, 17000 + i
    rc = f"DataDirectory {n}\nNickname n{i}\nAddress 127.0.0.1\nORPort 127.0.0.1:{orp}\nSocksPort 0\nExitRelay 1\nExitPolicy accept *:*\nContactInfo t@example.test\nLog notice file {n}/log\n"
    if i < 3:
        subprocess.run(["tor-gencert", "--create-identity-key", "-m", "12", "-a", f"127.0.0.1:{dirp}", "-i", n + "/keys/authority_identity_key",
            "-s", n + "/keys/authority_signing_key", "-c", n + "/keys/authority_certificate", "--passphrase-fd", "0"], input=b"x\n", check=True, capture_output=True)
        fp = subprocess.run([tor, "--list-fingerprint", "--orport", "1", "--dirserver", "x 127.0.0.1:1 " + "F" * 40, "--datadirectory", n],
            capture_output=True, text=True).stdout
        fp = "".join(re.search(r"n?\S* ((?:[0-9A-F]{4} ?){10})", fp).group(1).split())
        v3 = re.search(r"fingerprint (\w{40})", open(n + "/keys/authority_certificate").read()).group(1)
        auths.append(f"DirAuthority n{i} orport={orp} no-v2 v3ident={v3} 127.0.0.1:{dirp} {fp}\n")
        rc += f"DirPort 127.0.0.1:{dirp}\nAuthoritativeDirectory 1\nV3AuthoritativeDirectory 1\n" + "".join(f"{k} {v}\n" for k, v in {
            "V3AuthVotingInterval": 20, "V3AuthVoteDelay": 4, "V3AuthDistDelay": 4, "TestingV3AuthInitialVotingInterval": 20,
            "TestingV3AuthInitialVoteDelay": 4, "TestingV3AuthInitialDistDelay": 4}.items())
    nodes.append((n, rc))
common = common + "".join(auths)
ps = []
for n, rc in nodes:
    open(n + "/torrc", "w").write(common + rc)
    ps.append(subprocess.Popen([tor, "-f", n + "/torrc", "--quiet"]))
try:
    time.sleep(45)  # let the relays agree on a few maps of the network before anyone uses it
    # The wallet's servers are played by test/chains.py on this machine; it is still reached through an exit relay.
    hosts = re.findall(r'"([a-z0-9.-]+)": +true', open(os.path.dirname(os.path.abspath(__file__)) + "/../native/net/transport/http.go").read())
    open(d + "/client.conf", "w").write(common + "".join(f"MapAddress {h} 127.0.0.1\n" for h in hosts))
    while all(p.poll() is None for p in ps): time.sleep(1)
    print("a node exited", file=sys.stderr)
finally:
    for p in ps: p.terminate()
