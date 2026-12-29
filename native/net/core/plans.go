package core

import (
	"fmt"
	"math"
	"regexp"
	"slices"
	"strings"
)

// A group's admins make its tasks, and any member can finish one. Anyone can call a meeting; whoever called it, or an
// admin, can change it. The highest version wins, or of two equal ones the same one everywhere (plan.beats); answers are
// settled by mark.beats.

const (
	maxPlans, maxNotes       = 300, 1000
	hour, day          int64 = 3600000, 24 * 3600000
	farFuture          int64 = 4102444800000 // the year 2100
)

var planName = regexp.MustCompile(`^p[0-9a-f]{32}\.[vm][0-9]{1,10}$`)
var spaces = regexp.MustCompile(`\s+`)

func planID(pendingID string) string { id, _, _ := strings.Cut(pendingID, "."); return id }

// plansIn lists one chat's, or every chat's for "*".
func (n *Node) plansIn(chat string) []*plan {
	return filter(n.plans.all(), func(p *plan) bool {
		return p.Version > 0 && !p.Gone && (p.Chat == chat || chat == "*" && n.active(p))
	})
}

func (n *Node) active(p *plan) bool {
	g, c := n.groups.get(p.Chat), n.contacts.get(p.Chat)
	return p.Chat == "" || g != nil && !g.Out && !n.invited(p.Chat) || c != nil && c.Direct
}

func (n *Node) admin(chat string) bool {
	g := n.groups.get(chat)
	return g != nil && !g.Out && g.admin(n.fp)
}

func (n *Node) canChange(p *plan) bool {
	return n.active(p) && (p.Chat == "" || n.admin(p.Chat) || p.Meeting && p.Owner == n.fp)
}

// doneBy is who finished a task, or "".
func (p *plan) doneBy() string {
	if m := p.Marks[""]; m != nil && m.Value == 1 {
		return m.By
	}
	return ""
}

func (p *plan) doneAt() int64 {
	if m := p.Marks[""]; m != nil {
		return m.Time
	}
	return 0
}

// coming: 1 yes, -1 no, 0 has not said (since the time was last changed).
func (p *plan) coming(fp string) int {
	m := p.Marks[fp]
	switch {
	case m == nil && p.Owner == fp:
		return 1
	case m == nil || m.About != p.At && p.Owner != fp:
		return 0
	}
	return m.Value
}

func pick(yes bool, a, b string) string {
	if yes {
		return a
	}
	return b
}

func (n *Node) savePlan(id, chat string, meeting bool, title, notes string, at int64, mins int) string {
	title = clip(spaces.ReplaceAllString(strings.TrimSpace(title), " "), 100)
	if title == "" {
		fail(pick(meeting, "Give the meeting a name.", "Say what needs doing."))
	}
	if at < 0 || at > farFuture || meeting && at == 0 {
		fail("Choose a date and time.")
	}
	n.mustJoin(chat)
	t := now()
	var p *plan
	if id == "" {
		if !meeting && !n.admin(chat) {
			fail("Only the group's admins can add tasks.")
		}
		p = &plan{ID: newID("p"), Chat: chat, Owner: n.fp, Meeting: meeting, Created: t, Marks: map[string]*mark{}}
		if !n.active(p) {
			fail("This chat is gone.")
		}
		n.tidyPlans(t)
		if n.countPlans(chat) >= maxPlans {
			fail("That is too many. Delete some old ones first.")
		}
		n.plans.set(p.ID, p)
	} else {
		p = n.changeable(id)
	}
	moved := p.At != at
	if moved || p.Version == 0 {
		p.Told = t
	}
	p.Title, p.Notes, p.At, p.Mins = title, clip(strings.TrimSpace(notes), maxNotes), at, max(0, min(mins, 24*60))
	p.Version++
	if p.Chat != "" {
		what := pick(moved, "changed the time of: ", "changed: ")
		if p.Version == 1 {
			what = pick(meeting, "called a meeting: ", "added a task: ")
		}
		n.note(p.Chat, "You "+what+title)
	}
	n.tellPlan(p)
	n.save()
	n.changed()
	return p.ID
}

func (n *Node) countPlans(chat string) (k int) {
	for _, p := range n.plans.all() {
		if p.Chat == chat {
			k++
		}
	}
	return
}

func (n *Node) changeable(id string) *plan {
	p := n.plans.get(id)
	if p == nil || p.Gone {
		fail("That was deleted.")
	}
	if !n.canChange(p) {
		fail(pick(p.Meeting, "Only whoever called it, or an admin, can change that.", "Only the group's admins can change tasks."))
	}
	return p
}

func (n *Node) deletePlan(id string) {
	p := n.changeable(id)
	if p.Chat == "" {
		n.plans.del(id)
	} else {
		p.Gone = true
		p.Version++
		n.note(p.Chat, "You "+pick(p.Meeting, "cancelled the meeting: ", "deleted the task: ")+p.Title)
		n.tellPlan(p)
	}
	n.save()
	n.changed()
}

// markPlan finishes or reopens a task (1 or 0), or says whether we are coming to a meeting (1 or -1).
func (n *Node) markPlan(id string, value int) {
	p := n.plans.get(id)
	if p == nil || p.Gone || p.Version == 0 {
		fail("That was deleted.")
	}
	n.mustJoin(p.Chat)
	if !n.active(p) {
		fail("You are no longer in this group.")
	}
	if value != 1 && (p.Meeting && value != -1 || !p.Meeting && value != 0) {
		fail("Unknown answer")
	}
	key, was := "", 0
	if p.Meeting {
		key, was = n.fp, p.coming(n.fp)
	} else if p.doneBy() != "" {
		was = 1
	}
	if was == value {
		return
	}
	m := &mark{By: n.fp, N: 1, Value: value, Time: now(), About: p.At}
	if old := p.Marks[key]; old != nil {
		m.N = old.N + 1
	}
	p.Marks[key] = m
	if !p.Meeting {
		n.note(p.Chat, "You "+pick(value == 1, "finished: ", "reopened: ")+p.Title)
	}
	w := new(writer).str(pick(n.groups.has(p.Chat), p.Chat, ""))
	m.write(w)
	for _, f := range n.peers(p.Chat) {
		n.dropPending(f, p.ID+".m")
		n.sendReliable(f, fmt.Sprintf("%s.m%d", p.ID, m.N), tMark, w.b)
	}
	n.save()
	n.changed()
}

func (m *mark) write(w *writer) { w.i32(m.N).i32(m.Value).i64(m.Time).i64(m.About) }

func readMark(r *reader, by string) *mark {
	m := &mark{by, r.i32(), r.i32(), r.i64(), r.i64()}
	if m.N < 1 || m.Value < -1 || m.Value > 1 || m.Time < 0 {
		panic(errMalformed)
	}
	m.Time = min(m.Time, now())
	return m
}

func (n *Node) dropPending(peer, prefix string) {
	n.pending = filter(n.pending, func(p *pending) bool { return p.Peer != peer || !strings.HasPrefix(p.ID, prefix) })
}

func (n *Node) tellPlan(p *plan) {
	for _, f := range n.peers(p.Chat) {
		n.dropPending(f, p.ID+".v")
		n.sendPlan(p, f, false)
	}
}

// sendPlan: quiet is for someone who is catching up, so that a whole history is not announced as news.
func (n *Node) sendPlan(p *plan, to string, quiet bool) {
	group := n.groups.has(p.Chat)
	w := new(writer).str(pick(group, p.Chat, "")).flag(quiet).i32(p.Version).str(p.Owner).flag(p.Meeting).flag(p.Gone).i64(p.At).i64(p.Created).i32(p.Mins).str(p.Title).str(p.Notes)
	if group && n.admin(p.Chat) {
		w.i32(min(len(p.Marks), 64))
		k := 0
		for key, m := range p.Marks {
			if k++; k <= 64 {
				w.str(key).str(m.By)
				m.write(w)
			}
		}
	} else {
		w.i32(0)
	}
	n.sendReliable(to, fmt.Sprintf("%s.v%d", p.ID, p.Version), tPlan, w.b)
}

// relayPlans sends everything a group has planned, for someone who has just joined, or from a new admin.
func (n *Node) relayPlans(g *group, to string) {
	owed := map[string]bool{}
	for _, p := range n.pending {
		if p.Peer == to && strings.Contains(p.ID, ".v") {
			owed[planID(p.ID)] = true
		}
	}
	for _, p := range n.plans.all() {
		if p.Chat == g.ID && p.Version > 0 && !owed[p.ID] {
			n.sendPlan(p, to, true)
		}
	}
}

// dropTasks: once we are no longer an admin, tasks from us are refused.
func (n *Node) dropTasks(g *group) {
	n.pending = filter(n.pending, func(w *pending) bool {
		p := n.plans.get(planID(w.ID))
		return p == nil || p.Chat != g.ID || !strings.Contains(w.ID, ".v") || p.Meeting && p.Owner == n.fp
	})
}

// beats settles two changes that were made at the same moment.
func (p *plan) beats(old *plan) bool {
	if p.Version != old.Version || p.Gone != old.Gone {
		return p.Version > old.Version || p.Version == old.Version && p.Gone
	}
	all := func(p *plan) string { return fmt.Sprintf("%020d %06d %s\n%s", p.At, p.Mins, p.Title, p.Notes) }
	return all(p) > all(old)
}

func (n *Node) announce(news string) { n.announceNews(func() { n.events.plan(news) }) }

// acceptPlan returns whether to confirm it; without that it is sent again, for when the group's own news is still on its way.
func (n *Node) acceptPlan(from *contact, id string, r *reader) bool {
	if !planName.MatchString(id) {
		return true
	}
	gid := r.str(64)
	chat := gid
	if gid == "" {
		chat = from.FP
	}
	quiet := r.flag()
	p := &plan{ID: planID(id), Chat: chat, Version: r.i32(), Owner: r.str(64), Meeting: r.flag(), Gone: r.flag(), At: r.i64(), Created: r.i64(), Mins: r.i32(),
		Title: clip(strings.TrimSpace(r.str(1024)), 100), Notes: clip(r.str(4096), maxNotes), Marks: map[string]*mark{}}
	count := r.i32()
	if p.Version < 1 || p.Version > 1000000 || p.Title == "" || p.At < 0 || p.At > farFuture || p.Meeting && p.At == 0 || p.Mins < 0 || p.Mins > 24*60 || count < 0 || count > 64 {
		return true
	}
	if n.leftBehind(gid) {
		return true
	}
	if !n.permitted(from, gid) {
		return false
	}
	g := n.groups.get(gid)
	boss := g != nil && g.admin(from.FP)
	old := n.plans.get(p.ID)
	known := old != nil && old.Version > 0
	if old != nil && old.Chat != chat || known && old.Meeting != p.Meeting {
		return true
	}
	if known && !boss && old.Owner != from.FP {
		return g == nil // perhaps news of a new admin has yet to arrive
	}
	if !p.Meeting && g == nil {
		return true
	}
	if !boss && (!p.Meeting || p.Owner != from.FP) {
		return false
	}
	t := now()
	if old == nil {
		n.tidyPlans(t)
		if n.countPlans(chat) >= maxPlans {
			return true
		}
	}
	if known && old.Gone {
		return true
	}
	if old != nil {
		p.Marks = old.Marks
	}
	for range count {
		key, by := r.str(64), r.str(64)
		m := readMark(r, by)
		if fits := !p.Meeting && key == "" || p.Meeting && key == by && by != n.fp; boss && fits && by != "" && m.beats(p.Marks[key]) {
			p.Marks[key] = m
		}
	}
	if known && !p.beats(old) && !p.Gone {
		n.save()
		return true
	}
	moved := !known || old.At != p.At
	p.Told = t
	if known {
		p.Owner = old.Owner
		if !moved {
			p.Told = old.Told
		}
	}
	n.plans.set(p.ID, p)
	if !quiet && (!p.Gone || known) {
		var what, news string
		switch {
		case p.Gone:
			what, news = pick(p.Meeting, " cancelled the meeting: ", " deleted the task: "), pick(p.Meeting, "Meeting cancelled", "Task deleted")
		case !known:
			what, news = pick(p.Meeting, " called a meeting: ", " added a task: "), pick(p.Meeting, "New meeting", "New task")
		case moved:
			what, news = " changed the time of: ", pick(p.Meeting, "Meeting time changed", "Task deadline changed")
		default:
			what, news = " changed: ", pick(p.Meeting, "Meeting changed", "Task changed")
		}
		n.note(chat, n.title(from.FP)+what+p.Title)
		n.stir(chat, news)
	}
	n.save()
	return true
}

func (n *Node) acceptMark(from *contact, id string, r *reader) bool {
	if !planName.MatchString(id) {
		return true
	}
	gid := r.str(64)
	chat := gid
	if gid == "" {
		chat = from.FP
	}
	m := readMark(r, from.FP)
	if n.leftBehind(gid) {
		return true
	}
	if !n.permitted(from, gid) {
		return false
	}
	p := n.plans.get(planID(id))
	if p == nil { // the answer has overtaken the question
		if n.countPlans(chat) >= maxPlans {
			return true
		}
		// Kept under both keys until we know which kind it is; the other is never looked at.
		n.plans.set(planID(id), &plan{ID: planID(id), Chat: chat, Created: now(), Marks: map[string]*mark{"": m, from.FP: m}})
		n.save()
		return true
	}
	if p.Chat != chat || p.Gone {
		return true
	}
	keys := []string{pick(p.Meeting, from.FP, "")}
	if p.Version == 0 {
		keys = []string{"", from.FP}
	}
	for _, key := range keys {
		old, was := p.Marks[key], &mark{}
		if old != nil {
			was = old
		}
		if !m.beats(old) || m.N > was.N+10000 {
			continue
		}
		p.Marks[key] = m
		if p.Version == 0 || p.Meeting || was.Value == m.Value {
			continue
		}
		n.note(chat, n.title(from.FP)+pick(m.Value == 1, " finished: ", " reopened: ")+p.Title)
		n.stir(chat, pick(m.Value == 1, "A task was finished", "A task was reopened"))
	}
	n.save()
	return true
}

// stir counts and announces news in a chat, unless we have only been invited to it.
func (n *Node) stir(chat, news string) {
	if !n.invited(chat) {
		n.unread[chat]++
		n.announce(news)
	}
}

// tidyPlans drops what is long over. Deleted ones are remembered for a while, so that a late copy does not bring them back.
func (n *Node) tidyPlans(t int64) {
	for _, p := range n.plans.all() {
		keep := int64(3650)
		switch {
		case p.Version == 0:
			keep = 60
		case p.Gone:
			keep = 90
		case p.Meeting || p.doneBy() != "":
			keep = 365
		}
		if t-max(p.Created, p.At, p.doneAt()) > keep*day {
			n.plans.del(p.ID)
		}
	}
}

// warnings: a task a day before, an hour before and at its deadline; a meeting an hour and ten minutes before.
func (p *plan) warnings() []int64 {
	if p.Meeting {
		return []int64{hour, hour / 6}
	}
	return []int64{day, hour, 0}
}

func (n *Node) remindable(p *plan) bool {
	if p.Version == 0 || p.Gone || p.At == 0 || !n.active(p) {
		return false
	}
	if p.Meeting {
		return p.coming(n.fp) >= 0
	}
	return p.doneBy() == ""
}

func reminderText(p *plan, t int64) string {
	left := p.At - t
	switch {
	case p.Meeting && left < 60000:
		return "A meeting is starting"
	case p.Meeting:
		return "A meeting starts in " + span(left)
	case left <= 0:
		return "A task's deadline has passed"
	}
	return "A task is due in " + span(left)
}

// upcoming lists every reminder still to come, soonest first, for systems that must be told in advance.
func (n *Node) upcoming() (r []reminder) {
	t := now()
	for _, p := range n.plans.all() {
		if n.remindable(p) {
			for _, w := range p.warnings() {
				if at := p.At - w; at > max(p.Told, t) {
					r = append(r, reminder{at, reminderText(p, at)})
				}
			}
		}
	}
	slices.SortFunc(r, func(a, b reminder) int { return int(max(-1, min(1, a.At-b.At))) })
	return
}

type reminder struct {
	At   int64  `json:"at"`
	Text string `json:"text"`
}

// remind says what to remind the user of at this moment. Each is returned once.
func (n *Node) remind(t int64) (r []string) {
	touched := false
	for _, p := range n.plans.all() {
		if !n.remindable(p) {
			continue
		}
		due := false
		for _, w := range p.warnings() {
			due = due || p.At-w > p.Told && p.At-w <= t
		}
		if !due {
			continue
		}
		p.Told, touched = t, true
		if p.Meeting && p.At-t < -5*60000 {
			continue // we were off
		}
		r = append(r, reminderText(p, t))
	}
	if touched {
		n.save()
	}
	return
}

func span(ms int64) string {
	m := int64(max(1, math.Round(float64(ms)/60000)))
	switch {
	case m >= 23*60:
		return "a day"
	case m >= 90:
		return fmt.Sprintf("%d hours", int64(math.Round(float64(m)/60)))
	case m >= 55:
		return "an hour"
	case m == 1:
		return "a minute"
	}
	return fmt.Sprintf("%d minutes", m)
}
