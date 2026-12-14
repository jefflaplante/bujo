package conduit

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/jefflaplante/bujo/internal/model"
	"github.com/jefflaplante/bujo/internal/store"
)

// Views a daily-log change can affect.
var dailyViews = []string{"today", "stale"}

// Plugin serves the protocol over one bujo data directory.
type Plugin struct {
	Store   *store.Store
	Version string
	// Now returns the current time; nil means time.Now. Dates such as
	// "today" are taken in the journal's configured time zone.
	Now func() time.Time
}

// handler runs one tool. args is the raw JSON object of the call.
type handler func(p *Plugin, args json.RawMessage) (*CallResult, error)

type toolDef struct {
	Tool
	run handler
}

// errArgs marks a caller mistake, reported as a tool-level failure.
type errArgs struct{ msg string }

func (e errArgs) Error() string { return e.msg }

func argErr(format string, a ...any) error { return errArgs{fmt.Sprintf(format, a...)} }

// Manifest returns the plugin's manifest.
func (p *Plugin) Manifest() Manifest {
	m := Manifest{
		Protocol:    ProtocolVersion,
		Name:        "bujo",
		Version:     p.Version,
		Description: "Bullet journal: daily tasks, events and notes, the future log, monthly goals and collections.",
		Guide:       guide,
	}
	for _, d := range tools() {
		m.Tools = append(m.Tools, d.Tool)
	}
	m.Views = views()
	return m
}

// Call runs the named tool. A returned error is a protocol failure; a
// tool-level failure is a CallResult with OK false.
func (p *Plugin) Call(name string, args json.RawMessage) (*CallResult, error) {
	for _, d := range tools() {
		if d.Name != name {
			continue
		}
		if !p.Store.IsInitialized() {
			return &CallResult{OK: false, Error: "bujo is not initialized: run `bujo init` first"}, nil
		}
		res, err := d.run(p, args)
		if err != nil {
			return &CallResult{OK: false, Error: err.Error()}, nil
		}
		res.OK = true
		if d.Effect == "write" && res.Changed == nil {
			res.Changed = d.Changes
		}
		return res, nil
	}
	return nil, fmt.Errorf("unknown tool %q", name)
}

// decode reads a call's args strictly: unknown fields are refused, so a
// misspelled argument is reported rather than silently ignored.
func decode(raw json.RawMessage, v any) error {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || string(raw) == "null" {
		raw = []byte("{}")
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return argErr("invalid arguments: %v", err)
	}
	return nil
}

// location is the journal's time zone (config.json "timezone"), else local.
func (p *Plugin) location() *time.Location {
	if cfg, err := p.Store.LoadConfig(); err == nil && cfg.Timezone != "" {
		if loc, err := time.LoadLocation(cfg.Timezone); err == nil {
			return loc
		}
	}
	return time.Local
}

func (p *Plugin) now() time.Time {
	now := time.Now
	if p.Now != nil {
		now = p.Now
	}
	return now().In(p.location())
}

func (p *Plugin) today() string { return p.now().Format("2006-01-02") }

// resolveDate accepts today, tomorrow, yesterday or YYYY-MM-DD; "" is def.
func (p *Plugin) resolveDate(s, def string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "":
		return def, nil
	case "today":
		return p.today(), nil
	case "tomorrow":
		return p.now().AddDate(0, 0, 1).Format("2006-01-02"), nil
	case "yesterday":
		return p.now().AddDate(0, 0, -1).Format("2006-01-02"), nil
	}
	if _, err := time.Parse("2006-01-02", s); err != nil {
		return "", argErr("date %q: use YYYY-MM-DD, today, tomorrow or yesterday", s)
	}
	return s, nil
}

func validMonth(s string) error {
	if _, err := time.Parse("2006-01", s); err != nil {
		return argErr("month %q: use YYYY-MM", s)
	}
	return nil
}

func cleanTags(tags []string) []string {
	var out []string
	for _, t := range tags {
		if t = strings.TrimSpace(t); t != "" {
			out = append(out, t)
		}
	}
	return out
}

func required(name, v string) error {
	if strings.TrimSpace(v) == "" {
		return argErr("%s is required", name)
	}
	return nil
}

// ─── Schemas ────────────────────────────────────────────────────────────────

func obj(props map[string]any, req ...string) map[string]any {
	s := map[string]any{"type": "object", "properties": props, "additionalProperties": false}
	if len(req) > 0 {
		s["required"] = req
	}
	return s
}

func str(desc string) map[string]any { return map[string]any{"type": "string", "description": desc} }

func enum(desc string, vals ...string) map[string]any {
	return map[string]any{"type": "string", "description": desc, "enum": vals}
}

func boolean(desc string) map[string]any {
	return map[string]any{"type": "boolean", "description": desc}
}

func integer(desc string) map[string]any {
	return map[string]any{"type": "integer", "description": desc, "minimum": 0}
}

func strs(desc string) map[string]any {
	return map[string]any{"type": "array", "description": desc, "items": map[string]any{"type": "string"}}
}

var idArg = str("Entry id, or a unique prefix of it (as shown in list output)")

// ─── Tools ──────────────────────────────────────────────────────────────────

func tools() []toolDef {
	return []toolDef{
		{Tool{Name: "add", Effect: "write", Changes: dailyViews,
			Description: "Add a task, event or note to the daily log.",
			InputSchema: obj(map[string]any{
				"text":     str("What to write"),
				"type":     enum("Entry type (default task)", "task", "event", "note"),
				"date":     str("Day: YYYY-MM-DD, today, tomorrow or yesterday (default today)"),
				"time":     str("HH:MM, mainly for events"),
				"priority": boolean("Mark as priority"),
				"tags":     strs("Tags"),
			}, "text")}, toolAdd},
		{Tool{Name: "list", Effect: "read",
			Description: "List daily log entries for a day or a date range, optionally filtered.",
			InputSchema: obj(map[string]any{
				"date":   str("Day: YYYY-MM-DD, today, tomorrow, yesterday or week (default today). Ignored when from/to are given"),
				"from":   str("Range start, YYYY-MM-DD"),
				"to":     str("Range end, YYYY-MM-DD"),
				"status": enum("Only entries with this status", "open", "completed", "cancelled", "migrated_to_future", "logged"),
				"type":   enum("Only entries of this type", "task", "event", "note"),
				"tag":    str("Only entries with this tag"),
			})}, toolList},
		{Tool{Name: "complete", Effect: "write", Changes: dailyViews,
			Description: "Mark an open task done.",
			InputSchema: obj(map[string]any{"id": idArg}, "id")}, toolComplete},
		{Tool{Name: "cancel", Effect: "write", Changes: dailyViews,
			Description: "Cancel an open task (it no longer needs doing).",
			InputSchema: obj(map[string]any{"id": idArg}, "id")}, toolCancel},
		{Tool{Name: "migrate", Effect: "write", Changes: dailyViews,
			Description: "Move an open task to another day (default tomorrow), or to the future log with future true.",
			InputSchema: obj(map[string]any{
				"id":       idArg,
				"to":       str("Target day: YYYY-MM-DD, today or tomorrow (default tomorrow)"),
				"future":   boolean("Move to the future log instead of another day"),
				"month":    str("Future log target month, YYYY-MM"),
				"category": str("Future log category"),
			}, "id")}, toolMigrate},
		{Tool{Name: "search", Effect: "read",
			Description: "Search entries by text (case-insensitive substring) in the daily log, the future log or both.",
			InputSchema: obj(map[string]any{
				"query": str("Text to find"),
				"scope": enum("Where to look (default all)", "all", "daily", "future"),
			}, "query")}, toolSearch},
		{Tool{Name: "stale", Effect: "read",
			Description: "Open tasks that keep being put off: open for many days or migrated many times.",
			InputSchema: obj(map[string]any{
				"days":       integer("Days open (default from bujo config)"),
				"migrations": integer("Times migrated (default from bujo config)"),
			})}, toolStale},
		{Tool{Name: "future_list", Effect: "read",
			Description: "List the future log: items planned for later months.",
			InputSchema: obj(map[string]any{
				"month":  str("Only this month, YYYY-MM"),
				"status": enum("Only this status (default open)", "open", "completed", "cancelled", "all"),
			})}, toolFutureList},
		{Tool{Name: "future_add", Effect: "write",
			Description: "Add an item to the future log.",
			InputSchema: obj(map[string]any{
				"text":     str("What to write"),
				"month":    str("Target month, YYYY-MM"),
				"date":     str("Target day, YYYY-MM-DD"),
				"category": str("Category"),
				"priority": boolean("Mark as priority"),
				"tags":     strs("Tags"),
			}, "text")}, toolFutureAdd},
		{Tool{Name: "future_complete", Effect: "write",
			Description: "Mark a future log item done.",
			InputSchema: obj(map[string]any{"id": idArg}, "id")}, toolFutureComplete},
		{Tool{Name: "monthly_show", Effect: "read",
			Description: "Show a month's theme, goals, focus and reflection.",
			InputSchema: obj(map[string]any{"month": str("YYYY-MM (default this month)")})}, toolMonthlyShow},
		{Tool{Name: "monthly_set", Effect: "write",
			Description: "Set a month's theme, goals, focus or reflection. Only the fields given change; goals replaces the whole list.",
			InputSchema: obj(map[string]any{
				"month":      str("YYYY-MM (default this month)"),
				"theme":      str("Theme"),
				"goals":      strs("Goals (replaces the list)"),
				"focus":      str("Focus"),
				"reflection": str("End-of-month reflection"),
			})}, toolMonthlySet},
		{Tool{Name: "collection_show", Effect: "read",
			Description: "Without name: list collections. With name: show that collection's entries.",
			InputSchema: obj(map[string]any{"name": str("Collection name")})}, toolCollectionShow},
		{Tool{Name: "collection_add", Effect: "write",
			Description: "Add an entry (a JSON object of fields) to an existing collection.",
			InputSchema: obj(map[string]any{
				"name":  str("Collection name"),
				"entry": map[string]any{"type": "object", "description": "The entry's fields"},
			}, "name", "entry")}, toolCollectionAdd},
	}
}

const guide = `bujo is the owner's bullet journal. Use the bujo_* tools for anything about their tasks, to-dos, plans, events, notes or monthly goals; never read or edit the journal's files directly.

- Daily log: tasks (open → completed, cancelled, or migrated), events (with a time) and notes, each on a day.
- An open task that is not done today is migrated to another day (bujo_migrate), or to the future log (future: true) when it belongs to a later month. bujo_stale finds tasks being put off; suggest finishing, cancelling or scheduling them.
- Ids: every entry has an 8-character id; a unique prefix works. Get ids from bujo_list or bujo_search before changing an entry; never guess one.
- Dates take YYYY-MM-DD or today/tomorrow/yesterday, in the journal's own time zone.
- Show entries to the user as a short checklist, not raw JSON.`

// ─── Handlers ───────────────────────────────────────────────────────────────

func toolAdd(p *Plugin, raw json.RawMessage) (*CallResult, error) {
	var a struct {
		Text     string   `json:"text"`
		Type     string   `json:"type"`
		Date     string   `json:"date"`
		Time     string   `json:"time"`
		Priority bool     `json:"priority"`
		Tags     []string `json:"tags"`
	}
	if err := decode(raw, &a); err != nil {
		return nil, err
	}
	if err := required("text", a.Text); err != nil {
		return nil, err
	}
	t := model.EntryType(a.Type)
	switch t {
	case "":
		t = model.TypeTask
	case model.TypeTask, model.TypeEvent, model.TypeNote:
	default:
		return nil, argErr("type must be task, event or note")
	}
	date, err := p.resolveDate(a.Date, p.today())
	if err != nil {
		return nil, err
	}
	if a.Time != "" {
		if _, err := time.Parse("15:04", a.Time); err != nil {
			return nil, argErr("time %q: use HH:MM", a.Time)
		}
	}
	e, err := p.Store.AddEntry(t, strings.TrimSpace(a.Text), date, a.Time, a.Priority, cleanTags(a.Tags))
	if err != nil {
		return nil, err
	}
	return &CallResult{Content: "Added:\n" + entryLine(*e, true), Data: e}, nil
}

func toolList(p *Plugin, raw json.RawMessage) (*CallResult, error) {
	var a struct {
		Date, From, To, Status, Type, Tag string
	}
	if err := decode(raw, &a); err != nil {
		return nil, err
	}
	from, to, err := p.listRange(a.Date, a.From, a.To)
	if err != nil {
		return nil, err
	}
	entries, err := p.Store.ListEntries(from, to, model.EntryStatus(a.Status), model.EntryType(a.Type), a.Tag)
	if err != nil {
		return nil, err
	}
	sortEntries(entries)
	label := from
	if to != from {
		label = from + " → " + to
	}
	return &CallResult{Content: entriesMarkdown(label, entries, from != to), Data: nonNil(entries)}, nil
}

func (p *Plugin) listRange(date, from, to string) (string, string, error) {
	if from != "" || to != "" {
		f, err := p.resolveDate(from, p.today())
		if err != nil {
			return "", "", err
		}
		t, err := p.resolveDate(to, f)
		if err != nil {
			return "", "", err
		}
		if t < f {
			return "", "", argErr("to (%s) is before from (%s)", t, f)
		}
		return f, t, nil
	}
	if strings.EqualFold(date, "week") {
		now := p.now()
		wd := int(now.Weekday())
		if wd == 0 {
			wd = 7
		}
		mon := now.AddDate(0, 0, 1-wd)
		return mon.Format("2006-01-02"), mon.AddDate(0, 0, 6).Format("2006-01-02"), nil
	}
	d, err := p.resolveDate(date, p.today())
	return d, d, err
}

func toolComplete(p *Plugin, raw json.RawMessage) (*CallResult, error) {
	var a struct{ ID string }
	if err := decode(raw, &a); err != nil {
		return nil, err
	}
	if err := required("id", a.ID); err != nil {
		return nil, err
	}
	e, err := p.Store.CompleteEntry(a.ID)
	if err != nil {
		return nil, err
	}
	return &CallResult{Content: "Completed:\n" + entryLine(*e, true), Data: e}, nil
}

func toolCancel(p *Plugin, raw json.RawMessage) (*CallResult, error) {
	var a struct{ ID string }
	if err := decode(raw, &a); err != nil {
		return nil, err
	}
	if err := required("id", a.ID); err != nil {
		return nil, err
	}
	e, err := p.Store.CancelEntry(a.ID)
	if err != nil {
		return nil, err
	}
	return &CallResult{Content: "Cancelled:\n" + entryLine(*e, true), Data: e}, nil
}

func toolMigrate(p *Plugin, raw json.RawMessage) (*CallResult, error) {
	var a struct {
		ID       string `json:"id"`
		To       string `json:"to"`
		Future   bool   `json:"future"`
		Month    string `json:"month"`
		Category string `json:"category"`
	}
	if err := decode(raw, &a); err != nil {
		return nil, err
	}
	if err := required("id", a.ID); err != nil {
		return nil, err
	}
	if a.Future {
		if a.To != "" {
			return nil, argErr("give either to or future, not both")
		}
		if a.Month != "" {
			if err := validMonth(a.Month); err != nil {
				return nil, err
			}
		}
		fe, err := p.Store.MigrateToFuture(a.ID, a.Month, "", a.Category)
		if err != nil {
			return nil, err
		}
		return &CallResult{Content: "Moved to the future log:\n" + futureLine(*fe), Data: fe}, nil
	}
	if a.Month != "" || a.Category != "" {
		return nil, argErr("month and category apply only with future true")
	}
	to, err := p.resolveDate(a.To, p.now().AddDate(0, 0, 1).Format("2006-01-02"))
	if err != nil {
		return nil, err
	}
	e, err := p.Store.MigrateEntry(a.ID, to)
	if err != nil {
		return nil, err
	}
	return &CallResult{Content: "Migrated to " + to + ":\n" + entryLine(*e, true), Data: e}, nil
}

func toolSearch(p *Plugin, raw json.RawMessage) (*CallResult, error) {
	var a struct{ Query, Scope string }
	if err := decode(raw, &a); err != nil {
		return nil, err
	}
	if err := required("query", a.Query); err != nil {
		return nil, err
	}
	scope := a.Scope
	if scope == "" {
		scope = "all"
	}
	if scope != "all" && scope != "daily" && scope != "future" {
		return nil, argErr("scope must be all, daily or future")
	}
	var daily []model.Entry
	var future []model.FutureEntry
	var err error
	if scope != "future" {
		if daily, err = p.Store.SearchEntries(a.Query); err != nil {
			return nil, err
		}
		sortEntries(daily)
	}
	if scope != "daily" {
		if future, err = p.Store.SearchFuture(a.Query); err != nil {
			return nil, err
		}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "## Search: %q\n\n", a.Query)
	if len(daily) == 0 && len(future) == 0 {
		b.WriteString("_Nothing found._\n")
	}
	if len(daily) > 0 {
		b.WriteString("### Daily log\n\n")
		for _, e := range daily {
			b.WriteString(entryLine(e, false) + " · " + e.Date + "\n")
		}
		b.WriteString("\n")
	}
	if len(future) > 0 {
		b.WriteString("### Future log\n\n")
		for _, f := range future {
			b.WriteString(futureLine(f) + "\n")
		}
	}
	return &CallResult{Content: b.String(), Data: map[string]any{"daily": nonNil(daily), "future": nonNilF(future)}}, nil
}

func (p *Plugin) staleThresholds(days, migrations *int) (int, int) {
	d, m := 5, 3
	if cfg, err := p.Store.LoadConfig(); err == nil {
		if cfg.StaleThresholdDays > 0 {
			d = cfg.StaleThresholdDays
		}
		if cfg.NagThresholdMigrations > 0 {
			m = cfg.NagThresholdMigrations
		}
	}
	if days != nil {
		d = *days
	}
	if migrations != nil {
		m = *migrations
	}
	return d, m
}

func toolStale(p *Plugin, raw json.RawMessage) (*CallResult, error) {
	var a struct {
		Days       *int `json:"days"`
		Migrations *int `json:"migrations"`
	}
	if err := decode(raw, &a); err != nil {
		return nil, err
	}
	d, m := p.staleThresholds(a.Days, a.Migrations)
	entries, err := p.Store.StaleEntries(d, m)
	if err != nil {
		return nil, err
	}
	sortEntries(entries)
	var b strings.Builder
	fmt.Fprintf(&b, "## Stale tasks (open %d+ days or migrated %d+ times)\n\n", d, m)
	if len(entries) == 0 {
		b.WriteString("_None. Nothing is being put off._\n")
	}
	for _, e := range entries {
		fmt.Fprintf(&b, "%s · %s, open %d days\n", entryLine(e, false), e.Date, p.daysOpen(e))
	}
	return &CallResult{Content: b.String(), Data: nonNil(entries)}, nil
}

func (p *Plugin) daysOpen(e model.Entry) int {
	return int(p.now().Sub(e.Created).Hours() / 24)
}

func toolFutureList(p *Plugin, raw json.RawMessage) (*CallResult, error) {
	var a struct{ Month, Status string }
	if err := decode(raw, &a); err != nil {
		return nil, err
	}
	if a.Month != "" {
		if err := validMonth(a.Month); err != nil {
			return nil, err
		}
	}
	status := model.EntryStatus(a.Status)
	switch a.Status {
	case "":
		status = model.StatusOpen
	case "all":
		status = ""
	case "open", "completed", "cancelled":
	default:
		return nil, argErr("status must be open, completed, cancelled or all")
	}
	items, err := p.Store.ListFutureEntries(a.Month, status)
	if err != nil {
		return nil, err
	}
	sort.SliceStable(items, func(i, j int) bool { return futureWhen(items[i]) < futureWhen(items[j]) })
	var b strings.Builder
	b.WriteString("## Future log\n\n")
	if len(items) == 0 {
		b.WriteString("_Empty._\n")
	}
	for _, f := range items {
		b.WriteString(futureLine(f) + "\n")
	}
	return &CallResult{Content: b.String(), Data: nonNilF(items)}, nil
}

func toolFutureAdd(p *Plugin, raw json.RawMessage) (*CallResult, error) {
	var a struct {
		Text     string   `json:"text"`
		Month    string   `json:"month"`
		Date     string   `json:"date"`
		Category string   `json:"category"`
		Priority bool     `json:"priority"`
		Tags     []string `json:"tags"`
	}
	if err := decode(raw, &a); err != nil {
		return nil, err
	}
	if err := required("text", a.Text); err != nil {
		return nil, err
	}
	if a.Month != "" {
		if err := validMonth(a.Month); err != nil {
			return nil, err
		}
	}
	if a.Date != "" {
		d, err := p.resolveDate(a.Date, "")
		if err != nil {
			return nil, err
		}
		a.Date = d
		if a.Month == "" {
			a.Month = d[:7]
		}
	}
	fe, err := p.Store.AddFutureEntry(strings.TrimSpace(a.Text), a.Month, a.Date, a.Category, a.Priority, cleanTags(a.Tags))
	if err != nil {
		return nil, err
	}
	return &CallResult{Content: "Added to the future log:\n" + futureLine(*fe), Data: fe}, nil
}

func toolFutureComplete(p *Plugin, raw json.RawMessage) (*CallResult, error) {
	var a struct{ ID string }
	if err := decode(raw, &a); err != nil {
		return nil, err
	}
	if err := required("id", a.ID); err != nil {
		return nil, err
	}
	fe, err := p.Store.CompleteFutureEntry(a.ID)
	if err != nil {
		return nil, err
	}
	return &CallResult{Content: "Completed:\n" + futureLine(*fe), Data: fe}, nil
}

func (p *Plugin) month(s string) (string, error) {
	if s == "" {
		return p.now().Format("2006-01"), nil
	}
	return s, validMonth(s)
}

func toolMonthlyShow(p *Plugin, raw json.RawMessage) (*CallResult, error) {
	var a struct{ Month string }
	if err := decode(raw, &a); err != nil {
		return nil, err
	}
	month, err := p.month(a.Month)
	if err != nil {
		return nil, err
	}
	ml, err := p.Store.GetMonth(month)
	if err != nil {
		return nil, err
	}
	if ml == nil {
		return &CallResult{Content: "_Nothing set for " + month + "._", Data: map[string]any{"month": month}}, nil
	}
	return &CallResult{Content: monthMarkdown(*ml), Data: ml}, nil
}

func toolMonthlySet(p *Plugin, raw json.RawMessage) (*CallResult, error) {
	var a struct {
		Month      string   `json:"month"`
		Theme      string   `json:"theme"`
		Goals      []string `json:"goals"`
		Focus      string   `json:"focus"`
		Reflection string   `json:"reflection"`
	}
	if err := decode(raw, &a); err != nil {
		return nil, err
	}
	month, err := p.month(a.Month)
	if err != nil {
		return nil, err
	}
	if a.Theme == "" && a.Goals == nil && a.Focus == "" && a.Reflection == "" {
		return nil, argErr("give at least one of theme, goals, focus or reflection")
	}
	goals := a.Goals
	if goals != nil {
		goals = cleanTags(goals)
		if goals == nil {
			goals = []string{}
		}
	}
	ml, err := p.Store.SetMonth(month, a.Theme, a.Focus, a.Reflection, goals)
	if err != nil {
		return nil, err
	}
	return &CallResult{Content: monthMarkdown(*ml), Data: ml}, nil
}

func toolCollectionShow(p *Plugin, raw json.RawMessage) (*CallResult, error) {
	var a struct{ Name string }
	if err := decode(raw, &a); err != nil {
		return nil, err
	}
	if a.Name == "" {
		ci, err := p.Store.LoadCollectionsIndex()
		if err != nil {
			return nil, err
		}
		var b strings.Builder
		b.WriteString("## Collections\n\n")
		if len(ci.Collections) == 0 {
			b.WriteString("_None._\n")
		}
		for _, c := range ci.Collections {
			b.WriteString("- **" + c.Name + "**")
			if c.Description != "" {
				b.WriteString(": " + c.Description)
			}
			b.WriteString("\n")
		}
		return &CallResult{Content: b.String(), Data: ci.Collections}, nil
	}
	meta, err := p.Store.FindCollectionByName(a.Name)
	if err != nil {
		return nil, argErr("%v", err)
	}
	c, err := p.Store.LoadCollection(meta.File)
	if err != nil {
		return nil, err
	}
	out, _ := json.MarshalIndent(c.Entries, "", "  ")
	content := fmt.Sprintf("## %s (%d entries)\n\n```json\n%s\n```\n", meta.Name, len(c.Entries), out)
	return &CallResult{Content: content, Data: c}, nil
}

func toolCollectionAdd(p *Plugin, raw json.RawMessage) (*CallResult, error) {
	var a struct {
		Name  string         `json:"name"`
		Entry map[string]any `json:"entry"`
	}
	if err := decode(raw, &a); err != nil {
		return nil, err
	}
	if err := required("name", a.Name); err != nil {
		return nil, err
	}
	if len(a.Entry) == 0 {
		return nil, argErr("entry must be a non-empty object")
	}
	if _, err := p.Store.FindCollectionByName(a.Name); err != nil {
		return nil, argErr("%v (create it with `bujo collection create`)", err)
	}
	if err := p.Store.AddCollectionEntry(a.Name, a.Entry); err != nil {
		return nil, err
	}
	return &CallResult{Content: "Added to " + a.Name + ".", Data: a.Entry}, nil
}

// ─── Rendering ──────────────────────────────────────────────────────────────

// sortEntries orders by date, then tasks/events/notes, events by time.
func sortEntries(es []model.Entry) {
	rank := map[model.EntryType]int{model.TypeTask: 0, model.TypeEvent: 1, model.TypeNote: 2}
	sort.SliceStable(es, func(i, j int) bool {
		a, b := es[i], es[j]
		if a.Date != b.Date {
			return a.Date < b.Date
		}
		if rank[a.Type] != rank[b.Type] {
			return rank[a.Type] < rank[b.Type]
		}
		if a.Type == model.TypeEvent && a.Time != b.Time {
			return a.Time < b.Time
		}
		return false
	})
}

func signifier(e model.Entry) string {
	switch e.Type {
	case model.TypeEvent:
		return "○"
	case model.TypeNote:
		return "—"
	}
	switch e.Status {
	case model.StatusCompleted:
		return "[x]"
	case model.StatusCancelled:
		return "[-]"
	case model.StatusMigratedToFuture:
		return "[>]"
	}
	return "[ ]"
}

// entryLine renders one entry as a Markdown list item; the id is always
// shown so the model can refer back to it.
func entryLine(e model.Entry, withDate bool) string {
	var b strings.Builder
	b.WriteString("- " + signifier(e) + " ")
	if e.Priority {
		b.WriteString("**!** ")
	}
	if e.Time != "" {
		b.WriteString(e.Time + " ")
	}
	b.WriteString(e.Text)
	if len(e.Tags) > 0 {
		b.WriteString(" #" + strings.Join(e.Tags, " #"))
	}
	if n := len(e.Migrations); n > 0 {
		fmt.Fprintf(&b, " (migrated %d×)", n)
	}
	b.WriteString(" `" + e.ID + "`")
	if withDate {
		b.WriteString(" · " + e.Date)
	}
	return b.String()
}

func entriesMarkdown(label string, es []model.Entry, multiDay bool) string {
	var b strings.Builder
	b.WriteString("## BuJo · " + label + "\n\n")
	if len(es) == 0 {
		b.WriteString("_No entries._\n")
		return b.String()
	}
	day := ""
	for _, e := range es {
		if multiDay && e.Date != day {
			day = e.Date
			b.WriteString("\n### " + day + "\n\n")
		}
		b.WriteString(entryLine(e, false) + "\n")
	}
	return b.String()
}

func futureWhen(f model.FutureEntry) string {
	if f.TargetDate != "" {
		return f.TargetDate
	}
	if f.TargetMonth != "" {
		return f.TargetMonth
	}
	return "9999"
}

func futureLine(f model.FutureEntry) string {
	sig := "[ ]"
	switch f.Status {
	case model.StatusCompleted:
		sig = "[x]"
	case model.StatusCancelled:
		sig = "[-]"
	}
	var b strings.Builder
	b.WriteString("- " + sig + " ")
	if f.Priority {
		b.WriteString("**!** ")
	}
	b.WriteString(f.Text)
	when := f.TargetDate
	if when == "" {
		when = f.TargetMonth
	}
	if when != "" {
		b.WriteString(" · " + when)
	}
	if f.Category != "" {
		b.WriteString(" · " + f.Category)
	}
	b.WriteString(" `" + f.ID + "`")
	return b.String()
}

func monthMarkdown(m model.MonthlyLog) string {
	var b strings.Builder
	b.WriteString("## " + m.Month + "\n\n")
	if m.Theme != "" {
		b.WriteString("**Theme:** " + m.Theme + "\n\n")
	}
	if m.Focus != "" {
		b.WriteString("**Focus:** " + m.Focus + "\n\n")
	}
	if len(m.Goals) > 0 {
		b.WriteString("**Goals:**\n")
		for _, g := range m.Goals {
			b.WriteString("- " + g + "\n")
		}
		b.WriteString("\n")
	}
	if m.Reflection != "" {
		b.WriteString("**Reflection:** " + m.Reflection + "\n")
	}
	return b.String()
}

func nonNil(es []model.Entry) []model.Entry {
	if es == nil {
		return []model.Entry{}
	}
	return es
}

func nonNilF(fs []model.FutureEntry) []model.FutureEntry {
	if fs == nil {
		return []model.FutureEntry{}
	}
	return fs
}
