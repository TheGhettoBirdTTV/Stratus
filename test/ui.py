#!/usr/bin/env python3
"""Drives the app's real screens (Chrome) against real peers. Usage: ui.py SHOTS_DIR, with UiServer running. Needs playwright."""
import json, os, struct, sys, threading, time, urllib.request
from playwright.sync_api import sync_playwright
UI = os.path.join(os.path.dirname(os.path.abspath(__file__)), "..", "assets", "ui")
OUT = sys.argv[1]; os.makedirs(OUT, exist_ok=True)
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import chains
CH = chains.Chains(); HOSTS = set(chains.https(CH, os.environ["CERTS"]))
VAULT = os.path.join(UI, "..", "vault")
from PIL import Image, ImageDraw, ImageFilter
def scene(path, w=1600, h=1200, exif=True):
    """A made-up evening view, stored sideways with a location in it, the way phones do."""
    im = Image.new("RGB", (w, h)); d = ImageDraw.Draw(im)
    for y in range(h):
        t = y / h; d.line((0, y, w, y), fill=tuple(int(a + (b - a) * t) for a, b in zip((38, 52, 98), (250, 158, 96))))
    d.ellipse((w * .58, h * .38, w * .72, h * .38 + w * .14), fill=(255, 226, 160))
    import math
    for k, (y0, c) in enumerate(((.62, (120, 66, 92)), (.72, (74, 40, 72)), (.84, (34, 20, 44)))):
        d.polygon([(0, h)] + [(x, h * (y0 + .05 * math.sin(x / w * (5 + k * 2) + k * 1.7) + .015 * math.sin(x / 47))) for x in range(0, w + 8, 8)] + [(w, h)], fill=c)
    if not exif: im.save(path, quality=88); return
    e = Image.Exif(); e[0x0112] = 6; e[0x010F] = "SecretPhone"; g = e.get_ifd(0x8825); g[1] = "N"; g[2] = (40.0, 48.0, 49.0); g[3] = "W"; g[4] = (96.0, 40.0, 11.0)
    im.rotate(90, expand=True).save(path, quality=90, exif=e)

TYPES = dict(html="text/html", css="text/css", js="text/javascript", svg="image/svg+xml", woff2="font/woff2")

# GO=0,2 makes those phones run the core used on iPhone, Mac and Windows (native/net/core) instead of the Android one.
import air, gopeer, signal, subprocess
GO = {int(x): gopeer.Peer(os.environ["CORE"], os.environ["TORCONF"]) for x in os.environ.get("GO", "").split(",") if x}
def rpc(who, m, a="", b=""):
    if who in GO: return GO[who].rpc(m, str(a), str(b))
    s = lambda x: struct.pack(">I", len(x.encode())) + x.encode()
    return urllib.request.build_opener(urllib.request.ProxyHandler({})).open("http://127.0.0.1:18080/", struct.pack(">I", who) + s(m) + s(str(a)) + s(str(b))).read().decode()
def picture(who, path):
    if who in GO: return GO[who].picture(path)
    s = lambda x: struct.pack(">I", len(x)) + x.encode()
    return urllib.request.build_opener(urllib.request.ProxyHandler({})).open("http://127.0.0.1:18080/", struct.pack(">I", who) + s("#picture") + s(path) + s("")).read()
def call(who, m, a="", b=""):
    r = json.loads(rpc(who, m, a, b)); assert "error" not in r, r; return r

passed = 0
def ok(c, what):
    global passed
    assert c, "FAILED: " + what
    passed += 1; print("ok ", what, flush=True)

class Phone:
    def __init__(s, browser, who, w=390, h=844):
        s.who, s.seen, s.problems = who, "", []
        s.ctx = browser.new_context(viewport=dict(width=w, height=h), device_scale_factor=2, has_touch=True, is_mobile=True, permissions=["camera", "microphone"])
        s.p = s.ctx.new_page()
        s.p.on("console", lambda m: s.problems.append(m.text) if m.type in ("error", "warning") else None)
        s.p.on("pageerror", lambda e: s.problems.append(str(e)))
        s.p.on("dialog", s.bridge)
        s.p.route("**/*", s.serve)
        # A synchronous bridge that works under the page's own policy. Dialog text is limited, so long values go in slices.
        s.p.add_init_script("""window.Native = { call: (m, a, b) => { const t = JSON.stringify([m, a, b]); let i = 0; for (; t.length - i > 8000; i += 8000) prompt('+' + t.slice(i, i + 8000));
            const n = +prompt('=' + t.slice(i)); let r = ''; while (r.length < n) r += prompt('<' + r.length); return r; } };""")
        s.buf, s.res, s.vault, s.back = "", "", None, []
        s.p.goto("https://strata.invalid/index.html"); s.p.wait_for_timeout(400)
    def bridge(s, d):
        k, t = d.message[0], d.message[1:]
        if k == "<": return d.accept(s.res[int(t):int(t) + 8000])
        s.buf += t
        if k == "+": return d.accept("")
        m, s.buf = json.loads(s.buf), ""
        s.res = rpc(s.who, *m); d.accept(str(len(s.res.encode("utf-16-le")) // 2))
    def open_vault(s):
        """The wallet engine's own page. Its two calls go to the app's core, and web requests from there through Tor."""
        v = s.vault = s.ctx.new_page()
        v.on("console", lambda m: s.problems.append("vault: " + m.text) if m.type in ("error", "warning") else None); v.on("pageerror", lambda e: s.problems.append("vault: " + str(e)))
        v.route("**/*", lambda r: r.fulfill(body=open(f"{VAULT}/{r.request.url.split('/')[-1]}", "rb").read(), content_type=TYPES[r.request.url.split(".")[-1]]) if r.request.url in ("https://vault.invalid/index.html", "https://vault.invalid/engine.js") else (s.problems.append("vault asked for " + r.request.url) if "favicon" not in r.request.url else None, r.fulfill(status=404)))
        def http(i, url, method, body):
            def go(): st, b = rpc(s.who, "#http", method, url + "\x01" + (body or "")).split("\x01", 1); s.back.append(f"vault.answer({json.dumps(i)},{st},{json.dumps(b)})")
            threading.Thread(target=go, daemon=True).start()
        v.expose_function("vaultHttp", http); v.expose_function("vaultDone", lambda j, r, p: rpc(s.who, "#done", j, r + "\x01" + p) and None)
        v.add_init_script("window.Vault = { http: (...a) => { vaultHttp(...a); }, done: (...a) => { vaultDone(...a); } };")
        v.goto("https://vault.invalid/index.html"); s.p.bring_to_front()
    def pump(s):
        while s.back: s.vault.evaluate(s.back.pop(0))
        while True:
            t = rpc(s.who, "#todo")
            if not t: return
            if t[0] == "V":
                if not s.vault: s.open_vault()
                s.vault.evaluate(t[1:])
            else: s.p.evaluate(t[1:])
    def serve(s, r):
        if r.request.url.startswith("blob:"): return r.continue_()  # made by the page itself, never leaves it
        n = r.request.url.split("/")[-1]
        path = r.request.url.split("strata.invalid/")[-1]
        if path.startswith(("blob/", "thumb/", "face/")):
            d = picture(s.who, path); r.fulfill(body=d, content_type="image/jpeg") if d else r.fulfill(status=404); return
        if r.request.url.startswith("https://strata.invalid/") and os.path.exists(f"{UI}/{n}"):
            r.fulfill(body=open(f"{UI}/{n}", "rb").read(), content_type=TYPES[n.split(".")[-1]])
        else: s.problems.append("outside request " + r.request.url) if "favicon" not in r.request.url and not r.request.url.startswith("blob:") else None; r.fulfill(status=404)
    def sync(s, ms=350):
        s.pump()
        v = rpc(s.who, "#version")
        if v != s.seen: s.seen = v; s.p.evaluate("app.changed()")
        s.p.wait_for_timeout(ms)
    def until(s, text, secs=60, gone=False):
        end = time.time() + secs
        while time.time() < end:
            s.sync(120)
            if (s.p.get_by_text(text).count() == 0) == gone: s.p.wait_for_timeout(300); return
        s.shot("failed"); raise AssertionError(f"never saw {text!r}")
    def tap(s, name, exact=True): s.p.get_by_role("button", name=name, exact=exact).last.click(); s.sync(420)
    def shot(s, n): s.p.screenshot(path=f"{OUT}/{n}.png")

def wallet(a, fp, br):
    J, B, tests = fp["Jess"], fp["Bird"], {}
    last = lambda who, chat: call(who, "chat", chat)["messages"][-1]
    val = lambda k: json.loads(call(0, "get", k)["value"] or "null")
    fee_btc, fee_eth, fee_sol = "bc1qrekfv7sy48jjzn4h24knxay9yqqvghz6rrc0jr", "0xa077FE4139b64FBC0C59e95aAf0e242aE06b28de", "B5CqgfEVh53naGgC9buzRNDBRvur9FDexVksq8EJ2e3b"
    a.tap("You"); a.tap("Wallet"); a.shot("60-wallet-new"); ok(a.p.get_by_text("Real money").count() == 1 and a.p.get_by_text("est coins").count() == 0, "the wallet says it holds real money")
    rpc(0, "#refuse", 1); a.tap("Create a wallet"); a.until("Not confirmed"); ok(not call(0, "state")["wallet"], "no wallet without the screen lock"); rpc(0, "#refuse", 0); a.p.wait_for_timeout(2800)
    a.tap("Create a wallet"); a.until("Write these words"); a.shot("61-phrase"); words = a.p.locator(".phrase li").all_inner_texts()
    ok(len(words) == 12 and call(0, "state")["wallet"], "a wallet is made and its 12 words shown"); a.tap("I have written them down")
    blob = json.dumps([call(0, "state"), val("wallet"), val("walletBtc")]); ok(" ".join(words[:3]) not in blob and "xprv" not in blob, "stored wallet details hold no secret")
    a.until("0 BTC"); ok(a.p.get_by_text("Write down your recovery phrase").count() == 0, "backup reminder is gone once done")
    addr = {}
    for c, n in (("btc", "Bitcoin"), ("eth", "Ethereum"), ("sol", "Solana")):
        a.p.locator(".money", has_text=n).click(); a.until("Copy address"); a.p.wait_for_selector(".sheet .mono"); addr[c] = a.p.locator(".sheet .mono").inner_text()
        if c == "btc": a.shot("62-receive")
        a.tap("Copy address"); ok(rpc(0, "#log").endswith("copy " + addr[c]), n + " address can be copied"); a.tap("Close")
    CH.fund_btc(addr["btc"], 2_000_000); CH.fund_eth(addr["eth"], 2); CH.fund_sol(addr["sol"], 5); CH.fund_sol(fee_sol, 1)
    a.tap("Back"); a.tap("You"); a.tap("Wallet"); a.until("0.02 BTC"); a.until("2 ETH"); a.until("5 SOL"); a.p.wait_for_timeout(2600); a.shot("63-wallet"); ok(True, "coins arrive in all three balances")
    ok(all(":443" not in u for _, u in CH.log) and any("coinbase" in u for _, u in CH.log), "its requests really went out through Tor")
    # Bitcoin, in dollars. $100 is the top of the 0.65% bracket.
    to = "bc1qw508d6qejxtdg4y5r3zarvary0c5xw7kv8f3t4"
    a.tap("Send"); a.p.get_by_label("Address to pay").fill("bc1qw508d6qejxtdg4y5r3zarvary0c5xw7kv8f3t5"); a.p.get_by_label("Amount", exact=True).fill("100"); a.tap("Continue"); a.until("address", 60); a.p.wait_for_timeout(300); a.shot("64-typo"); ok(a.p.get_by_role("button", name="Confirm and send").count() == 0, "a mistyped address is refused"); a.p.wait_for_timeout(2800)
    a.p.get_by_label("Address to pay").fill(to); a.shot("65-send"); a.tap("Continue"); a.until("Confirm and send"); a.shot("66-confirm")
    t = a.p.locator(".sheet").inner_text(); ok("Service fee, 0.65%" in t and "$100.00" in t and "$0.65" in t and "$99.35" in t, "the fee is shown before paying: $100 costs $0.65 and $99.35 arrives")
    a.tap("Confirm and send"); a.until("is on its way"); a.shot("67-sent"); a.tap("Done")
    asked = [l for l in rpc(0, "#log").split("\1") if l.startswith("confirm Pay")]; ok(len(asked) == 1 and to in asked[0] and "BTC ($99.35)" in asked[0] and "leaves your wallet" in asked[0], "the phone's own question names amount and address: " + asked[0][:140])
    e = val("walletLog")[0]; from_addr = lambda x: chains.bs.address_to_scriptpubkey(x).data.hex(); pays = dict(CH.last_btc["outs"]); outs = {x: pays[from_addr(x)] for x in (to, fee_btc)}
    total = outs[to] + outs[fee_btc]; ok(outs[fee_btc] == int(total * 65 // 10000) and abs(total * CH.price["btc"] / 1e8 - 100) < .3, f"on the chain: {outs[to]} to them, {outs[fee_btc]} to Strata, together $100")
    a.tap("Back"); a.tap("You"); a.tap("Support Strata"); a.until("takes real Bitcoin"); a.shot("93-support"); ok("bc1qrekfv7sy48jjzn4h24knxay9yqqvghz6rrc0jr" in a.p.locator(".mono").last.inner_text(), "the support page shows the developer's Bitcoin address")
    a.p.locator(".tabs button", has_text="Solana").last.click(); a.sync(); ok(fee_sol in a.p.locator(".mono").last.inner_text(), "and the others"); s0 = CH.sol_balance(fee_sol); a.tap("Send from my wallet"); a.p.get_by_label("Amount", exact=True).last.fill("15"); a.tap("Continue"); a.until("all of it supports"); a.shot("94-support-confirm"); a.tap("Confirm and send"); a.until("is on its way"); a.tap("Done")
    ok(CH.sol_balance(fee_sol) - s0 == 100_000_000, "a $15 gift arrives whole"); a.tap("Back"); a.tap("You"); a.tap("Wallet"); a.until("SOL")
    # Ethereum, everything but the network fee stays exact.
    a.tap("Send"); a.p.locator(".tabs button", has_text="Ethereum").click(); a.p.locator(".unit").click(); eto = "0x" + "11" * 20; a.p.get_by_label("Address to pay").fill(eto); a.p.get_by_label("Amount", exact=True).fill("0.5")
    a.tap("Continue"); a.until("Confirm and send"); a.shot("68-confirm-eth"); f0 = CH.eth.get_balance(fee_eth); a.tap("Confirm and send"); a.until("is on its way"); a.tap("Done")
    e = val("walletLog")[0]; got, fee = CH.eth.get_balance("0x" + "11" * 20), CH.eth.get_balance(fee_eth) - f0
    ok(got + fee == 5 * 10**17 and fee * 10000 == 5 * 10**17 * round(e["service"]["usd"] / e["amount"]["usd"] * 10000), f"Ethereum: 0.5 leaves, {got / 1e18} arrives, {fee / 1e18} to Strata")
    # Solana in a chat: Jess offers, Bird shares an address... and the other way round, so both sides are seen.
    a.tap("Back"); a.p.locator(".chat", has_text="Jess").click(); a.sync()
    j = Phone(br, 1); j.tap("You"); j.tap("Wallet"); j.tap("I have one"); j.p.get_by_label("Recovery phrase").fill("legal winner thank year wave sausage worth useful legal winner thank yellow"); j.shot("69-restore"); j.tap("Restore wallet"); j.until("0 SOL"); ok(True, "a wallet can be restored from its words"); j.tap("Back")
    a.tap("Attach"); a.shot("70-attach-money"); a.tap("Money"); a.p.locator(".tabs button", has_text="Solana").click(); a.p.get_by_label("Amount in US dollars").fill("20"); a.shot("71-money"); a.tap("Offer to send"); a.until("You want to send"); 
    j.p.locator(".chat", has=j.p.get_by_text("Bird", exact=True)).click(); j.until("Wants to send you"); j.shot("72-offer"); j.tap("Share my address"); j.until("Share address"); j.shot("73-consent"); j.tap("Share address"); j.until("You asked for")
    a.until("Asks for"); a.shot("74-asked"); a.p.locator(".pay .btn", has_text="Pay").last.click(); a.sync(); ok(a.p.get_by_role("textbox", name="Address to pay").count() == 0, "their address is filled in and fixed"); b0, s0 = CH.sol_balance(fee_sol), json.loads(call(1, "get", "wallet")["value"])["pub"]["sol"]
    a.tap("Continue"); a.until("Confirm and send"); a.shot("75-confirm-sol"); a.tap("Confirm and send"); a.until("is on its way"); a.tap("Done"); a.until("You paid"); a.shot("76-paid"); j.until("Says they paid you"); j.shot("77-paid-theirs")
    sent = CH.sol_balance(s0) + CH.sol_balance(fee_sol) - b0; ok((CH.sol_balance(fee_sol) - b0) == sent * 65 // 10000 and sent > 0, f"Solana in a chat: {CH.sol_balance(s0) / 1e9} arrives, {(CH.sol_balance(fee_sol) - b0) / 1e9} to Strata")
    call(1, "send", B, "strata:pay1 ask btc real <b>x</b> 1"); a.until("strata:pay1 ask"); ok(a.p.locator(".pay").count() == 3, "a malformed money message is just text")
    j.tap("Back"); j.problems[:] = [p for p in j.problems if "404" not in p]  # the disguised script from media()
    ok(not j.problems, "Jess's screens clean " + str(j.problems[:3])); j.ctx.close(); a.p.bring_to_front(); a.tap("Back")
    # The line drops at the worst moment.
    a.tap("You"); a.tap("Wallet"); a.until("SOL"); a.tap("Send"); a.p.get_by_label("Address to pay").fill(to); a.p.get_by_label("Amount", exact=True).fill("50"); a.tap("Continue"); a.until("Confirm and send"); CH.down = HOSTS
    a.tap("Confirm and send"); a.until("Not sure it was sent", 120); a.shot("78-unsure"); n = len(val("walletLog")); a.tap("Done"); CH.down = set(); a.p.evaluate("app.back()"); a.sync()
    a.p.locator(".item", has_text="Unclear").first.click(); a.sync(); a.tap("Try sending it again"); a.until("is on its way"); a.tap("Done"); ok(len(val("walletLog")) == n and val("walletLog")[0]["state"] == "sent", "an interrupted payment is sent again without paying twice")
    CH.mine_btc(); a.tap("Back"); a.tap("You"); a.tap("Wallet"); a.until("Done, "); a.p.wait_for_timeout(1200); a.p.evaluate("document.querySelector('.screen:last-of-type .scroll').scrollTop = 330"); a.p.wait_for_timeout(150); a.shot("79-history"); ok(True, "payments are marked done once confirmed")
    a.tap("Show recovery phrase"); a.until("Write these words"); ok(a.p.locator(".phrase li").all_inner_texts() == words, "the phrase can be shown again, after the screen lock"); a.tap("Later")
    a.tap("Remove wallet from this " + ("computer" if 0 in GO else "phone")); a.shot("80-remove"); a.tap("Remove wallet"); a.until("Create a wallet"); ok(not call(0, "state")["wallet"] and val("walletLog") is None, "removing the wallet leaves nothing"); a.tap("Back")

def plans(a, fp):
    import datetime
    J, B = fp["Jess"], fp["Bird"]
    name = "Bird Seed crew"; g = [c for c in call(0, "state")["chats"] if c["group"]][0]["id"]
    mine = lambda who: {p["title"]: p for p in call(who, "plans", g)["plans"]}
    def wait(f, what, secs=60):
        end = time.time() + secs
        while not f(): assert time.time() < end, "timed out: " + what; a.p.wait_for_timeout(150)
    day = lambda n: (datetime.date.today() + datetime.timedelta(n)).isoformat()
    a.p.locator(".chat", has_text=name).click(); a.sync(); a.tap("Attach"); a.shot("81-attach-group"); a.p.get_by_role("button", name="Task", exact=True).click(); a.sync()
    a.tap("Add task"); ok(a.p.get_by_text("Say what needs doing").count() == 1, "a task needs a name"); a.p.wait_for_timeout(2700)
    a.p.get_by_label("Task", exact=True).fill("Edit episode 42"); a.p.get_by_role("checkbox", name="Deadline").click(); a.sync(); a.p.get_by_label("Date").fill(day(-1)); a.tap("Add task"); ok(a.p.get_by_text("already passed").count() == 1, "a deadline must be ahead"); a.p.wait_for_timeout(2700)
    a.p.get_by_label("Date").fill(day(2)); a.p.get_by_label("Time").fill("18:30"); a.p.get_by_label("Notes").fill("Cut the first ten minutes, and level the voices."); a.shot("82-new-task"); a.tap("Add task")
    wait(lambda: "Edit episode 42" in mine(1) and "Edit episode 42" in mine(3), "task arrives"); t = mine(1)["Edit episode 42"]; at = datetime.datetime.fromtimestamp(t["at"] / 1000)
    ok(at.date().isoformat() == day(2) and (at.hour, at.minute) == (18, 30) and not t["change"], "the task reaches everyone with its deadline, and only the admin can change it")
    ok("plan New task" in rpc(1, "#log") and "plan New task" in rpc(3, "#log"), "everyone is notified, without saying what it is")
    a.until("1 task"); a.p.wait_for_timeout(2600); a.shot("83-chat-strip"); call(1, "planMark", t["id"], 1); a.until("Jess finished"); ok(a.p.locator(".planned").count() == 0, "anyone can finish it; the chat says who")
    call(0, "plan", g, f"\ntask\n0\n0\nBook the venue\n"); call(0, "plan", g, f"\ntask\n{int(time.time() * 1000) + 1500}\n0\nSend the invoice\n"); a.p.wait_for_timeout(2000)
    # Jess calls a meeting in the group.
    when = int(datetime.datetime.combine(datetime.date.today() + datetime.timedelta(1), datetime.time(20)).timestamp() * 1000)
    call(1, "plan", g, f"\nmeeting\n{when}\n120\nRecord episode 43\nBring a headset"); a.until("Record episode 43"); a.sync(); a.p.locator(".planned").click(); a.sync(); a.shot("84-board")
    ok(a.p.locator(".plan.late").count() == 1 and a.p.locator(".plan .tagged").count() == 1 and a.p.locator(".plan.past").count() == 1, "the list shows what is overdue, waiting for an answer, and finished")
    a.p.locator(".plan .grow", has_text="Record").click(); a.sync(); a.shot("85-meeting"); a.p.get_by_role("button", name="Going", exact=True).click(); a.sync(); wait(lambda: "Bird" in mine(1)["Record episode 43"]["coming"], "answer"); ok(True, "saying yes reaches whoever called it")
    a.p.get_by_role("checkbox", name="Finish Book the venue").click(); a.sync(); wait(lambda: mine(3)["Book the venue"]["done"] == "Bird", "done"); ok(True, "a tap finishes a task")
    a.tap("Back"); a.tap("Back"); a.p.wait_for_timeout(2600); a.shot("86-home"); ok(a.p.locator(".cal .count").inner_text() == "1", "the calendar button counts what is overdue or on today")
    a.tap("Calendar"); a.shot("87-calendar"); a.p.get_by_role("button", name=(datetime.date.today() + datetime.timedelta(1)).strftime("%A, %B ") + str((datetime.date.today() + datetime.timedelta(1)).day) + ", meeting").click(); a.sync(); ok(a.p.locator(".plan", has_text="Record episode 43").count() == 1, "the calendar shows the day's meetings"); a.shot("88-calendar-day")
    a.tap("Tasks"); a.shot("89-all-tasks"); ok(a.p.locator(".plan", has_text="Send the invoice").count() == 1, "and all open tasks"); a.tap("Month")
    a.tap("Add to calendar"); a.shot("90-with-whom"); a.p.locator(".sheet .item", has_text="Just me").click(); a.sync(); a.p.get_by_label("Meeting name").fill("Vet for the cats"); a.shot("91-new-entry"); a.p.get_by_role("button", name="Add to calendar").last.click(); a.sync(); a.p.wait_for_timeout(2600); ok(a.p.locator(".plan", has_text="Vet for the cats").count() == 1 and "Vet" not in rpc(1, "plans"), "a private entry stays on this phone")
    a.tap("Next month"); a.tap("Previous month"); a.tap("Add to calendar"); a.p.locator(".sheet .item", has_text="Jess").click(); a.sync(); a.p.get_by_label("Meeting name").fill("Coffee"); a.tap("2 hours"); a.tap("Send invitation"); wait(lambda: any(p["title"] == "Coffee" and p["mins"] == 120 for p in call(1, "plans", B)["plans"]), "invitation"); ok(True, "a meeting with one person")
    a.p.locator(".plan .grow", has_text="Coffee").click(); a.sync(); a.tap("Cancel it"); a.shot("92-cancel"); a.tap("Cancel the meeting"); wait(lambda: not call(1, "plans", B)["plans"], "cancelled"); ok("plan Meeting cancelled" in rpc(1, "#log"), "cancelling tells them")
    a.p.evaluate("app.back()"); a.p.wait_for_timeout(400); a.p.evaluate("app.calendar()"); a.p.wait_for_timeout(400); ok(a.p.get_by_role("button", name="Next month").count() == 1, "a reminder opens the calendar"); a.tap("Back")

def bluetooth(a, fp, air):
    """0 and 1 lose the internet. 3 stands between them and still has it. Nobody else is near."""
    J, B, D = fp["Jess"], fp["Bird"], fp["Dana"]
    chat = lambda who, c: call(who, "chat", c)
    def wait(f, what, secs=90):
        end = time.time() + secs
        while not f():
            if time.time() > end:
                for w in range(4): st = call(w, "state"); print("phone", w, st["bluetooth"], st["internet"], [(c["name"], c["online"], c["nearby"], c["id"][:6], c["group"]) for c in st["chats"]], [(m["text"], m.get("status")) for m in (chat(w, g[0]["id"]).get("messages") or [])][-3:])
                assert 0, "timed out: " + what
            a.p.wait_for_timeout(150)
    wait(lambda: chat(0, J)["online"] and chat(1, B)["online"], "both on the internet"); a.p.wait_for_timeout(1500)
    g = [c for c in call(0, "state")["chats"] if c["group"] and not c["out"]]
    ok(not chat(0, J)["nearby"], "with the internet, nothing goes over Bluetooth")
    ok(json.loads(rpc(0, "get", "mesh")).get("error") and "mesh" not in rpc(0, "state"), "the screens never see the Bluetooth keys")
    air.near((0, 3), (3, 1)); a.p.wait_for_timeout(1500)
    for i in (0, 1): rpc(i, "#online", 0)
    a.until("No internet"); wait(lambda: not chat(3, B)["online"] or chat(3, B)["nearby"], "the internet way is really gone")
    call(0, "send", J, "is this thing on?"); wait(lambda: chat(0, J)["nearby"] and chat(1, B)["nearby"], "connected over Bluetooth", 120); a.sync(600); a.shot("95-offline")
    wait(lambda: any(m["text"] == "is this thing on?" for m in chat(1, B)["messages"]), "message"); ok(air.carried[3] > 3000, f"with no internet, a message arrives through someone in between ({air.carried[3]} bytes carried)")
    a.p.locator(".chat", has_text="Jess").click(); a.sync(); call(1, "send", B, "loud and clear"); a.until("loud and clear"); a.until("Connected over Bluetooth"); a.shot("96-bluetooth-chat")
    ok(json.loads(rpc(0, "startCall", J)).get("error", "").startswith("Calls need the internet"), "calls say they need the internet")
    # Small files go, large ones wait.
    small, big = "/tmp/small.jpg", "/tmp/big.jpg"; scene(small, 320, 240, False); open(big, "wb").write(open(small, "rb").read() + os.urandom(1_300_000))
    rpc(1, "#attach", B, f"image||image/jpeg|320|240|0||{big}|"); rpc(1, "#attach", B, f"image||image/jpeg|320|240|0||{small}|")
    f = lambda k: [m["file"] for m in chat(0, J)["messages"] if m["file"] and (m["file"]["size"] > 1e6) == k][-1]
    wait(lambda: any(m["file"] and m["file"]["size"] < 1e6 and m["file"]["done"] for m in chat(0, J)["messages"][-2:]), "small photo", 120); ok(f(True)["held"] and not f(True)["done"], "a small photo comes over Bluetooth, a large one waits")
    a.sync(700); a.shot("97-held")
    g = [c for c in call(0, "state")["chats"] if c["group"] and not c["out"]]
    if g: call(0, "send", g[0]["id"], "group check"); wait(lambda: any(m["text"] == "group check" for m in chat(1, g[0]["id"])["messages"]) and any(m["text"] == "group check" for m in chat(3, g[0]["id"])["messages"]), "group"); ok(True, "groups work too, with the person who has internet as well")
    # The one in between leaves; someone who is a stranger to Jess takes over.
    air.near((0, 2), (2, 1)); call(0, "send", J, "other way round"); wait(lambda: any(m["text"] == "other way round" for m in chat(1, B)["messages"]), "another way", 150); ok(True, "when that person walks off, it finds another way")
    # Back online.
    for i in (0, 1): rpc(i, "#online", 1)
    wait(lambda: chat(0, J)["online"] and not chat(0, J)["nearby"], "back on the internet", 150); wait(lambda: f(True)["done"], "large photo", 120); ok(True, "when the internet returns it takes over, and the large photo follows")
    a.tap("Back"); a.until("No internet", gone=True)
    # A Wi-Fi that leads nowhere: the network looks fine, but every relay has gone silent.
    if os.environ.get("RELAYS"):
        relays = [int(x) for x in subprocess.run(["pgrep", "-P", os.environ["RELAYS"], "-x", "tor"], capture_output=True, text=True).stdout.split()]; assert len(relays) == 8; began = time.time()
        for x in relays: os.kill(x, signal.SIGSTOP)
        try: wait(lambda: not call(0, "state")["internet"], "noticed", 240); a.until("No internet"); took = time.time() - began; wait(lambda: not call(1, "state")["internet"], "both notice", 120); call(0, "send", J, "dead line"); wait(lambda: any(m["text"] == "dead line" for m in chat(1, B)["messages"]), "over Bluetooth instead", 150)
        finally:
            for x in relays: os.kill(x, signal.SIGCONT)
        ok(True, f"a Wi-Fi with no internet behind it is noticed too, after {took:.0f} s"); wait(lambda: chat(0, J)["online"] and not chat(0, J)["nearby"], "back again", 240); a.until("No internet", gone=True); ok(True, "and so is its return")
    # Everyone helps carry: there is no switch, only what the system allows.
    a.tap("You"); a.tap("Profile and settings"); a.p.get_by_text("Bluetooth network").scroll_into_view_if_needed(); a.sync(); a.shot("98-setting")
    ok(a.p.get_by_role("checkbox", name="Bluetooth").count() == 0 and a.p.get_by_text("helps carry messages for everyone").count() == 1, "the settings say that every device helps carry"); rpc(0, "set", "bluetooth", "off"); a.p.wait_for_timeout(800)
    ok(air.on[0], "and nothing switches that off"); a.tap("Back"); air.near()

def media(a, fp):
    """Voice messages, photos and files, both directions, with Jess."""
    J, B = fp["Jess"], fp["Bird"]
    last = lambda who, chat: call(who, "chat", chat)["messages"][-1]
    def wait(f, secs=60, what="?"):
        end = time.time() + secs
        while not f(): assert time.time() < end, "timed out: " + what; a.p.wait_for_timeout(150)  # not sleep: the page needs its bridge answered meanwhile
    call(0, "delete", J, last(0, J)["id"]); a.sync()
    # Record and send.
    a.tap("Record a voice message"); a.p.evaluate("app.mic(true)"); a.p.wait_for_timeout(2600); a.shot("31-recording"); a.tap("Send voice message")
    wait(lambda: (last(1, B)["file"] or {}).get("done"), what="voice message arrives"); f = last(1, B)["file"]
    ok(f["kind"] == "voice" and 1500 < f["ms"] < 6000 and len(f["wave"]) == 80 and int(f["wave"], 16) > 0, f"voice message recorded and received ({f['ms']} ms, {f['size']} bytes)")
    a.until(", delivered"); a.p.get_by_role("button", name="Play voice message").last.click(); a.p.wait_for_timeout(700)
    ok(a.p.get_by_role("button", name="Pause", exact=True).count() == 1 and a.p.locator(".wave .past").count() > 3, "it plays back, with progress"); a.shot("41-voice")
    a.p.wait_for_timeout(int(f["ms"]) + 600); ok(a.p.get_by_role("button", name="Pause", exact=True).count() == 0, "and stops at the end")
    n = len(call(0, "chat", J)["messages"]); a.tap("Record a voice message"); a.p.evaluate("app.mic(true)"); a.p.wait_for_timeout(900); a.tap("Delete recording")
    ok(len(call(0, "chat", J)["messages"]) == n and a.p.get_by_label("Message", exact=True).is_visible(), "a recording can be thrown away")
    a.tap("Record a voice message"); a.p.evaluate("app.mic(false)"); a.p.wait_for_timeout(300); ok(a.p.get_by_text("needs the microphone").count() == 1, "microphone refusal explained"); a.p.wait_for_timeout(2600)
    # Photo with a location in it, stored sideways.
    scene("/tmp/scene.jpg"); assert b"SecretPhone" in open("/tmp/scene.jpg", "rb").read()
    a.tap("Attach"); a.shot("32-attach")
    with a.p.expect_file_chooser() as c: a.p.get_by_role("button", name="Photos").click()
    c.value.set_files("/tmp/scene.jpg"); a.p.wait_for_timeout(900); a.p.get_by_label("Caption").fill("view from the roof"); a.shot("33-photo-preview"); a.p.get_by_role("button", name="Send", exact=True).last.click()
    wait(lambda: (last(1, B)["file"] or {}).get("kind") == "image" and last(1, B)["file"]["done"], what="photo arrives"); m = last(1, B)
    raw = picture(1, "blob/" + m["file"]["blob"]); open("/tmp/got.jpg", "wb").write(raw); im = Image.open("/tmp/got.jpg")
    ok(im.size == (1600, 1200) and m["text"] == "view from the roof", "photo arrives upright with its caption")
    ok(b"SecretPhone" not in raw and not im.getexif() and b"Exif" not in raw, "location and camera details are gone")
    ok(picture(2, "blob/" + m["file"]["blob"]) == b"", "nobody else's phone has it")
    a.sync(900); ok(a.p.locator(".photo img").last.evaluate("i => i.naturalWidth") == 1600, "photo shows in the chat")
    a.p.get_by_role("button", name="Open photo").last.click(); a.sync(); a.shot("34-viewer"); a.p.locator(".stage img").click(); a.p.wait_for_timeout(200); ok(a.p.locator(".stage.near").count() == 1, "photo zooms"); a.p.evaluate("app.back()"); a.p.wait_for_timeout(400)
    # File out.
    open("/tmp/Setlist (final).pdf", "wb").write(os.urandom(700000)); a.tap("Attach")
    with a.p.expect_file_chooser() as c: a.p.get_by_role("button", name="File", exact=True).click()
    c.value.set_files("/tmp/Setlist (final).pdf"); a.p.wait_for_timeout(400); a.shot("35-file-confirm"); a.tap("Send file"); a.until("Not downloaded yet"); ok(last(1, B)["file"]["got"] if "got" in last(1, B)["file"] else not last(1, B)["file"]["done"], "file is offered, not pushed")
    call(1, "download", last(1, B)["file"]["blob"], 1); wait(lambda: last(1, B)["file"]["done"], what="file"); a.until("Not downloaded yet", gone=True); ok(last(0, J)["file"]["missing"] == 0, "sender sees it was downloaded")
    # Things coming in.
    scene("/tmp/in.jpg", 900, 1200, False); Image.open("/tmp/in.jpg").resize((21, 28)).save("/tmp/th.jpg", quality=60)
    rpc(1, "#attach", B, "image||image/jpeg|900|1200|0||/tmp/in.jpg|/tmp/th.jpg"); wait(lambda: last(0, J)["file"]["kind"] == "image" and last(0, J)["file"]["done"], what="incoming photo"); a.sync(600)
    open("/tmp/x.svg", "w").write("<svg xmlns='http://www.w3.org/2000/svg'><script>alert(1)</script></svg>" + " " * 99)
    rpc(1, "#attach", B, "image||image/svg+xml|100|100|0||/tmp/x.svg|"); wait(lambda: last(0, J)["file"]["size"] < 999 and last(0, J)["file"]["done"], what="svg"); a.sync(600)
    ok(picture(0, "blob/" + last(0, J)["file"]["blob"]) == b"", "a script dressed up as a photo is refused"); a.problems[:] = [p for p in a.problems if "404" not in p]
    call(0, "delete", J, last(0, J)["id"])
    open("/tmp/ep.zip", "wb").write(os.urandom(5_300_000)); rpc(1, "#attach", B, "file|Bird Seed ep 41 raw.zip|application/zip|0|0|0||/tmp/ep.zip|"); a.until("Tap to download"); a.shot("36-media-chat")
    a.p.locator(".doc").last.click(); a.sync(100); a.until("Tap to download", gone=True, secs=60); wait(lambda: last(0, J)["file"]["done"], what="incoming file"); a.sync(500)
    a.p.locator(".doc").last.click(); a.sync(); a.shot("37-save"); a.tap("Save to phone"); ok("save Bird Seed ep 41 raw.zip application/zip" in rpc(0, "#log"), "download on tap, then save")
    # Long press.
    box = a.p.locator(".doc").last.bounding_box(); cdp = a.ctx.new_cdp_session(a.p); at = [dict(x=box["x"] + 30, y=box["y"] + 20)]
    cdp.send("Input.dispatchTouchEvent", dict(type="touchStart", touchPoints=at)); a.p.wait_for_timeout(600); cdp.send("Input.dispatchTouchEvent", dict(type="touchEnd", touchPoints=[])); a.p.wait_for_timeout(300)
    a.shot("38-options"); n = len(call(0, "chat", J)["messages"]); a.tap("Delete from this " + ("computer" if 0 in GO else "phone")); ok(len(call(0, "chat", J)["messages"]) == n - 1, "long press, delete")
    # In-app camera.
    a.tap("Attach"); a.p.get_by_role("button", name="Camera").click(); a.p.evaluate("app.camera(true)"); a.p.wait_for_timeout(1500); a.tap("Take photo"); a.p.wait_for_timeout(1200); a.shot("39-camera-preview")
    a.p.get_by_role("button", name="Send", exact=True).last.click(); wait(lambda: last(0, J)["mine"] and last(0, J)["file"] and last(0, J)["file"]["kind"] == "image", what="camera photo sent"); a.p.wait_for_timeout(500); ok(a.p.locator(".view").count() == 0, "photo taken inside the app is sent")
    call(0, "delete", J, last(0, J)["id"]); a.sync(500); a.shot("40-media-chat-end")

def identities(a, fp):
    ids = lambda: call(0, "state")["identities"]
    a.tap("You"); a.shot("50-one-identity"); a.tap("Add an identity"); a.tap("Create"); ok(a.p.get_by_text("Give it a name first").count() == 1, "an identity needs a name")
    a.p.get_by_label("Name for this identity").fill("Night Owl"); a.shot("51-new-identity"); a.tap("Create"); a.shot("52-second-identity")
    st = call(0, "state"); ok(st["name"] == "Night Owl" and len(ids()) == 2 and not st["chats"] and a.p.get_by_text("as Night Owl").count() == 1 and a.p.locator(".chat").count() == 0, "new identity starts empty and says who you are")
    ok(st["look"] == "agate" and a.p.evaluate("document.documentElement.className") == "agate", "and has its own look"); a.until("Connecting.", 60, gone=True)
    # Marcus meets Night Owl without knowing it is Bird.
    call(2, "add", call(0, "invite")["text"]); a.until("wants to connect"); a.tap("Accept"); a.until("Connected. Say hello", 60)
    a.p.locator(".chat", has_text="Marcus").click(); a.sync(); ok(a.p.get_by_placeholder("Message as Night Owl").count() == 1, "the message box says who is talking")
    a.p.get_by_label("Message", exact=True).fill("we have not met"); a.tap("Send"); a.until(", delivered"); a.shot("53-as-owl"); a.tap("Back")
    names = sorted(c["name"] for c in call(2, "state")["chats"] if not c["group"]); ok(names == ["Bird", "Night Owl"], "the other side sees two unrelated people")
    # A message for Bird while being Night Owl.
    call(1, "send", fp["Bird"], "you around?"); end = time.time() + 40
    while not any(i["unread"] and not i["current"] for i in ids()): assert time.time() < end; time.sleep(.2)
    a.sync(500); ok(a.p.locator(".nudge").count() == 1 and a.p.locator(".chat", has_text="Jess").count() == 0, "a dot shows news for the other identity, nothing more")
    a.tap("You"); a.shot("54-switcher")
    # Calls ring whoever is on screen, and say who is wanted.
    a.p.evaluate("app.back()"); call(1, "startCall", fp["Bird"]); a.until("Wants to talk to Bird"); a.shot("55-call-for-other");
    if 0 not in GO:
        rpc(0, "#lock", 1); a.p.evaluate("app.changed()"); a.p.wait_for_timeout(300)
        ok(a.p.get_by_text("to Bird").count() == 0 and "Bird" not in rpc(0, "state"), "the lock screen does not say which identity"); rpc(0, "#lock", 0); a.p.evaluate("app.changed()"); a.p.wait_for_timeout(300)
    a.tap("Answer"); a.until("You are Bird"); a.tap("Hang up"); a.until("Hang up", gone=True)
    a.tap("You"); a.p.locator(".who-list button", has_text="Bird").click(); a.sync(500); ok(call(0, "state")["name"] == "Bird" and a.p.locator(".chat", has_text="Jess").count() == 1 and a.p.evaluate("document.documentElement.className") == "garnet", "switching brings back chats and look")
    # Erase Night Owl.
    a.tap("You"); a.p.locator(".who-list button", has_text="Night Owl").click(); a.sync(500); a.tap("You"); a.tap("Profile and settings"); a.p.get_by_role("button", name="Erase this identity").click(); a.sync(); a.shot("56-erase"); a.tap("Erase Night Owl"); a.sync(500)
    ok(call(0, "state")["name"] == "Bird" and len(ids()) == 1 and (os.listdir(GO[0].dir) and len([d for d in os.listdir(GO[0].dir) if len(d) == 8]) == 1 if 0 in GO else "erase " in rpc(0, "#log")) and a.p.get_by_text("as Bird").count() == 0, "erased, back to being Bird")

def deleting(a, fp):
    B = fp["Bird"]; g = [c for c in call(0, "state")["chats"] if c["group"]][0]
    def press(name):
        b = a.p.locator(".chat", has_text=name).bounding_box(); cdp = a.ctx.new_cdp_session(a.p)
        cdp.send("Input.dispatchTouchEvent", dict(type="touchStart", touchPoints=[dict(x=b["x"] + 120, y=b["y"] + 30)])); a.p.wait_for_timeout(600)
        cdp.send("Input.dispatchTouchEvent", dict(type="touchEnd", touchPoints=[])); a.p.wait_for_timeout(300)
    row = lambda n: a.p.locator(".chat .name", has_text=n).count()
    press("Marcus"); a.shot("61-chat-options"); a.tap("Delete chat"); a.shot("62-delete-chat"); a.tap("Delete chat"); a.sync(500)
    ok(row("Marcus") == 0 and not call(0, "chat", fp["Marcus"])["messages"] and call(0, "chat", fp["Marcus"])["accepted"], "hold a chat to delete it; the person stays")
    a.tap("Everyone you know"); a.shot("63-everyone"); a.p.locator(".chat", has_text="Marcus").last.click(); a.sync(500)
    a.p.get_by_label("Message", exact=True).fill("fresh start"); a.tap("Send"); a.tap("Back"); a.sync(400); ok(row("Marcus") == 1, "writing to them brings the chat back")
    a.p.locator(".chat", has_text="Bird Seed crew").click(); a.sync(); a.p.locator(".who").click(); a.sync(); a.shot("64-group-details"); a.tap("Delete chat"); a.tap("Delete chat"); a.sync(500)
    ok(row("Bird Seed crew") == 0, "a group chat can be deleted from its page"); call(2, "send", g["id"], "still on for 8?"); a.until("still on for 8?"); ok(row("Bird Seed crew") == 1, "and returns when someone writes")

def people(a, fp):
    """Pictures, and changing who is in a group."""
    scene("/tmp/me.jpg"); g = [c for c in call(0, "state")["chats"] if c["group"]][0]["id"]
    a.tap("You"); a.tap("Profile and settings"); a.p.get_by_role("button", name="Add a picture").click(); a.sync()
    with a.p.expect_file_chooser() as c: a.p.get_by_role("button", name="Choose a photo").click()
    c.value.set_files("/tmp/me.jpg"); a.p.wait_for_timeout(1000); a.shot("70-picture"); a.tap("Use this picture"); a.shot("71-profile"); mine = call(0, "state")["pic"]; assert mine, "picture kept"
    raw = picture(0, "face/" + mine); ok(len(raw) <= 32768 and b"SecretPhone" not in raw and b"Exif" not in raw, f"profile picture set, small and without hidden details ({len(raw)} bytes)")
    end = time.time() + 40
    while not call(1, "chat", fp["Bird"])["pic"]: assert time.time() < end; a.p.wait_for_timeout(150)
    ok(picture(1, "face/" + call(1, "chat", fp["Bird"])["pic"]) == raw, "contacts get it")
    # Jess has one too.
    scene("/tmp/j.jpg", 600, 600, False); im = Image.open("/tmp/j.jpg").crop((200, 150, 600, 550)).resize((320, 320)); im.save("/tmp/j2.jpg", quality=80)
    import base64; call(1, "picture", base64.b64encode(open("/tmp/j2.jpg", "rb").read()).decode()); a.tap("Back"); end = time.time() + 40
    while not call(0, "chat", fp["Jess"])["pic"]: assert time.time() < end; a.p.wait_for_timeout(150)
    a.sync(600); a.shot("72-chats-pictures"); ok(a.p.locator(".chat image").count() == 1, "and it shows in the list")
    a.p.locator(".chat", has_text="Bird Seed crew").click(); a.sync(); a.p.locator(".who").click(); a.sync(); a.shot("73-group-admin")
    a.p.locator(".item", has_text="Dana").click(); a.sync(); a.shot("74-manage"); a.tap("Remove from group"); a.tap("Remove"); a.sync(500); assert a.p.locator(".item", has_text="Dana").count() == 0
    end = time.time() + 40
    while not call(3, "chat", g)["out"]: assert time.time() < end; a.p.wait_for_timeout(150)
    ok(True, "the owner can remove someone"); d = Phone(a.p.context.browser, 3); d.p.locator(".chat", has_text="Bird Seed crew").click(); d.sync(); d.shot("75-removed")
    ok(d.p.get_by_text("no longer in this group").count() >= 1 and not d.p.get_by_label("Message", exact=True).is_visible(), "they can read but not write"); d.ctx.close()
    a.tap("Add people"); a.p.get_by_role("checkbox", name="Dana").click(); a.shot("76-add-people"); a.tap("Add to group"); a.sync(500); assert a.p.locator(".item", has_text="Dana").count() == 1; end = time.time() + 40
    while call(3, "chat", g)["out"]: assert time.time() < end; a.p.wait_for_timeout(150)
    join(g, 3)
    a.tap("Back"); a.sync(); a.shot("77-group-notes"); ok(a.p.locator(".day", has_text="You added Dana").count() == 1, "and add them again, with notes in the chat"); a.tap("Back")
    # A second admin, chosen on the screen, adds and removes people too.
    a.p.locator(".chat", has_text="Bird Seed crew").click(); a.sync(); a.p.locator(".who").click(); a.sync(); a.p.locator(".item", has_text="Dana").click(); a.sync(); a.shot("77b-owner-choices"); a.tap("Make admin"); a.sync(); a.tap("Make admin"); a.sync(500)
    who = lambda w, n: [m for m in call(w, "chat", g)["members"] if m["name"] == n]
    end = time.time() + 40
    while not call(3, "chat", g)["admin"]: assert time.time() < end; a.p.wait_for_timeout(150)
    a.shot("77c-two-admins"); ok(a.p.locator(".item", has_text="Dana").get_by_text("Admin").count() == 1 and a.p.get_by_text("Owner", exact=True).count() == 1, "the owner can make someone else an admin")
    ok(json.loads(rpc(3, "groupRemove", g, fp["Bird"])).get("error", "").startswith("Only the group's owner"), "an admin cannot remove the owner")
    m = fp["Marcus"]; call(3, "groupRemove", g, m); end = time.time() + 40
    while who(0, "Marcus") or not call(2, "chat", g)["out"]: assert time.time() < end; a.p.wait_for_timeout(150)
    ok(True, "the second admin removes someone, and everyone agrees"); call(0, "groupAdd", g, m); end = time.time() + 40
    while call(2, "chat", g)["out"] or not who(3, "Marcus"): assert time.time() < end; a.p.wait_for_timeout(150)
    join(g, 2); call(0, "groupMember", g, fp["Dana"]); a.tap("Back"); a.tap("Back"); a.sync()
    call(2, "remove", g); a.until("Marcus left"); ok(True, "anyone can leave")
    a.tap("Add someone"); a.p.get_by_role("button", name="Share the app").scroll_into_view_if_needed(); a.shot("78-add-someone"); a.tap("Share the app"); a.shot("79-share-app"); a.tap("Copy the link" if 0 in GO else "Choose how to send it"); ok("shareapp" in rpc(0, "#log"), "the app can be shared from inside"); a.tap("Back")

def join(g, *who):
    """Says yes to an invitation to a group, once it is there."""
    end = time.time() + 60
    for i in who:
        while not any(c["id"] == g for c in call(i, "state")["chats"]): assert time.time() < end; time.sleep(.2)
        call(i, "join", g)

def trouble(a, fp):
    """What people see when the phone cannot save, when someone invites them to a group, and the sounds."""
    J, B = fp["Jess"], fp["Bird"]
    old = call(0, "invite")["text"]; a.tap("You"); a.tap("Profile and settings"); rpc(0, "#full", 1)
    a.tap("Make a new invite"); a.until("No new invite yet"); a.shot("100-invite-failed"); ok(call(0, "invite")["text"] == old and a.p.get_by_text("no longer works").count() == 0, "a new invite that cannot be saved is not announced, and the old one still works")
    a.tap("Try again"); a.until("No new invite yet"); a.tap("Cancel"); a.tap("Back"); a.until("Not saved"); a.shot("101-not-saved"); ok(True, "the warning stays on the first screen")
    n = len(call(0, "chat", J)["messages"]); call(1, "send", B, "are you there?"); a.p.wait_for_timeout(2500); m = call(1, "chat", B)["messages"][-1]; ok(m["waiting"] == 1 and len(call(0, "chat", J)["messages"]) == n, "a message that cannot be stored is not confirmed: it waits with its sender")
    a.p.locator(".chat", has_text="Jess").click(); a.sync(); a.p.get_by_label("Message", exact=True).fill("does this go?"); a.tap("Send"); a.until("it was not sent"); ok(a.p.get_by_label("Message", exact=True).input_value() == "does this go?", "what could not be sent stays in the box"); a.shot("102-not-sent"); a.p.get_by_label("Message", exact=True).fill(""); a.tap("Back")
    a.tap("Try again"); ok(a.p.get_by_text("Not saved").count() == 1, "trying again too early changes nothing"); rpc(0, "#full", 0); a.tap("Try again"); a.until("Not saved", gone=True); a.until("are you there?", 60)
    end = time.time() + 40
    while call(1, "chat", B)["messages"][-1]["waiting"]: assert time.time() < end; a.p.wait_for_timeout(150)
    ok(sum(m["text"] == "are you there?" for m in call(0, "chat", J)["messages"]) == 1, "with room again, it arrives once and is confirmed")
    # An invitation.
    g = call(1, "group", "Late night takes", ",".join([B] + ([fp["Marcus"]] if any(c["id"] == fp["Marcus"] for c in call(1, "state")["chats"]) else [])))["id"]; a.until("invites you to this group"); a.shot("103-invitation"); call(1, "send", g, "anyone up?"); a.p.wait_for_timeout(1500)
    call(1, "startCall", g); a.p.wait_for_timeout(1500); ok(not call(0, "state")["call"], "a group we have not joined cannot ring"); call(1, "hangup")
    a.p.locator(".chat", has_text="Late night takes").click(); a.sync(); a.shot("104-join"); ok(a.p.get_by_text("anyone up?").count() == 0 and not a.p.get_by_label("Message", exact=True).is_visible(), "nothing of it is shown before that"); a.tap("Join group"); a.until("anyone up?"); a.shot("105-joined"); ok(a.p.get_by_label("Message", exact=True).is_visible(), "joining opens it"); a.tap("Back"); call(1, "remove", g); a.p.wait_for_timeout(1200)
    g2 = call(1, "group", "Spam", B)["id"]; a.until("Spam"); a.p.locator(".chat", has_text="Spam").click(); a.sync(); a.tap("Decline"); a.until("Spam", gone=True); end = time.time() + 40
    while len(call(1, "chat", g2)["members"]) > 1: assert time.time() < end; a.p.wait_for_timeout(150)
    ok(True, "declining takes it away, and the admin sees that"); call(1, "remove", g2); call(0, "remove", g)
    # Sounds.
    a.tap("You"); a.tap("Profile and settings"); a.p.locator(".item", has_text="Messages:").click(); a.sync(); a.p.get_by_role("radio", name="Harp").click(); a.sync(); a.p.get_by_role("radio", name="Lantern").click(); a.sync(); a.shot("106-sounds"); s = call(0, "state")
    ok(s["tone"] == "tone-harp" and s["ring"] == "ring-lantern" and a.p.get_by_role("radio", name="Harp").get_attribute("aria-checked") == "true", "a sound for messages and one for calls can be chosen"); a.tap("Back"); ok(a.p.get_by_text("Messages: Harp").count() == 1 and a.p.get_by_text("Calls: Lantern").count() == 1, "and settings show them")
    a.tap("Back")

def locked(a, B, J):
    call(1, "startCall", B); rpc(0, "#lock", 1); a.until("Wants to talk"); a.shot("17-ringing-locked")
    ok(a.p.locator(".chat").count() == 0 and "chats" not in call(0, "state") and rpc(0, "chat", J) == "{}", "locked phone shows only the call")
    a.tap("Answer"); a.until("Hang up"); a.sync(900); ok(a.p.get_by_role("button", name="Back to chats").count() == 0, "no way to chats while locked"); a.shot("18-call")
    call(1, "hangup"); a.until("Hang up", gone=True); ok(a.p.locator(".screen").count() == 0, "locked phone shows nothing after the call")
    rpc(0, "#lock", 0); a.p.evaluate("app.changed()"); a.until("Chats")

def main():
    with sync_playwright() as pw:
        br = pw.chromium.launch(executable_path="/usr/bin/google-chrome", args=["--no-sandbox", "--use-fake-ui-for-media-stream", "--use-fake-device-for-media-stream"] +
            ([f"--use-file-for-fake-video-capture={os.environ['CAM']}"] if "CAM" in os.environ else []))
        a = Phone(br, 0)
        a.shot("01-welcome")
        a.p.get_by_label("Your name").fill("Bird"); a.tap("Start"); a.shot("02-connecting")
        for i, n in ((1, "Jess"), (2, "Marcus"), (3, "Dana")): call(i, "name", n)
        end = time.time() + 120
        while not all(call(i, "state")["ready"] for i in range(4)): assert time.time() < end, "Tor"; time.sleep(.5)
        a.until("Bring someone in"); a.until("Connecting.", gone=True); a.shot("03-empty")
        a.tap("New group"); ok(a.p.get_by_text("Add someone first").count() == 1, "groups can always be found, and explain what they need"); a.shot("60-group-empty"); a.tap("Back")
        a.tap("Add someone"); a.shot("04-invite")
        a.tap("Send an invite"); shared = [l for l in rpc(0, "#log").split("\1") if l.startswith("share")][-1]
        ok("strata:3" in shared, "share hands over the invite")
        call(1, "add", shared); a.tap("Back"); a.until("wants to connect"); a.shot("05-request")
        ok(call(1, "chat", call(0, "state")["fp"])["accepted"] is False, "friend is waiting")
        a.tap("Accept"); a.until("Connected. Say hello"); ok(True, "accepting connects")
        # Paste Marcus's invite.
        a.tap("Add someone"); a.tap("Paste"); a.p.get_by_label("Their invite").fill("nonsense"); a.tap("Continue"); a.shot("06-bad-paste")
        ok(a.p.get_by_text("not a Strata invite").count() == 1, "bad paste explains itself")
        a.p.wait_for_timeout(2700)
        a.p.get_by_label("Their invite").fill("yo add me " + call(2, "invite")["text"]); a.sync(); a.shot("07-confirm")
        a.tap("Add Marcus"); a.until("Waiting for them to accept"); a.shot("08-waiting")
        a.p.get_by_label("Message", exact=True).fill("Yo it's Bird"); a.tap("Send"); a.until("Sends when you are both connected")
        fp = {n: call(i, "state")["fp"] for i, n in ((0, "Bird"), (1, "Jess"), (2, "Marcus"), (3, "Dana"))}
        end = time.time() + 60
        while not call(2, "state")["requests"]: assert time.time() < end; time.sleep(.3)
        call(2, "accept", fp["Bird"]); a.until(", delivered"); ok(True, "message typed early is delivered on accept")
        a.tap("Back")
        call(3, "add", call(0, "invite")["text"]); a.until("Dana"); a.tap("Accept"); a.until("wants to connect", gone=True)
        if os.environ.get("ONLY") == "bluetooth":
            join(call(0, "group", "Bird Seed crew", ",".join((fp["Jess"], fp["Dana"])))["id"], 1, 3); a.until("Bird Seed crew"); a.p.wait_for_timeout(1500); bluetooth(a, fp, air.Air(rpc, (0, 1, 2, 3))); ok(not a.problems, "no errors " + str(a.problems[:5])); return
        if os.environ.get("ONLY") == "plans":
            join(call(0, "group", "Bird Seed crew", ",".join((fp["Jess"], fp["Dana"])))["id"], 1, 3); a.until("Bird Seed crew"); a.p.wait_for_timeout(1500); plans(a, fp); ok(not a.problems, "no errors " + str(a.problems[:5])); return
        if os.environ.get("ONLY") == "trouble": trouble(a, fp); ok(not a.problems, "no errors " + str(a.problems[:5])); return
        if os.environ.get("ONLY") == "wallet": wallet(a, fp, br); ok(not a.problems, "no errors " + str(a.problems[:5])); return
        # Conversation with Jess.
        a.p.locator(".chat", has_text="Jess").click(); a.sync()
        J, B = fp["Jess"], fp["Bird"]
        for n, (who, t) in enumerate(((1, "hey, did you get it working??"), (0, "Yeah, on mobile data right now and it just connected"), (1, "wait actually"), (1, "that was fast. call me in a sec?"),
                       (0, "Give me two minutes, feeding the cats"), (1, "<img src=x onerror=alert(1)> does this do anything"))):
            if n == 5: a.until(", delivered"); a.shot("09-chat")
            if who: call(1, "send", B, t); a.until(t)
            else: a.p.get_by_label("Message", exact=True).fill(t); a.tap("Send"); a.until(t)
        ok(a.p.locator(".line img").count() == 0, "HTML in a message stays text")
        a.until(", delivered"); a.shot("09-chat-html")
        media(a, fp)
        a.p.locator(".who").click(); a.sync(); a.shot("10-person")
        ok("".join(a.p.locator(".digits span").all_inner_texts()).lower() == J[:40], "safety code is theirs")
        a.p.get_by_role("checkbox").click(); a.sync(); ok(a.p.get_by_role("checkbox").get_attribute("aria-checked") == "true", "codes match can be ticked")
        a.tap("Back"); a.tap("Back")
        # Group.
        a.tap("New group"); a.p.get_by_label("Group name").fill("Bird Seed crew")
        for n in ("Jess", "Marcus", "Dana"): a.p.get_by_role("checkbox", name=n).click()
        a.sync(); a.shot("11-new-group"); a.tap("Create group"); a.until("3 of 3 connected")
        g = [c for c in call(0, "state")["chats"] if c["group"]][0]["id"]
        join(g, 1, 2, 3)
        call(2, "send", g, "mic check for tonight?"); a.until("mic check"); call(3, "send", g, "I can do 8"); a.until("I can do 8")
        a.p.get_by_label("Message", exact=True).fill("8 works. I'll start the call"); a.tap("Send"); a.until(", delivered"); a.shot("12-group")
        # Call from the group.
        a.tap("Call"); a.shot("13-calling")
        end = time.time() + 60
        while not all(call(i, "state")["call"] for i in (1, 2, 3)): assert time.time() < end; time.sleep(.2)
        for i in (1, 2, 3): call(i, "answer")
        end = time.time() + 60
        while len(call(0, "state")["call"]["joined"]) < 3: assert time.time() < end; time.sleep(.2)
        a.sync(1300); a.shot("14-group-call"); a.tap("Mute"); ok(a.p.get_by_role("button", name="Muted").count() == 1, "mute shows")
        a.tap("Back to chats"); ok(a.p.get_by_text("On a call with").count() > 0, "call can be tucked away"); a.shot("15-call-bar")
        a.p.locator(".onair:visible").click(); a.sync(); a.tap("Hang up"); a.until("Hang up", gone=True); ok(True, "hang up closes the call screen")
        a.tap("Back"); call(1, "send", B, "okay calling you now"); call(1, "send", B, "pick up pick up"); a.until("pick up pick up"); a.shot("16-chats")
        ok(a.p.locator(".chat", has_text="Jess").locator(".count").inner_text() == "2", "unread count")
        # Incoming, over the lock screen. Only phones have one.
        for i in (1, 2, 3): call(i, "hangup")
        if 0 not in GO: locked(a, B, J)
        else:
            rpc(0, "#lock", 1); a.until("Strata is locked"); a.shot("17-locked"); ok(a.p.locator(".chat").count() == 0 and "chats" not in call(0, "state") and rpc(0, "chat", J) == "{}" and picture(0, "face/x") == b"", "locked with a password, a computer shows nothing")
            call(1, "startCall", B); a.until("Wants to talk"); a.shot("17-ringing-locked"); a.tap("Answer"); a.until("Hang up"); a.sync(900); ok(a.p.get_by_role("button", name="Back to chats").count() == 0, "but calls can be answered"); a.shot("18-call"); call(1, "hangup"); a.until("Hang up", gone=True)
            ok(a.p.get_by_text("Strata is locked").count() == 1, "and it is locked again after"); rpc(0, "#lock", ""); a.until("Chats")
        deleting(a, fp)
        people(a, fp)
        bluetooth(a, fp, air.Air(rpc, (0, 1, 2, 3)))
        plans(a, fp)
        trouble(a, fp)
        wallet(a, fp, br)
        identities(a, fp)
        # Settings and looks.
        me = lambda: (a.tap("You"), a.tap("Profile and settings"))
        me(); a.shot("19-settings")
        for look, tag in (("Agate", "agate"), ("Sulfur", "sulfur")):
            a.tap(look); a.shot(f"20-settings-{tag}"); a.tap("Back"); a.shot(f"21-chats-{tag}")
            a.p.locator(".chat", has_text="Jess").click(); a.sync(); a.shot(f"22-chat-{tag}"); a.tap("Back")
            call(1, "startCall", B); a.until("Wants to talk"); a.shot(f"23-ringing-{tag}"); a.tap("Decline"); a.until("Decline", gone=True)
            a.tap("Add someone"); a.shot(f"24-invite-{tag}"); a.tap("Back"); me()
        a.tap("Pebble"); ok("icon pebble" in rpc(0, "#log"), "icon choice reaches the phone"); a.tap("Garnet")
        # New versions: what the settings and the list of chats say, and that installing is only possible when it makes sense.
        if 0 not in GO:
            rpc(0, "#update", "0||0||"); a.sync(300); ok(a.p.get_by_text("You have the newest version").count() == 1, "settings say when there is nothing new")
            rpc(0, "#update", "2|0.11.0|40||"); a.sync(300); ok(a.p.get_by_text("Getting Strata 0.11.0: 40%").count() == 1, "and how far a download is")
            ok("nothing to install" in str(rpc(0, "update", "install")), "what is not there cannot be installed")
            rpc(0, "#update", "3|0.11.0|100|Updates by themselves.|/x/Strata-android.apk"); a.sync(300); a.p.get_by_text("Strata 0.11.0 is ready").scroll_into_view_if_needed(); a.shot("120-update")
            rpc(0, "#update", "4||0||"); a.sync(300); ok(a.p.get_by_text("Strata 0.11.0 is ready").count() == 1, "a later check that fails does not lose a finished download")
            a.p.locator(".screen").last.get_by_role("button", name="Install", exact=True).click(); a.sync(300); ok("install /x/Strata-android.apk" in rpc(0, "#log") and "found 0.11.0 /x/Strata-android.apk" in rpc(0, "#log"), "and it can be installed")
            a.tap("Back"); a.shot("121-update-home"); ok(a.p.get_by_text("Ready to install").count() == 1, "the list of chats says so too")
            rpc(0, "#update", "0||0||"); a.sync(300); ok(a.p.get_by_text("Ready to install").count() == 0, "until it is installed"); me()
        a.p.evaluate("document.querySelector('.screen:last-of-type .scroll').scrollTop = 1e5"); a.p.wait_for_timeout(100); a.shot("25-settings-end")
        a.tap("Back"); a.p.locator(".chat", has_text="Dana").click(); a.sync(); a.p.locator(".who").click(); a.sync(); a.tap("Block and delete"); a.shot("26-block")
        ok(a.p.get_by_text("You are both in Bird Seed crew").count() == 1, "blocking says what goes on in a shared group"); before = call(0, "invite")["text"]; a.p.get_by_role("checkbox", name="Make a new invite too").click(); a.shot("26-block-invite")
        a.tap("Block and delete"); a.until("Add someone"); a.p.wait_for_timeout(400); ok(call(0, "invite")["text"] != before, "and can change the invite too")
        ok(a.p.locator(".chat .name", has_text="Dana").count() == 0, "blocked person is gone")
        ok(a.p.evaluate("app.back()") is False, "back on the first screen leaves the app")
        ok(a.p.evaluate("document.documentElement.scrollWidth <= innerWidth"), "nothing overflows sideways")
        ok(not a.problems, "no errors, blocked styles or outside requests " + str(a.problems[:5]))
        # Scanning, with a video of Jess's code as the camera.
        s = Phone(br, 3, 320, 568); s.shot("27-small-chats"); s.tap("Add someone"); s.shot("28-small-invite"); s.tap("Back")
        s.p.locator(".chat").first.click(); s.sync(); s.shot("29-small-chat"); ok(not s.problems, "small phone clean " + str(s.problems[:3]))
        # Scanning: film Dana's code at an angle, soft and noisy, and use that as the camera.
        s.tap("Back"); s.tap("Add someone"); s.p.locator(".code").screenshot(path="/tmp/code.png"); br.close()
        import subprocess
        subprocess.run(["ffmpeg", "-y", "-loglevel", "error", "-loop", "1", "-i", "/tmp/code.png", "-vf", "scale=560:560,rotate=0.2:ow=1280:oh=720:c=0x6b5a50,gblur=0.8,noise=alls=12:allf=t,format=yuvj420p",
                        "-t", "2", "-r", "15", "-c:v", "mjpeg", "-q:v", "4", "/tmp/cam.mjpeg"], check=True)
        br = pw.chromium.launch(executable_path="/usr/bin/google-chrome", args=["--no-sandbox", "--use-fake-ui-for-media-stream", "--use-fake-device-for-media-stream", "--use-file-for-fake-video-capture=/tmp/cam.mjpeg"])
        c = Phone(br, 1); c.tap("Add someone"); c.tap("Scan"); c.p.evaluate("app.camera(false)"); ok(c.p.get_by_text("allow it in your phone").count() == 1, "camera refusal explained")
        c.p.evaluate("app.camera(true)"); c.until("Add Dana?", 20); c.shot("30-scanned"); ok(not c.problems, "scanning finds the code in a poor picture " + str(c.problems[:3]))
        c.tap("Add Dana"); c.until("Waiting for them", gone=False) if not call(1, "state")["chats"] else None; br.close()
    print(passed, "screen checks passed")
main()
