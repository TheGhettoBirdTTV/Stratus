"use strict";
(function () {
  var state = {};
  // ---- talking to the app ----
  function api(method, a, b) {
    var r = JSON.parse(Native.call(method, a == null ? "" : String(a), b == null ? "" : String(b)));
    if (r.error) { var e = new Error(r.error); e.told = true; throw e; }
    return r;
  }
  function attempt(f) { try { return f(); } catch (e) { toast(e.message); } }

  /** What Strata is running on, for sentences about it. */
  function here() { return state.device === "desktop" ? "computer" : "phone"; }

  // ---- small helpers. Text always goes through text nodes, never through HTML. ----
  var SVG = "http://www.w3.org/2000/svg";
  /** A tap whose action fails says why, and the screen goes back to how things really are. */
  function guard(f) { return function (x) { try { return f.call(this, x); } catch (e) { if (!e.told) throw e; toast(e.message); load(); } }; }
  function h(tag, props) {
    var e = document.createElement(tag);
    for (var k in props) {
      if (k === "on") e.addEventListener("click", guard(props[k]));
      else if (k === "cls") e.className = props[k];
      else if (k in e) e[k] = props[k];
      else e.setAttribute(k, props[k]);
    }
    for (var i = 2; i < arguments.length; i++) add(e, arguments[i]);
    return e;
  }
  function add(e, kid) {
    if (Array.isArray(kid)) kid.forEach(function (k) { add(e, k); });
    else if (kid != null && kid !== false) e.appendChild(typeof kid === "object" ? kid : document.createTextNode(kid));
  }
  function svg(tag, attrs, kids) {
    var e = document.createElementNS(SVG, tag);
    for (var k in attrs) e.setAttribute(k, attrs[k]);
    (kids || []).forEach(function (k) { e.appendChild(k); });
    return e;
  }
  function fill(e) { while (e.firstChild) e.removeChild(e.firstChild); for (var i = 1; i < arguments.length; i++) add(e, arguments[i]); return e; }

  var ICONS = {
    back: "M15 5l-7 7 7 7", phone: "M6.5 3.5h3l1.6 4.4-2.1 1.7a12 12 0 0 0 5.4 5.4l1.7-2.1 4.4 1.6v3a2 2 0 0 1-2.2 2A17 17 0 0 1 4.500 5.700a2 2 0 0 1 2-2.200z",
    send: "M12 20V5M5.500 11.500L12 5l6.500 6.500", tick: "M5 12.500l4.500 4.500L19 7.500", plus: "M12 5v14M5 12h14",
    people: "M9 11a3.500 3.500 0 1 0 0-7 3.500 3.500 0 0 0 0 7zM2.500 20c.3-3.800 2.900-6 6.500-6s6.200 2.200 6.500 6M16 4.300a3.500 3.500 0 0 1 0 6.400M18 14.400c2.200.8 3.400 2.800 3.500 5.600",
    scan: "M4 9V5.500A1.500 1.500 0 0 1 5.500 4H9M15 4h3.500A1.500 1.500 0 0 1 20 5.500V9M20 15v3.500a1.500 1.500 0 0 1-1.500 1.500H15M9 20H5.500A1.500 1.500 0 0 1 4 18.500V15M4 12h16",
    paste: "M9 4.500H6.500A1.500 1.500 0 0 0 5 6v13.500A1.500 1.500 0 0 0 6.500 21h11a1.500 1.500 0 0 0 1.500-1.500V6a1.500 1.500 0 0 0-1.500-1.500H15M9 3h6v4H9z",
    share: "M12 15V3.500M7.500 7.500L12 3l4.500 4.500M5 12v7a1.500 1.500 0 0 0 1.500 1.500h11A1.500 1.500 0 0 0 19 19v-7",
    mic: "M12 15a3.500 3.500 0 0 0 3.500-3.500v-5a3.500 3.500 0 0 0-7 0v5A3.500 3.500 0 0 0 12 15zM5.500 11.500a6.500 6.500 0 0 0 13 0M12 18v3.500", 
    micoff: "M12 15a3.500 3.500 0 0 0 3.500-3.500v-5a3.500 3.500 0 0 0-7 0v5A3.500 3.500 0 0 0 12 15zM5.500 11.500a6.500 6.500 0 0 0 13 0M12 18v3.500M4 4l16 16",
    speaker: "M4 9.500v5h3.500L12 18.500v-13L7.500 9.500zM15.500 9a4.200 4.200 0 0 1 0 6M18 6.500a8 8 0 0 1 0 11", down: "M5 9l7 7 7-7",
    money: "M4 7.500A1.500 1.500 0 0 1 5.500 6h13A1.500 1.500 0 0 1 20 7.500v9a1.500 1.500 0 0 1-1.500 1.500h-13A1.500 1.500 0 0 1 4 16.500zM12 14.500a2.500 2.500 0 1 0 0-5 2.500 2.500 0 0 0 0 5zM7 12h.01M17 12h.01",
    blue: "M7 7.500l10 9L12 21V3l5 4.500-10 9", calendar: "M5.500 5.500h13A1.500 1.500 0 0 1 20 7v11.500a1.500 1.500 0 0 1-1.500 1.500h-13A1.500 1.500 0 0 1 4 18.500V7a1.500 1.500 0 0 1 1.500-1.500zM4 10.500h16M8.500 3.500v4M15.500 3.500v4", next: "M9 5l7 7-7 7",
    check: "M12 20.500a8.500 8.500 0 1 0 0-17 8.500 8.500 0 0 0 0 17zM8.300 12.300l2.600 2.600 4.900-5.200", heart: "M12 20s-7.500-4.600-7.500-10A4.200 4.200 0 0 1 12 7.300 4.200 4.200 0 0 1 19.500 10c0 5.400-7.500 10-7.500 10z",
    play: "M8 5.500v13l11-6.500z", pause: "M8.500 5.500v13M15.500 5.500v13", bin: "M5 7h14M10 7V4.500h4V7M6.500 7l.8 12.500h9.400L17.500 7M10.200 10.500v5.500M13.800 10.500v5.500",
    file: "M13.500 3.500H7A1.500 1.500 0 0 0 5.500 5v14A1.500 1.500 0 0 0 7 20.500h10a1.500 1.500 0 0 0 1.500-1.500V8.500zM13.500 3.500v5h5", save: "M12 4v11.500M7.500 11.500L12 16l4.500-4.500M5 20h14",
    photo: "M5.500 4.500h13A1.500 1.500 0 0 1 20 6v12a1.500 1.500 0 0 1-1.500 1.500h-13A1.500 1.500 0 0 1 4 18V6a1.500 1.500 0 0 1 1.500-1.500zM4.500 17l4.500-4.500 3.500 3.500 2.500-2.500 4.500 4.500M15.500 9.500h.01",
    camera: "M8.500 6L10 4h4l1.500 2H19a1.500 1.500 0 0 1 1.500 1.500v10A1.500 1.500 0 0 1 19 19H5a1.500 1.500 0 0 1-1.500-1.500v-10A1.500 1.500 0 0 1 5 6zM12 15.500a3.300 3.300 0 1 0 0-6.600 3.300 3.300 0 0 0 0 6.600z"
  };
  function icon(name) {
    return svg("svg", { viewBox: "0 0 24 24", fill: "none", stroke: "currentColor", "stroke-width": 2, "stroke-linecap": "round", "stroke-linejoin": "round", "aria-hidden": "true" },
      [svg("path", { d: ICONS[name] })]);
  }
  function hangIcon() { var i = icon("phone"); i.firstChild.setAttribute("transform", "rotate(135 12 12)"); return i; }
  function iconBtn(name, label, on) { return h("button", { cls: "icon", "aria-label": label, on: on }, icon(name)); }
  function btn(label, on, cls, ic) { return h("button", { cls: "btn " + (cls || ""), on: on }, ic && icon(ic), label); }

  // ---- stones: a picture drawn from someone's key, so a different key looks different ----
  var MINERALS = [["#b8344a", "#ff7e5f", "#ffc08a", "#fff3e2"], ["#2440c8", "#5f86ff", "#a9c2ff", "#f3f6fc"], ["#8a6100", "#e5a800", "#ffd94a", "#fff9dc"],
    ["#14603e", "#2f9e62", "#8fd694", "#edfbe6"], ["#a3195b", "#ec4e8c", "#ffa3c0", "#fff0f4"], ["#7a3b1d", "#c96f3b", "#f0ac78", "#fff0e0"],
    ["#2e5a78", "#5e9cc0", "#afd8ea", "#f2fbff"], ["#3c3a44", "#77727f", "#bdb7bf", "#f7f3f2"], ["#5b2148", "#a0447e", "#de8cbc", "#fdecf6"], ["#4d5a16", "#8c9e2c", "#cfd877", "#fbfce4"]];
  function rings(seed, cx, cy, size) {
    var at = 0;
    function next() { at = (at + 2) % (seed.length - 2); return parseInt(seed.substr(at, 2), 16) / 255; }
    var colors = MINERALS[parseInt(seed.substr(0, 2), 16) % MINERALS.length], n = 7 + Math.floor(next() * 3.99), turn = next() * 6.28, out = [];
    var corners = [];
    for (var i = 0; i < n; i++) corners.push([turn + (i + (next() - .5) * .55) * 6.283 / n, .88 + next() * .12]);
    [1, .76, .5, .26].forEach(function (scale, r) {
      var d = corners.map(function (c) {
        var k = size * scale * (r ? c[1] * (.9 + next() * .16) : c[1]);
        return (cx + k * Math.cos(c[0])).toFixed(1) + "," + (cy + k * Math.sin(c[0])).toFixed(1);
      });
      out.push(svg("path", { d: "M" + d.join("L") + "Z", fill: colors[r] }));
    });
    return out;
  }
  var clips = 0;
  function stone(id, group, pic) {
    if (pic) {
      // Their picture, set in their own stone: the frame still comes from the key, so a copied picture has the wrong frame.
      var edge = rings(id, 50, 50, 49), name = "clip" + clips++;
      edge[0].setAttribute("fill", edge[1].getAttribute("fill"));
      return svg("svg", { viewBox: "0 0 100 100", "aria-hidden": "true" }, [edge[0], svg("clipPath", { id: name }, [svg("path", { d: edge[0].getAttribute("d"), transform: "translate(50 50) scale(.89) translate(-50 -50)" })]),
        svg("image", { href: pic.indexOf("data:") === 0 || pic.indexOf("blob:") === 0 ? pic : "face/" + pic, x: 0, y: 0, width: 100, height: 100, preserveAspectRatio: "xMidYMid slice", "clip-path": "url(#" + name + ")" })]);
    }
    var hex = group ? id.slice(1) : id, kids;
    if (!group) kids = rings(hex, 50, 50, 49);
    else {
      kids = rings(hex, 34, 36, 33);
      var gap = rings(hex.slice(8) + hex.slice(0, 8), 66, 64, 33);
      kids = kids.concat(gap);
    }
    return svg("svg", { viewBox: "0 0 100 100", "aria-hidden": "true" }, kids);
  }
  function face(id, group, pic) { return h("div", { cls: "face" }, stone(id, group, pic)); }

  var KIT = { here: here, h: h, add: add, fill: fill, btn: btn, icon: icon, iconBtn: iconBtn, face: face, sheet: sheet, closeSheet: function () { return closeSheet(); }, toast: function (t) { toast(t); }, api: api,
    screen: function (c) { return screen(c); }, top: function (t) { return top(t); }, push: function (s, r) { push(s, r); }, pop: function (n) { return pop(n); }, load: function () { load(); }, qr: function (t) { return qr(t); },
    scan: function (t, n) { return scan(t, n); }, shortTime: function (t) { return shortTime(t); }, state: function () { return state; }, redraw: function () { stack.forEach(function (s) { if (s.redraw) s.redraw(); }); } }, W = WalletUI(KIT), P = PlansUI(KIT);

  // ---- time ----
  function clock(t) { return new Date(t).toLocaleTimeString([], { hour: "numeric", minute: "2-digit" }); }
  function dayOf(t) {
    var d = new Date(t), now = new Date(), days = Math.round((new Date(now.getFullYear(), now.getMonth(), now.getDate()) - new Date(d.getFullYear(), d.getMonth(), d.getDate())) / 864e5);
    if (days === 0) return "Today";
    if (days === 1) return "Yesterday";
    return d.toLocaleDateString([], days > 0 && days < 7 ? { weekday: "long" } : { day: "numeric", month: "short", year: d.getFullYear() === now.getFullYear() ? undefined : "numeric" });
  }
  function shortTime(t) { var d = dayOf(t); return d === "Today" ? clock(t) : d; }
  function length(since) { var s = Math.max(0, Math.floor((Date.now() - since) / 1000)), m = Math.floor(s / 60); return (m > 59 ? Math.floor(m / 60) + ":" + ("0" + m % 60).slice(-2) : m) + ":" + ("0" + s % 60).slice(-2); }

  // ---- screens ----
  var root = document.getElementById("app"), stack = [], callUp = null, callHidden = false;

  function push(screen, rise) {
    var old = stack[stack.length - 1];
    if (document.activeElement) document.activeElement.blur();
    stack.push(screen);
    if (rise) screen.el.classList.add("rise");
    if (old) {
      screen.el.classList.add("enter");
      root.appendChild(screen.el);
      screen.el.getBoundingClientRect();
      screen.el.classList.add("move");
      screen.el.classList.remove("enter");
      setTimeout(function () { screen.el.classList.remove("move"); if (stack.indexOf(old) >= 0 && stack[stack.length - 1] !== old) old.el.style.visibility = "hidden"; }, 280);
    } else root.appendChild(screen.el);
    screen.update();
    raise();
  }
  function pop(now) {
    if (stack.length < 2) return false;
    var s = stack.pop(), top = stack[stack.length - 1];
    if (document.activeElement) document.activeElement.blur();
    if (s.close) s.close();
    top.el.style.visibility = "";
    top.update();
    if (now) { s.el.remove(); return true; }
    s.el.classList.add("move", "enter");
    setTimeout(function () { s.el.remove(); }, 270);
    return true;
  }
  function home() { while (stack.length > 2) pop(true); pop(); }
  function goChat(id) { while (stack.length > 1) pop(true); push(talk(id)); }
  function screen(cls) { return h("section", { cls: "screen " + (cls || "") }); }
  function top(title, extra) { return h("div", { cls: "top" }, iconBtn("back", "Back", function () { pop(); }), h("h2", {}, title), extra); }

  var sheetEl = null, toastEl = null;
  function sheet() {
    closeSheet();
    if (document.activeElement) document.activeElement.blur();
    var box = h("div", { cls: "sheet" });
    for (var i = 0; i < arguments.length; i++) add(box, arguments[i]);
    sheetEl = h("div", { cls: "shade", on: function (e) { if (e.target === sheetEl) closeSheet(); } }, box);
    root.appendChild(sheetEl);
    return box;
  }
  function closeSheet() { if (sheetEl) { sheetEl.remove(); sheetEl = null; return true; } return false; }
  function toast(text) {
    if (toastEl) toastEl.remove();
    var t = toastEl = h("div", { cls: "toast", role: "status" }, text);
    root.appendChild(t);
    setTimeout(function () { t.remove(); }, Math.max(2600, text.length * 55));
  }

  function welcome() {
    var el = screen("welcome"), field = h("input", { cls: "field", placeholder: "Your name", maxLength: 40, autocomplete: "off", "aria-label": "Your name" });
    function go() { if (!field.value.trim()) { field.focus(); return; } api("name", field.value); el.remove(); stack = []; load(); }
    field.addEventListener("keydown", function (e) { if (e.key === "Enter") go(); });
    add(el, [h("div", { cls: "stone" }, h("img", { src: "geode-mark.svg", alt: "" })),
      h("div", { cls: "words" }, h("h1", {}, "Just you and them."),
        h("p", { cls: "dim" }, "Messages and calls that only your two phones can open. No account and no phone number."),
        field, btn("Start", go, "main wide"))]);
    return { el: el, update: function () {} };
  }

  function chats() {
    var el = screen("home"), air = h("div"), list = h("div", { cls: "scroll" }), me = h("button", { cls: "me", "aria-label": "You", on: identities }), as = h("div", { cls: "as dim" });
    var foot = h("div", { cls: "foot row" }), sig = "", cal = h("button", { cls: "me cal", "aria-label": "Calendar", on: function () { push(P.calendar()); } });
    add(el, [air, h("div", { cls: "head" }, h("div", {}, h("h1", {}, "Chats"), as), h("div", { cls: "row" }, cal, me)), list, foot]);
    return {
      el: el, update: function () {
        onAir(air);
        var due = P.today(), s = JSON.stringify([state.pic, state.chats, state.requests, state.ready, state.tor, state.internet, state.bluetooth, state.identities, new Date().toDateString(), due, state.update && state.update.state]);
        if (s === sig) return;
        sig = s;
        fill(me, stone(state.fp, false, state.pic), others() ? h("span", { cls: "nudge", "aria-label": "Something new for another identity" }) : null);
        fill(cal, icon("calendar"), due ? h("span", { cls: "count" }, due) : null);
        fill(as, several() ? "as " + state.name : null);
        var rows = [];
        if (!state.internet) rows.push(offline());
        else if (!state.ready) rows.push(h("div", { cls: "linkup" }, h("div", { cls: "small dim" }, "Connecting. The first time can take a minute."), meter(state.tor)));
        if (newer()) rows.push(h("div", { cls: "offline" }, h("div", { cls: "grow" }, h("b", {}, "Strata " + state.update.version), h("div", { cls: "small" }, state.update.state === "ready" ? "Ready to install" : "There is a new version")), updateButton("slim")));
        state.requests.forEach(function (r) {
          rows.push(h("div", { cls: "ask" }, h("div", { cls: "who" }, face(r.fp), h("div", {}, h("div", { cls: "name" }, r.name), h("div", { cls: "small dim" }, "Has your invite and wants to connect"))),
            h("div", { cls: "row" }, btn("Decline", function () { api("decline", r.fp); load(); }), btn("Accept", function () { api("accept", r.fp); load(); }, "main"))));
        });
        var all = state.chats.filter(function (c) { return !c.hidden; }).sort(function (a, b) { return !!b.by - !!a.by || b.time - a.time; });
        all.forEach(function (c) {
          var last = c.by ? c.by + " invites you to this group" : c.text ? (c.note ? "" : c.mine ? "You: " : c.group ? c.from + ": " : "") + W.describe(c.text) : !c.accepted ? "Waiting for them to accept" : c.group ? c.size + " people" : c.nearby ? "Connected over Bluetooth. Say hello" : c.online ? "Connected. Say hello" : "Say hello";
          var row = h("button", { cls: "chat" + (c.unread ? " new" : ""), on: function () { push(talk(c.id)); } }, face(c.id, c.group, c.pic),
            h("div", { cls: "mid" }, h("div", { cls: "name" }, h("span", {}, c.name)), h("div", { cls: "last" }, last)),
            h("div", { cls: "side" }, c.time ? shortTime(c.time) : "", c.unread ? h("div", {}, h("span", { cls: "count" }, c.unread > 99 ? "99+" : c.unread)) : null));
          hold(row, function () { chatOptions(c); });
          rows.push(row);
        });
        if (all.length < state.chats.length) rows.push(h("div", { cls: "center" }, h("button", { cls: "link", on: function () { push(everyone()); } }, "Everyone you know")));
        if (!state.chats.length && !state.requests.length) rows.push(h("div", { cls: "empty" }, h("div", { cls: "stone" }, stone(state.fp)), h("h2", {}, "Bring someone in"),
          h("p", { cls: "dim" }, "Send an invite, or scan their code if they are next to you. This stone is yours: friends will see it beside your name.")));
        fill(list, rows);
        fill(foot, btn("Add someone", function () { push(invite()); }, "main", "plus"), btn("New group", function () { push(newGroup()); }, "", "people"));
      }
    };
  }
  /** What the Bluetooth network is doing, in a few words. */
  function blueState() {
    var b = state.bluetooth;
    return b.state === "off" ? "Bluetooth is switched off on this " + here() : b.state === "denied" ? "Strata is not allowed to use Bluetooth" : b.state === "none" ? "This " + here() + " cannot do it" : b.state === "on" ? "On" : "Starting";
  }
  function offline() {
    var b = state.bluetooth, fine = b.state === "on";
    var text = fine ? b.near ? "Using Bluetooth. " + (b.near === 1 ? "1 person you know is" : b.near + " people you know are") + " within reach." : "Using Bluetooth. Looking for people you know." : blueState() + ".";
    return h("div", { cls: "offline" }, icon("blue"), h("div", { cls: "grow" }, h("b", {}, "No internet"), h("div", { cls: "small" }, text)), b.state === "denied" || b.state === "off" ? btn(b.state === "denied" ? "Allow" : "Turn on", function () { api("set", "bluetooth", ""); load(); }, "slim") : null);
  }
  /** People and groups, including those whose chat was deleted. */
  function everyone() {
    var el = screen(), body = h("div", { cls: "scroll" }), sig = "";
    add(el, [top("Everyone you know"), body]);
    return {
      el: el, update: function () {
        var s = JSON.stringify(state.chats);
        if (s === sig) return;
        sig = s;
        fill(body, state.chats.slice().sort(function (a, b) { return a.name.localeCompare(b.name); }).map(function (c) {
          return h("button", { cls: "chat", on: function () { goChat(c.id); } }, face(c.id, c.group, c.pic), h("div", { cls: "mid" }, h("div", { cls: "name" }, h("span", {}, c.name)),
            h("div", { cls: "last" }, c.group ? c.size + " people" : !c.accepted ? "Waiting for them to accept" : c.nearby ? "Connected over Bluetooth" : c.online ? "Connected" : "Not connected right now")));
        }));
      }
    };
  }
  function chatOptions(c) {
    sheet(face(c.id, c.group, c.pic), h("h2", {}, c.name), c.by ? null : btn("Delete chat", function () { if (c.out) askRemove(c.id, c.name, true, false, true); else askDelete(c.id, c.name, c.group); }, "wide", "bin"),
      c.by ? btn("Decline", function () { decline(c); }, "wide") : c.out ? null : btn(c.group ? "Leave group" : "Block and delete", function () { askRemove(c.id, c.name, c.group, c.admin); }, "wide"), btn("Cancel", closeSheet, "wide"));
  }
  function decline(c) { closeSheet(); api("remove", c.id); load(); home(); }
  function askDelete(id, name, group) {
    sheet(h("h2", {}, "Delete this chat?"), h("p", { cls: "dim" }, ("Every message, photo and file in it is removed from this " + here() + ", and anything not sent yet is cancelled. ") +
      (group ? "You stay in " + name + "." : name + " stays a contact.") + " Other people keep their copies."),
      btn("Delete chat", function () { closeSheet(); attempt(function () { api("deleteChat", id); }); load(); home(); }, "stop wide"), btn("Cancel", closeSheet, "wide"));
  }
  function askRemove(id, name, group, admin, out) {
    if (group) {
      var verb = out ? "Delete chat" : "Leave group";
      sheet(h("h2", {}, out ? "Delete this chat?" : "Leave " + name + "?"), h("p", { cls: "dim" }, (out ? "It is removed from this " + here() + "." : "This also deletes the chat from this " + here() + ".") + (admin ? " You own this group. When you leave, one of its admins becomes the owner, or whoever has been in it longest. You can choose someone yourself first, under Manage." : "")),
        btn(verb, function () { closeSheet(); api("remove", id); load(); home(); }, "stop wide"), btn("Cancel", closeSheet, "wide"));
      return;
    }
    var fresh = false, shared = state.chats.filter(function (c) { return c.group && !c.out && !c.by && api("chat", c.id).members.some(function (m) { return m.fp === id; }); });
    var row = h("button", { cls: "item", role: "checkbox", "aria-checked": "false", on: function () { fresh = !fresh; row.classList.toggle("on", fresh); row.setAttribute("aria-checked", String(fresh)); } },
      h("div", { cls: "grow" }, "Make a new invite too", h("div", { cls: "small dim" }, "Someone who still has your invite can tell when this " + here() + " is nearby. A new one stops that, and nobody can use the old one any more.")), h("span", { cls: "tick" }, icon("tick")));
    sheet(h("h2", {}, "Block " + name + "?"), h("p", { cls: "dim" }, "They can no longer write to you or call you directly, and are not told. This also deletes the chat from this " + here() + "."),
      shared.length ? h("p", { cls: "dim" }, "You are both in " + shared.map(function (c) { return c.name; }).join(" and ") + ". There you still see each other's messages. To stop that, leave the group" + (shared.some(function (c) { return c.admin; }) ? " or remove them from it." : ".")) : null,
      row, btn("Block and delete", function () { closeSheet(); api("remove", id, fresh ? "fresh" : ""); load(); home(); }, "stop wide"), btn("Cancel", closeSheet, "wide"));
  }
  function memberSheet(id, group, m, owner) {
    function ask(title, text, verb, method, cls) {
      return function () {
        sheet(h("h2", {}, title), h("p", { cls: "dim" }, text), btn(verb, function () { closeSheet(); attempt(function () { api(method, id, m.fp); }); load(); }, cls), btn("Cancel", closeSheet, "wide"));
      };
    }
    sheet(face(m.fp, false, m.pic), h("h2", {}, m.name),
      !owner ? null : m.admin ? btn("Remove as admin", ask("Remove " + m.name + " as admin?", "They stay in the group, but can no longer add or remove people or give it tasks.", "Remove as admin", "groupMember", "main wide"), "wide")
        : btn("Make admin", ask("Make " + m.name + " an admin?", "Admins can add and remove people, and give the group tasks. Only you can appoint or remove admins.", "Make admin", "groupAdmin", "main wide"), "wide"),
      owner ? btn("Make owner", ask("Hand " + group + " over to " + m.name + "?", "The owner decides who the admins are. You stay an admin, and only " + m.name + " can give this back.", "Make owner", "groupOwner", "main wide"), "wide") : null,
      btn("Remove from group", ask("Remove " + m.name + "?", "They see that they were removed, keep what they already received, and get nothing said in " + group + " from now on.", "Remove", "groupRemove", "stop wide"), "wide"), btn("Cancel", closeSheet, "wide"));
  }

  // ---- identities ----
  function several() { return state.identities && state.identities.length > 1; }
  function others() { return state.identities.some(function (i) { return !i.current && i.unread; }); }
  function identities() {
    sheet(h("h2", {}, "Your identities"), h("div", { cls: "who-list" }, state.identities.map(function (i) {
      return h("button", { cls: "item" + (i.current ? " on" : ""), "aria-current": String(i.current), on: function () { closeSheet(); if (!i.current) become(i.id); } },
        face(i.fp, false, i.pic), h("div", { cls: "grow name" }, i.name || "New"), i.unread && !i.current ? h("span", { cls: "count" }, i.unread > 99 ? "99+" : i.unread) : null, i.current ? h("span", { cls: "tick" }, icon("tick")) : null);
    })), state.identities.length < 5 ? btn("Add an identity", newIdentity, "wide", "plus") : null,
      btn("Wallet", function () { closeSheet(); push(W.screen()); }, "wide", "money"),
      btn("Support Strata", function () { closeSheet(); push(W.support()); }, "wide", "heart"),
      btn("Profile and settings", function () { closeSheet(); push(settings()); }, "wide"));
  }
  function become(id) { attempt(function () { api("switch", id); restart(); }); }
  function restart() {
    Media.stop();
    stack.forEach(function (s) { if (s.close) s.close(); s.el.remove(); });
    stack = [];
    closeSheet();
    load();
    if (stack[0]) stack[0].el.classList.add("arrive");
  }
  function newIdentity() {
    var f = h("input", { cls: "field", placeholder: "Name", maxLength: 40, autocomplete: "off", "aria-label": "Name for this identity" });
    function go() { attempt(function () { api("newIdentity", f.value.replace(/[\r\n]/g, " ")); restart(); }); }
    f.addEventListener("keydown", function (e) { if (e.key === "Enter") go(); });
    sheet(h("h2", {}, "New identity"), h("p", { cls: "dim" }, "A separate you, with its own invite, contacts and chats. Strata never tells anyone that both are yours."), f, btn("Create", go, "main wide"), btn("Cancel", closeSheet, "wide"));
    f.focus();
  }

  function meter(p) { var i = h("i"); i.style.width = Math.max(4, p) + "%"; return h("div", { cls: "bar", role: "progressbar", "aria-valuenow": p }, i); }
  function onAir(box) {
    var c = state.call;
    fill(box, state.unsaved ? h("div", { cls: "offline unsaved", role: "alert" }, h("div", { cls: "grow" }, h("b", {}, "Not saved"), h("div", { cls: "small" }, state.unsaved)), btn("Try again", function () { api("saveAgain"); load(); toast("Saved"); }, "slim")) : null, c && callHidden ? h("button", { cls: "onair", on: function () { callHidden = false; showCall(); } }, h("span", {}, "On a call with " + c.name), h("span", { cls: "t" }, "Return")) : null);
  }

  function talk(id) {
    var el = screen("talk"), air = h("div"), who = h("button", { cls: "who", on: function () { push(details(id)); } }), callBtn = iconBtn("phone", "Call", function () { attempt(function () { api("startCall", id); }); });
    var planned = h("div"), lines = h("div", { cls: "lines" }), box = h("div", { cls: "scroll" }, lines), sig = "", known = null;
    var input = h("textarea", { rows: 1, placeholder: several() ? "Message as " + state.name : "Message", maxLength: 4000, "aria-label": "Message" });
    var sendBtn = h("button", { cls: "icon", "aria-label": "Record a voice message", on: function () { if (input.value.trim()) send(); else record(); } }, icon("mic")), typed = false;
    var write = h("div", { cls: "write" }, h("button", { cls: "icon soft", "aria-label": "Attach", on: function () { attach(id, info); } }, icon("plus")), input, sendBtn), recBar = null, cache = {}, info = {}, gone = h("p", { cls: "gone dim" }, "You are no longer in this group. You can still read what was said.");
    // Keep the keyboard up when tapping send.
    sendBtn.addEventListener("mousedown", function (e) { e.preventDefault(); });
    function size() {
      var now = !!input.value.trim();
      if (now !== typed) { typed = now; fill(sendBtn, icon(now ? "send" : "mic")); sendBtn.setAttribute("aria-label", now ? "Send" : "Record a voice message"); }
      input.style.height = "auto"; input.style.height = Math.min(140, input.scrollHeight) + "px";
    }
    var asked = null;
    /** Someone put us in a group. Until we say yes, nothing in it is shown or sent. */
    function invitation(c) {
      if (asked) return;
      callBtn.style.visibility = "hidden"; gone.style.display = "none";
      [planned, box, write].forEach(function (e) { e.style.display = "none"; });
      fill(who, face(id, true, c.pic), h("div", {}, h("div", { cls: "name" }, c.name), h("div", { cls: "small dim" }, "Invitation")));
      el.appendChild(asked = h("div", { cls: "scroll pad" }, h("p", { cls: "lead" }, c.by + " invites you to this group."), h("div", { cls: "block" }, h("h2", {}, "Who is in it"), c.members.filter(function (m) { return !m.me; }).map(function (m) {
        return h("div", { cls: "item" }, face(m.fp, false, m.pic), h("div", { cls: "grow" }, m.name, m.owner || m.admin ? h("div", { cls: "small dim" }, m.owner ? "Owner" : "Admin") : m.known ? null : h("div", { cls: "small dim" }, "Not one of your contacts")));
      })), h("p", { cls: "dim small" }, "If you join, all of them can write to you here, call the group and see when you are connected. Photos from people you do not know wait until you tap them. You can leave at any time."),
        h("div", { cls: "block stackup" }, btn("Join group", function () { api("join", id); sig = ""; load(); }, "main wide"), btn("Decline", function () { decline(c); }, "wide"))));
    }
    function record() {
      Media.stop();
      recBar = recorder(id, function () { recBar.el.remove(); recBar = null; write.style.display = ""; });
      write.style.display = "none";
      el.appendChild(recBar.el);
      recBar.start();
    }
    input.addEventListener("input", size);
    // With a real keyboard, Enter sends and Shift with Enter starts a line.
    input.addEventListener("keydown", function (e) { if (e.key === "Enter" && !e.shiftKey && !e.isComposing && !touch) { e.preventDefault(); send(); } });
    window.addEventListener("resize", down);
    function down() { box.scrollTop = box.scrollHeight; }
    function send() { if (!input.value.trim()) return; attempt(function () { api("send", id, input.value); input.value = ""; size(); load(); down(); }); }
    add(el, [air, h("div", { cls: "top" }, iconBtn("back", "Back", function () { pop(); }), who, callBtn), planned, box, gone, write]);
    return {
      el: el, id: id, away: function () { if (recBar) recBar.pause(); }, close: function () { window.removeEventListener("resize", down); Media.stop(); if (recBar) recBar.cancel(); },
      update: function () {
        var c;
        try { c = api("chat", id); } catch (e) { return; }
        info = c;
        if (c.by) { onAir(air); invitation(c); return; }
        if (asked) { asked.remove(); asked = null; [planned, box, write].forEach(function (e) { e.style.display = ""; }); }
        onAir(air);
        if (stack[stack.length - 1].el === el && !document.hidden && (!state.call || callHidden)) try { api("read", id); } catch (e) { /* the warning above says so */ }
        var s = JSON.stringify([c, !!state.call, dayOf(Date.now()), Math.floor(Date.now() / 60000)]);
        if (state.call) { Media.stop(); if (recBar) recBar.pause(); }
        if (s === sig) return;
        sig = s;
        callBtn.style.visibility = c.accepted && !c.out && !state.call ? "" : "hidden";
        var here = c.group ? c.members.filter(function (m) { return m.online && !m.me; }).length : 0;
        var status = c.out ? "You are not in this group" : c.group ? (here ? here + " of " + (c.members.length - 1) + " connected" : c.members.length + " people") : !c.accepted ? "Waiting for them to accept" : c.nearby ? "Connected over Bluetooth" : c.online ? "Connected" : "Not connected right now";
        fill(who, face(id, c.group, c.pic), h("div", {}, h("div", { cls: "name" }, c.name), h("div", { cls: "small dim" }, status)));
        write.style.display = c.out || recBar ? "none" : "";
        gone.style.display = c.out ? "" : "none";
        fill(planned, c.out ? null : P.strip(id, c.plans));
        var stick = !known || box.scrollHeight - box.scrollTop - box.clientHeight < 80, seen = {}, out = [], ms = c.messages;
        ms.forEach(function (m, i) {
          var p = ms[i - 1], n = ms[i + 1], day = !p || dayOf(p.time) !== dayOf(m.time);
          if (day) out.push(h("div", { cls: "day" }, dayOf(m.time)));
          var first = day || p.note || p.from !== m.from || m.time - p.time > 6e5, last = !n || n.note || n.from !== m.from || n.time - m.time > 6e5 || dayOf(n.time) !== dayOf(m.time);
          seen[m.id] = 1;
          if (m.note) { out.push(h("div", { cls: "day" }, m.text)); return; }
          var key = JSON.stringify([m, first, last]);
          if (!cache[m.id] || cache[m.id].key !== key) {
            var body = m.file ? fileBubble(m) : W.card(m, id, c.name) || h("p", {}, m.text), note = "", f = m.file;
            if (m.mine && m.waiting) note = c.group ? "Waiting for " + m.waiting : "Sends when you are both connected";
            else if (m.mine && f && f.missing) note = f.part ? "Sending, " + f.part + "%" : f.kind === "file" ? "Not downloaded yet" : "Sending";
            else if (last || f) note = clock(m.time) + (m.mine ? ", delivered" : "");
            hold(body, function () { options(id, m); });
            cache[m.id] = { key: key, el: h("div", { cls: "line" + (m.mine ? " mine" : "") + (first ? " first" : "") + (last ? " last" : "") + (known && m.mine && !known[m.id] ? " fresh" : "") },
              c.group && !m.mine && first ? h("div", { cls: "from" }, stone(m.from, false, m.pic), m.name) : null, body, note ? h("div", { cls: "when" }, note) : null) };
          }
          out.push(cache[m.id].el);
        });
        if (!ms.length) out.push(h("div", { cls: "hint" }, face(id, c.group, c.pic), h("p", { cls: "dim" }, c.group ? "Only the people in this group can read what is said here." :
          !c.accepted ? c.name + " needs to accept you first. You can write now and it will be delivered then." : "Only you and " + c.name + " can read what is said here.")));
        for (var k in cache) if (!seen[k]) delete cache[k];
        fill(lines, out);
        known = seen;
        if (stick) down();
      }
    };
  }
  // ---- photos, voice messages and files in a chat ----
  function bytes(n) { return n < 1000 ? n + " B" : n < 1e6 ? Math.round(n / 1000) + " KB" : (n / 1e6).toFixed(n < 1e7 ? 1 : 0) + " MB"; }
  function fileState(f) { return f.gone ? "No longer available" : f.done ? bytes(f.size) : f.held && f.wanted ? "Waits for the internet, " + bytes(f.size) : f.wanted ? "Downloading, " + f.part + "% of " + bytes(f.size) : f.part ? "Paused at " + f.part + "% of " + bytes(f.size) : "Tap to download, " + bytes(f.size); }
  function toggle(f) { if (f.gone) { toast("The sender no longer has this"); return; } api("download", f.blob, f.wanted ? 0 : 1); load(); }

  function fileBubble(m) {
    var f = m.file, caption = m.text ? h("div", { cls: "cap" }, m.text) : null, b;
    if (f.kind === "image") {
      var k = Math.min(1, 264 / (f.w || 264), 330 / (f.h || 330)), w = Math.max(120, Math.round((f.w || 264) * k)), t = Math.max(90, Math.round((f.h || 200) * k));
      b = h("button", { cls: "photo", "aria-label": f.done ? "Open photo" : "Photo, " + fileState(f), on: function () { if (f.done) push(viewer(m), true); else toggle(f); } },
        f.thumb ? h("img", { cls: "soft", src: "thumb/" + f.blob, alt: "" }) : null,
        f.done ? h("img", { src: "blob/" + f.blob, alt: "Photo" }) : h("span", {}, fileState(f)));
      b.style.width = w + "px"; b.style.height = t + "px";
      return h("div", { cls: "b pic" }, b, caption && (caption.style.maxWidth = w + "px", caption));
    }
    if (f.kind === "voice") return h("div", { cls: "b" }, voice(f), caption);
    return h("div", { cls: "b" }, h("button", { cls: "doc", on: function () { if (f.done) saveSheet(m); else toggle(f); } },
      h("span", { cls: "round" }, icon(f.done ? "file" : f.wanted ? "pause" : "save")), h("span", { cls: "grow" }, h("b", {}, f.name || "File"), h("span", { cls: "sub" }, fileState(f)))), caption);
  }

  function voice(f) {
    var bars = h("span", { cls: "wave" }), time = h("span", { cls: "sub" }), levels = f.wave.match(/../g) || [], total = f.ms / 1000;
    if (!levels.length) for (var i = 0; i < 40; i++) levels.push("30");
    levels.forEach(function (x) { var b = h("i"); b.style.height = Math.max(10, parseInt(x, 16) / 2.55) + "%"; bars.appendChild(b); });
    var play = h("button", { cls: "round", "aria-label": "Play voice message", on: function () { if (!f.done) toggle(f); else go(); } }, icon(f.done ? "play" : "save"));
    function go(at) {
      attempt(function () {
        Media.play(f.blob, function () { return api("sound", f.blob).data; }, at, paint, function () { toast("This voice message cannot be played"); });
      });
    }
    function paint(now) {  // now: null when stopped, else {at, length, playing}
      var share = now ? now.at / now.length : 0;
      for (var i = 0; i < bars.childNodes.length; i++) bars.childNodes[i].className = now && i / bars.childNodes.length < share ? "past" : "";
      var on = !!(now && now.playing);
      if (play.on !== on) { play.on = on; fill(play, icon(on ? "pause" : f.done ? "play" : "save")); play.setAttribute("aria-label", on ? "Pause" : "Play voice message"); }
      time.textContent = f.done ? span(now ? now.at : total) : f.gone ? "Gone" : f.part + "%";
    }
    bars.addEventListener("click", function (e) { if (!f.done) return; var r = bars.getBoundingClientRect(); go(Math.max(0, Math.min(.999, (e.clientX - r.left) / r.width))); });
    paint(Media.watch(f.blob, paint));
    return h("div", { cls: "voice" }, play, bars, time);
  }
  function span(s) { s = Math.max(0, Math.round(s)); return Math.floor(s / 60) + ":" + ("0" + s % 60).slice(-2); }

  function options(id, m) {
    var f = m.file;
    sheet(m.text ? btn("Copy text", function () { api("copy", m.text); closeSheet(); toast("Copied"); }, "wide") : null,
      f && f.done ? btn("Save to phone", function () { saveSheet(m); }, "wide") : null,
      btn(("Delete from this " + here() + ""), function () { closeSheet(); api("delete", id, m.id); load(); }, "wide"));
  }
  function saveSheet(m) {
    var f = m.file;
    sheet(h("h2", {}, f.kind === "file" ? f.name || "File" : f.kind === "voice" ? "Voice message" : "Photo"),
      h("p", { cls: "dim" }, "Inside Strata this is encrypted. A saved copy is a normal file that other apps can open." + (f.kind === "file" && !m.mine ? " Only open files you were expecting." : "")),
      btn("Save to phone", function () { closeSheet(); attempt(function () { api("save", f.blob); }); }, "main wide", "save"), btn("Cancel", closeSheet, "wide"));
  }

  function viewer(m) {
    var el = screen("view"), img = h("img", { src: "blob/" + m.file.blob, alt: "Photo" }), box = h("div", { cls: "stage" }, img);
    img.addEventListener("click", function (e) {
      var r = img.getBoundingClientRect(), x = (e.clientX - r.left) / r.width, y = (e.clientY - r.top) / r.height, big = box.classList.toggle("near");
      if (big) { box.scrollLeft = img.offsetWidth * x - box.clientWidth / 2; box.scrollTop = img.offsetHeight * y - box.clientHeight / 2; }
    });
    add(el, [h("div", { cls: "top" }, iconBtn("back", "Back", function () { pop(); }), h("h2", {}, ""), iconBtn("save", "Save to phone", function () { saveSheet(m); })), box, m.text ? h("p", { cls: "words" }, m.text) : null]);
    return { el: el, update: function () {} };
  }

  // ---- sending them ----
  function choose(accept, many, then) {
    var i = h("input", { type: "file", multiple: !!many });
    if (accept) i.accept = accept;
    i.style.display = "none";
    i.addEventListener("change", function () { var l = [].slice.call(i.files); i.remove(); if (l.length) then(l); });
    root.appendChild(i);
    i.click();
  }
  function attach(id, c) {
    var pair = !c.group && c.accepted;
    function tile(ic, name, f) { return h("button", { cls: "tile", on: function () { closeSheet(); f(); } }, h("span", {}, icon(ic)), name); }
    sheet(h("div", { cls: "tiles" }, tile("photo", "Photos", function () { choose("image/*", true, function (l) { push(photos(id, l.slice(0, 10))); if (l.length > 10) toast("Sending the first 10"); }); }),
      tile("camera", "Camera", function () { push(snap(id), true); }), tile("file", "File", function () { choose("", false, function (l) { oneFile(id, l[0]); }); }), pair ? tile("money", "Money", function () { W.money(id, c.name); }) : null,
      c.group && c.admin ? tile("check", "Task", function () { push(P.form(id, false)); }) : null, c.group || pair ? tile("calendar", "Meeting", function () { push(P.form(id, true)); }) : null));
  }
  function oneFile(id, file) {
    if (file.size > 100 * 1024 * 1024) { toast("Files can be up to 100 MB"); return; }
    if (!file.size) { toast("That file is empty"); return; }
    sheet(h("div", { cls: "bigdoc" }, icon("file")), h("h2", {}, file.name), h("p", { cls: "dim" }, bytes(file.size) + ". Sent exactly as it is, including any details saved inside it, such as where a photo was taken." + (file.size > 1e7 ? " This one may take a while." : "")),
      btn("Send file", function () { upload(id, file, { kind: "file", name: file.name, mime: file.type }, "", closeSheet); }, "main wide"), btn("Cancel", closeSheet, "wide"));
  }
  /** Copies the bytes into the app, then sends. */
  function upload(id, blob, info, caption, done) {
    var note = h("p", { cls: "dim" }, "Preparing"), stopped = false, slow = setTimeout(function () { sheet(h("h2", {}, "Preparing"), note, btn("Cancel", function () { stopped = true; closeSheet(); }, "wide")); }, 500);
    Media.store(api, blob, function (share) { note.textContent = Math.round(share * 100) + "%"; return !stopped; }, function (err, name) {
      clearTimeout(slow);
      if (err) { closeSheet(); if (!stopped) toast(err.message); if (done) done(false); return; }
      attempt(function () {
        api("sendFile", id, [name, info.kind, (info.name || "").replace(/[\r\n]/g, " "), info.mime || "application/octet-stream", info.w || 0, info.h || 0, info.ms || 0, info.wave || "", info.thumb || "", caption].join("\n"));
      });
      closeSheet();
      if (done) done(true);
      load();
    });
  }
  function photos(id, files) {
    var el = screen(), strip = h("div", { cls: "strip" }), field = h("input", { cls: "field", placeholder: "Add a caption", maxLength: 1000, autocomplete: "off", "aria-label": "Caption" }), ready = [], urls = [];
    var go = btn("Send", function () {
      go.disabled = true;
      (function next(i) {
        if (i === ready.length) { pop(); return; }
        upload(id, ready[i].blob, ready[i], i ? "" : field.value, function (ok) { if (ok) next(i + 1); else go.disabled = false; });
      })(0);
    }, "main wide");
    go.disabled = true;
    add(el, [top(files.length > 1 ? files.length + " photos" : "Photo"), strip, h("div", { cls: "foot" }, field, h("p", { cls: "dim small" }, "Location and camera details are removed."), go)]);
    (function next(i) {
      if (i === files.length) { go.disabled = !ready.length; if (!ready.length) { pop(); } return; }
      Media.photo(files[i], function (err, p) {
        if (err) toast("That picture could not be read. Try sending it as a file.");
        else { ready.push(p); var u = URL.createObjectURL(p.blob); urls.push(u); add(strip, h("img", { src: u, alt: "Photo " + (i + 1) })); }
        next(i + 1);
      });
    })(0);
    return { el: el, update: function () {}, close: function () { urls.forEach(function (u) { URL.revokeObjectURL(u); }); } };
  }

  function recorder(id, end) {
    var rec = Media.recorder(), wave = h("div", { cls: "live" }), time = h("span", { cls: "sub" }, "0:00"), started = false, open = true;
    var sendIt = h("button", { cls: "icon", "aria-label": "Send voice message", on: send }, icon("send"));
    var el = h("div", { cls: "write rec" }, h("button", { cls: "icon soft", "aria-label": "Delete recording", on: cancel }, icon("bin")), h("div", { cls: "tape" }, h("i", { cls: "dot" }), wave, time), sendIt);
    for (var i = 0; i < 32; i++) wave.appendChild(h("i"));
    function cancel() { if (!open) return; open = false; rec.cancel(); mic = null; end(); }
    function send() {
      if (!started || !open) return;
      sendIt.disabled = true;
      rec.finish(function (r) {
        if (!open) return;
        if (!r || r.ms < 700) { toast("Too short. Tap the microphone, talk, then send."); cancel(); return; }
        upload(id, r.blob, { kind: "voice", mime: r.blob.type || "audio/webm", ms: r.ms, wave: r.wave }, "", function (ok) { if (ok) { open = false; mic = null; end(); } else sendIt.disabled = false; });
      });
    }
    function paint(levels, ms, live) {
      time.textContent = span(ms / 1000);
      el.classList.toggle("still", !live);
      for (var i = 0; i < 32; i++) wave.childNodes[i].style.height = Math.max(8, levels[levels.length - 32 + i] || 0) + "%";
    }
    return {
      el: el, cancel: cancel, pause: function () { rec.pause(); }, start: function () {
        mic = function (ok) {
          if (!open) return;
          if (!ok) { toast("Strata needs the microphone to record. You can allow it in your phone's settings."); cancel(); return; }
          rec.start(paint, function (err) { if (!open) return; if (err) { toast("The microphone could not be started"); cancel(); } else started = true; });
        };
        try { api("mic"); } catch (e) { toast(e.message); setTimeout(cancel, 0); }
      }
    };
  }

  var touch = "ontouchstart" in window || navigator.maxTouchPoints > 0;
  document.addEventListener("keydown", function (e) { if (e.key === "Escape" && !touch) window.app.back(); });
  // Lifting the finger after a long press must not press whatever has just appeared under it.
  var lifting = false;
  document.addEventListener("touchstart", function () { lifting = false; }, { capture: true, passive: true });
  document.addEventListener("click", function (x) { if (lifting) { lifting = false; x.stopPropagation(); x.preventDefault(); } }, true);
  function hold(e, f) {
    var t = null;
    e.addEventListener("touchstart", function () { t = setTimeout(function () { lifting = true; f(); }, 450); }, { passive: true });
    ["touchend", "touchmove", "touchcancel"].forEach(function (n) { e.addEventListener(n, function () { clearTimeout(t); }, { passive: true }); });
    e.addEventListener("contextmenu", function (x) { x.preventDefault(); if (!("ontouchstart" in window)) f(); });
  }

  function details(id) {
    var el = screen(), body = h("div", { cls: "scroll pad" }), sig = "";
    add(el, [top(""), body]);
    return {
      el: el, update: function () {
        var c;
        try { c = api("chat", id); } catch (e) { return; }
        var s = JSON.stringify([c.members, c.verified, c.accepted, c.name, c.pic, c.out, c.admin, c.owner, state.ai && api("ai").chats[id]]);
        if (s === sig) return;
        sig = s;
        var kids = [h("div", { cls: "big" }, stone(id, c.group, c.pic)), h("h1", { cls: "center" }, c.name)];
        if (c.group && !c.out) kids.push(h("div", { cls: "block" }, h("p", { cls: "dim small" }, c.members.length === 1 ? "Only you" : c.members.length + " people"), c.members.slice().sort(function (a, b) { return (b.owner ? 2 : b.admin ? 1 : 0) - (a.owner ? 2 : a.admin ? 1 : 0); }).map(function (m) {
          var act = !m.me && (c.owner || c.admin && !m.admin);
          return h(act ? "button" : "div", { cls: "item", on: function () { if (act) memberSheet(id, c.name, m, c.owner); } }, face(m.fp, false, m.pic), h("div", { cls: "grow" }, m.name + (m.me ? " (you)" : ""), m.owner || m.admin ? h("div", { cls: "small dim" }, m.owner ? "Owner" : "Admin") : null), act ? h("span", { cls: "dim small" }, "Manage") : null);
        }), c.admin ? btn("Add people", function () { push(newGroup(id, c)); }, "wide", "plus") : h("p", { cls: "dim small" }, "The admins can add and remove people. You can leave at any time.")));
        if (!c.out && (c.group || c.accepted)) kids.splice(2, 0, btn(c.group ? "Tasks and meetings" : "Meetings", function () { push(P.board(id)); }, "wide", "calendar"));
        if (c.group && !c.out) { /* shown above */ } else if (c.group) kids.push(h("p", { cls: "dim center" }, "You are no longer in this group."));
        else {
          var row = h("button", { cls: "item" + (c.verified ? " on" : ""), role: "checkbox", "aria-checked": String(c.verified), on: function () { api("verify", id, c.verified ? 0 : 1); load(); } }, h("div", { cls: "grow" }, "Our codes match"), h("span", { cls: "tick" }, icon("tick")));
          kids.push(h("div", { cls: "block" }, h("h2", {}, "Safety code"), h("p", { cls: "dim small" }, "Compare it with the code in " + c.name + "'s own profile, in person or on a call where you know their voice. Do not compare it over the same chat that carried the invite: whoever could swap the invite could swap the code too. If the codes match, nobody did."), digits(id), row));
        }
        if (state.ai && !c.out && !c.by) kids.push(h("div", { cls: "block" }, h("h2", {}, "AI assistant"), h("button", { cls: "item", on: function () { maySheet(id, c.name, api("ai").chats[id], load); } }, h("div", { cls: "grow" }, mayText(api("ai").chats[id])), icon("next"))));
        kids.push(h("div", { cls: "block stackup" }, btn("Delete chat", function () { if (c.out) askRemove(id, c.name, true, false, true); else askDelete(id, c.name, c.group); }, "wide", "bin"),
          c.out ? null : btn(c.group ? "Leave group" : "Block and delete", function () { askRemove(id, c.name, c.group, c.owner && c.members.length > 1); }, "wide")));
        fill(body, kids);
      }
    };
  }
  function digits(fp) { return h("div", { cls: "digits", "aria-label": "Safety code" }, fp.slice(0, 40).toUpperCase().match(/.{4}/g).map(function (g) { return h("span", {}, g); })); }

  function invite() {
    var el = screen(), body = h("div", { cls: "scroll pad" }), shown = "";
    add(el, [top("Add someone"), body]);
    return {
      el: el, update: function () {
        var text = "";
        try { text = api("invite").text; } catch (e) { }
        if (shown === (text || "wait")) return;
        shown = text || "wait";
        fill(body, text ? [h("div", { cls: "code" }, qr(text)), h("p", { cls: "dim small center" }, "Next to each other? Let them scan this. You decide who gets in."),
            h("div", { cls: "block" }, btn("Send an invite", function () { api("share", "Add me on Strata. Copy this whole message, then open Strata and choose Add someone, Paste.\n\n" + text); }, "main wide", "share"))]
          : h("div", { cls: "block" }, h("p", { cls: "dim" }, "Your invite will be ready once Strata is connected."), meter(state.tor)),
          h("div", { cls: "block" }, h("h2", {}, "Have theirs?"), h("div", { cls: "row" }, btn("Scan", function () { push(scan(), true); }, "", "scan"), btn("Paste", pasteSheet, "", "paste"))),
          h("div", { cls: "block" }, h("h2", {}, "Do they need Strata?"), h("p", { cls: "dim small" }, on("android") ? "It is not in any app store, so give them your copy." : "It is not in any app store. Send them the download link."), btn("Share the app", shareApp, "wide", "share")));
      }
    };
  }
  /** "android" unless the app says otherwise. */
  function on(what) { return (state.device || "android") === what; }
  function shareApp() {
    if (!on("android")) {
      sheet(h("h2", {}, "Share the app"), h("p", { cls: "dim" }, "Send them the link to the download page. It has Strata for Android, iPhone, Mac, Windows and Linux."),
        btn(on("ios") ? "Send the link" : "Copy the link", function () { closeSheet(); attempt(function () { api("shareApp"); }); }, "main wide", "share"), btn("Cancel", closeSheet, "wide"));
      return;
    }
    sheet(h("h2", {}, "Share the app"), h("p", { cls: "dim" }, "This sends the Strata installer itself, about 8 MB. Quick Share or Bluetooth is easiest when they are next to you. For Android 8 or newer."),
      h("p", { cls: "dim small" }, "On their phone: open the file, allow installing from that app when Android asks, then come back here to send your invite. Some mail apps refuse to carry installers."),
      btn("Choose how to send it", function () { closeSheet(); attempt(function () { api("shareApp"); }); }, "main wide", "share"), btn("Cancel", closeSheet, "wide"));
  }
  function qr(text) {
    var q = qrcode(0, "L"), d = "", n, x, y;
    q.addData(text);
    q.make();
    n = q.getModuleCount();
    for (y = 0; y < n; y++) for (x = 0; x < n; x++) if (q.isDark(y, x)) d += "M" + x + "," + y + "h1v1h-1z";
    return svg("svg", { viewBox: "0 0 " + n + " " + n, role: "img", "aria-label": "Your invite code", "shape-rendering": "crispEdges" }, [svg("path", { d: d, fill: "#14060d" })]);
  }
  function pasteSheet() {
    var f = h("input", { cls: "field", placeholder: "Paste their message here", autocomplete: "off", "aria-label": "Their invite" });
    f.addEventListener("input", function () { if (f.value.indexOf("strata:3") >= 0) consider(f.value); });
    sheet(h("h2", {}, "Paste their invite"), h("p", { cls: "dim" }, "Copy the whole message they sent you. Extra words are fine."), f, btn("Continue", function () { consider(f.value); }, "main wide"));
    f.focus();
  }
  function consider(text) {
    attempt(function () {
      var p = api("readInvite", text);
      sheet(face(p.fp), h("h2", {}, "Add " + (p.name || "this person") + "?"), h("p", { cls: "dim" }, "They will be asked to accept you" + (several() ? " as " + state.name + "." : ".")),
        btn("Add " + (p.name || "them"), function () { closeSheet(); attempt(function () { var id = api("add", text).id; load(); goChat(id); }); }, "main wide"), btn("Cancel", closeSheet, "wide"));
    });
  }

  var camera = null, mic = null;
  function snap(id) {
    var el = screen("view"), video = h("video", { muted: true, playsInline: true, autoplay: true }), stream = null, open = true, front = false, note = h("p", { cls: "words" });
    function start() {
      if (stream) stream.getTracks().forEach(function (t) { t.stop(); });
      navigator.mediaDevices.getUserMedia({ video: { facingMode: front ? "user" : "environment", width: { ideal: 1920 }, height: { ideal: 1440 } }, audio: false }).then(function (s) {
        if (!open) { s.getTracks().forEach(function (t) { t.stop(); }); return; }
        stream = s; video.srcObject = s;
      }).catch(function () { fill(note, "The camera could not be started."); });
    }
    function take() {
      if (video.readyState < 2) return;
      var c = document.createElement("canvas");
      c.width = video.videoWidth; c.height = video.videoHeight;
      c.getContext("2d").drawImage(video, 0, 0);
      c.toBlob(function (b) { pop(true); photos1(id, b); }, "image/jpeg", .95);
    }
    function photos1(id, b) { push(photos(id, [b])); }
    add(el, [h("div", { cls: "top" }, iconBtn("back", "Back", function () { pop(); }), h("h2", {}, ""), btn("Flip", function () { front = !front; start(); }, "slim")), h("div", { cls: "stage" }, video), note,
      h("div", { cls: "shoot" }, h("button", { cls: "shutter", "aria-label": "Take photo", on: take }))]);
    camera = function (ok) { if (open) { if (ok) start(); else fill(note, "Strata needs the camera for this. You can allow it in your phone's settings."); } };
    api("camera");
    return { el: el, update: function () {}, close: function () { open = false; camera = null; if (stream) stream.getTracks().forEach(function (t) { t.stop(); }); } };
  }
  /** take: given a code's text, returns true once it is what was wanted. */
  function scan(take, hint) {
    take = take || function (t) { if (t.indexOf("strata:3") < 0) return false; consider(t); return true; };
    var el = screen(), video = h("video", { muted: true, playsInline: true, autoplay: true }), stream = null, open = true, note = h("p", { cls: "dim small pad" }, hint || "Point at the code on their Add someone screen.");
    var frame = svg("svg", { viewBox: "0 0 24 24", fill: "none", stroke: "currentColor", "stroke-width": .7, "stroke-linecap": "round" }, [svg("path", { d: "M1 6V3a2 2 0 0 1 2-2h3M18 1h3a2 2 0 0 1 2 2v3M23 18v3a2 2 0 0 1-2 2h-3M6 23H3a2 2 0 0 1-2-2v-3" })]);
    add(el, [top(hint ? "Scan a code" : "Scan their code"), note, h("div", { cls: "cam" }, video, frame)]);
    var canvas = document.createElement("canvas"), ctx = canvas.getContext("2d", { willReadFrequently: true });
    function look() {
      if (!open) return;
      if (video.readyState >= 2 && !sheetEl) {
        var k = Math.min(1, 640 / Math.max(video.videoWidth, video.videoHeight));
        canvas.width = video.videoWidth * k; canvas.height = video.videoHeight * k;
        ctx.drawImage(video, 0, 0, canvas.width, canvas.height);
        var hit = jsQR(ctx.getImageData(0, 0, canvas.width, canvas.height).data, canvas.width, canvas.height, { inversionAttempts: "dontInvert" });
        if (hit && hit.data) take(hit.data);
      }
      setTimeout(look, 160);
    }
    camera = function (ok) {
      if (!open) return;
      if (!ok) { fill(note, "Strata needs the camera to scan. You can allow it in your phone's settings, or paste their invite instead."); return; }
      navigator.mediaDevices.getUserMedia({ video: { facingMode: "environment", width: { ideal: 1280 } }, audio: false }).then(function (s) {
        if (!open) { s.getTracks().forEach(function (t) { t.stop(); }); return; }
        stream = s; video.srcObject = s; look();
      }).catch(function () { fill(note, "The camera could not be started. You can paste their invite instead."); });
    };
    api("camera");
    return { el: el, update: function () {}, close: function () { open = false; camera = null; if (stream) stream.getTracks().forEach(function (t) { t.stop(); }); } };
  }

  /** Makes a group, or adds people to the one given. */
  function newGroup(into, now) {
    var have = {}, room = 99;
    if (into) { now.members.forEach(function (m) { have[m.fp] = 1; }); room = 100 - now.members.length; }
    var el = screen(), picked = {}, name = h("input", { cls: "field", placeholder: "Group name", maxLength: 40, autocomplete: "off", "aria-label": "Group name" });
    var go = into ? btn("Add to group", function () { attempt(function () { api("groupAdd", into, Object.keys(picked).join(",")); load(); pop(); }); }, "main wide") : btn("Create group", function () { attempt(function () { var id = api("group", name.value.trim(), Object.keys(picked).join(",")).id; load(); goChat(id); }); }, "main wide"), list = h("div", { cls: "block" });
    function check() { go.disabled = !into && !name.value.trim() || !Object.keys(picked).length; }
    name.addEventListener("input", check);
    var ready = 0, waiting = 0;
    state.chats.forEach(function (c) {
      if (c.group || have[c.id]) return;
      if (!c.accepted) {
        waiting++;
        add(list, h("div", { cls: "item faint" }, face(c.id, false, c.pic), h("div", { cls: "grow" }, c.name, h("div", { cls: "small dim" }, "Has not accepted you yet"))));
        return;
      }
      ready++;
      var row = h("button", { cls: "item", role: "checkbox", "aria-checked": "false", on: function () {
        if (picked[c.id]) delete picked[c.id]; else if (Object.keys(picked).length < room) picked[c.id] = 1; else toast("A group can have 100 people at most");
        row.classList.toggle("on", !!picked[c.id]); row.setAttribute("aria-checked", String(!!picked[c.id])); check();
      } }, face(c.id, false, c.pic), h("div", { cls: "grow" }, c.name), h("span", { cls: "tick" }, icon("tick")));
      add(list, row);
    });
    if (!ready) {
      add(el, [top(into ? "Add people" : "New group"), h("div", { cls: "scroll" }, h("div", { cls: "empty" }, h("div", { cls: "stone" }, stone(into || "g" + state.fp, true)), h("h2", {}, into ? "Everyone is here already" : waiting ? "Almost there" : "Add someone first"),
        h("p", { cls: "dim" }, into ? "Everybody who has accepted you is in this group. Add someone new to Strata first, then come back." : waiting ? "You can start a group as soon as someone accepts you." : "A group is made from people you are connected to. Add one or more, then come back here.")), waiting ? h("div", { cls: "pad" }, list) : null),
        h("div", { cls: "foot" }, btn("Add someone", function () { pop(true); push(invite()); }, "main wide", "plus"))]);
      return { el: el, update: function () {} };
    }
    check();
    add(el, [top(into ? "Add people" : "New group"), h("div", { cls: "scroll pad" }, into ? null : name, list, h("p", { cls: "dim small" }, into ? "They see what is said from now on, not what came before. Everyone in a group can see each other's names." : "The group will be yours. You can add and remove people later, and make others admins too.")), h("div", { cls: "foot" }, go)]);
    return { el: el, update: function () {} };
  }

  var LOOKS = [["garnet", "Garnet"], ["agate", "Agate"], ["sulfur", "Sulfur"]], MARKS = [["geode", "Geode"], ["pebble", "Pebble"], ["overlap", "Overlap"]];
  function pictureSheet() {
    sheet(face(state.fp, false, state.pic), h("h2", {}, "Your picture"), h("p", { cls: "dim" }, "Only people who have accepted you, and whom you have accepted, can see it." + (several() ? " Use a different one for each identity, or anyone who knows both can tell." : "")),
      btn("Choose a photo", function () { closeSheet(); choose("image/*", false, function (l) { Media.face(l[0], function (err, data) {
        if (err) { toast("That picture could not be read"); return; }
        sheet(h("div", { cls: "face huge" }, stone(state.fp, false, data)), h("h2", {}, "Use this one?"), btn("Use this picture", function () { closeSheet(); attempt(function () { api("picture", data.slice(data.indexOf(",") + 1)); }); load(); }, "main wide"), btn("Cancel", closeSheet, "wide"));
      }); }); }, "main wide", "photo"),
      state.pic ? btn("Remove picture", function () { closeSheet(); api("picture", ""); load(); }, "wide") : null, btn("Cancel", closeSheet, "wide"));
  }
  function newInvite() {
    try { api("resetInvite"); toast("Your old invite no longer works"); }
    catch (e) { sheet(h("h2", {}, "No new invite yet"), h("p", { cls: "dim" }, e.message), btn("Try again", function () { closeSheet(); newInvite(); }, "main wide"), btn("Cancel", closeSheet, "wide")); load(); }
  }

  // ---- sounds ----
  var TONES = [["", ""], ["tone-pebble", "Pebble"], ["tone-drip", "Drip"], ["tone-chime", "Chime"], ["tone-glint", "Glint"], ["tone-hollow", "Hollow"], ["tone-harp", "Harp"], ["tone-owl", "Owl"], ["tone-spark", "Spark"], ["none", "No sound"]],
    RINGS = [["", ""], ["ring-geode", "Geode"], ["ring-marimba", "Marimba"], ["ring-lantern", "Lantern"], ["ring-tide", "Tide"], ["ring-musicbox", "Music box"], ["ring-classic", "Classic bell"], ["ring-pulse", "Pulse"], ["ring-owl", "Night owl"], ["none", "No sound"]];
  function usual(key) { return key === "ring" && on("desktop") ? "Geode" : on("desktop") ? "The computer's own" : on("ios") ? "The iPhone's own" : "The phone's own"; }
  function tuneName(key) { var l = (key === "ring" ? RINGS : TONES).filter(function (x) { return x[0] === (state[key] || ""); })[0]; return !l || !l[0] ? usual(key) : l[1]; }
  function sounds() {
    var el = screen(), body = h("div", { cls: "scroll pad" });
    add(el, [top("Sounds"), body]);
    function list(key, all) {
      return h("div", { cls: "tunes" }, all.filter(function (x) { return !(key === "ring" && on("desktop") && x[0] === "ring-geode"); }).map(function (x) {
        var now = (state[key] || "") === x[0];
        return h("button", { cls: "item" + (now ? " on" : ""), role: "radio", "aria-checked": String(now), on: function () {
          api("set", key, x[0]);
          var play = x[0] || (key === "ring" && on("desktop") ? "ring-geode" : "");
          if (play && play !== "none") chime(play); else Media.stop();
          load();
        } }, h("div", { cls: "grow" }, x[0] ? x[1] : usual(key)), h("span", { cls: "tick" }, icon("tick")));
      }));
    }
    return { el: el, close: function () { Media.stop(); }, update: function () {
      fill(body, h("p", { cls: "dim small" }, "Tap one to hear it. It is used for every identity on this " + here() + ", so a sound never tells which of them it is for."),
        h("div", { cls: "block" }, h("h2", {}, "Messages and reminders"), list("tone", TONES)), h("div", { cls: "block" }, h("h2", {}, "Calls"), list("ring", RINGS)));
    } };
  }
  function chime(name) {
    try { var d = api("tune", name).data; if (d) Media.chime(d); } catch (e) { /* silence is no reason to stop */ }
  }

  // ---- the lock (computers only; phones have their own) ----
  function lockBlock() {
    if (!on("desktop")) return null;
    var l;
    try { l = api("lock"); } catch (e) { return null; }
    function times() {
      sheet(h("h2", {}, "Lock when nobody is here"), [[1, "After 1 minute"], [5, "After 5 minutes"], [15, "After 15 minutes"], [60, "After an hour"], [0, "Only when this computer locks"]].map(function (t) {
        return h("button", { cls: "item" + (l.after === t[0] ? " on" : ""), role: "radio", "aria-checked": String(l.after === t[0]), on: function () { api("lock", "after " + t[0]); closeSheet(); again(); } }, h("div", { cls: "grow" }, t[1]), h("span", { cls: "tick" }, icon("tick")));
      }), btn("Cancel", closeSheet, "wide"));
    }
    return h("div", { cls: "block stackup" }, h("h2", {}, "App lock"), h("p", { cls: "dim small" }, l.on ? "Strata opens with your password, and locks " + (l.after ? "after " + (l.after === 60 ? "an hour" : l.after === 1 ? "a minute" : l.after + " minutes") + " without anyone here, and " : "") + "when this computer locks or sleeps." : "Anyone who uses this computer while you are signed in can open Strata. A password stops that, and is also needed to read its files."),
      l.on ? [btn("Lock now", function () { api("lock", "now"); }, "main wide"), btn("When to lock", times, "wide"), btn("Change password", function () { api("lock", "set"); }, "wide"), l.needed ? null : btn("Remove password", function () { api("lock", "off"); }, "wide")] : btn("Set a password", function () { api("lock", "set"); }, "wide"));
  }
  var again = function () {};
  function lockScreen() {
    return h("section", { cls: "screen welcome lockup" }, h("div", { cls: "stone" }, h("img", { src: "geode-mark.svg", alt: "" })), h("div", { cls: "words" }, h("h1", {}, "Strata is locked"), h("p", { cls: "dim" }, "Messages still arrive. You see them when you unlock it."), btn("Unlock", function () { api("unlock"); }, "main wide")));
  }

  // ---- the AI assistant (computers only): what it may see and do is decided by the core, never here ----
  var MAY = [["", "No access"], ["read", "It can read"], ["reply", "It can read and reply"]];
  function mayText(v) { return MAY.filter(function (m) { return m[0] === (v || ""); })[0][1]; }
  function maySheet(id, name, now, then) {
    sheet(h("h2", {}, "The AI assistant in " + name), MAY.map(function (m) {
      return h("button", { cls: "item" + (m[0] === (now || "") ? " on" : ""), role: "radio", "aria-checked": String(m[0] === (now || "")), on: function () { closeSheet(); attempt(function () { api("ai", "chat", id + " " + m[0]); }); then(); } }, h("div", { cls: "grow" }, m[1]), h("span", { cls: "tick" }, icon("tick")));
    }), h("p", { cls: "dim small" }, "What is said there then goes to the AI's company. People see [AI] in front of everything it writes."), btn("Cancel", closeSheet, "wide"));
  }
  function check(label, detail, on, f) {
    return h("button", { cls: "item" + (on ? " on" : ""), role: "checkbox", "aria-checked": String(!!on), "aria-label": label, on: f }, h("div", { cls: "grow" }, label, detail ? h("div", { cls: "small dim" }, detail) : null), h("span", { cls: "tick" }, icon("tick")));
  }
  function assistant() {
    var el = screen(), body = h("div", { cls: "scroll pad" }), sig = "", note = h("textarea", { cls: "field", rows: 4, maxLength: 4000, placeholder: "For example: I work until six on weekdays. Be friendly, and tell people I will call back.", "aria-label": "Notes for the assistant" }), links = api("aiConnect");
    note.addEventListener("change", function () { attempt(function () { api("ai", "about", note.value); }); });
    add(el, [top("AI assistant"), body]);
    function change(k, v) { return function () { attempt(function () { api("ai", k, v); }); load(); update(); }; }
    function join(who, name, yes) {
      return function () {
        var go = function () { closeSheet(); attempt(function () { links = api("aiConnect", who, yes ? "1" : ""); toast(yes ? "Connected. Restart " + name + " to see Strata there" : name + " no longer knows Strata"); }); sig = ""; update(); };
        if (!yes) { go(); return; }
        sheet(h("h2", {}, "Connect " + name + "?"), h("p", { cls: "dim" }, "This adds Strata to the list of tools in " + name + "'s own settings on this computer. " + name + " then sees the chats you choose here, and nothing else."), btn("Connect " + name, go, "main wide"), btn("Cancel", closeSheet, "wide"));
      };
    }
    function update() {
      var a = api("ai"), s = JSON.stringify([a, links, state.chats.map(function (c) { return [c.id, c.name, c.out, c.by]; })]);
      if (s === sig) return;
      if (!sig) note.value = a.about || "";
      sig = s;
      var chats = state.chats.filter(function (c) { return !c.out && !c.by && c.accepted !== false; });
      fill(body, h("p", { cls: "dim" }, "Let Claude or ChatGPT read and answer the chats you choose, and take calls. It uses the account you already have with them."),
        h("div", { cls: "block" }, check("AI assistant", a.on ? "On for " + state.name : "Off", a.on, change("on", a.on ? "" : "1"))),
        !a.on ? null : [
          h("div", { cls: "block" }, h("h2", {}, "Chats it may see"), chats.length ? chats.map(function (c) {
            return h("button", { cls: "item", on: function () { maySheet(c.id, c.name, a.chats[c.id], function () { load(); update(); }); } }, face(c.id, c.group, c.pic), h("div", { cls: "grow" }, c.name, h("div", { cls: "small dim" }, mayText(a.chats[c.id]))), icon("next"));
          }) : h("p", { cls: "dim small" }, "You have no chats yet.")),
          h("div", { cls: "block" }, h("h2", {}, "Answer by itself"), h("p", { cls: "dim small" }, "While Strata runs, also with its window closed, it answers in the chats where it can reply. In a group it only speaks when someone writes @ai or @" + state.name + "."),
            [["", "Nobody", ""], ["claude", "Claude", "Needs Claude Code on this computer, signed in"], ["chatgpt", "ChatGPT", "Needs Codex on this computer, signed in with ChatGPT"]].map(function (e) {
              return h("button", { cls: "item" + (a.engine === e[0] ? " on" : ""), role: "radio", "aria-checked": String(a.engine === e[0]), on: change("engine", e[0]) }, h("div", { cls: "grow" }, e[1], e[2] ? h("div", { cls: "small dim" }, e[2]) : null), h("span", { cls: "tick" }, icon("tick")));
            }), a.problem ? h("p", { cls: "small", role: "alert" }, a.problem) : null,
            check("Take calls too", "It picks up after a few seconds if you do not, says that it is an AI, and talks. It understands English.", a.calls, change("calls", a.calls ? "" : "1"))),
          h("div", { cls: "block" }, h("h2", {}, "Notes for the assistant"), note, h("p", { cls: "dim small" }, "It reads these before every answer. Do not write anything here that nobody may learn.")),
          h("div", { cls: "block stackup" }, h("h2", {}, "Use it from their apps"), h("p", { cls: "dim small" }, "Ask Claude or ChatGPT about your chats, or tell it to wait for messages and calls and handle them. " + (a.clients ? a.clients + (a.clients === 1 ? " app is" : " apps are") + " connected now." : "")),
            [["claude", "Claude"], ["chatgpt", "ChatGPT"]].map(function (w) { return btn((links[w[0]] ? "Disconnect " : "Connect ") + w[1], join(w[0], w[1], !links[w[0]]), links[w[0]] ? "wide" : "main wide"); }),
            links.command ? btn("Copy the command for another app", function () { api("copy", links.command); toast("Copied"); }, "wide") : null)],
        h("p", { cls: "dim small" }, "Strata itself stays as private as before. But what the assistant reads or hears leaves your computer, as text, for the company behind it, and its rules apply. The others in a chat did not choose that, so everything it writes starts with [AI], and it introduces itself in calls. Someone could try to trick it into saying what it knows: it sees only the chats you chose and your notes, and Strata gives it no way into your files."));
    }
    return { el: el, update: update, close: function () { if (document.activeElement === note) note.blur(); } };
  }
  function assistantBlock() {
    if (!on("desktop")) return null;
    return h("div", { cls: "block" }, h("h2", {}, "AI assistant"), h("button", { cls: "item", on: function () { push(assistant()); } }, h("div", { cls: "grow" }, state.ai ? "On" : "Off", h("div", { cls: "small dim" }, "Claude or ChatGPT, in chats you choose")), icon("next")));
  }

  // ---- new versions of Strata ----

  function newer() { return state.update && (state.update.state === "ready" || state.update.state === "new"); }
  function updateButton(cls) {
    var u = state.update;
    if (!u.self) return btn("Show me", function () { getByHand(); }, cls);
    if (u.state === "new") return btn("Download", function () { api("update", "get"); load(); }, cls);
    return btn(on("desktop") ? "Restart" : "Install", function () { attempt(function () { api("update", "install"); toast(on("desktop") ? "Installing. Strata opens again by itself." : "Installing"); }); }, cls);
  }
  /** An iPhone lets no app replace itself. */
  function getByHand() {
    sheet(h("h2", {}, "Strata " + state.update.version), h("p", { cls: "dim changes" }, state.update.notes), h("p", { cls: "dim small" }, "Apple does not let Strata install this by itself. Get the new file from the download page and install it the way you did the first time. Your chats stay. If AltStore or SideStore put Strata here, update it there."),
      btn("Open the download page", function () { attempt(function () { api("update", "install"); closeSheet(); }); }, "main wide"), btn("Later", closeSheet, "wide"));
  }
  function updateBlock() {
    var u = state.update;
    if (!u) return null;
    var busy = u.state === "asking" || u.state === "loading";
    return h("div", { cls: "block" }, h("h2", {}, "Updates"), h("div", { cls: "item" }, h("div", { cls: "grow" },
        u.state === "asking" ? "Looking for a new version" : u.state === "loading" ? "Getting Strata " + u.version + ": " + u.percent + "%" : u.state === "ready" ? "Strata " + u.version + " is ready" : u.state === "new" ? "Strata " + u.version + " is out" : u.state === "failed" ? "Could not check for a new version. Strata tries again by itself." : u.state === "none" ? "You have the newest version" : "Strata looks for a new version once it is connected",
        h("div", { cls: "small dim" }, "This is " + u.now + (u.checked ? ". Last checked " + new Date(u.checked).toLocaleString([], { month: "short", day: "numeric", hour: "2-digit", minute: "2-digit" }) : "")))),
      u.state === "loading" ? meter(u.percent) : null,
      newer() && u.notes ? h("p", { cls: "dim small changes" }, u.notes) : null,
      newer() ? updateButton("main wide") : busy ? null : btn("Check for updates", function () { api("update", "look"); load(); }, "wide"),
      h("p", { cls: "dim small" }, "Strata checks every few hours, through Tor, and only accepts a version signed by its maker. " + (u.self ? on("desktop") ? "It gets new ones by itself and installs them when you quit Strata, or at once if you restart it here." : "On Wi-Fi it gets new ones by itself. Your phone may ask before it installs them." : "")));
  }

  function settings() {
    var el = screen(), body = h("div", { cls: "scroll pad" }), sig = "";
    add(el, [top(""), body]);
    function picks(set, now, key, draw) {
      return h("div", { cls: "picks" }, set.map(function (o) {
        return h("button", { cls: "pick" + (o[0] === now ? " on" : ""), "aria-pressed": String(o[0] === now), on: function () { api("set", key, o[0]); load(); } }, h("div", { cls: "show" }, draw(o[0])), o[1]);
      }));
    }
    return {
      el: el, update: function () {
        var s = JSON.stringify([state.pic, state.name, state.look, state.icon, state.ready, state.tor, state.identities.length, state.internet, state.bluetooth, state.tone, state.ring, state.ai, state.update, on("desktop") ? api("lock") : 0]);
        again = function () { sig = ""; load(); };
        if (s === sig) return;
        sig = s;
        fill(body, h("button", { cls: "big", "aria-label": "Your picture", on: pictureSheet }, stone(state.fp, false, state.pic)), h("h1", { cls: "center" }, state.name),
          h("div", { cls: "center links" }, h("button", { cls: "link", on: pictureSheet }, state.pic ? "Change picture" : "Add a picture"), h("button", { cls: "link", on: function () {
            var f = h("input", { cls: "field", value: state.name, maxLength: 40, autocomplete: "off", "aria-label": "Your name" });
            sheet(h("h2", {}, "Your name"), h("p", { cls: "dim" }, "New people see this. Existing contacts keep the name they know."), f, btn("Save", function () { api("name", f.value); closeSheet(); load(); }, "main wide"));
          } }, "Change name")),
          h("div", { cls: "block" }, h("h2", {}, "Look"), picks(LOOKS, state.look || "garnet", "look", function (n) { return h("div", { cls: "demo " + n }, h("i"), h("i")); })),
          h("div", { cls: "block" }, h("h2", {}, "App icon"), picks(MARKS, state.icon || "geode", "icon", function (n) { return h("img", { src: n + ".svg", alt: "" }); })),
          h("div", { cls: "block" }, h("h2", {}, "Sounds"), h("button", { cls: "item", on: function () { push(sounds()); } }, h("div", { cls: "grow" }, "Messages: " + tuneName("tone"), h("div", { cls: "small dim" }, "Calls: " + tuneName("ring"))), icon("next"))),
          lockBlock(),
          assistantBlock(),
          updateBlock(),
          h("div", { cls: "block" }, h("h2", {}, "Your safety code"), h("p", { cls: "dim small" }, "Read this to a friend in person, or on a call where they know your voice, so they can check it is really you."), digits(state.fp)),
          h("div", { cls: "block" }, h("h2", {}, "Your invite"), h("p", { cls: "dim small" }, "If your invite reached the wrong people, make a new one. The old one stops working and your contacts stay."),
            btn("Make a new invite", function () { newInvite(); }, "wide")),
          h("div", { cls: "block" }, h("h2", {}, "Bluetooth network"), h("div", { cls: "item" },
            h("div", { cls: "grow" }, blueState(), state.bluetooth.near ? h("div", { cls: "small dim" }, state.bluetooth.near + (state.bluetooth.near === 1 ? " person" : " people") + " you know within reach") : null)),
            state.bluetooth.state === "denied" || state.bluetooth.state === "off" ? btn(state.bluetooth.state === "off" ? "Turn Bluetooth on" : "Allow Bluetooth", function () { api("set", "bluetooth", ""); load(); }, "wide") : null,
            h("p", { cls: "dim small" }, "Every " + (on("desktop") ? "computer and phone" : "phone and computer") + " with Strata helps carry messages for everyone, so there is a network even when the internet is gone. A message can cross any number of them, as long as they form a chain at that moment. This " + here() + " cannot read what it carries, or tell who it is for. Only the person it was sent to can open it."),
            h("p", { cls: "dim small" }, "Your own messages go this way only when there is no internet. It takes some battery. Calls and files over 1 MB wait for the internet. Someone nearby can notice that a device here runs Strata, though not whose: where that is a danger, switch off Bluetooth on this " + here() + " itself.")),
          h("div", { cls: "block" }, h("h2", {}, "How private is this?"), h("p", { cls: "dim small" }, "What you say is encrypted between your devices and travels through the Tor network, so the people you talk to do not see your IP address. That adds a short delay to calls. Tor makes you hard to trace, not impossible: someone who can watch large parts of the internet, or this " + here() + " itself, may still learn who talks to whom. " +
            (state.ready ? "You are connected now." : "Connecting now: " + state.tor + "%.")),
            h("p", { cls: "dim small" }, "Strata has not been checked by independent security experts yet. Do not rely on it where your safety or a lot of money depends on it.")),
          h("div", { cls: "block" }, h("h2", {}, "Erase " + state.name), h("p", { cls: "dim small" }, ("Deletes this identity's keys, contacts, chats and files from this " + here() + ". Its address stops working.") + (several() ? " Your other identities are not affected." : " You start again from nothing.")),
            btn("Erase this identity", function () {
              sheet(face(state.fp, false, state.pic), h("h2", {}, "Erase " + state.name + "?"), h("p", { cls: "dim" }, "This cannot be undone, and the people it knows are not told." + (state.wallet ? " Its wallet is destroyed too: without the recovery phrase on paper, any coins in it are lost." : "")),
                btn("Erase " + state.name, function () { attempt(function () { api("erase", state.identity); restart(); }); }, "stop wide"), btn("Cancel", closeSheet, "wide"));
            }, "wide")));
      }
    };
  }

  // ---- calls ----
  function callScreen(c) {
    var el = screen("call rise"), label = h("div", { cls: "label" }), stones = h("div", { cls: "stones" }), keys = h("div", { cls: "keys" }), sig = "", time = null, paths = {}, timer;
    var hide = h("div", { cls: "top" }, iconBtn("down", "Back to chats", function () { callHidden = true; showCall(); update(); }));
    hide.style.alignSelf = "stretch"; hide.style.position = "absolute"; hide.style.left = "0";
    function key(ic, text, on, cls) { return h("button", { cls: "key " + (cls || ""), on: on }, h("span", {}, ic), text); }
    function tick() { var c = state.call; if (time && c && c.connected) time.textContent = length(c.since); }
    function levels() {
      if (!state.call || !state.call.connected) return;
      api("levels").peers.forEach(function (p) {
        (paths[p.fp] || []).forEach(function (e, i) { e.style.transform = "scale(" + (1 + p.level / 100 * [.1, .22, .4, .75][i]).toFixed(3) + ")"; });
      });
    }
    add(el, [h("div", { cls: "label" }, label), stones, keys]);
    label.className = "";
    timer = setInterval(function () { if (!document.hidden) { levels(); tick(); } }, 120);
    return {
      el: el, close: function () { clearInterval(timer); }, update: function () {
        var c = state.call, s = JSON.stringify([c, state.locked]);
        if (!c || s === sig) return;
        sig = s;
        if (state.locked || c.ringing) hide.remove(); else el.appendChild(hide);
        el.classList.toggle("waiting", !c.connected);
        time = h("p", { cls: "dim" }, c.ringing ? (c.group ? "Group call" : "Wants to talk") + (c.as ? " to " + c.as : "") : c.connected ? "" : "Calling");
        fill(label, h("h1", {}, c.name), time, c.as && !c.ringing ? h("p", { cls: "dim small" }, "You are " + c.as) : null, c.robot && c.connected ? h("p", { cls: "dim small" }, "Your AI assistant is on the phone. You are not heard.") : null);
        tick();
        var who = c.group && c.joined.length ? c.joined : null;
        paths = {};
        stones.className = "stones" + (who && who.length > 1 ? " many" : "");
        fill(stones, (who || [{ fp: c.chat, pic: c.pic, online: true }]).map(function (p) {
          var g = c.group && !who, x = stone(p.fp, g, p.pic);
          if (!g) paths[p.fp] = [].slice.call(x.childNodes).filter(function (e) { return e.tagName === "path"; });
          return h("div", { cls: "stone" + (c.connected && !p.online ? " away" : "") }, x, who && p.name);
        }));
        if (c.ringing) fill(keys, key(hangIcon(), "Decline", function () { api("hangup"); }, "stop"), h("div", { cls: "key" }), key(icon("phone"), "Answer", function () { api("answer"); }, "main"));
        else fill(keys, c.robot ? c.connected && key(icon("phone"), "Take over", function () { api("ai", "takeOver"); }, "main") : c.connected && key(icon(c.muted ? "micoff" : "mic"), c.muted ? "Muted" : "Mute", function () { api("mute", c.muted ? 0 : 1); load(); }, c.muted ? "on" : ""),
          key(hangIcon(), "Hang up", function () { api("hangup"); }, "stop"),
          c.connected && !c.robot && key(icon("speaker"), "Speaker", function () { api("speaker", c.speaker ? 0 : 1); load(); }, c.speaker ? "on" : ""));
      }
    };
  }
  function showCall() {
    var c = state.call;
    if (callUp && (!c || callUp.id !== c.id)) { callUp.close(); callUp.el.remove(); callUp = null; callHidden = false; }
    if (c && !callUp) { closeSheet(); if (document.activeElement) document.activeElement.blur(); callUp = callScreen(c); callUp.id = c.id; root.appendChild(callUp.el); }
    if (callUp) { callUp.el.style.display = callHidden && !state.locked ? "none" : ""; callUp.update(); }
  }
  function raise() { if (callUp) root.appendChild(callUp.el); }

  // ---- keeping up with changes ----
  var themed = false;
  function theme() {
    var look = LOOKS.some(function (l) { return l[0] === state.look; }) ? state.look : "garnet";
    if (themed && document.documentElement.className === look) return;
    themed = true;
    document.documentElement.className = look;
    api("look", getComputedStyle(document.documentElement).getPropertyValue("--bg").trim(), look === "garnet" ? 0 : 1);
  }
  function load() { state = api("state"); theme(); update(); }
  function update() {
    if (state.locked) {
      root.classList.add("locked"); stack.forEach(function (s) { s.el.remove(); if (s.close) s.close(); }); stack = []; closeSheet();
      if (on("desktop") && !lockUp) { root.appendChild(lockUp = lockScreen()); raise(); }
    }
    else if (lockUp) { lockUp.remove(); lockUp = null; root.classList.remove("locked"); update(); return; }
    else if (!stack.length) push(state.name ? chats() : welcome());
    else { stack[0].update(); if (stack.length > 1) stack[stack.length - 1].update(); }
    showCall();
  }
  var queued = false, lockUp = null;
  window.app = {
    changed: function () { if (!queued) { queued = true; setTimeout(function () { queued = false; load(); }, 30); } },
    back: function () {
      if (closeSheet()) return true;
      if (callUp && !callHidden) { if (!state.call.ringing && !state.locked) { callHidden = true; showCall(); update(); return true; } return false; }
      return pop();
    },
    say: toast,
    chime: chime,
    calendar: function () { if (state.name && !state.locked && !stack.some(function (s) { return s.calendar; })) { while (stack.length > 1) pop(true); push(P.calendar()); } },
    wallet: function (job, json) { W.done(job, json); },
    camera: function (ok) { if (camera) camera(ok); },
    mic: function (ok) { if (mic) mic(ok); },
    open: function (text) { if (state.name) consider(text); }
  };
  document.addEventListener("visibilitychange", function () { if (!document.hidden) load(); else { var t = stack[stack.length - 1]; if (t && t.away) t.away(); } });
  load();
})();
