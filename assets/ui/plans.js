"use strict";
/** Tasks, meetings and the calendar. */
function PlansUI(U) {
  var here = U.here, h = U.h, btn = U.btn, sheet = U.sheet, closeSheet = U.closeSheet, toast = U.toast, api = U.api, MIN = 60000, DAY = 864e5;

  // ---- dates, always in this phone's own time ----
  function midnight(t) { var d = new Date(t); return new Date(d.getFullYear(), d.getMonth(), d.getDate()); }
  function plus(d, n) { return new Date(d.getFullYear(), d.getMonth(), d.getDate() + n); }
  function same(a, b) { return midnight(a).getTime() === midnight(b).getTime(); }
  function day(t) {
    var n = Math.round((midnight(t) - midnight(Date.now())) / DAY), d = new Date(t);
    return n === 0 ? "Today" : n === 1 ? "Tomorrow" : n === -1 ? "Yesterday" : d.toLocaleDateString([], { weekday: "short", day: "numeric", month: "short", year: d.getFullYear() === new Date().getFullYear() ? undefined : "numeric" });
  }
  function clock(t) { return new Date(t).toLocaleTimeString([], { hour: "numeric", minute: "2-digit" }); }
  function when(p) { return day(p.at) + ", " + clock(p.at); }
  function lasts(m) { return m < 60 ? m + " minutes" : m === 60 ? "1 hour" : m % 60 ? Math.floor(m / 60) + " h " + m % 60 + " min" : m / 60 + " hours"; }
  function two(n) { return ("0" + n).slice(-2); }
  function dateValue(t) { var d = new Date(t); return d.getFullYear() + "-" + two(d.getMonth() + 1) + "-" + two(d.getDate()); }
  function timeValue(t) { var d = new Date(t); return two(d.getHours()) + ":" + two(d.getMinutes()); }
  function moment(date, time) { var a = date.split("-"), b = time.split(":"); return date && time ? new Date(+a[0], a[1] - 1, +a[2], +b[0], +b[1]).getTime() : 0; }

  function all(chat) { return api("plans", chat || "").plans; }
  function over(p) { return p.meeting && p.at + p.mins * MIN < Date.now(); }
  function late(p) { return !p.meeting && !p.done && p.at && p.at < Date.now(); }
  function soonest(a, b) { return (a.at || 9e15) - (b.at || 9e15) || a.created - b.created; }
  function changed() { U.load(); U.redraw(); }
  function mark(p, v) { try { api("planMark", p.id, v); } catch (e) { toast(e.message); } changed(); }

  // ---- rows ----
  function row(p, inChat) {
    var sub, side;
    if (p.meeting) {
      sub = (p.at ? clock(p.at) : "") + (p.mins ? ", " + lasts(p.mins) : "") + (p.where && !inChat ? ", " + p.where : "");
      if (inChat) sub = when(p) + (p.mins ? ", " + lasts(p.mins) : "");
      side = p.chat && !p.me && !over(p) ? h("span", { cls: "tagged" }, "Reply") : p.me < 0 ? h("span", { cls: "dim small" }, "Not going") : null;
    } else sub = p.done ? "Done by " + p.done + ", " + day(p.doneAt).replace(/^T/, "t").replace(/^Y/, "y") : (p.at ? (late(p) ? "Was due " : "Due ") + when(p).replace(/^T/, "t").replace(/^Y/, "y") : "No deadline") + (inChat ? "" : ", " + p.where);
    var lead = p.meeting ? h("span", { cls: "leaf", "aria-hidden": "true" }, h("i", {}, new Date(p.at).toLocaleDateString([], { month: "short" })), h("b", {}, new Date(p.at).getDate()))
      : h("button", { cls: "check" + (p.done ? " on" : ""), role: "checkbox", "aria-checked": String(!!p.done), "aria-label": (p.done ? "Reopen " : "Finish ") + p.title, on: function () { mark(p, p.done ? 0 : 1); if (!p.done) toast("Done. The group is told."); } }, U.icon("tick"));
    return h("div", { cls: "plan" + (p.done || p.meeting && over(p) ? " past" : "") + (late(p) ? " late" : "") }, lead, h("button", { cls: "grow", on: function () { open(p); } }, h("b", {}, p.title), h("span", { cls: "small" }, sub)), side);
  }

  function open(p) {
    function people(label, l) { return l.length ? h("p", { cls: "small" }, h("b", {}, label + ": "), l.join(", ")) : null; }
    var live = p.meeting && p.chat && Date.now() > p.at - 15 * MIN && !over(p);
    sheet(h("h2", {}, p.title), h("p", {}, p.meeting ? [when(p), p.mins ? ", for " + lasts(p.mins) : ""] : p.at ? (late(p) ? "Was due " : "Due ") + when(p) : "No deadline"),
      h("p", { cls: "dim small" }, p.chat ? (p.meeting ? "Called by " : "From ") + (p.owner === "You" ? "you" : p.owner) + (p.group ? ", in " + p.where : ", with " + p.where) : "Only you can see this."),
      p.notes ? h("p", { cls: "notes" }, p.notes) : null,
      p.meeting && p.chat ? h("div", { cls: "who-comes" }, people("Going", p.coming), people("Not going", p.away), people("No answer yet", p.unsaid)) : null,
      p.done ? h("p", { cls: "small" }, h("b", {}, "Done by " + p.done), ", " + when({ at: p.doneAt })) : null,
      live ? btn("Start the call", function () { closeSheet(); try { api("startCall", p.chat); } catch (e) { toast(e.message); } }, "main wide", "phone") : null,
      p.meeting && p.chat && !over(p) ? h("div", { cls: "row answer" }, btn("Going", function () { closeSheet(); mark(p, 1); }, p.me > 0 ? "main" : "", p.me > 0 ? "tick" : null), btn("Not going", function () { closeSheet(); mark(p, -1); }, p.me < 0 ? "main" : "", p.me < 0 ? "tick" : null)) : null,
      !p.meeting ? btn(p.done ? "Reopen task" : "Mark as done", function () { closeSheet(); mark(p, p.done ? 0 : 1); }, p.done ? "wide" : "main wide") : null,
      p.change ? h("div", { cls: "row answer" }, btn("Change", function () { closeSheet(); U.push(form(p.chat, p.meeting, p)); }), btn(p.meeting && p.chat ? "Cancel it" : "Delete", function () {
        sheet(h("h2", {}, p.meeting && p.chat ? "Cancel " + p.title + "?" : "Delete " + p.title + "?"), h("p", { cls: "dim" }, p.chat ? "It disappears for everyone, and they are told." : ("It is removed from this " + here() + ".")), btn(p.meeting && p.chat ? "Cancel the meeting" : "Delete", function () { closeSheet(); try { api("planDelete", p.id); } catch (e) { toast(e.message); } changed(); }, "stop wide"), btn("Keep it", closeSheet, "wide"));
      })) : null, btn("Close", closeSheet, "wide"));
  }

  // ---- making and changing ----
  function form(chat, meeting, p, on) {
    var el = U.screen(), next = new Date(); next.setHours(next.getHours() + 1, 0, 0, 0);
    if (on && !same(on, Date.now())) { next = new Date(on); next.setHours(meeting ? 19 : 18, 0, 0, 0); }
    var at = p ? p.at : meeting ? next.getTime() : on ? next.getTime() : 0, mins = p ? p.mins : 60;
    var title = h("input", { cls: "field", placeholder: meeting ? "What is it for?" : "What needs doing?", maxLength: 100, value: p ? p.title : "", autocomplete: "off", "aria-label": meeting ? "Meeting name" : "Task" });
    var notes = h("textarea", { cls: "field notes-in", placeholder: "Notes, if any", rows: 3, maxLength: 1000, value: p ? p.notes : "", "aria-label": "Notes" });
    var date = h("input", { cls: "field", type: "date", "aria-label": "Date" }), time = h("input", { cls: "field", type: "time", "aria-label": "Time" }), whenBox = h("div", {}), lengths = h("div", { cls: "tabs" });
    function setTime(t) { date.value = dateValue(t); time.value = timeValue(t); }
    if (at) setTime(at);
    function drawWhen() {
      U.fill(whenBox, meeting ? null : h("button", { cls: "item" + (at ? " on" : ""), role: "checkbox", "aria-checked": String(!!at), on: function () { if (at) at = 0; else { at = plus(midnight(Date.now()), 1).getTime() + 18 * 60 * MIN; setTime(at); } drawWhen(); } }, h("div", { cls: "grow" }, "Deadline"), h("span", { cls: "tick" }, U.icon("tick"))),
        at ? h("div", { cls: "row dated" }, date, time) : null, !meeting && at ? h("p", { cls: "dim small" }, "Everyone is reminded a day before, an hour before, and when it passes.") : null);
    }
    function drawLengths() { U.fill(lengths, [[30, "30 min"], [60, "1 hour"], [120, "2 hours"]].concat([30, 60, 120].indexOf(mins) < 0 ? [[mins, lasts(mins)]] : []).map(function (x) { return h("button", { cls: x[0] === mins ? "on" : "", "aria-pressed": String(x[0] === mins), on: function () { mins = x[0]; drawLengths(); } }, x[1]); })); }
    drawWhen(); drawLengths();
    var where = chat ? U.state().chats.filter(function (c) { return c.id === chat; })[0] : null;
    U.add(el, [U.top(p ? "Change " + (meeting ? "meeting" : "task") : meeting ? chat ? "New meeting" : "New entry" : "New task"), h("div", { cls: "scroll pad" },
      where ? h("p", { cls: "dim small lead" }, where.group ? "For everyone in " + where.name : "With " + where.name) : h("p", { cls: "dim small lead" }, ("Only on this " + here() + ". Nobody else sees it.")),
      title, whenBox, meeting ? [h("h2", { cls: "part" }, "How long"), lengths, h("p", { cls: "dim small" }, "Times are in your own time zone, and shown to others in theirs. Reminders come an hour and ten minutes before.")] : null, h("div", { cls: "part" }, notes)),
      h("div", { cls: "foot" }, btn(p ? "Save changes" : meeting ? chat ? "Send invitation" : "Add to calendar" : "Add task", function () {
        var t = at ? moment(date.value, time.value) : 0;
        if (at && !t) { toast("Choose a date and a time"); return; }
        if (t && t < Date.now() && (!p || t !== p.at)) { toast("That time has already passed"); return; }
        try { api("plan", chat, [p ? p.id : "", meeting ? "meeting" : "task", t, meeting ? mins : 0, title.value.replace(/\s+/g, " "), notes.value].join("\n")); } catch (e) { toast(e.message); return; }
        U.pop(); changed();
        toast(p ? "Saved" : meeting ? chat ? "Invitation sent" : "Added" : "Task added");
      }, "main wide"))]);
    return { el: el, update: function () { } };
  }

  // ---- one chat's tasks and meetings ----
  function board(chat) {
    var el = U.screen(), body = h("div", { cls: "scroll pad" }), foot = h("div", { cls: "foot row" }), sig = "";
    U.add(el, [U.top("Tasks and meetings"), body, foot]);
    function update() {
      var c = U.state().chats.filter(function (x) { return x.id === chat; })[0], l;
      if (!c) return;
      try { l = all(chat); } catch (e) { return; }
      var admin = c.group && api("chat", chat).admin, s = JSON.stringify([l, admin, c.out, Math.floor(Date.now() / MIN)]);
      if (s === sig) return;
      sig = s;
      var todo = l.filter(function (p) { return !p.meeting && !p.done; }).sort(soonest), done = l.filter(function (p) { return p.done; }).sort(function (a, b) { return b.doneAt - a.doneAt; }), meets = l.filter(function (p) { return p.meeting && !over(p); }).sort(soonest);
      function rows(x) { return x.map(function (p) { return row(p, true); }); }
      U.fill(body, c.group ? h("div", { cls: "block" }, h("h2", {}, "Tasks"), todo.length ? rows(todo) : h("p", { cls: "dim" }, admin ? "Nothing to do. Add a task and anyone in the group can finish it." : "Nothing to do. The admin adds tasks here, and anyone can finish one.")) : null,
        h("div", { cls: "block" }, h("h2", {}, "Meetings"), meets.length ? rows(meets) : h("p", { cls: "dim" }, "Nothing planned.")), done.length ? h("div", { cls: "block" }, h("h2", {}, "Finished"), rows(done.slice(0, 30))) : null);
      U.fill(foot, c.out ? null : [admin ? btn("New task", function () { U.push(form(chat, false)); }, "main", "check") : null, btn("New meeting", function () { U.push(form(chat, true)); }, admin ? "" : "main", "calendar")]);
    }
    return { el: el, update: update, redraw: update };
  }
  /** The line at the top of a chat. */
  function strip(chat, plans) {
    var todo = plans.filter(function (p) { return !p.meeting && !p.done; }), meets = plans.filter(function (p) { return p.meeting && !over(p) && p.me >= 0; }).sort(soonest), lateOnes = todo.filter(late).length;
    if (!todo.length && !meets.length) return null;
    return h("button", { cls: "planned", on: function () { U.push(board(chat)); } }, U.icon(meets.length ? "calendar" : "check"), h("span", { cls: "grow" }, meets.length ? h("span", {}, h("b", {}, meets[0].title), " " + when(meets[0]).replace(/^T/, "t")) : null,
      todo.length ? h("span", {}, h("b", {}, todo.length + (todo.length > 1 ? " tasks" : " task")), lateOnes ? " " + (lateOnes === todo.length ? "overdue" : lateOnes + " overdue") : " to do") : null), h("span", { cls: "dim" }, "View"));
  }

  // ---- the calendar ----
  function calendar() {
    var el = U.screen(), today = midnight(Date.now()), picked = today, month = new Date(today.getFullYear(), today.getMonth(), 1), tab = "month", body = h("div", { cls: "scroll pad" }), tabs = h("div", { cls: "tabs" }), sig = "";
    var first = /-(US|CA|MX|BR|JP|IL|IN|PH|ZA|KR|TW|HK)$/i.test(navigator.language) || navigator.language === "en" ? 0 : 1;
    U.add(el, [U.top("Calendar"), h("div", { cls: "pad slim" }, tabs), body, h("div", { cls: "foot" }, btn("Add to calendar", choose, "main wide", "plus"))]);
    function draw(l) {
      U.fill(tabs, [["month", "Month"], ["tasks", "Tasks"]].map(function (t) { return h("button", { cls: tab === t[0] ? "on" : "", "aria-pressed": String(tab === t[0]), on: function () { tab = t[0]; update(true); } }, t[1]); }));
      if (tab === "tasks") {
        var todo = l.filter(function (p) { return !p.meeting && !p.done; }).sort(soonest);
        U.fill(body, todo.length ? todo.map(function (p) { return row(p); }) : h("div", { cls: "empty near" }, h("h2", {}, "All done"), h("p", { cls: "dim" }, "Tasks from all your groups show up here. A group's admin adds them from inside the group.")));
        return;
      }
      var start = plus(month, -((month.getDay() - first + 7) % 7)), cells = [], names = [], weeks = Math.ceil(((month.getDay() - first + 7) % 7 + new Date(month.getFullYear(), month.getMonth() + 1, 0).getDate()) / 7);
      for (var i = 0; i < 7; i++) names.push(h("span", { cls: "dim" }, plus(start, i).toLocaleDateString([], { weekday: "narrow" })));
      for (i = 0; i < weeks * 7; i++) (function (d) {
        var here = l.filter(function (p) { return p.at && same(p.at, d) && !(p.me < 0); }), m = here.some(function (p) { return p.meeting; }), t = here.some(function (p) { return !p.meeting && !p.done; });
        cells.push(h("button", { cls: "date" + (d.getMonth() !== month.getMonth() ? " other" : "") + (same(d, today) ? " today" : "") + (same(d, picked) ? " on" : ""), "aria-pressed": String(same(d, picked)), "aria-label": d.toLocaleDateString([], { weekday: "long", day: "numeric", month: "long" }) + (m ? ", meeting" : "") + (t ? ", deadline" : ""),
          on: function () { picked = d; if (d.getMonth() !== month.getMonth()) month = new Date(d.getFullYear(), d.getMonth(), 1); update(true); } }, d.getDate(), h("i", {}, m ? h("u", {}) : null, t ? h("u", { cls: "due" }) : null)));
      })(plus(start, i));
      var l1 = l.filter(function (p) { return p.at && same(p.at, picked); }).sort(soonest);
      U.fill(body, h("div", { cls: "month" }, U.iconBtn("back", "Previous month", function () { month = new Date(month.getFullYear(), month.getMonth() - 1, 1); update(true); }), h("h2", {}, month.toLocaleDateString([], { month: "long", year: "numeric" })), U.iconBtn("next", "Next month", function () { month = new Date(month.getFullYear(), month.getMonth() + 1, 1); update(true); })),
        h("div", { cls: "days" }, names, cells), h("h2", { cls: "part" }, day(picked)), l1.length ? l1.map(function (p) { return row(p); }) : h("p", { cls: "dim" }, "Nothing planned."));
    }
    function update(now) {
      var l;
      try { l = all(); } catch (e) { return; }
      var s = JSON.stringify([l, Math.floor(Date.now() / MIN)]);
      if (s === sig && now !== true) return;
      sig = s;
      var at = body.scrollTop;
      draw(l);
      body.scrollTop = at;
    }
    function choose() {
      var l = U.state().chats.filter(function (c) { return !c.out && c.accepted; }).sort(function (a, b) { return b.time - a.time; });
      if (!l.length) { U.push(form("", true, null, picked)); return; }
      sheet(h("h2", {}, "Who is it with?"), h("div", { cls: "who-list" }, h("button", { cls: "item", on: function () { closeSheet(); U.push(form("", true, null, picked)); } }, U.face(U.state().fp, false, U.state().pic), h("div", { cls: "grow name" }, "Just me")),
        l.map(function (c) { return h("button", { cls: "item", on: function () { closeSheet(); U.push(form(c.id, true, null, picked)); } }, U.face(c.id, c.group, c.pic), h("div", { cls: "grow name" }, c.name)); })), btn("Cancel", closeSheet, "wide"));
    }
    return { el: el, update: update, redraw: function () { update(true); }, calendar: true };
  }
  /** Things on today, for the button on the first screen. */
  function today() { try { return all().filter(function (p) { return late(p) || p.at && same(p.at, Date.now()) && !p.done && !(p.me < 0) && !over(p); }).length; } catch (e) { return 0; } }

  return { calendar: calendar, board: board, strip: strip, form: form, today: today };
}
