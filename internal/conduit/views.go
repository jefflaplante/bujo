package conduit

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/jefflaplante/bujo/internal/model"
	"github.com/jefflaplante/bujo/internal/store"
)

// The views are the journal's pages as Conduit home tiles. Each is a scene
// in Conduit's surface vocabulary (docs/plugins.md, docs/rich-client.md):
// lists of bullets whose row actions name this plugin's own tools, so a tap,
// a swipe or a drag of a bullet is one `bujo conduit call` with no model
// turn. A marked row stays on its page with its glyph, as on paper.

func views() []View {
	return []View{
		{Name: "ritual", Title: "Reflection",
			Description: "The daily reflection: in the morning what today is for, in the evening a mark for every open task and a line about the day."},
		{Name: "today", Title: "Today",
			Description: "Today's log in the order it was written, with a line to log a new task, event or note."},
		{Name: "month", Title: "This month",
			Description: "The monthly log: theme, the days with events, and the month's task page."},
		{Name: "future", Title: "Future log",
			Description: "The months ahead and someday: pull an item into this month, push it out or strike it."},
		{Name: "migration", Title: "Monthly migration",
			Description: "Last month's tasks that still have no mark, one decision each. Empty once last month is settled."},
		{Name: "trackers", Title: "Trackers",
			Description: "One row of squares per tracker for the last 15 days; tap a square to fill it."},
		{Name: "collections", Title: "Collections",
			Description: "The index of collections and the open tasks on their pages."},
		{Name: "stale", Title: "Stale tasks",
			Description: "Open tasks that keep being put off, to finish, move, rewrite or let go."},
	}
}

// View draws the named view as a surface scene.
func (p *Plugin) View(name string) (*ViewResult, error) {
	if !p.Store.IsInitialized() {
		return &ViewResult{OK: false, Error: "bujo is not initialized: run `bujo init` first"}, nil
	}
	if err := p.Store.Ready(); err != nil {
		return &ViewResult{OK: false, Error: err.Error()}, nil
	}
	draw := map[string]func(*viewer) (string, map[string]any, error){
		"ritual": (*viewer).ritual, "today": (*viewer).today, "month": (*viewer).month,
		"future": (*viewer).future, "migration": (*viewer).migration, "trackers": (*viewer).trackers,
		"collections": (*viewer).collections, "stale": (*viewer).stale,
	}[name]
	if draw == nil {
		return nil, fmt.Errorf("unknown view %q", name)
	}
	v := &viewer{p: p, s: p.Store, now: p.now(), limit: 3}
	if cfg, err := p.Store.LoadConfig(); err == nil {
		v.limit = cfg.RewriteLimit()
		v.evening = cfg.Evening()
	}
	title, root, err := draw(v)
	if err != nil {
		return nil, err
	}
	return &ViewResult{OK: true, Title: title, Root: root}, nil
}

// viewer holds what one draw needs.
type viewer struct {
	p       *Plugin
	s       *store.Store
	now     time.Time
	limit   int    // migrations after which a task must be rewritten; 0 = never
	evening string // HH:MM the evening reflection starts
}

func (v *viewer) day() string    { return v.now.Format("2006-01-02") }
func (v *viewer) month0() string { return v.now.Format("2006-01") }

// monthAt is the first day of the month n months from this one.
func (v *viewer) monthAt(n int) time.Time {
	return time.Date(v.now.Year(), v.now.Month(), 1, 0, 0, 0, 0, v.now.Location()).AddDate(0, n, 0)
}

// ─── Glyphs ─────────────────────────────────────────────────────────────────

// Icon names of Conduit's list vocabulary; the client owns the artwork.
const (
	iconTask      = "bujo-task"
	iconDone      = "bujo-done"
	iconMigrated  = "bujo-migrated"
	iconScheduled = "bujo-scheduled"
	iconStruck    = "bujo-struck"
	iconEvent     = "bujo-event"
	iconNote      = "bujo-note"
)

var sigIcon = map[string]string{
	model.SigPriority:    "bujo-priority",
	model.SigInspiration: "bujo-inspiration",
	model.SigExplore:     "bujo-explore",
}

// glyph is the bullet an entry is drawn with. A struck event or note keeps
// its own bullet; the row is struck through.
func glyph(e model.Entry) string {
	switch e.Type {
	case model.TypeEvent:
		return iconEvent
	case model.TypeNote:
		return iconNote
	}
	switch e.Status {
	case model.StatusCompleted:
		return iconDone
	case model.StatusMigrated:
		return iconMigrated
	case model.StatusScheduled:
		return iconScheduled
	case model.StatusCancelled:
		return iconStruck
	}
	return iconTask
}

// ─── Actions ────────────────────────────────────────────────────────────────

// Action ids. Every one calls a tool of this plugin with the row's entry id.
const (
	actDone      = "done"
	actReopen    = "reopen"
	actTomorrow  = "tomorrow"
	actToday     = "today"     // migrate to today (from an earlier day or a collection)
	actMonth     = "month"     // migrate to this month's task page
	actLater     = "later"     // schedule into the future log: a menu of when
	actStrike    = "strike"    // cancel
	actRewrite   = "rewrite"   // migrate, written out again
	actTask      = "task"      // a note that turns out to be a task
	actPull      = "pull"      // future log or month page → today
	actPullMonth = "pullmonth" // future log → this month's task page
	actPush      = "push"      // future log: one month later
	actPriority  = "priority"
	actInspire   = "inspiration"
	actExplore   = "explore"
)

var refArgs = map[string]any{"id": "{{item.ref}}"}

func args(extra map[string]any) map[string]any {
	out := map[string]any{"id": "{{item.ref}}"}
	for k, val := range extra {
		out[k] = val
	}
	return out
}

func act(id, label, icon, tone, pending, tool string, a map[string]any) map[string]any {
	out := map[string]any{
		"id": id, "label": label, "icon": icon, "tone": tone, "effect": "keep",
		"plugin": map[string]any{"tool": tool, "args": a},
	}
	if pending != "" {
		out["pending_icon"] = pending
	}
	return out
}

// action builds the action with the given id. rewriteTo is where this
// list's rewrite sends the task ("tomorrow", "today" or "month").
func (v *viewer) action(id, rewriteTo string) map[string]any {
	switch id {
	case actDone:
		return act(id, "Done", iconDone, "ok", iconDone, "complete", refArgs)
	case actReopen:
		return act(id, "Reopen", iconTask, "neutral", iconTask, "reopen", refArgs)
	case actTomorrow:
		return act(id, "Tomorrow", iconMigrated, "info", iconMigrated, "migrate", args(map[string]any{"to": "tomorrow"}))
	case actToday:
		return act(id, "Today", iconMigrated, "info", iconMigrated, "migrate", args(map[string]any{"to": "today"}))
	case actMonth:
		return act(id, v.now.Format("January"), iconMigrated, "info", iconMigrated, "migrate", args(map[string]any{"to": "month"}))
	case actLater:
		a := act(id, "Later", iconScheduled, "accent", iconScheduled, "schedule", refArgs)
		opts := []any{
			map[string]any{"label": "Next week", "args": map[string]any{"date": v.now.AddDate(0, 0, 7).Format("2006-01-02")}},
		}
		for n := 1; n <= 3; n++ {
			m := v.monthAt(n)
			opts = append(opts, map[string]any{"label": m.Format("January"), "args": map[string]any{"month": m.Format("2006-01")}})
		}
		a["options"] = append(opts, map[string]any{"label": "Someday", "args": map[string]any{}})
		return a
	case actStrike:
		return act(id, "Strike", iconStruck, "muted", iconStruck, "cancel", refArgs)
	case actRewrite:
		a := act(id, "Rewrite", iconMigrated, "warn", iconMigrated, "migrate",
			args(map[string]any{"to": rewriteTo, "rewrite": "{{input.text}}"}))
		a["input"] = map[string]any{"placeholder": "Write the task out again to keep it"}
		return a
	case actTask:
		return act(id, "Make task", iconTask, "accent", iconTask, "edit", args(map[string]any{"type": "task"}))
	case actPull:
		return act(id, "Today", iconMigrated, "info", iconMigrated, "pull", args(map[string]any{"to": "today"}))
	case actPullMonth:
		return act(id, v.now.Format("January"), iconMigrated, "info", iconMigrated, "pull", args(map[string]any{"to": "month"}))
	case actPush:
		return act(id, "Push a month", iconScheduled, "accent", "", "schedule", args(map[string]any{"month": "+1"}))
	case actPriority, actInspire, actExplore:
		label := strings.ToUpper(id[:1]) + id[1:]
		return act(id, label, sigIcon[id], "neutral", "", "signify", args(map[string]any{"signifier": id}))
	}
	return nil
}

// ─── Lists ──────────────────────────────────────────────────────────────────

// mode is the kind of page a list shows: it decides what each row offers.
type mode int

const (
	modeDay        mode = iota // a day's log
	modeCarried                // open tasks from earlier days, in the morning
	modePull                   // future-log and month-page entries offered for today
	modeMonth                  // the month's task page
	modeFuture                 // the future log
	modeMigration              // last month's undecided tasks
	modeCollection             // a collection's page
	modeRead                   // shown, nothing offered
	modeReflection             // the lines about a day: struck or marked, nothing else
)

// offer is what one row offers.
type offer struct {
	leading, trailing []string
	tap               string
	menu              bool // the list's hold menu (signifiers) applies
}

// offers decides a row's gestures from its entry and the list's mode.
func (v *viewer) offers(e model.Entry, m mode, hops int) offer {
	if m == modeRead {
		return offer{}
	}
	resting := e.Status == model.StatusOpen || e.Status == model.StatusLogged
	if !resting {
		if e.Status == model.StatusCompleted || e.Status == model.StatusCancelled {
			o := offer{leading: []string{actReopen}}
			if e.Status == model.StatusCompleted {
				o.tap = actReopen
			}
			return o
		}
		return offer{} // migrated or scheduled: the open copy is elsewhere
	}
	if m == modeReflection {
		return offer{trailing: []string{actStrike}, menu: true}
	}
	if m == modeFuture {
		return offer{leading: []string{actPullMonth}, trailing: []string{actPush, actStrike}, menu: true}
	}
	if m == modePull {
		return offer{leading: []string{actPull}, trailing: []string{actStrike}, tap: actPull, menu: true}
	}
	switch e.Type {
	case model.TypeEvent:
		if m == modeDay {
			return offer{trailing: []string{actTomorrow, actStrike}, menu: true}
		}
		return offer{trailing: []string{actStrike}, menu: true}
	case model.TypeNote:
		return offer{trailing: []string{actTask, actStrike}, menu: true}
	}
	// An open task. One that has been moved too often must be rewritten to
	// move again.
	move := map[mode]string{modeDay: actTomorrow, modeCarried: actToday, modeMonth: actPull,
		modeMigration: actMonth, modeCollection: actToday}[m]
	if v.limit > 0 && hops >= v.limit && m != modeMonth {
		move = actRewrite
	}
	o := offer{leading: []string{actDone}, trailing: []string{move, actLater, actStrike}, tap: actDone, menu: true}
	if m == modeCarried && move == actToday {
		o.leading, o.trailing, o.tap = []string{actToday, actDone}, []string{actLater, actStrike}, actToday
	}
	return o
}

// list collects rows and the actions they use.
type list struct {
	v         *viewer
	id        string
	mode      mode
	empty     string
	maxRows   int
	rewriteTo string
	items     []any
	used      map[string]bool
	hasTask   bool
	compose   map[string]any
	copies    map[string]model.Entry
}

func (v *viewer) newList(id string, m mode, empty string, es []model.Entry) *list {
	l := &list{v: v, id: id, mode: m, empty: empty, maxRows: 12, used: map[string]bool{},
		rewriteTo: map[mode]string{modeCarried: "today", modeMigration: "month", modeCollection: "today"}[m]}
	if l.rewriteTo == "" {
		l.rewriteTo = "tomorrow"
	}
	l.copies = v.s.Copies(es)
	for _, e := range nest(es) {
		l.add(e.Entry, e.depth, "")
	}
	return l
}

// nested is an entry with its nesting depth.
type nested struct {
	model.Entry
	depth int
}

// nest orders entries so each follows its parent, keeping the logged order
// among siblings. An entry whose parent is not in the list is top level.
func nest(es []model.Entry) []nested {
	in := map[string]bool{}
	for _, e := range es {
		in[e.ID] = true
	}
	kids := map[string][]model.Entry{}
	var top []model.Entry
	for _, e := range es {
		if e.Parent != "" && in[e.Parent] && e.Parent != e.ID {
			kids[e.Parent] = append(kids[e.Parent], e)
		} else {
			top = append(top, e)
		}
	}
	var out []nested
	var walk func(e model.Entry, d int)
	walk = func(e model.Entry, d int) {
		out = append(out, nested{e, d})
		if d >= 8 {
			return
		}
		for _, k := range kids[e.ID] {
			walk(k, d+1)
		}
	}
	for _, e := range top {
		walk(e, 0)
	}
	return out
}

// add appends a row for e. subtitle, when given, replaces the tag line.
func (l *list) add(e model.Entry, depth int, subtitle string) map[string]any {
	v := l.v
	hops := v.s.Hops(e)
	it := map[string]any{"id": e.ID, "ref": e.ID, "title": clip(e.Text, 300), "icon": glyph(e)}
	if e.Status == model.StatusCancelled {
		it["struck"] = true
	}
	if e.Status != model.StatusOpen && e.Status != model.StatusLogged {
		it["tone"] = "muted"
	}
	if depth > 2 {
		depth = 2
	}
	if depth > 0 {
		it["indent"] = depth
	}
	var sigs []string
	for _, s := range model.Signifiers {
		if e.Has(s) {
			sigs = append(sigs, sigIcon[s])
		}
	}
	if len(sigs) > 0 {
		it["signifiers"] = sigs
	}
	if subtitle == "" {
		subtitle = tagLine(e.Tags)
	}
	if subtitle != "" {
		it["subtitle"] = subtitle
	}
	if c, ok := l.copies[e.ID]; ok {
		it["meta"] = "→ " + v.place(c)
	} else if e.Time != "" {
		it["meta"] = e.Time
	}
	if hops > 0 {
		it["badge"] = fmt.Sprintf("%d×", hops)
	}
	it["detail"] = v.detail(e, hops)
	o := v.offers(e, l.mode, hops)
	it["leading"], it["trailing"] = strsOrEmpty(o.leading), strsOrEmpty(o.trailing)
	if o.tap != "" {
		it["tap"] = o.tap
	}
	if !o.menu {
		it["menu"] = []string{}
	}
	for _, id := range append(append([]string{o.tap}, o.leading...), o.trailing...) {
		if id != "" {
			l.used[id] = true
		}
	}
	if e.Type == model.TypeTask && e.Status == model.StatusOpen && l.mode != modeRead {
		l.hasTask = true
	}
	l.items = append(l.items, it)
	return it
}

func strsOrEmpty(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// order is the order actions are declared in, and the order of the phase
// slider's stops: nearest decision first.
var order = []string{actDone, actReopen, actPull, actPullMonth, actToday, actTomorrow, actMonth, actRewrite,
	actLater, actPush, actTask, actStrike}

var signifierActions = []string{actPriority, actInspire, actExplore}

// node is the list as a scene node.
func (l *list) node() map[string]any {
	n := map[string]any{"type": "list", "id": l.id, "max_rows": l.maxRows}
	if l.empty != "" {
		n["empty"] = l.empty
	}
	items := l.items
	if items == nil {
		items = []any{}
	}
	n["items"] = items
	var actions []any
	var slider []string
	for _, id := range order {
		if !l.used[id] {
			continue
		}
		actions = append(actions, l.v.action(id, l.rewriteTo))
		// The slider is for an open task's marks. Reopen is an undo and
		// rewrite needs typing: neither is a stop.
		if l.hasTask && id != actReopen && id != actRewrite && id != actTask && id != actPush && len(slider) < 5 {
			slider = append(slider, id)
		}
	}
	if l.mode != modeRead && len(l.items) > 0 {
		for _, id := range signifierActions {
			actions = append(actions, l.v.action(id, ""))
		}
		n["menu"] = signifierActions
	}
	if len(actions) > 0 {
		n["actions"] = actions
	}
	if len(slider) > 1 {
		n["slider"] = slider
	}
	if l.compose != nil {
		n["compose"] = l.compose
	}
	return n
}

func composeLine(placeholder, tool string, a map[string]any) map[string]any {
	// Conduit refuses a placeholder over 80 characters.
	return map[string]any{"placeholder": clip(placeholder, 80), "plugin": map[string]any{"tool": tool, "args": a}}
}

// ─── Small nodes ────────────────────────────────────────────────────────────

func text(value, style string) map[string]any {
	return map[string]any{"type": "text", "value": value, "style": style}
}

func label(value string) map[string]any { return text(value, "label") }

func stack(children ...any) map[string]any {
	return map[string]any{"type": "stack", "axis": "v", "gap": 8, "children": children}
}

// button is an action node that calls one of this plugin's tools.
func button(id, lbl, tool string, a map[string]any) map[string]any {
	if a == nil {
		a = map[string]any{}
	}
	return map[string]any{"type": "action", "action_id": id, "label": lbl,
		"plugin": map[string]any{"tool": tool, "args": a}}
}

// ─── Text ───────────────────────────────────────────────────────────────────

func clip(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max-1]) + "…"
}

func tagLine(tags []string) string {
	if len(tags) == 0 {
		return ""
	}
	return "#" + strings.Join(tags, " #")
}

// shortDay is "Dec 16" for a YYYY-MM-DD day.
func shortDay(d string) string {
	t, err := time.Parse("2006-01-02", d)
	if err != nil {
		return d
	}
	return t.Format("Jan 2")
}

func monthName(m string) string {
	t, err := time.Parse("2006-01", m)
	if err != nil {
		return m
	}
	return t.Format("January")
}

// place says where an entry is, in a word or two: "Dec 16", "December",
// "Future · Mar", "Someday", a collection's name.
func (v *viewer) place(e model.Entry) string {
	switch e.Scope {
	case model.ScopeMonth:
		return monthName(e.Month)
	case model.ScopeFuture:
		switch {
		case e.Date != "":
			return shortDay(e.Date)
		case e.Month != "":
			t, _ := time.Parse("2006-01", e.Month)
			return t.Format("Jan")
		}
		return "someday"
	case model.ScopeCollection:
		if meta, err := v.s.Collection(e.Collection); err == nil {
			return meta.Name
		}
		return e.Collection
	}
	if e.Date == v.day() {
		return "today"
	}
	return shortDay(e.Date)
}

// detail is the row's opened text: the entry and its thread, as Markdown.
func (v *viewer) detail(e model.Entry, hops int) string {
	var b strings.Builder
	b.WriteString("**" + e.Text + "**\n\n")
	fmt.Fprintf(&b, "- %s, %s, on %s\n", e.Type, e.Status, v.place(e))
	if e.Time != "" {
		b.WriteString("- Time: " + e.Time + "\n")
	}
	for _, s := range model.Signifiers {
		if e.Has(s) {
			b.WriteString("- " + strings.ToUpper(s[:1]) + s[1:] + "\n")
		}
	}
	if len(e.Tags) > 0 {
		b.WriteString("- Tags: " + strings.Join(e.Tags, ", ") + "\n")
	}
	if hops > 0 {
		b.WriteString("- " + v.trail(e) + "\n")
	}
	b.WriteString("- Id: `" + e.ID + "`\n")
	return b.String()
}

// trail is "First logged Nov 22. Moved Nov 25, Dec 1." for a task that has
// been copied forward.
func (v *viewer) trail(e model.Entry) string {
	var moved []string
	cur := e
	for n := 0; cur.From != "" && n < 50; n++ {
		moved = append([]string{cur.Created.In(v.now.Location()).Format("Jan 2")}, moved...)
		prev, err := v.s.Get(cur.From)
		if err != nil {
			break
		}
		cur = *prev
	}
	out := "First logged " + cur.Created.In(v.now.Location()).Format("Jan 2") + "."
	if len(moved) > 0 {
		out += " Moved " + strings.Join(moved, ", ") + "."
	}
	return out
}

// daysOpen is how long ago the first copy of e's task was written.
func (v *viewer) daysOpen(e model.Entry) int {
	return int(v.now.Sub(v.s.First(e).Created).Hours() / 24)
}

func plural(n int, one, many string) string {
	if n == 1 {
		return fmt.Sprintf("%d %s", n, one)
	}
	return fmt.Sprintf("%d %s", n, many)
}

// counts tallies tasks by what became of them.
func counts(es []model.Entry) (open, done, moved, struck int) {
	for _, e := range es {
		if e.Type != model.TypeTask {
			continue
		}
		switch e.Status {
		case model.StatusOpen:
			open++
		case model.StatusCompleted:
			done++
		case model.StatusMigrated, model.StatusScheduled:
			moved++
		case model.StatusCancelled:
			struck++
		}
	}
	return
}

// ─── Today ──────────────────────────────────────────────────────────────────

func (v *viewer) dayEntries(day string) ([]model.Entry, error) {
	return v.s.List(store.Filter{From: day, To: day})
}

func (v *viewer) today() (string, map[string]any, error) {
	es, err := v.dayEntries(v.day())
	if err != nil {
		return "", nil, err
	}
	l := v.newList("bujo-today", modeDay, "Nothing logged today", es)
	l.maxRows = 20
	l.compose = composeLine("Log:  . task   o event   - note", "log", map[string]any{"text": "{{input.text}}"})
	open, done, _, _ := counts(es)
	title := v.now.Format("Mon Jan 2") + " · " + fmt.Sprintf("%d open", open)
	if done > 0 {
		title += fmt.Sprintf(" · %d done", done)
	}
	return title, l.node(), nil
}

// ─── Ritual ─────────────────────────────────────────────────────────────────

func (v *viewer) ritual() (string, map[string]any, error) {
	day := v.day()
	closed, err := v.s.Reviewed(model.ReviewDay, day)
	if err != nil {
		return "", nil, err
	}
	set, err := v.s.Reviewed(model.ReviewMorning, day)
	if err != nil {
		return "", nil, err
	}
	es, err := v.dayEntries(day)
	if err != nil {
		return "", nil, err
	}
	open, done, moved, struck := counts(es)
	isEvening := v.evening != "" && v.now.Format("15:04") >= v.evening
	switch {
	case closed != nil:
		line := fmt.Sprintf("Day closed · %d done", done)
		if moved > 0 {
			line += fmt.Sprintf(" · %d moved", moved)
		}
		if struck > 0 {
			line += fmt.Sprintf(" · %d struck", struck)
		}
		if open > 0 {
			line += fmt.Sprintf(" · %d left open", open)
		}
		return "Reflection", text(line, "caption"), nil
	case isEvening:
		return v.eveningScene(es, open)
	case set == nil:
		return v.morningScene(es)
	}
	line := fmt.Sprintf("Day is set · %d open · %d done. The evening reflection starts at %s.", open, done, v.evening)
	return "Reflection", text(line, "caption"), nil
}

func (v *viewer) morningScene(todays []model.Entry) (string, map[string]any, error) {
	day := v.day()
	kids := []any{text("Before the day starts: read yesterday, then choose what today is for.", "caption")}

	// Carried: open tasks left on earlier days. Nothing moved them here.
	from := v.now.AddDate(0, 0, -31).Format("2006-01-02")
	yesterday := v.now.AddDate(0, 0, -1).Format("2006-01-02")
	carried, err := v.s.List(store.Filter{From: from, To: yesterday, Type: model.TypeTask, Status: model.StatusOpen})
	if err != nil {
		return "", nil, err
	}
	if len(carried) > 0 {
		l := v.newList("bujo-ritual-carried", modeCarried, "", nil)
		for i := len(carried) - 1; i >= 0; i-- { // nearest day first
			l.add(carried[i], 0, "Open since "+shortDay(carried[i].Date))
		}
		kids = append(kids, label("Carried from earlier days"), l.node())
	}

	// Due from the future log: this month's items, and dated ones once
	// their day has come.
	fut, err := v.s.List(store.Filter{Scope: model.ScopeFuture})
	if err != nil {
		return "", nil, err
	}
	var due []model.Entry
	for _, e := range fut {
		resting := e.Status == model.StatusOpen || e.Status == model.StatusLogged
		if resting && e.Month != "" && e.Month <= v.month0() && (e.Date == "" || e.Date <= day) {
			due = append(due, e)
		}
	}
	if len(due) > 0 {
		l := v.newList("bujo-ritual-due", modePull, "", nil)
		for _, e := range due {
			l.add(e, 0, "Future log · "+v.place(e))
		}
		kids = append(kids, label("Due from the future log"), l.node())
	}

	// This month's task page: things for the month, not yet on a day.
	page, err := v.s.List(store.Filter{Scope: model.ScopeMonth, Month: v.month0(), Type: model.TypeTask, Status: model.StatusOpen})
	if err != nil {
		return "", nil, err
	}
	if len(page) > 0 {
		l := v.newList("bujo-ritual-month", modePull, "", nil)
		for _, e := range page {
			l.add(e, 0, "Monthly log")
		}
		l.maxRows = 8
		kids = append(kids, label("This month, not yet on a day"), l.node())
	}

	l := v.newList("bujo-ritual-today", modeDay, "Nothing on today yet", todays)
	l.compose = composeLine("Add to today", "log", map[string]any{"text": "{{input.text}}"})
	kids = append(kids, label("Today so far"), l.node(),
		button("day-set", "Day is set", "review_close", map[string]any{"kind": model.ReviewMorning}))
	return "Morning · " + v.now.Format("Mon Jan 2"), stack(kids...), nil
}

func (v *viewer) eveningScene(todays []model.Entry, open int) (string, map[string]any, error) {
	var tasks []model.Entry
	for _, e := range todays {
		if e.Type == model.TypeTask {
			tasks = append(tasks, e)
		}
	}
	decided := len(tasks) - open
	l := v.newList("bujo-ritual-evening", modeDay, "No tasks today", tasks)
	l.maxRows = 20
	// What has been written about the day, as the notes they are, over the
	// line the next one is typed into.
	var lines []model.Entry
	for _, e := range todays {
		if e.Type == model.TypeNote && containsStr(e.Tags, "reflection") && e.Status != model.StatusCancelled {
			lines = append(lines, e)
		}
	}
	r := v.newList("bujo-ritual-reflection", modeReflection, "", lines)
	for _, it := range r.items {
		delete(it.(map[string]any), "subtitle") // the tag says nothing here
	}
	r.compose = composeLine("One line about today", "reflect", map[string]any{"text": "{{input.text}}"})
	// A reflection is a note whatever it starts with.
	r.compose["icon"] = "bujo-note"
	kids := []any{
		text(fmt.Sprintf("%d of %d decided", decided, len(tasks)), "title"),
		text("Every open task gets a mark before the day closes. Nothing rolls over by itself.", "caption"),
		l.node(),
		r.node(),
	}
	if open == 0 {
		kids = append(kids, button("day-close", "Close the day", "review_close", map[string]any{"kind": model.ReviewDay}))
	} else {
		b := button("day-close", fmt.Sprintf("Close the day · %d left", open), "review_close",
			map[string]any{"kind": model.ReviewDay, "force": true})
		b["confirm"] = fmt.Sprintf("Close the day with %s still open? They stay on today's page.", plural(open, "task", "tasks"))
		kids = append(kids, b)
	}
	return "Evening · " + v.now.Format("Mon Jan 2"), stack(kids...), nil
}

func containsStr(xs []string, x string) bool {
	for _, s := range xs {
		if s == x {
			return true
		}
	}
	return false
}

// ─── Month ──────────────────────────────────────────────────────────────────

func (v *viewer) month() (string, map[string]any, error) {
	m := v.month0()
	var kids []any
	ml, err := v.s.GetMonth(m)
	if err != nil {
		return "", nil, err
	}
	if ml != nil {
		if ml.Theme != "" {
			kids = append(kids, text(ml.Theme, "title"))
		}
		if ml.Focus != "" {
			kids = append(kids, text("Focus: "+ml.Focus, "caption"))
		}
	}

	// The calendar page: the month's events from today on.
	first := v.monthAt(0)
	last := v.monthAt(1).AddDate(0, 0, -1)
	days, err := v.s.List(store.Filter{From: first.Format("2006-01-02"), To: last.Format("2006-01-02"), Type: model.TypeEvent})
	if err != nil {
		return "", nil, err
	}
	cal := v.newList("bujo-month-days", modeRead, "", nil)
	cal.maxRows = 8
	for _, e := range days {
		if e.Date < v.day() || e.Status == model.StatusCancelled {
			continue
		}
		it := cal.add(e, 0, "")
		when := shortDay(e.Date)
		if t, err := time.Parse("2006-01-02", e.Date); err == nil {
			when = t.Format("Mon 2")
		}
		if e.Time != "" {
			when += " · " + e.Time
		}
		it["meta"] = when
	}
	if len(cal.items) > 0 {
		kids = append(kids, label("Coming up"), cal.node())
	}

	page, err := v.s.List(store.Filter{Scope: model.ScopeMonth, Month: m})
	if err != nil {
		return "", nil, err
	}
	open, done, _, _ := counts(page)
	l := v.newList("bujo-month-tasks", modeMonth, "Nothing on this month's task page", page)
	l.maxRows = 20
	l.compose = composeLine("Add to "+v.now.Format("January"), "log", map[string]any{"text": "{{input.text}}", "scope": "month"})
	kids = append(kids, label(fmt.Sprintf("Task page · %d open · %d done", open, done)), l.node())

	if ml != nil && len(ml.Goals) > 0 {
		var b strings.Builder
		for _, g := range ml.Goals {
			b.WriteString("- " + g + "\n")
		}
		kids = append(kids, label("Goals"), map[string]any{"type": "markdown", "value": b.String()})
	}
	return v.now.Format("January 2006"), stack(kids...), nil
}

// ─── Future log ─────────────────────────────────────────────────────────────

func (v *viewer) future() (string, map[string]any, error) {
	all, err := v.s.List(store.Filter{Scope: model.ScopeFuture})
	if err != nil {
		return "", nil, err
	}
	// The months ahead that have something, then anything overdue, then
	// someday. A row that was pulled, finished or struck keeps its mark here
	// for the day it was decided, so the mark is seen to land and can be
	// taken back; after that it is history (bujo history, bujo stats). Someday
	// has no date to age out by, so without this its decided rows pile up.
	groups := map[string][]model.Entry{}
	var keys []string
	total := 0
	for _, e := range all {
		k := e.Month
		if k == "" {
			k = "someday"
		}
		if _, ok := groups[k]; !ok {
			keys = append(keys, k)
		}
		groups[k] = append(groups[k], e)
		if e.Status == model.StatusOpen || e.Status == model.StatusLogged {
			total++
		}
	}
	var kids []any
	shown := 0
	for _, k := range keys { // List sorts by month, undated last
		es := groups[k]
		live := false
		for _, e := range es {
			if e.Status == model.StatusOpen || e.Status == model.StatusLogged {
				live = true
			}
		}
		// A month that is over and fully decided is history.
		if !live && k != "someday" && k < v.month0() {
			continue
		}
		copies := v.s.Copies(es)
		kept := es[:0:0]
		for _, e := range es {
			if v.decidedBefore(e, copies) {
				continue
			}
			kept = append(kept, e)
		}
		if len(kept) == 0 {
			continue
		}
		es = kept
		if shown == 7 {
			break
		}
		shown++
		head := "Someday, no month"
		id := "bujo-future-someday"
		if k != "someday" {
			t, _ := time.Parse("2006-01", k)
			head = strings.ToUpper(t.Format("Jan"))
			if t.Year() != v.now.Year() {
				head += " " + t.Format("2006")
			}
			id = "bujo-future-" + k
		}
		l := v.newList(id, modeFuture, "", nil)
		l.maxRows = 8
		l.copies = copies
		for _, e := range es {
			it := l.add(e, 0, "")
			if _, moved := l.copies[e.ID]; !moved && e.Date != "" {
				if t, err := time.Parse("2006-01-02", e.Date); err == nil {
					it["meta"] = t.Format("2")
				}
			}
		}
		kids = append(kids, label(head), l.node())
	}
	add := v.newList("bujo-future-add", modeRead, "Nothing in the future log", nil)
	add.compose = composeLine("Someday…", "future_add", map[string]any{"text": "{{input.text}}"})
	if len(kids) > 0 {
		add.empty = ""
	}
	kids = append(kids, add.node())
	return fmt.Sprintf("Future log · %d", total), stack(kids...), nil
}

// decidedBefore reports whether e got its final mark on an earlier day than
// today: finished or struck then, or moved to a copy written then. A moved
// row whose copy cannot be found has no day to go by and counts as earlier.
func (v *viewer) decidedBefore(e model.Entry, copies map[string]model.Entry) bool {
	var at time.Time
	switch e.Status {
	case model.StatusCompleted:
		if e.Completed != nil {
			at = *e.Completed
		}
	case model.StatusCancelled:
		if e.Cancelled != nil {
			at = *e.Cancelled
		}
	case model.StatusMigrated, model.StatusScheduled:
		if c, ok := copies[e.ID]; ok {
			at = c.Created
		}
	default:
		return false
	}
	return at.IsZero() || at.In(v.now.Location()).Format("2006-01-02") < v.day()
}

// ─── Monthly migration ──────────────────────────────────────────────────────

func (v *viewer) migration() (string, map[string]any, error) {
	last := v.monthAt(-1)
	st, err := v.s.Review(model.ReviewMonth, last.Format("2006-01"))
	if err != nil {
		return "", nil, err
	}
	if len(st.Undecided) == 0 {
		line := last.Format("January") + " is settled: every task has its mark."
		if st.Total == 0 {
			line = "Nothing to migrate from " + last.Format("January") + "."
		}
		return "Monthly migration", text(line, "caption"), nil
	}
	l := v.newList("bujo-migration", modeMigration, "", nil)
	l.maxRows = 20
	for _, e := range st.Undecided {
		hops := v.s.Hops(e)
		sub := fmt.Sprintf("Open %s", plural(v.daysOpen(e), "day", "days"))
		if hops > 0 {
			sub += fmt.Sprintf(" · migrated %d×", hops)
		}
		if v.limit > 0 && hops >= v.limit {
			sub += " · rewrite to keep it"
		}
		l.add(e, 0, sub)
	}
	title := fmt.Sprintf("%s → %s · %d of %d", last.Format("Jan"), v.now.Format("Jan"), st.Decided, st.Total)
	return title, stack(
		text("Is it still worth your time? Each task gets one decision: did it, "+v.now.Format("January")+", later, or let go.", "caption"),
		l.node(),
	), nil
}

// ─── Trackers ───────────────────────────────────────────────────────────────

const trackerDays = 15

// newTrackerLine is the list under the trackers: a line to type a new
// tracker's name into.
func newTrackerLine() map[string]any {
	return map[string]any{"type": "list", "id": "bujo-trackers-new", "items": []any{},
		"compose": composeLine("New tracker", "collection_create",
			map[string]any{"name": "{{input.text}}", "kind": model.KindTracker})}
}

func (v *viewer) trackers() (string, map[string]any, error) {
	idx, err := v.s.Collections()
	if err != nil {
		return "", nil, err
	}
	var kids []any
	n := 0
	for _, c := range idx.Collections {
		if c.Kind != model.KindTracker {
			continue
		}
		if n == 8 {
			break
		}
		n++
		marked, err := v.s.TrackerDays(c.Slug)
		if err != nil {
			return "", nil, err
		}
		var squares []any
		for i := trackerDays - 1; i >= 0; i-- {
			d := v.now.AddDate(0, 0, -i)
			day := d.Format("2006-01-02")
			sq := button("trk."+c.Slug+"."+day, d.Format("2"), "track",
				map[string]any{"tracker": c.Name, "date": day, "on": !marked[day]})
			sq["style"] = "square"
			if marked[day] {
				sq["on"] = true
			}
			if i == 0 {
				sq["tone"] = "accent"
			}
			squares = append(squares, sq)
		}
		kids = append(kids, label(c.Name),
			map[string]any{"type": "stack", "axis": "h", "gap": 4, "children": squares})
	}
	if n == 0 {
		return "Trackers", stack(
			text("No trackers yet. A tracker is a habit with one square per day: type its name below, then tap a day to fill it.", "caption"),
			newTrackerLine()), nil
	}
	kids = append(kids, newTrackerLine())
	return fmt.Sprintf("Trackers · last %d days", trackerDays), stack(kids...), nil
}

// ─── Collections ────────────────────────────────────────────────────────────

// Bounds on what the collections tile shows.
const (
	detailRecords   = 30  // records in a records collection's opened detail
	detailRecordLen = 400 // characters of one record there
	detailMarkDays  = 60  // days a tracker's detail counts back
	colPages        = 8   // collections drawn with their own add line
	colRecordRows   = 3   // newest records drawn under a records collection
)

// collections is the index of every collection, then a section for each
// bullets and records collection with a line to add to it: its open
// entries (or its newest records) above the line. Only the agreed list
// vocabulary is used, so a client from before these sections works.
func (v *viewer) collections() (string, map[string]any, error) {
	idx, err := v.s.Collections()
	if err != nil {
		return "", nil, err
	}
	index := map[string]any{"type": "list", "id": "bujo-collections", "empty": "No collections yet", "max_rows": 12,
		"compose": composeLine("New collection: a name; records: or tracker: before it for those", "collection_create",
			map[string]any{"line": "{{input.text}}"})}
	var rows, pages []any
	for _, c := range idx.Collections {
		row := map[string]any{"id": c.Slug, "ref": c.Slug, "title": c.Name, "meta": c.Kind, "icon": "folder",
			"leading": []string{}, "trailing": []string{}, "menu": []string{}}
		if c.Description != "" {
			row["subtitle"] = clip(c.Description, 200)
		}
		page := len(pages) < 2*colPages
		switch c.Kind {
		case model.KindBullets:
			es, err := v.s.List(store.Filter{Scope: model.ScopeCollection, Collection: c.Name})
			if err != nil {
				return "", nil, err
			}
			row["badge"] = fmt.Sprintf("%d", len(es))
			row["detail"] = "**" + c.Name + "**\n\n" + p2md(v.p, es)
			if page {
				var open []model.Entry
				for _, e := range es {
					if e.Status == model.StatusOpen || e.Status == model.StatusLogged {
						open = append(open, e)
					}
				}
				l := v.newList("bujo-col-"+c.Slug, modeCollection, "", open)
				l.maxRows = 5
				l.compose = composeLine("Add to "+c.Name, "log", map[string]any{"text": "{{input.text}}", "collection": c.Name})
				pages = append(pages, label(c.Name), l.node())
			}
		case model.KindRecords:
			p, err := v.s.CollectionPage(&c)
			if err != nil {
				return "", nil, err
			}
			row["badge"] = fmt.Sprintf("%d", len(p.Records))
			row["detail"] = "**" + c.Name + "**\n\n" + records2md(p.Records)
			if page {
				pages = append(pages, label(c.Name), recordsList(c, p.Records))
			}
		case model.KindTracker:
			days, err := v.s.TrackerDays(c.Slug)
			if err != nil {
				return "", nil, err
			}
			row["badge"] = fmt.Sprintf("%d", len(days))
			row["detail"] = "**" + c.Name + "**\n\n" + v.marks2md(days)
		}
		rows = append(rows, row)
	}
	if rows == nil {
		rows = []any{}
	}
	index["items"] = rows
	return fmt.Sprintf("Collections · %d", len(rows)), stack(append([]any{index}, pages...)...), nil
}

// recordsList is a records collection's newest records, read only, with a
// line to type a new one into.
func recordsList(c model.CollectionMeta, recs []map[string]any) map[string]any {
	items := []any{}
	for i := len(recs) - 1; i >= 0 && len(items) < colRecordRows; i-- {
		line := recordLine(recs[i])
		items = append(items, map[string]any{"id": fmt.Sprintf("r%d", i), "title": clip(line, 120), "icon": iconNote,
			"detail": "- " + clip(recordMD(recs[i]), detailRecordLen), "leading": []string{}, "trailing": []string{}, "menu": []string{}})
	}
	n := map[string]any{"type": "list", "id": "bujo-rec-" + c.Slug, "max_rows": colRecordRows,
		"empty": "No records yet", "items": items,
		"compose": composeLine("Add to "+c.Name+": key: value; key: value", "collection_add",
			map[string]any{"name": c.Name, "line": "{{input.text}}"})}
	if len(recs) > colRecordRows {
		n["max_rows"] = colRecordRows
	}
	return n
}

// recordKeys is a record's field names, sorted, with text first.
func recordKeysOf(r map[string]any) []string {
	keys := make([]string, 0, len(r))
	for k := range r {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(a, b int) bool {
		if (keys[a] == "text") != (keys[b] == "text") {
			return keys[a] == "text"
		}
		return keys[a] < keys[b]
	})
	return keys
}

// recordLine is a record as plain text: key: value; key: value.
func recordLine(r map[string]any) string {
	var parts []string
	for _, k := range recordKeysOf(r) {
		val := strings.Join(strings.Fields(recordValue(r[k])), " ")
		if k == "text" && len(r) == 1 {
			return val
		}
		parts = append(parts, k+": "+val)
	}
	return strings.Join(parts, "; ")
}

// recordMD is a record as Markdown: **key**: value · **key**: value.
func recordMD(r map[string]any) string {
	var parts []string
	for _, k := range recordKeysOf(r) {
		parts = append(parts, "**"+mdEscape(k)+"**: "+mdEscape(recordValue(r[k])))
	}
	return strings.Join(parts, " · ")
}

// p2md is a collection's page as a Markdown checklist.
func p2md(_ *Plugin, es []model.Entry) string {
	if len(es) == 0 {
		return "_Nothing on this page yet. Type the first line under the collection below._"
	}
	var b strings.Builder
	for _, e := range es {
		b.WriteString("- " + Bullet(e) + " " + e.Text + "\n")
	}
	return b.String()
}

// records2md is a records collection as Markdown, one record a line, its
// fields as **key**: value in the order of their names. The newest come
// first, at most detailRecords of them, each clipped.
func records2md(recs []map[string]any) string {
	if len(recs) == 0 {
		return "_No records yet. Type one under the collection below: key: value; key: value, or plain text._"
	}
	var b strings.Builder
	n := 0
	for i := len(recs) - 1; i >= 0 && n < detailRecords; i-- {
		n++
		b.WriteString("- " + clip(recordMD(recs[i]), detailRecordLen) + "\n")
	}
	if len(recs) > n {
		fmt.Fprintf(&b, "\n_%d older records not shown._\n", len(recs)-n)
	}
	return b.String()
}

// recordValue is a record's value as one line of text.
func recordValue(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case nil:
		return ""
	case bool, float64:
		return fmt.Sprint(x)
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprint(v)
	}
	return string(raw)
}

// mdEscape keeps a value's characters from being read as Markdown.
func mdEscape(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	return strings.NewReplacer("\\", "\\\\", "*", "\\*", "_", "\\_", "`", "\\`", "[", "\\[", "]", "\\]", "#", "\\#", "<", "\\<").Replace(s)
}

// marks2md says how a tracker has gone: the count over the last
// detailMarkDays, then the marked days by month, newest month first.
func (v *viewer) marks2md(days map[string]bool) string {
	if len(days) == 0 {
		return "_Not marked yet. Fill a day on the Trackers tile._"
	}
	from := v.now.AddDate(0, 0, -(detailMarkDays - 1)).Format("2006-01-02")
	recent := 0
	byMonth := map[string][]string{}
	for d := range days {
		if d >= from && d <= v.day() {
			recent++
		}
		byMonth[d[:7]] = append(byMonth[d[:7]], d)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Marked on %d of the last %d days, %s in all.\n\n", recent, detailMarkDays, plural(len(days), "day", "days"))
	months := make([]string, 0, len(byMonth))
	for m := range byMonth {
		months = append(months, m)
	}
	sort.Sort(sort.Reverse(sort.StringSlice(months)))
	for i, m := range months {
		if i == 6 {
			fmt.Fprintf(&b, "\n_%d earlier months not shown._\n", len(months)-i)
			break
		}
		ds := byMonth[m]
		sort.Strings(ds)
		nums := make([]string, len(ds))
		for k, d := range ds {
			nums[k] = strings.TrimLeft(d[8:], "0")
		}
		t, _ := time.Parse("2006-01", m)
		b.WriteString("- **" + t.Format("Jan 2006") + "**: " + strings.Join(nums, " ") + "\n")
	}
	return b.String()
}

// ─── Stale ──────────────────────────────────────────────────────────────────

func (v *viewer) stale() (string, map[string]any, error) {
	d, m := v.p.staleThresholds(nil, nil)
	tasks, err := v.s.Stale(d, m)
	if err != nil {
		return "", nil, err
	}
	l := v.newList("bujo-stale", modeDay, "Nothing is being put off", nil)
	for _, t := range tasks {
		l.add(t.Entry, 0, fmt.Sprintf("Open %s · on %s", plural(t.DaysOpen, "day", "days"), v.place(t.Entry)))
	}
	title := "Stale"
	if len(tasks) > 0 {
		title = fmt.Sprintf("Stale · %d to face", len(tasks))
	}
	return title, l.node(), nil
}
