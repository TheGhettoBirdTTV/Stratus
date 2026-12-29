"use strict";
/** The wallet's screens. Keys and signing live in a separate page (assets/vault); this one only asks. */
function WalletUI(U) {
  var here = U.here, h = U.h, btn = U.btn, face = U.face, sheet = U.sheet, closeSheet = U.closeSheet, toast = U.toast, api = U.api;
  var COINS = { btc: ["Bitcoin", "BTC"], eth: ["Ethereum", "ETH"], sol: ["Solana", "SOL"] }, NET = "real";
  var jobs = {}, count = 0, seen = null, seenFor = "";

  function run(op, args) {
    return new Promise(function (ok, no) {
      var id = "w" + (++count);
      jobs[id] = function (r) { if (r.error) no(new Error(r.error)); else ok(r); };
      try { api("wallet", id, op + "\n" + JSON.stringify(args || {})); } catch (e) { delete jobs[id]; no(e); }
    });
  }
  function done(id, json) { var f = jobs[id]; delete jobs[id]; if (f) f(JSON.parse(json)); }
  function get(k, or) { var v = api("get", k).value; return v ? JSON.parse(v) : or; }
  function set(k, v) { api("set", k, JSON.stringify(v)); }
  function base(more) { var a = { net: NET, pub: get("wallet").pub, btcState: btcState() }; for (var k in more) a[k] = more[k]; return a; }
  // Which Bitcoin addresses are in use. What older versions kept here was about test coins.
  function btcState() { var s = get("walletBtc", null); return s && s.real ? s : null; }
  function keepBtc(s) { s.real = 1; set("walletBtc", s); }
  function dollars(n) { return n == null ? "" : n > 0 && n < .01 ? "under $0.01" : "$" + n.toLocaleString("en-US", { minimumFractionDigits: 2, maximumFractionDigits: 2 }); }
  function short(a) { return a.length > 20 ? a.slice(0, 10) + "…" + a.slice(-8) : a; }
  function trim(n) { var p = String(n).split("."); return p[1] && p[1].length > 8 ? p[0] + "." + p[1].slice(0, 8) : String(n); }
  function coinMark(c) { return h("span", { cls: "coin " + c }, COINS[c][1]); }
  function busy(text) { return sheet(h("h2", {}, text), h("div", { cls: "bar run" }, h("i")), h("p", { cls: "dim small" }, "This goes through Tor and can take a little while.")); }
  function careful() { return h("p", { cls: "testing" }, "Real money. This wallet has not been checked by independent experts yet, so keep only small amounts in it."); }

  // ---- the log of payments made from here ----
  function log() { return get("walletLog", []).filter(function (e) { return e.net === NET; }); }
  function record(e) { var l = log().filter(function (x) { return x.txid !== e.txid; }); l.unshift(e); set("walletLog", l.slice(0, 100)); }

  // ---- main screen ----
  function screen() {
    var el = U.screen(), body = h("div", { cls: "scroll pad" }), foot = h("div", { cls: "foot row" }), mode = "", loading = false, open = true;
    U.add(el, [U.top("Wallet"), body, foot]);
    function draw() {
      if (!U.state().wallet) {
        U.fill(body, careful(), h("div", { cls: "empty near" }, h("div", { cls: "coins" }, coinMark("btc"), coinMark("eth"), coinMark("sol")), h("h2", {}, "A wallet for " + U.state().name),
          h("p", { cls: "dim" }, "Hold, send and receive Bitcoin, Ethereum and Solana. " + (U.state().device === "desktop" ? "Only this computer has the key, and every payment needs your wallet password." : ("Only this " + here() + " has the key, and every payment needs your screen lock.")))), fees());
        U.fill(foot, btn("Create a wallet", create, "main"), btn("I have one", restore));
        return;
      }
      var now = seen || {};
      U.fill(body, careful(), get("walletSafe", 0) ? null : h("button", { cls: "ask warn", on: reveal }, h("b", {}, "Write down your recovery phrase"), h("div", { cls: "small dim" }, "Without it, a lost or broken phone means lost coins.")),
        Object.keys(COINS).map(function (c) {
          var v = now[c] || {};
          return h("button", { cls: "chat money", on: function () { receive(c); } }, coinMark(c), h("div", { cls: "mid" }, h("div", { cls: "name" }, h("span", {}, COINS[c][0])),
            h("div", { cls: "last" }, v.error ? v.error : v.balance == null ? "Loading" : trim(v.balance) + " " + COINS[c][1] + (v.pending ? (v.incoming ? ", " : ", minus ") + trim(v.pending) + " confirming" : ""))),
            h("div", { cls: "side amount" }, v.balance == null ? "" : dollars(v.usd)));
        }), history(), h("div", { cls: "block" }, h("h2", {}, "Fees"), fees()),
        h("div", { cls: "block stackup" }, btn("Show recovery phrase", reveal, "wide"), btn(("Remove wallet from this " + here() + ""), forget, "wide")));
      U.fill(foot, btn("Send", function () { send({}); }, "main", "send"), btn("Receive", function () { receive("btc"); }, "", "save"));
    }
    function refresh() {
      if (loading || !U.state().wallet) return;
      loading = true;
      run("overview", base()).then(function (r) {
        loading = false; seen = r; seenFor = U.state().identity;
        if (r.btc && r.btc.state) keepBtc(r.btc.state);
        if (open) draw();
      }, function (e) { loading = false; if (open) toast(e.message); });
      follow(function () { if (open) draw(); });
    }
    if (seenFor !== U.state().identity) seen = null;
    var timer = setInterval(function () { if (!document.hidden) refresh(); }, 60000);
    return { el: el, close: function () { open = false; clearInterval(timer); }, update: function () { var m = U.state().identity + U.state().wallet + U.state().ready; if (m !== mode) { mode = m; draw(); if (U.state().ready) refresh(); } }, redraw: function () { draw(); refresh(); } };
  }
  function fees() {
    return h("div", { cls: "fees small dim" }, h("p", {}, "Strata takes a service fee out of each payment, so the person you pay receives slightly less than you send. It depends on the amount:"),
      h("div", { cls: "table" }, [["Up to $10", "0.75%"], ["Up to $100", "0.65%"], ["Up to $500", "0.50%"], ["Up to $1,000", "0.40%"], ["Up to $5,000", "0.30%"], ["Up to $10,000", "0.20%"], ["Over $10,000", "0.10%"]].map(function (r) { return h("div", {}, h("span", {}, r[0]), h("span", {}, r[1])); })),
      h("p", {}, "The coin's own network fee is separate and paid on top. You see both before you confirm."));
  }
  var WORDS = { sending: "Being sent", sent: "Waiting for the network", confirmed: "Done", failed: "Failed, coins returned", refused: "Refused by the network, nothing sent", unknown: "Unclear whether it went out", expired: "Did not go through, nothing sent" };
  function history() {
    var l = log();
    if (!l.length) return null;
    return h("div", { cls: "block" }, h("h2", {}, "Sent"), l.slice(0, 20).map(function (e) {
      return h("button", { cls: "item", on: function () { detail(e); } }, coinMark(e.coin), h("div", { cls: "grow" }, h("div", {}, trim(e.amount.coin) + " " + COINS[e.coin][1] + (e.who ? " to " + e.who : "")), h("div", { cls: "small dim" }, WORDS[e.state] + ", " + U.shortTime(e.at))));
    }));
  }
  function lines(rows) { return h("div", { cls: "table lines" }, rows.filter(Boolean).map(function (r) { return h("div", { cls: r[2] || "" }, h("span", {}, r[0]), h("span", {}, r[1])); })); }
  function amount(coin, a) { return [trim(a.coin) + " " + COINS[coin][1], h("div", { cls: "dim small" }, dollars(a.usd))]; }
  function detail(e) {
    sheet(h("h2", {}, WORDS[e.state]), lines([["Sent", amount(e.coin, e.amount)], ["Service fee", amount(e.coin, e.service)], ["They receive", amount(e.coin, e.gets)], ["When", U.shortTime(e.at)]]),
      h("p", { cls: "small dim break" }, "To " + e.to), h("p", { cls: "small dim break" }, "Transaction " + e.txid), btn("Copy transaction number", function () { api("copy", e.txid); toast("Copied"); }, "wide"),
      e.raw && (e.state === "unknown" || e.state === "sending") ? btn("Try sending it again", function () { closeSheet(); push(e); }, "wide") : null, btn("Close", closeSheet, "wide"));
  }
  /** Asks what became of payments that are not settled yet. */
  function follow(then) {
    var open = log().filter(function (e) { return e.state === "sent" || e.state === "unknown" || e.state === "sending"; }).slice(0, 5);
    open.forEach(function (e) {
      run("status", e).then(function (r) {
        var s = r.state, was = e.state;
        if (s.confirmed) { e.state = "confirmed"; delete e.raw; }
        else if (s.failed) { e.state = "failed"; delete e.raw; }
        else if (s.confirmed === false) e.state = "sent";
        else if (s.missing && e.coin === "sol" && Date.now() - e.at > 240000) { e.state = "expired"; delete e.raw; }
        if (e.state !== was) { record(e); then(); }
      }, function () { });
    });
  }

  // ---- making, restoring, showing, removing ----
  function create() { busy("Making your wallet"); run("create").then(function () { keepBtc({ r: 0, c: 0, done: 1 }); closeSheet(); U.load(); reveal(); }, fail); }
  function fail(e) { closeSheet(); toast(e.message); }
  function restore() {
    var f = h("textarea", { cls: "field words-in", rows: 4, placeholder: "word word word", autocomplete: "off", spellcheck: false, "aria-label": "Recovery phrase", autocapitalize: "none" });
    sheet(h("h2", {}, "Recovery phrase"), h("p", { cls: "dim" }, "Type the 12 or 24 words in order, with spaces between them."), f, btn("Restore wallet", function () { var p = f.value; busy("Restoring"); run("restore", { phrase: p }).then(function () { closeSheet(); U.load(); }, function (e) { toast(e.message); restore(); }); }, "main wide"), btn("Cancel", closeSheet, "wide"));
  }
  function reveal() {
    run("reveal").then(function (r) {
      sheet(h("h2", {}, "Your recovery phrase"), h("p", { cls: "dim" }, "Write these words on paper, in order. Anyone who has them has your coins. Never type them into a website or send them to anyone, including people who say they are from Strata."),
        h("ol", { cls: "phrase" }, r.phrase.split(" ").map(function (w) { return h("li", {}, w); })), btn("I have written them down", function () { set("walletSafe", 1); closeSheet(); U.redraw(); }, "main wide"), btn("Later", closeSheet, "wide"));
    }, fail);
  }
  function forget() {
    sheet(h("h2", {}, "Remove this wallet?"), h("p", { cls: "dim" }, ("The key is destroyed on this " + here() + ". If you have not written down the recovery phrase, the coins are lost for good.")),
      btn("Remove wallet", function () { run("forget").then(function () { closeSheet(); seen = null; U.load(); U.redraw(); }, fail); }, "stop wide"), btn("Cancel", closeSheet, "wide"));
  }

  // ---- receiving ----
  function receive(coin) {
    var a = (seen && seen[coin] && seen[coin].receive), box = h("div", {});
    function show(addr) {
      U.fill(box, h("div", { cls: "code small" }, U.qr(addr)), h("p", { cls: "break mono" }, addr));
    }
    sheet(h("div", { cls: "tabs" }, Object.keys(COINS).map(function (c) { return h("button", { cls: c === coin ? "on" : "", on: function () { if (c !== coin) receive(c); } }, COINS[c][0]); })), box,
      get("walletSafe", 0) ? null : h("button", { cls: "ask warn", on: reveal }, h("b", {}, "First, write down your recovery phrase"), h("div", { cls: "small dim" }, "Without it, a lost or broken " + here() + " means lost coins.")),
      h("p", { cls: "dim small" }, coin === "btc" ? "Send only Bitcoin here, from any wallet or exchange. A new address is used after each payment." : coin === "eth" ? "Send only Ethereum (ETH) here, on the Ethereum network itself. Tokens, and ETH on other networks such as Base or Arbitrum, do not show up in Strata." : "Send only Solana (SOL) here. Tokens do not show up in Strata."),
      btn("Copy address", function () { if (a) { api("copy", a); toast("Copied"); } }, "main wide", "paste"), btn("Close", closeSheet, "wide"));
    if (a) show(a); else run("address", base({ coin: coin })).then(function (r) { a = r.address; show(a); }, fail);
  }

  // ---- sending ----
  /** how: coin, to, amount (in coins), who (a name), chat (to report back to). */
  function send(how) { U.push(sender(how)); }
  function sender(how) {
    var el = U.screen(), coin = how.coin || "btc", inDollars = !how.amount, tabs = h("div", { cls: "tabs" }), have = h("p", { cls: "dim small" }), all = false;
    var to = h("input", { cls: "field", placeholder: "Address", value: how.to || "", autocomplete: "off", spellcheck: false, autocapitalize: "none", "aria-label": "Address to pay", readOnly: !!how.to });
    var sum = h("input", { cls: "field sum", placeholder: "0", inputMode: "decimal", value: how.amount || "", autocomplete: "off", "aria-label": "Amount" }), unit = h("button", { cls: "unit", on: function () { inDollars = !inDollars; all = false; sum.value = ""; draw(); } });
    sum.addEventListener("input", function () { all = false; });
    var go = btn("Continue", next, "main wide");
    function draw() {
      U.fill(tabs, Object.keys(COINS).filter(function (c) { return !how.coin || c === coin; }).map(function (c) { return h("button", { cls: c === coin ? "on" : "", on: function () { coin = c; all = false; draw(); } }, COINS[c][0]); }));
      U.fill(unit, inDollars ? "US dollars" : COINS[coin][1]);
      unit.setAttribute("aria-label", "Amount is in " + (inDollars ? "US dollars" : COINS[coin][1]) + ". Tap to change");
      var v = seen && seen[coin];
      U.fill(have, v && v.balance != null ? "You have " + trim(v.balance) + " " + COINS[coin][1] + (v.usd == null ? "" : ", " + dollars(v.usd)) : "");
    }
    function next() {
      var amt = all ? "all" : sum.value.replace(/[$,\s]/g, "");
      if (!to.value.trim()) { toast("Enter or scan an address"); return; }
      if (!amt) { toast("Enter an amount"); sum.focus(); return; }
      busy("Checking prices and fees");
      run("quote", base({ coin: coin, to: to.value, amount: amt, inDollars: inDollars && !all })).then(function (q) { if (q.btcState) keepBtc(q.btcState); confirm(q, how); }, fail);
    }
    U.add(el, [U.top(how.who ? "Pay " + how.who : "Send"), h("div", { cls: "scroll pad" }, tabs, how.to ? h("p", { cls: "small dim break" }, "To " + how.who + ", " + how.to) : h("div", { cls: "row to" }, to, U.iconBtn("scan", "Scan an address", function () {
      U.push(U.scan(function (t) { if (t.length > 120) return false; to.value = t; U.pop(); return true; }, "Point at their address code."), true); })),
      h("div", { cls: "row to" }, sum, unit), h("div", { cls: "row between" }, have, h("button", { cls: "link", on: function () { all = true; inDollars = false; draw(); sum.value = "Everything"; } }, "Send everything")),
      h("p", { cls: "dim small" }, "The amount is what leaves you, before the coin's network fee. Strata's service fee comes out of it.")), h("div", { cls: "foot" }, go)]);
    draw();
    return { el: el, update: draw };
  }
  function confirm(q, how) {
    var why = q.waived === "support" ? "No service fee: all of it supports Strata." : q.waived === "small" ? "No service fee on this one: it would be too small for the network to carry." : q.waived === "account" ? "No service fee on this one." : "";
    sheet(h("h2", {}, "Send " + trim(q.amount.coin) + " " + COINS[q.coin][1] + "?"), lines([["You send", amount(q.coin, q.amount)], q.waived ? null : ["Service fee, " + q.rate + "%", ["−", amount(q.coin, q.service)]],
      [(how.who || "They") + (how.who ? " receives" : " receive"), amount(q.coin, q.gets), "strong"], ["Network fee, on top", amount(q.coin, q.network)], ["Leaves your wallet", amount(q.coin, q.total)]]),
      why ? h("p", { cls: "small dim" }, why) : null, h("p", { cls: "small dim break" }, "To " + q.to), h("p", { cls: "small dim" }, "Payments cannot be undone."),
      btn("Confirm and send", function () {
        busy("Signing");
        run("sign", { id: q.id }).then(function (s) {
          // Written down before it goes out, so that nothing can be sent and then forgotten.
          var e = { coin: q.coin, net: q.net, txid: s.txid, raw: s.raw, to: q.to, who: how.who || "", chat: how.chat || "", amount: q.amount, service: q.service, gets: q.gets, network: q.network, at: Date.now(), state: "sending" };
          record(e);
          push(e, true);
        }, fail);
      }, "main wide"), btn("Cancel", closeSheet, "wide"));
  }
  function push(e, first) {
    busy("Sending");
    run("broadcast", { coin: e.coin, net: e.net, raw: e.raw }).then(function (r) {
      e.state = r.state; e.why = r.why;
      if (r.state === "refused") delete e.raw;
      record(e);
      if (r.state === "sent" && e.chat && !e.told) { e.told = 1; record(e); try { api("send", e.chat, note("paid", e.coin, e.txid, e.gets.coin)); } catch (x) { } }
      if (first && r.state === "sent") U.pop();
      U.redraw();
      sheet(h("div", { cls: "round big-tick " + r.state }, r.state === "sent" ? U.icon("tick") : h("b", {}, "!")), h("h2", {}, r.state === "sent" ? "Sent" : r.state === "refused" ? "Not sent" : "Not sure it was sent"),
        h("p", { cls: "dim" }, r.state === "sent" ? trim(e.gets.coin) + " " + COINS[e.coin][1] + " is on its way. It can take a few minutes to confirm." : r.state === "refused" ? "The network refused the payment, and your coins have not moved. " + (r.why || "") :
          "The connection dropped at the wrong moment. Do not make a new payment yet. Open this one in your wallet and choose Try sending it again: that is safe, and cannot pay twice."), btn("Done", closeSheet, "main wide"));
    }, fail);
  }

  // ---- supporting the people who make Strata ----
  function support() {
    var el = U.screen(), coin = "btc", body = h("div", { cls: "scroll pad" }), foot = h("div", { cls: "foot row" }), to = null, note = h("p", { cls: "dim" }, "Getting the addresses");
    U.add(el, [U.top("Support Strata"), body, foot]);
    function draw() {
      U.fill(body, h("p", { cls: "dim lead" }, "Strata has no ads and no subscriptions. If you like it, you can send its developer a gift in Bitcoin, Ethereum or Solana. Strata takes no service fee from it."),
        h("div", { cls: "tabs" }, Object.keys(COINS).map(function (c) { return h("button", { cls: c === coin ? "on" : "", "aria-pressed": String(c === coin), on: function () { coin = c; draw(); } }, COINS[c][0]); })),
        to ? [h("div", { cls: "code small" }, U.qr(to[coin].real)), h("p", { cls: "break mono center" }, to[coin].real), h("p", { cls: "dim small center" }, "This address takes real " + COINS[coin][0] + ", from any wallet app or exchange. Send only " + COINS[coin][0] + " to it. Payments are public and cannot be undone.")] : note);
      U.fill(foot, to ? [btn("Copy address", function () { api("copy", to[coin].real); toast("Copied"); }, "main", "paste"), btn("Send from my wallet", function () { need(function () { send({ coin: coin, to: to[coin].real, who: "Strata" }); }); })] : null);
    }
    draw();
    run("support").then(function (r) { to = r; draw(); }, function (e) { U.fill(note, e.message); });
    return { el: el, update: function () { } };
  }

  // ---- money inside a chat: ordinary messages with a fixed shape ----
  function note(kind, coin, what, amt) { return "strata:pay1 " + [kind, coin, NET, what || "-", amt || "-"].join(" "); }
  function read(text) {
    var m = /^strata:pay1 (ask|offer|paid) (btc|eth|sol) (test|real) ([A-Za-z0-9-]{1,100}) ([0-9]{1,12}(?:\.[0-9]{1,18})?|-)$/.exec(text || "");
    return m ? { kind: m[1], coin: m[2], net: m[3], what: m[4] === "-" ? "" : m[4], amount: m[5] === "-" ? "" : m[5] } : null;
  }
  function describe(text) { var p = read(text); if (!p) return text; var a = p.amount ? trim(p.amount) + " " + COINS[p.coin][1] : COINS[p.coin][0]; return p.kind === "paid" ? "Payment, " + a : p.kind === "ask" ? "Request for " + a : "Offer to send " + a; }
  function need(then) { if (U.state().wallet) { then(); return; } closeSheet(); U.push(screen()); toast("Create a wallet first"); }
  function card(m, chat, name) {
    var p = read(m.text);
    if (!p) return null;
    var a = p.amount ? trim(p.amount) + " " + COINS[p.coin][1] : COINS[p.coin][0], act = null, title, sub = "";
    if (p.kind === "ask") {
      title = m.mine ? "You asked for " + a : "Asks for " + a; sub = "To " + short(p.what);
      if (!m.mine && p.net === NET) act = btn("Pay", function () { need(function () { send({ coin: p.coin, to: p.what, amount: p.amount, who: name, chat: chat }); }); }, "main wide");
    } else if (p.kind === "offer") {
      title = m.mine ? "You want to send " + a : "Wants to send you " + a; sub = m.mine ? "Waiting for their address" : "They need your address first";
      if (!m.mine && p.net === NET) act = btn("Share my address", function () { need(function () { answer(p, chat); }); }, "main wide");
    } else { title = m.mine ? "You paid. " + a + " arrives" : "Says they paid you " + a; sub = m.mine ? "Transaction " + short(p.what) : "Your wallet shows when it arrives"; }
    return h("div", { cls: "b pay" }, h("div", { cls: "row" }, coinMark(p.coin), h("div", {}, h("b", {}, title), h("div", { cls: "sub break" }, sub), h("div", { cls: "sub" }, p.net === "test" ? "Made with test coins by an older version" : ""))), act);
  }
  function answer(p, chat) {
    run("address", base({ coin: p.coin })).then(function (r) {
      sheet(h("h2", {}, "Share your " + COINS[p.coin][0] + " address?"), h("p", { cls: "dim" }, p.coin === "btc" ? "They can pay you with it, and could look up payments made to it." : "They can pay you with it. Anyone who has it can also see your " + COINS[p.coin][0] + " balance and past payments, because those are public."),
        btn("Share address", function () { closeSheet(); api("send", chat, note("ask", p.coin, r.address, p.amount)); U.load(); }, "main wide"), btn("Cancel", closeSheet, "wide"));
    }, fail);
  }
  /** From the attach menu. */
  function money(chat, name) {
    need(function () {
      var coin = "btc", f = h("input", { cls: "field", placeholder: "Amount in US dollars", inputMode: "decimal", autocomplete: "off", "aria-label": "Amount in US dollars" }), tabs = h("div", { cls: "tabs" });
      function draw() { U.fill(tabs, Object.keys(COINS).map(function (c) { return h("button", { cls: c === coin ? "on" : "", on: function () { coin = c; draw(); } }, COINS[c][0]); })); }
      function go(kind) {
        var usd = f.value.replace(/[$,\s]/g, "");
        if (!/^\d{1,9}(\.\d{1,2})?$/.test(usd) || !(+usd > 0)) { toast("Enter an amount, like 10"); return; }
        var c = coin;
        busy("Getting the price");
        run("price", { coin: c }).then(function (r) {
          var amt = (usd / r.price).toFixed(8).replace(/\.?0+$/, "");
          if (!(+amt > 0)) throw new Error("That is too small to send.");
          closeSheet();
          if (kind === "offer") { api("send", chat, note("offer", c, "", amt)); U.load(); } else answer({ coin: c, amount: amt }, chat);
        }).catch(fail);
      }
      draw();
      sheet(h("h2", {}, "Money with " + name), tabs, f, h("p", { cls: "dim small" }, "To send, " + name + " first shares an address. Strata's service fee of 0.1% to 0.75% comes out of the amount."), btn("Offer to send", function () { go("offer"); }, "main wide"), btn("Ask for money", function () { go("ask"); }, "wide"), btn("Cancel", closeSheet, "wide"));
    });
  }

  return { support: support, screen: screen, done: done, card: card, describe: describe, money: money };
}
