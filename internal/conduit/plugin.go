package conduit

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/jefflaplante/bujo/internal/export"
	"github.com/jefflaplante/bujo/internal/model"
	"github.com/jefflaplante/bujo/internal/store"
)

// Plugin serves the protocol over one journal. Every tool is also a CLI
// command (cmd/tools.go builds the commands from these definitions), so the
// command line, the agent and a tap on a tile all run the same code.
type Plugin struct {
	Store   *store.Store
	Version string
	// DirSource says what chose the journal's directory (--dir, $BUJO_DIR,
	// the default), for the paths report.
	DirSource string
}

// handler runs one tool. args is the raw JSON object of the call.
type handler func(p *Plugin, args json.RawMessage) (*CallResult, error)

// ToolDef is one tool with its handler.
type ToolDef struct {
	Tool
	// Arg names the property the CLI also takes as its first plain argument
	// (`bujo complete <id>`).
	Arg string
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
		Description: "Bullet journal: daily log, monthly log, future log, collections, trackers and the daily and monthly reflection.",
		Guide:       guide,
	}
	for _, d := range Tools() {
		m.Tools = append(m.Tools, d.Tool)
	}
	m.Views = views()
	return m
}

// Call runs the named tool for the caller ctx describes. A returned error
// is a protocol failure; a tool-level failure is a CallResult with OK false.
func (p *Plugin) Call(name string, args json.RawMessage, ctx CallContext) (*CallResult, error) {
	for _, d := range Tools() {
		if d.Name != name {
			continue
		}
		p.Store.Origin = ctx.Origin
		// paths answers for a directory with no journal too.
		if name != "upgrade" && name != "paths" {
			if err := p.Store.Ready(); err != nil {
				return &CallResult{OK: false, Error: err.Error()}, nil
			}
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

func (p *Plugin) now() time.Time { return p.Store.Clock() }

func (p *Plugin) today() string { return p.Store.Today() }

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

// resolveMonth accepts YYYY-MM, this, next or last; "" is def.
func (p *Plugin) resolveMonth(s, def string) (string, error) {
	first := time.Date(p.now().Year(), p.now().Month(), 1, 0, 0, 0, 0, p.now().Location())
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "":
		return def, nil
	case "this":
		return first.Format("2006-01"), nil
	case "next":
		return first.AddDate(0, 1, 0).Format("2006-01"), nil
	case "last":
		return first.AddDate(0, -1, 0).Format("2006-01"), nil
	}
	if _, err := time.Parse("2006-01", s); err != nil {
		return "", argErr("month %q: use YYYY-MM, this, next or last", s)
	}
	return s, nil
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

var (
	idArg    = str("Entry id, or a unique prefix of it (as shown in list output)")
	dateArg  = "YYYY-MM-DD, today, tomorrow or yesterday"
	monthArg = "YYYY-MM, this, next or last"
	scopeArg = enum("Which page: day (default), month (the month's task page), future (the future log) or collection", "day", "month", "future", "collection")
	sigNames = []string{model.SigPriority, model.SigInspiration, model.SigExplore}
	statuses = []string{"open", "completed", "migrated", "scheduled", "cancelled", "logged"}
)

// View sets a change can affect. Stale lists open tasks of every scope, so
// a change to any task can change it.
var (
	dayViews        = []string{"today", "ritual", "month", "migration", "stale"}
	monthViews      = []string{"month", "ritual", "migration", "stale"}
	futureViews     = []string{"future", "ritual", "stale"}
	collectionViews = []string{"collections", "collection", "stale"}
	entryViews      = []string{"today", "ritual", "month", "future", "migration", "collections", "collection", "stale"}
	// recordViews show a records collection: the index's count and its sheet.
	recordViews = []string{"collections", "collection"}
	// allViews is for a change to a collection itself: its name is written
	// wherever one of its entries is pointed at.
	allViews = []string{"ritual", "today", "month", "future", "migration", "trackers", "collections", "collection", "stale"}
)

// changedBy names the views that show any of the given entries' pages.
func changedBy(es ...*model.Entry) []string {
	seen := map[string]bool{}
	for _, e := range es {
		if e == nil {
			continue
		}
		vs := dayViews
		switch e.Scope {
		case model.ScopeMonth:
			vs = monthViews
		case model.ScopeFuture:
			vs = futureViews
		case model.ScopeCollection:
			vs = collectionViews
		}
		for _, v := range vs {
			seen[v] = true
		}
	}
	out := []string{}
	for _, v := range entryViews {
		if seen[v] {
			out = append(out, v)
		}
	}
	return out
}

// ─── Tools ──────────────────────────────────────────────────────────────────

// Tools lists every tool.
func Tools() []ToolDef {
	placeProps := func(props map[string]any) map[string]any {
		props["scope"] = scopeArg
		props["date"] = str("Day (" + dateArg + "; default today), or a future entry's target day")
		props["month"] = str("Month page or future target month (" + monthArg + ")")
		props["collection"] = str("Collection name: write the entry on that collection's page")
		props["parent"] = str("Id of the entry on the same page to nest this one under")
		return props
	}
	return []ToolDef{
		{Tool{Name: "log", Effect: "write", Changes: entryViews,
			Description: "Rapid logging: write one line. A leading `.` makes a task (the default), `o` an event, `-` a note; leading `*` `!` `?` mark priority, inspiration, explore; `@HH:MM` sets the time and `#tag` words become tags.",
			InputSchema: obj(placeProps(map[string]any{
				"text": str("The line, e.g. `* . renew the Acme certificate #ops` or `o standup @09:30`"),
			}), "text")}, "text", toolLog},
		{Tool{Name: "add", Effect: "write", Changes: entryViews,
			Description: "Add a task, event or note with each field given separately (log is shorter).",
			InputSchema: obj(placeProps(map[string]any{
				"text":       str("What to write"),
				"type":       enum("Entry type (default task)", "task", "event", "note"),
				"time":       str("HH:MM, mainly for events"),
				"priority":   boolean("Mark as priority"),
				"signifiers": map[string]any{"type": "array", "description": "Signifiers", "items": map[string]any{"type": "string", "enum": sigNames}},
				"tags":       strs("Tags"),
			}), "text")}, "", toolAdd},
		{Tool{Name: "list", Effect: "read",
			Description: "List a page in the order it was logged: a day or range of days (default today), a month's task page, the future log or a collection.",
			InputSchema: obj(map[string]any{
				"scope":      scopeArg,
				"date":       str("Day: " + dateArg + ", or week (default today). Ignored when from/to are given"),
				"from":       str("Range start, YYYY-MM-DD"),
				"to":         str("Range end, YYYY-MM-DD"),
				"month":      str("Month page or future target month (" + monthArg + ")"),
				"collection": str("Collection name"),
				"status":     enum("Only entries with this status", statuses...),
				"type":       enum("Only entries of this type", "task", "event", "note"),
				"tag":        str("Only entries with this tag"),
			})}, "", toolList},
		{Tool{Name: "search", Effect: "read",
			Description: "Search entries by text (case-insensitive substring) on every page, or one kind of page.",
			InputSchema: obj(map[string]any{
				"query": str("Text to find"),
				"scope": enum("Where to look (default all)", "all", "day", "month", "future", "collection"),
			}, "query")}, "query", toolSearch},
		{Tool{Name: "complete", Effect: "write", Changes: entryViews,
			Description: "Mark an open task done.",
			InputSchema: obj(map[string]any{"id": idArg}, "id")}, "id", entryTool("Completed", (*store.Store).Complete)},
		{Tool{Name: "reopen", Effect: "write", Changes: entryViews,
			Description: "Take back a complete or a cancel: the entry is open (or logged) again.",
			InputSchema: obj(map[string]any{"id": idArg}, "id")}, "id", entryTool("Reopened", (*store.Store).Reopen)},
		{Tool{Name: "cancel", Effect: "write", Changes: entryViews,
			Description: "Strike an entry: a task no longer worth doing, an event that did not happen, a note that was wrong. It stays on its page, struck through.",
			InputSchema: obj(map[string]any{"id": idArg}, "id")}, "id", entryTool("Struck", (*store.Store).Cancel)},
		{Tool{Name: "edit", Effect: "write", Changes: entryViews,
			Description: "Change an entry's text, time, type or tags. Only the fields given change; a note that turns out to be a task takes type task.",
			InputSchema: obj(map[string]any{
				"id":   idArg,
				"text": str("New text"),
				"time": str("HH:MM, or empty to clear"),
				"type": enum("New type", "task", "event", "note"),
				"tags": strs("Tags (replaces the list)"),
			}, "id")}, "id", toolEdit},
		{Tool{Name: "signify", Effect: "write", Changes: entryViews,
			Description: "Set, clear or toggle a signifier in an entry's margin: priority, inspiration or explore.",
			InputSchema: obj(map[string]any{
				"id":        idArg,
				"signifier": enum("Which signifier", sigNames...),
				"on":        boolean("true sets it, false clears it; leave out to toggle"),
			}, "id", "signifier")}, "id", toolSignify},
		{Tool{Name: "migrate", Effect: "write", Changes: entryViews,
			Description: "Move an open task forward. The task stays on its page marked migrated and an open copy is written on the target: a day (default tomorrow), `month` for this month's task page, or a collection. A task already migrated `rewrite_after` times (default 3) is refused unless `rewrite` gives its text written out again; ask the owner whether it is still worth doing before you rewrite.",
			InputSchema: obj(map[string]any{
				"id":         idArg,
				"to":         str("Target: a day (" + dateArg + "; default tomorrow), or `month` / YYYY-MM for a month's task page"),
				"collection": str("Collection name: migrate into this collection instead"),
				"rewrite":    str("The task rewritten; the copy takes this text"),
			}, "id")}, "id", toolMigrate},
		{Tool{Name: "schedule", Effect: "write", Changes: entryViews,
			Description: "Send an open task to the future log. The task stays on its page marked scheduled and an open copy is written in the future log for a month or a day; with neither it is someday. An entry already in the future log only gets the new target.",
			InputSchema: obj(map[string]any{
				"id":    idArg,
				"month": str("Target month (" + monthArg + ", or +1 for one month later than now)"),
				"date":  str("Target day, YYYY-MM-DD"),
			}, "id")}, "id", toolSchedule},
		{Tool{Name: "pull", Effect: "write", Changes: entryViews,
			Description: "Bring a future-log or month-page entry nearer: it is marked migrated and an open copy is written on today, or on this month's task page with to month.",
			InputSchema: obj(map[string]any{
				"id": idArg,
				"to": enum("Where the copy goes (default: this month for a future entry, today for a month entry)", "today", "month"),
			}, "id")}, "id", toolPull},
		{Tool{Name: "future_list", Effect: "read",
			Description: "List the future log: items for later months and someday.",
			InputSchema: obj(map[string]any{
				"month":  str("Only this month (" + monthArg + ")"),
				"status": enum("Only this status (default open)", "open", "completed", "cancelled", "migrated", "all"),
			})}, "", toolFutureList},
		{Tool{Name: "future_add", Effect: "write", Changes: futureViews,
			Description: "Add an item to the future log for a month or a day; with neither it is someday.",
			InputSchema: obj(map[string]any{
				"text":     str("What to write (rapid-logging marks work as in log)"),
				"month":    str("Target month (" + monthArg + ")"),
				"date":     str("Target day, YYYY-MM-DD"),
				"priority": boolean("Mark as priority"),
				"tags":     strs("Tags"),
			}, "text")}, "text", toolFutureAdd},
		{Tool{Name: "future_complete", Effect: "write", Changes: futureViews,
			Description: "Mark a future log item done (the same as complete).",
			InputSchema: obj(map[string]any{"id": idArg}, "id")}, "id", entryTool("Completed", (*store.Store).Complete)},
		{Tool{Name: "monthly_show", Effect: "read",
			Description: "Show a month's theme, goals, focus and reflection, and its task page.",
			InputSchema: obj(map[string]any{"month": str(monthArg + " (default this month)")})}, "", toolMonthlyShow},
		{Tool{Name: "monthly_set", Effect: "write", Changes: []string{"month"},
			Description: "Set a month's theme, goals, focus or reflection. Only the fields given change; goals replaces the whole list.",
			InputSchema: obj(map[string]any{
				"month":      str(monthArg + " (default this month)"),
				"theme":      str("Theme"),
				"goals":      strs("Goals (replaces the list)"),
				"focus":      str("Focus"),
				"reflection": str("End-of-month reflection"),
			})}, "", toolMonthlySet},
		{Tool{Name: "review_status", Effect: "read",
			Description: "What is still undecided on a day or in a month: the open tasks that need a mark (done, migrated, scheduled or struck) before it can be closed. Nothing rolls over by itself.",
			InputSchema: obj(map[string]any{
				"kind":  enum("day (default) or month", "day", "month"),
				"date":  str("The day (" + dateArg + "; default today)"),
				"month": str("The month (" + monthArg + "; default this month)"),
			})}, "", toolReviewStatus},
		{Tool{Name: "review_close", Effect: "write", Changes: []string{"today", "ritual", "month", "migration"},
			Description: "Close a day or a month, or with kind morning say the day is set. A day or month with undecided tasks is refused unless force. reflection is saved as a note tagged reflection.",
			InputSchema: obj(map[string]any{
				"kind":       enum("day (default), month or morning", "day", "month", "morning"),
				"date":       str("The day (" + dateArg + "; default today)"),
				"month":      str("The month (" + monthArg + "; default this month)"),
				"reflection": str("One line about the day or month"),
				"force":      boolean("Close although tasks are undecided"),
			})}, "", toolReviewClose},
		{Tool{Name: "reflect", Effect: "write", Changes: []string{"today", "ritual", "month"},
			Description: "Write one line about a day (default today) or a month: a note tagged reflection. * ! ? at its start are signifiers, as in log. It does not close the day; review_close does.",
			InputSchema: obj(map[string]any{
				"text":  str("The reflection"),
				"date":  str("The day (" + dateArg + "; default today)"),
				"month": str("Reflect on a month instead (" + monthArg + ")"),
			}, "text")}, "text", toolReflect},
		{Tool{Name: "collection_show", Effect: "read",
			Description: "Without name: the index of collections. With name: that collection's page (bullets), records or tracker marks.",
			InputSchema: obj(map[string]any{"name": str("Collection name")})}, "name", toolCollectionShow},
		{Tool{Name: "collection_create", Effect: "write", Changes: []string{"collections", "trackers"},
			Description: "Create a collection: bullets (a page of entries, the default), records (freeform objects such as birthdays) or tracker (one mark per day, such as a habit).",
			InputSchema: obj(map[string]any{
				"name":        str("Collection name"),
				"kind":        enum("Kind (default bullets)", "bullets", "records", "tracker"),
				"description": str("What it is for"),
				"line":        str("Instead of name and kind: the collection as typed on a tile, a name, or `records:` or `tracker:` before it for those kinds"),
			})}, "name", toolCollectionCreate},
		{Tool{Name: "collection_add", Effect: "write", Changes: recordViews,
			Description: "Add a record (a JSON object of fields) to a records collection. For a bullets collection use log with collection.",
			InputSchema: obj(map[string]any{
				"name":  str("Collection name"),
				"entry": map[string]any{"type": "object", "description": "The record's fields"},
				"line":  str("Instead of entry: the record as typed, `key: value; key: value`, or plain text (stored as text)"),
			}, "name")}, "name", toolCollectionAdd},
		{Tool{Name: "collection_record_edit", Effect: "write", Changes: recordViews,
			Description: "Replace the fields of one record of a records collection. The record is named by its id (the `_id` collection_show prints, or a unique prefix of it).",
			InputSchema: obj(map[string]any{
				"name":  str("Collection name"),
				"id":    str("The record's id"),
				"entry": map[string]any{"type": "object", "description": "The record's new fields, all of them"},
				"line":  str("Instead of entry: the record as typed, `key: value; key: value`, or plain text"),
			}, "name", "id")}, "name", toolRecordEdit},
		{Tool{Name: "collection_record_remove", Effect: "write", Changes: recordViews,
			Description: "Remove one record from a records collection, by its id. The record is gone from the journal's files; the journal's git history still has it.",
			InputSchema: obj(map[string]any{
				"name": str("Collection name"),
				"id":   str("The record's id"),
			}, "name", "id")}, "name", toolRecordRemove},
		{Tool{Name: "collection_rename", Effect: "write", Changes: allViews,
			Description: "Give a collection a new name. Its entries, records or marks stay with it.",
			InputSchema: obj(map[string]any{
				"name": str("The collection's current name"),
				"to":   str("Its new name"),
			}, "name", "to")}, "name", toolCollectionRename},
		{Tool{Name: "collection_describe", Effect: "write", Changes: recordViews,
			Description: "Set what a collection is for: the line under its name in the index. An empty description clears it.",
			InputSchema: obj(map[string]any{
				"name":        str("Collection name"),
				"description": str("What it is for"),
			}, "name")}, "name", toolCollectionDescribe},
		{Tool{Name: "collection_delete", Effect: "write", Changes: allViews,
			Description: "Delete a collection and everything in it: its entries, records or marks. Nothing of it stays in the journal's files; the journal's git history still has it (`git revert` the delete's commit brings it back). Ask the owner before calling this.",
			InputSchema: obj(map[string]any{"name": str("Collection name")}, "name")}, "name", toolCollectionDelete},
		{Tool{Name: "collection_convert", Effect: "write", Changes: []string{"collections", "trackers"},
			Description: "Turn a records collection of habits into trackers: one tracker per distinct name, marked on the days its records hold. The records collection is left as it is; run it again and nothing changes. Use dry_run first to see what it would make.",
			InputSchema: obj(map[string]any{
				"name":        str("The records collection"),
				"to":          enum("What to turn it into", "tracker"),
				"dry_run":     boolean("Only say what it would make"),
				"name_field":  str("The record field naming each habit (default: name, habit, title, tracker or text)"),
				"dates_field": str("The record field holding the days it was done (default: the one field that holds days)"),
			}, "name")}, "name", toolCollectionConvert},
		{Tool{Name: "track", Effect: "write", Changes: []string{"trackers", "collections", "collection"},
			Description: "Mark a tracker's day: on true fills it, false clears it, left out toggles.",
			InputSchema: obj(map[string]any{
				"tracker": str("Tracker name"),
				"date":    str("The day (" + dateArg + "; default today)"),
				"on":      boolean("true fills the day, false clears it; leave out to toggle"),
			}, "tracker")}, "tracker", toolTrack},
		{Tool{Name: "stats", Effect: "read",
			Description: "A month in numbers: tasks by what became of them, events, notes, and the month's changes by command and by origin (cli, tap, agent).",
			InputSchema: obj(map[string]any{"month": str(monthArg + " (default this month)")})}, "", toolStats},
		{Tool{Name: "history", Effect: "read",
			Description: "One task's whole thread: every copy it left as it was migrated or scheduled, and every change made to them.",
			InputSchema: obj(map[string]any{"id": idArg}, "id")}, "id", toolHistory},
		{Tool{Name: "stale", Effect: "read",
			Description: "Open tasks that keep being put off: first logged many days ago or migrated many times.",
			InputSchema: obj(map[string]any{
				"days":       integer("Days since first logged (default from bujo config)"),
				"migrations": integer("Times migrated (default from bujo config)"),
			})}, "", toolStale},
		{Tool{Name: "export", Effect: "write",
			Description: "Write the journal as Markdown files for Obsidian, to the configured export path.",
			InputSchema: obj(map[string]any{"target": str("Directory to write to (default: obsidian_export_path from bujo config)")})}, "", toolExport},
		{Tool{Name: "paths", Effect: "read",
			Description: "Where this journal is and what chose that place: the data directory, its config file, entries, event log and git history, the Markdown export target, the environment variables consulted, and any second journal found on the machine. For checking that the command line and the plugin use one journal. Reads only; shows no entries.",
			InputSchema: obj(map[string]any{})}, "", toolPaths},
		{Tool{Name: "upgrade", Effect: "write", Changes: entryViews,
			Description: "Bring a journal up to date, in place: convert the old single-file layout to the current one, and give an id to every record written before records had ids. Does nothing to a journal that is already current.",
			InputSchema: obj(map[string]any{})}, "", toolUpgrade},
	}
}

const guide = `bujo is the owner's bullet journal. Use the bujo_* tools for anything about their tasks, to-dos, plans, events, notes, habits or monthly goals; never read or edit the journal's files directly.

- Pages: each day has a log (tasks, events, notes, in the order written); each month has a task page (things for this month, not yet on a day); the future log holds later months and someday; collections are pages by topic; a tracker is one mark per day.
- A task is open until it gets a mark: done (bujo_complete), migrated to another day, this month or a collection (bujo_migrate), scheduled into the future log (bujo_schedule), or struck (bujo_cancel). A marked task stays on its page; migrating writes an open copy on the target, so one task can have several entries in one thread (bujo_history).
- Nothing rolls over by itself. A day ends with every open task decided (bujo_review_status, then bujo_review_close); at the start of a month last month's open tasks are decided the same way. Never migrate tasks in bulk unasked: each one is the owner's decision.
- A task migrated three times must be rewritten to move again (rewrite). That friction is deliberate: ask whether it is still worth doing.
- bujo_log takes rapid-logging lines: ". task", "o event @09:30", "- note", with * ! ? in front for priority, inspiration, explore.
- Ids: every entry has an 8-character id; a unique prefix works. Get ids from bujo_list or bujo_search before changing an entry; never guess one.
- Dates take YYYY-MM-DD or today/tomorrow/yesterday, months YYYY-MM or this/next/last, in the journal's own time zone.
- Show entries to the user as a short checklist, not raw JSON.`

// ─── Handlers: writing ──────────────────────────────────────────────────────

type placeArgs struct {
	Scope      string `json:"scope"`
	Date       string `json:"date"`
	Month      string `json:"month"`
	Collection string `json:"collection"`
	Parent     string `json:"parent"`
}

func (p *Plugin) placed(spec store.AddSpec, a placeArgs) (store.AddSpec, error) {
	var err error
	spec.Scope, spec.Collection, spec.Parent = model.Scope(a.Scope), a.Collection, a.Parent
	if spec.Date, err = p.resolveDate(a.Date, ""); err != nil {
		return spec, err
	}
	if spec.Month, err = p.resolveMonth(a.Month, ""); err != nil {
		return spec, err
	}
	return spec, nil
}

func (p *Plugin) added(spec store.AddSpec) (*CallResult, error) {
	e, err := p.Store.Add(spec)
	if err != nil {
		return nil, err
	}
	return &CallResult{Content: "Added:\n" + p.entryLine(*e, true), Data: e, Changed: changedBy(e)}, nil
}

func toolLog(p *Plugin, raw json.RawMessage) (*CallResult, error) {
	var a struct {
		Text string `json:"text"`
		placeArgs
	}
	if err := decode(raw, &a); err != nil {
		return nil, err
	}
	spec, err := p.placed(store.ParseRapid(a.Text), a.placeArgs)
	if err != nil {
		return nil, err
	}
	return p.added(spec)
}

func toolAdd(p *Plugin, raw json.RawMessage) (*CallResult, error) {
	var a struct {
		Text       string   `json:"text"`
		Type       string   `json:"type"`
		Time       string   `json:"time"`
		Priority   bool     `json:"priority"`
		Signifiers []string `json:"signifiers"`
		Tags       []string `json:"tags"`
		placeArgs
	}
	if err := decode(raw, &a); err != nil {
		return nil, err
	}
	spec := store.AddSpec{Type: model.EntryType(a.Type), Text: a.Text, Time: a.Time, Signifiers: a.Signifiers, Tags: a.Tags}
	if a.Priority {
		spec.Signifiers = append([]string{model.SigPriority}, spec.Signifiers...)
	}
	spec, err := p.placed(spec, a.placeArgs)
	if err != nil {
		return nil, err
	}
	return p.added(spec)
}

// entryTool is a tool that takes an id and changes that one entry.
func entryTool(verb string, op func(*store.Store, string) (*model.Entry, error)) handler {
	return func(p *Plugin, raw json.RawMessage) (*CallResult, error) {
		var a struct{ ID string }
		if err := decode(raw, &a); err != nil {
			return nil, err
		}
		if err := required("id", a.ID); err != nil {
			return nil, err
		}
		e, err := op(p.Store, a.ID)
		if err != nil {
			return nil, err
		}
		return &CallResult{Content: verb + ":\n" + p.entryLine(*e, true), Data: e, Changed: changedBy(e)}, nil
	}
}

func toolEdit(p *Plugin, raw json.RawMessage) (*CallResult, error) {
	var a struct {
		ID   string    `json:"id"`
		Text *string   `json:"text"`
		Time *string   `json:"time"`
		Type *string   `json:"type"`
		Tags *[]string `json:"tags"`
	}
	if err := decode(raw, &a); err != nil {
		return nil, err
	}
	spec := store.EditSpec{Text: a.Text, Time: a.Time, Tags: a.Tags}
	if a.Type != nil {
		t := model.EntryType(*a.Type)
		spec.Type = &t
	}
	e, err := p.Store.Edit(a.ID, spec)
	if err != nil {
		return nil, err
	}
	return &CallResult{Content: "Edited:\n" + p.entryLine(*e, true), Data: e, Changed: changedBy(e)}, nil
}

func toolSignify(p *Plugin, raw json.RawMessage) (*CallResult, error) {
	var a struct {
		ID        string `json:"id"`
		Signifier string `json:"signifier"`
		On        *bool  `json:"on"`
	}
	if err := decode(raw, &a); err != nil {
		return nil, err
	}
	e, err := p.Store.Signify(a.ID, a.Signifier, a.On)
	if err != nil {
		return nil, err
	}
	return &CallResult{Content: "Marked:\n" + p.entryLine(*e, true), Data: e, Changed: changedBy(e)}, nil
}

// moved reports an entry that left a copy behind.
func (p *Plugin) moved(verb string, orig, copy *model.Entry, err error) (*CallResult, error) {
	if err != nil {
		return nil, err
	}
	content := fmt.Sprintf("%s:\n%s\nNow:\n%s", verb, p.entryLine(*orig, true), p.entryLine(*copy, true))
	return &CallResult{Content: content, Data: map[string]any{"original": orig, "entry": copy}, Changed: changedBy(orig, copy)}, nil
}

func toolMigrate(p *Plugin, raw json.RawMessage) (*CallResult, error) {
	var a struct {
		ID         string `json:"id"`
		To         string `json:"to"`
		Collection string `json:"collection"`
		Rewrite    string `json:"rewrite"`
	}
	if err := decode(raw, &a); err != nil {
		return nil, err
	}
	spec := store.MigrateSpec{Collection: a.Collection, Rewrite: a.Rewrite}
	to := strings.ToLower(strings.TrimSpace(a.To))
	switch {
	case a.Collection != "":
		if to != "" {
			return nil, argErr("give either to or collection, not both")
		}
	case to == "month":
		spec.ToMonth = p.Store.ThisMonth()
	case len(to) == 7 || to == "this" || to == "next":
		m, err := p.resolveMonth(to, "")
		if err != nil {
			return nil, err
		}
		spec.ToMonth = m
	default:
		d, err := p.resolveDate(to, p.now().AddDate(0, 0, 1).Format("2006-01-02"))
		if err != nil {
			return nil, err
		}
		spec.ToDate = d
	}
	orig, copy, err := p.Store.Migrate(a.ID, spec)
	return p.moved("Migrated", orig, copy, err)
}

func toolSchedule(p *Plugin, raw json.RawMessage) (*CallResult, error) {
	var a struct{ ID, Month, Date string }
	if err := decode(raw, &a); err != nil {
		return nil, err
	}
	if err := required("id", a.ID); err != nil {
		return nil, err
	}
	e, err := p.Store.Get(a.ID)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(a.Month) == "+1" {
		// One month after the entry's own target, or after this month.
		base := p.Store.ThisMonth()
		if e.Scope == model.ScopeFuture && e.Month != "" {
			base = e.Month
		}
		t, err := time.Parse("2006-01", base)
		if err != nil {
			return nil, argErr("month %q cannot be pushed", base)
		}
		a.Month, a.Date = t.AddDate(0, 1, 0).Format("2006-01"), ""
	}
	month, err := p.resolveMonth(a.Month, "")
	if err != nil {
		return nil, err
	}
	date, err := p.resolveDate(a.Date, "")
	if err != nil {
		return nil, err
	}
	if e.Scope == model.ScopeFuture {
		// Already in the future log: only its target moves.
		got, err := p.Store.Reschedule(a.ID, month, date)
		if err != nil {
			return nil, err
		}
		return &CallResult{Content: "Rescheduled:\n" + p.entryLine(*got, true), Data: map[string]any{"entry": got}, Changed: changedBy(got)}, nil
	}
	orig, copy, err := p.Store.Schedule(a.ID, month, date)
	return p.moved("Scheduled", orig, copy, err)
}

func toolReflect(p *Plugin, raw json.RawMessage) (*CallResult, error) {
	var a struct{ Text, Date, Month string }
	if err := decode(raw, &a); err != nil {
		return nil, err
	}
	if err := required("text", a.Text); err != nil {
		return nil, err
	}
	spec := store.Reflection(a.Text)
	if a.Month != "" {
		m, err := p.resolveMonth(a.Month, "")
		if err != nil {
			return nil, err
		}
		spec.Scope, spec.Month = model.ScopeMonth, m
	} else {
		d, err := p.resolveDate(a.Date, p.today())
		if err != nil {
			return nil, err
		}
		spec.Date = d
	}
	e, err := p.Store.Add(spec)
	if err != nil {
		return nil, err
	}
	return &CallResult{Content: "Reflection saved:\n" + p.entryLine(*e, true), Data: e, Changed: changedBy(e)}, nil
}

func toolPull(p *Plugin, raw json.RawMessage) (*CallResult, error) {
	var a struct{ ID, To string }
	if err := decode(raw, &a); err != nil {
		return nil, err
	}
	e, err := p.Store.Get(a.ID)
	if err != nil {
		return nil, err
	}
	toMonth := e.Scope == model.ScopeFuture
	switch a.To {
	case "":
	case "today":
		toMonth = false
	case "month":
		toMonth = true
	default:
		return nil, argErr("to must be today or month")
	}
	orig, copy, err := p.Store.Pull(a.ID, toMonth)
	return p.moved("Pulled", orig, copy, err)
}

func toolFutureAdd(p *Plugin, raw json.RawMessage) (*CallResult, error) {
	var a struct {
		Text     string   `json:"text"`
		Month    string   `json:"month"`
		Date     string   `json:"date"`
		Priority bool     `json:"priority"`
		Tags     []string `json:"tags"`
	}
	if err := decode(raw, &a); err != nil {
		return nil, err
	}
	spec := store.ParseRapid(a.Text)
	spec.Tags = append(spec.Tags, a.Tags...)
	if a.Priority {
		spec.Signifiers = append(spec.Signifiers, model.SigPriority)
	}
	spec, err := p.placed(spec, placeArgs{Scope: "future", Date: a.Date, Month: a.Month})
	if err != nil {
		return nil, err
	}
	return p.added(spec)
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
	month, err := p.resolveMonth(a.Month, p.Store.ThisMonth())
	if err != nil {
		return nil, err
	}
	if a.Theme == "" && a.Goals == nil && a.Focus == "" && a.Reflection == "" {
		return nil, argErr("give at least one of theme, goals, focus or reflection")
	}
	goals := a.Goals
	if goals != nil {
		goals = []string{}
		for _, g := range a.Goals {
			if g = strings.TrimSpace(g); g != "" {
				goals = append(goals, g)
			}
		}
	}
	ml, err := p.Store.SetMonth(month, a.Theme, a.Focus, a.Reflection, goals)
	if err != nil {
		return nil, err
	}
	return &CallResult{Content: monthMarkdown(*ml), Data: ml}, nil
}

func (p *Plugin) reviewKey(kind, date, month string) (string, error) {
	if kind == model.ReviewMonth {
		return p.resolveMonth(month, p.Store.ThisMonth())
	}
	return p.resolveDate(date, p.today())
}

func toolReviewClose(p *Plugin, raw json.RawMessage) (*CallResult, error) {
	var a struct {
		Kind, Date, Month, Reflection string
		Force                         bool
	}
	if err := decode(raw, &a); err != nil {
		return nil, err
	}
	if a.Kind == "" {
		a.Kind = model.ReviewDay
	}
	key, err := p.reviewKey(a.Kind, a.Date, a.Month)
	if err != nil {
		return nil, err
	}
	r, err := p.Store.CloseReview(a.Kind, key, a.Reflection, a.Force)
	if err != nil {
		return nil, err
	}
	content := "Closed " + r.Key + "."
	if a.Kind == model.ReviewMorning {
		content = "The day is set: " + r.Key + "."
	}
	if r.Forced {
		content += " Some tasks were left undecided."
	}
	return &CallResult{Content: content, Data: r}, nil
}

func toolCollectionCreate(p *Plugin, raw json.RawMessage) (*CallResult, error) {
	var a struct{ Name, Kind, Description, Line string }
	if err := decode(raw, &a); err != nil {
		return nil, err
	}
	if a.Line != "" {
		if a.Name != "" || a.Kind != "" {
			return nil, argErr("give line, or name and kind, not both")
		}
		a.Name, a.Kind = store.ParseCollectionLine(a.Line)
	}
	if strings.TrimSpace(a.Name) == "" {
		return nil, argErr("name is required")
	}
	meta, err := p.Store.CreateCollection(a.Name, a.Kind, a.Description)
	if err != nil {
		return nil, err
	}
	return &CallResult{Content: fmt.Sprintf("Created the %s collection **%s**.", meta.Kind, meta.Name), Data: meta}, nil
}

func toolCollectionAdd(p *Plugin, raw json.RawMessage) (*CallResult, error) {
	var a struct {
		Name  string         `json:"name"`
		Entry map[string]any `json:"entry"`
		Line  string         `json:"line"`
	}
	if err := decode(raw, &a); err != nil {
		return nil, err
	}
	if a.Line != "" {
		if len(a.Entry) > 0 {
			return nil, argErr("give entry or line, not both")
		}
		rec, err := store.ParseRecordLine(a.Line)
		if err != nil {
			return nil, err
		}
		a.Entry = rec
	}
	if len(a.Entry) == 0 {
		return nil, argErr("entry must be a non-empty object")
	}
	rec, err := p.Store.AddRecord(a.Name, a.Entry)
	if err != nil {
		return nil, err
	}
	return &CallResult{Content: "Added to " + a.Name + ".", Data: rec}, nil
}

func toolRecordEdit(p *Plugin, raw json.RawMessage) (*CallResult, error) {
	var a struct {
		Name  string         `json:"name"`
		ID    string         `json:"id"`
		Entry map[string]any `json:"entry"`
		Line  string         `json:"line"`
	}
	if err := decode(raw, &a); err != nil {
		return nil, err
	}
	if err := required("id", a.ID); err != nil {
		return nil, err
	}
	var rec map[string]any
	var err error
	switch {
	case a.Line != "" && len(a.Entry) > 0:
		return nil, argErr("give entry or line, not both")
	case a.Line != "":
		rec, err = p.Store.EditRecordLine(a.Name, a.ID, a.Line)
	case len(a.Entry) > 0:
		rec, err = p.Store.EditRecord(a.Name, a.ID, a.Entry)
	default:
		return nil, argErr("entry must be a non-empty object")
	}
	if err != nil {
		return nil, err
	}
	return &CallResult{Content: "Edited the record in " + a.Name + ".", Data: rec}, nil
}

func toolRecordRemove(p *Plugin, raw json.RawMessage) (*CallResult, error) {
	var a struct{ Name, ID string }
	if err := decode(raw, &a); err != nil {
		return nil, err
	}
	if err := required("id", a.ID); err != nil {
		return nil, err
	}
	rec, err := p.Store.RemoveRecord(a.Name, a.ID)
	if err != nil {
		return nil, err
	}
	return &CallResult{Content: "Removed the record from " + a.Name + ". The journal's git history still has it.", Data: rec}, nil
}

func toolCollectionRename(p *Plugin, raw json.RawMessage) (*CallResult, error) {
	var a struct{ Name, To string }
	if err := decode(raw, &a); err != nil {
		return nil, err
	}
	meta, err := p.Store.RenameCollection(a.Name, a.To)
	if err != nil {
		return nil, err
	}
	return &CallResult{Content: fmt.Sprintf("Renamed to **%s**.", meta.Name), Data: meta}, nil
}

func toolCollectionDescribe(p *Plugin, raw json.RawMessage) (*CallResult, error) {
	var a struct{ Name, Description string }
	if err := decode(raw, &a); err != nil {
		return nil, err
	}
	meta, err := p.Store.DescribeCollection(a.Name, a.Description)
	if err != nil {
		return nil, err
	}
	return &CallResult{Content: fmt.Sprintf("Described **%s**.", meta.Name), Data: meta}, nil
}

func toolCollectionDelete(p *Plugin, raw json.RawMessage) (*CallResult, error) {
	var a struct{ Name string }
	if err := decode(raw, &a); err != nil {
		return nil, err
	}
	meta, err := p.Store.DeleteCollection(a.Name)
	if err != nil {
		return nil, err
	}
	return &CallResult{Content: fmt.Sprintf("Deleted the %s collection **%s**. The journal's git history still has it.", meta.Kind, meta.Name), Data: meta}, nil
}

func toolCollectionConvert(p *Plugin, raw json.RawMessage) (*CallResult, error) {
	var a struct {
		Name       string `json:"name"`
		To         string `json:"to"`
		DryRun     bool   `json:"dry_run"`
		NameField  string `json:"name_field"`
		DatesField string `json:"dates_field"`
	}
	if err := decode(raw, &a); err != nil {
		return nil, err
	}
	if a.To != "" && a.To != model.KindTracker {
		return nil, argErr("to must be tracker")
	}
	plan, err := p.Store.ConvertToTrackers(a.Name, store.ConvertOptions{NameField: a.NameField, DatesField: a.DatesField, DryRun: a.DryRun})
	if err != nil {
		return nil, err
	}
	var b strings.Builder
	switch {
	case a.DryRun:
		fmt.Fprintf(&b, "Dry run: nothing written. Converting %s would:\n", plan.From)
	case plan.Changed:
		fmt.Fprintf(&b, "Converted %s (left as it is):\n", plan.From)
	default:
		fmt.Fprintf(&b, "Nothing to do: every tracker from %s is already there with its days.\n", plan.From)
	}
	dates := plan.DatesField
	if dates == "" {
		dates = "(none: no field holds days, so the trackers start empty)"
	}
	fmt.Fprintf(&b, "  name field: %s; days field: %s\n", plan.NameField, dates)
	for _, t := range plan.Trackers {
		verb := "create"
		if t.Exists {
			verb = "add to"
		}
		if !a.DryRun {
			verb = map[string]string{"create": "created", "add to": "added to"}[verb]
		}
		if t.Exists && len(t.NewDays) == 0 {
			fmt.Fprintf(&b, "  tracker %q is already there with every day its %d records hold\n", t.Name, t.Records)
			continue
		}
		fmt.Fprintf(&b, "  %s tracker %q from %d records: %d new days", verb, t.Name, t.Records, len(t.NewDays))
		if n := len(t.NewDays); n > 0 {
			fmt.Fprintf(&b, " (%s to %s)", t.NewDays[0], t.NewDays[n-1])
		}
		if len(t.SkipDays) > 0 {
			fmt.Fprintf(&b, "; not read as days: %s", strings.Join(t.SkipDays, ", "))
		}
		b.WriteString("\n")
	}
	res := &CallResult{Content: b.String(), Data: plan}
	if a.DryRun || !plan.Changed {
		res.Changed = []string{}
	}
	return res, nil
}

func toolTrack(p *Plugin, raw json.RawMessage) (*CallResult, error) {
	var a struct {
		Tracker string `json:"tracker"`
		Date    string `json:"date"`
		On      *bool  `json:"on"`
	}
	if err := decode(raw, &a); err != nil {
		return nil, err
	}
	date, err := p.resolveDate(a.Date, p.today())
	if err != nil {
		return nil, err
	}
	on, err := p.Store.Track(a.Tracker, date, a.On)
	if err != nil {
		return nil, err
	}
	state := "cleared"
	if on {
		state = "filled"
	}
	return &CallResult{Content: fmt.Sprintf("%s %s: %s.", a.Tracker, date, state),
		Data: map[string]any{"tracker": a.Tracker, "date": date, "on": on}}, nil
}

func toolExport(p *Plugin, raw json.RawMessage) (*CallResult, error) {
	var a struct{ Target string }
	if err := decode(raw, &a); err != nil {
		return nil, err
	}
	target := a.Target
	if target == "" {
		cfg, err := p.Store.LoadConfig()
		if err != nil {
			return nil, err
		}
		target = cfg.ObsidianExportPath
	}
	if target == "" {
		return nil, argErr("no export target: set obsidian_export_path in the bujo config or give target")
	}
	if err := export.New(p.Store, target).ExportAll(); err != nil {
		return nil, err
	}
	return &CallResult{Content: "Exported to " + target + ".", Data: map[string]any{"target": target}}, nil
}

func toolUpgrade(p *Plugin, raw json.RawMessage) (*CallResult, error) {
	if err := decode(raw, &struct{}{}); err != nil {
		return nil, err
	}
	rep, err := p.Store.Upgrade()
	if err != nil {
		return nil, err
	}
	tidied := ""
	if rep.Tidied > 0 {
		tidied = fmt.Sprintf(" Tidied %d entries whose text repeated their own bullet or time.", rep.Tidied)
	}
	if rep.RecordIDs > 0 {
		tidied += fmt.Sprintf(" Gave ids to %s.", plural(rep.RecordIDs, "record", "records"))
	}
	if rep.Already {
		changed := []string{}
		if rep.Tidied > 0 {
			changed = entryViews
		} else if rep.RecordIDs > 0 {
			changed = recordViews
		}
		return &CallResult{Content: "This journal is already in the current layout." + tidied, Data: rep, Changed: changed}, nil
	}
	content := fmt.Sprintf("Upgraded: %d entries in %d months (%d migrated copies written out), %d future items, %d collections.",
		rep.Entries, rep.Months, rep.Copies, rep.Future, rep.Collections) + tidied
	return &CallResult{Content: content, Data: rep}, nil
}

// ─── Handlers: reading ──────────────────────────────────────────────────────

func toolList(p *Plugin, raw json.RawMessage) (*CallResult, error) {
	var a struct {
		Scope, Date, From, To, Month, Collection, Status, Type, Tag string
	}
	if err := decode(raw, &a); err != nil {
		return nil, err
	}
	f := store.Filter{Scope: model.Scope(a.Scope), Collection: a.Collection,
		Status: model.EntryStatus(a.Status), Type: model.EntryType(a.Type), Tag: a.Tag}
	if f.Scope == "" && a.Collection != "" {
		f.Scope = model.ScopeCollection
	}
	label := ""
	var err error
	switch f.Scope {
	case "", model.ScopeDay:
		if f.From, f.To, err = p.listRange(a.Date, a.From, a.To); err != nil {
			return nil, err
		}
		if label = f.From; f.To != f.From {
			label = f.From + " → " + f.To
		}
	case model.ScopeMonth:
		if f.Month, err = p.resolveMonth(a.Month, p.Store.ThisMonth()); err != nil {
			return nil, err
		}
		label = f.Month + " task page"
	case model.ScopeFuture:
		if f.Month, err = p.resolveMonth(a.Month, ""); err != nil {
			return nil, err
		}
		label = "future log"
	default:
		label = a.Collection
	}
	entries, err := p.Store.List(f)
	if err != nil {
		return nil, err
	}
	return &CallResult{Content: p.entriesMarkdown(label, entries, f.From != f.To), Data: entries}, nil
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

func toolSearch(p *Plugin, raw json.RawMessage) (*CallResult, error) {
	var a struct{ Query, Scope string }
	if err := decode(raw, &a); err != nil {
		return nil, err
	}
	if err := required("query", a.Query); err != nil {
		return nil, err
	}
	scope := model.Scope(a.Scope)
	switch a.Scope {
	case "", "all":
		scope = ""
	case "daily": // the name earlier versions used
		scope = model.ScopeDay
	case "day", "month", "future", "collection":
	default:
		return nil, argErr("scope must be all, day, month, future or collection")
	}
	found, err := p.Store.Search(a.Query, scope)
	if err != nil {
		return nil, err
	}
	var b strings.Builder
	fmt.Fprintf(&b, "## Search: %q\n\n", a.Query)
	if len(found) == 0 {
		b.WriteString("_Nothing found._\n")
	}
	for _, e := range found {
		b.WriteString(p.entryLine(e, true) + "\n")
	}
	return &CallResult{Content: b.String(), Data: found}, nil
}

func toolFutureList(p *Plugin, raw json.RawMessage) (*CallResult, error) {
	var a struct{ Month, Status string }
	if err := decode(raw, &a); err != nil {
		return nil, err
	}
	month, err := p.resolveMonth(a.Month, "")
	if err != nil {
		return nil, err
	}
	f := store.Filter{Scope: model.ScopeFuture, Month: month, Status: model.EntryStatus(a.Status)}
	switch a.Status {
	case "":
		f.Status = model.StatusOpen
	case "all":
		f.Status = ""
	case "open", "completed", "cancelled", "migrated":
	default:
		return nil, argErr("status must be open, completed, cancelled, migrated or all")
	}
	items, err := p.Store.List(f)
	if err != nil {
		return nil, err
	}
	return &CallResult{Content: p.entriesMarkdown("future log", items, false), Data: items}, nil
}

func toolMonthlyShow(p *Plugin, raw json.RawMessage) (*CallResult, error) {
	var a struct{ Month string }
	if err := decode(raw, &a); err != nil {
		return nil, err
	}
	month, err := p.resolveMonth(a.Month, p.Store.ThisMonth())
	if err != nil {
		return nil, err
	}
	ml, err := p.Store.GetMonth(month)
	if err != nil {
		return nil, err
	}
	tasks, err := p.Store.List(store.Filter{Scope: model.ScopeMonth, Month: month})
	if err != nil {
		return nil, err
	}
	var b strings.Builder
	if ml == nil {
		b.WriteString("## " + month + "\n\n_No theme or goals set._\n")
	} else {
		b.WriteString(monthMarkdown(*ml))
	}
	if len(tasks) > 0 {
		b.WriteString("\n### Task page\n\n")
		for _, e := range tasks {
			b.WriteString(p.entryLine(e, false) + "\n")
		}
	}
	return &CallResult{Content: b.String(), Data: map[string]any{"month": month, "log": ml, "tasks": tasks}}, nil
}

func toolReviewStatus(p *Plugin, raw json.RawMessage) (*CallResult, error) {
	var a struct{ Kind, Date, Month string }
	if err := decode(raw, &a); err != nil {
		return nil, err
	}
	if a.Kind == "" {
		a.Kind = model.ReviewDay
	}
	if a.Kind != model.ReviewDay && a.Kind != model.ReviewMonth {
		return nil, argErr("kind must be day or month")
	}
	key, err := p.reviewKey(a.Kind, a.Date, a.Month)
	if err != nil {
		return nil, err
	}
	st, err := p.Store.Review(a.Kind, key)
	if err != nil {
		return nil, err
	}
	var b strings.Builder
	fmt.Fprintf(&b, "## Review of %s: %d of %d decided", st.Key, st.Decided, st.Total)
	if st.Closed {
		b.WriteString(" (closed)")
	}
	b.WriteString("\n\n")
	if len(st.Undecided) == 0 {
		b.WriteString("_Nothing is undecided._\n")
	}
	for _, e := range st.Undecided {
		b.WriteString(p.entryLine(e, a.Kind == model.ReviewMonth) + "\n")
	}
	return &CallResult{Content: b.String(), Data: st}, nil
}

func toolCollectionShow(p *Plugin, raw json.RawMessage) (*CallResult, error) {
	var a struct{ Name string }
	if err := decode(raw, &a); err != nil {
		return nil, err
	}
	if a.Name == "" {
		idx, err := p.Store.Collections()
		if err != nil {
			return nil, err
		}
		var b strings.Builder
		b.WriteString("## Collections\n\n")
		if len(idx.Collections) == 0 {
			b.WriteString("_None._\n")
		}
		for _, c := range idx.Collections {
			b.WriteString("- **" + c.Name + "** (" + c.Kind + ")")
			if c.Description != "" {
				b.WriteString(": " + c.Description)
			}
			b.WriteString("\n")
		}
		return &CallResult{Content: b.String(), Data: idx.Collections}, nil
	}
	meta, err := p.Store.Collection(a.Name)
	if err != nil {
		return nil, argErr("%v", err)
	}
	switch meta.Kind {
	case model.KindTracker:
		days, err := p.Store.TrackerDays(meta.Slug)
		if err != nil {
			return nil, err
		}
		list := make([]string, 0, len(days))
		for d := range days {
			list = append(list, d)
		}
		sort.Strings(list)
		recent := list
		if len(recent) > 31 {
			recent = recent[len(recent)-31:]
		}
		content := fmt.Sprintf("## %s (tracker, %d days marked)\n\n%s\n", meta.Name, len(list), strings.Join(recent, ", "))
		return &CallResult{Content: content, Data: map[string]any{"collection": meta, "days": list}}, nil
	case model.KindBullets:
		entries, err := p.Store.List(store.Filter{Scope: model.ScopeCollection, Collection: meta.Name})
		if err != nil {
			return nil, err
		}
		return &CallResult{Content: p.entriesMarkdown(meta.Name, entries, false), Data: map[string]any{"collection": meta, "entries": entries}}, nil
	}
	page, err := p.Store.CollectionPage(meta)
	if err != nil {
		return nil, err
	}
	records := page.Records
	if records == nil {
		records = []map[string]any{}
	}
	out, _ := json.MarshalIndent(records, "", "  ")
	content := fmt.Sprintf("## %s (%d records)\n\n```json\n%s\n```\n", meta.Name, len(records), out)
	return &CallResult{Content: content, Data: map[string]any{"collection": meta, "records": records}}, nil
}

func toolStats(p *Plugin, raw json.RawMessage) (*CallResult, error) {
	var a struct{ Month string }
	if err := decode(raw, &a); err != nil {
		return nil, err
	}
	month, err := p.resolveMonth(a.Month, p.Store.ThisMonth())
	if err != nil {
		return nil, err
	}
	st, err := p.Store.MonthStats(month)
	if err != nil {
		return nil, err
	}
	var b strings.Builder
	fmt.Fprintf(&b, "## %s in numbers\n\n- Tasks: %d", month, st.Tasks)
	for _, s := range model.Statuses {
		if n := st.ByStatus[s]; n > 0 {
			fmt.Fprintf(&b, ", %d %s", n, s)
		}
	}
	fmt.Fprintf(&b, "\n- Events: %d\n- Notes: %d\n", st.Events, st.Notes)
	for _, m := range []struct {
		label string
		m     map[string]int
	}{{"Changes", st.Actions}, {"Made by", st.Origins}} {
		keys := make([]string, 0, len(m.m))
		for k := range m.m {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		parts := make([]string, 0, len(keys))
		for _, k := range keys {
			parts = append(parts, fmt.Sprintf("%d %s", m.m[k], k))
		}
		if len(parts) > 0 {
			fmt.Fprintf(&b, "- %s: %s\n", m.label, strings.Join(parts, ", "))
		}
	}
	return &CallResult{Content: b.String(), Data: st}, nil
}

func toolHistory(p *Plugin, raw json.RawMessage) (*CallResult, error) {
	var a struct{ ID string }
	if err := decode(raw, &a); err != nil {
		return nil, err
	}
	copies, err := p.Store.Thread(a.ID)
	if err != nil {
		return nil, err
	}
	thread := copies[0].Thread
	events, err := p.Store.Events(func(ev model.Event) bool { return ev.Thread == thread })
	if err != nil {
		return nil, err
	}
	var b strings.Builder
	fmt.Fprintf(&b, "## History of %q (migrated %d×)\n\n", copies[len(copies)-1].Text, len(copies)-1)
	for _, e := range copies {
		b.WriteString(p.entryLine(e, true) + "\n")
	}
	if len(events) > 0 {
		b.WriteString("\n### Changes\n\n")
		loc := p.Store.Location()
		for _, ev := range events {
			fmt.Fprintf(&b, "- %s %s `%s`", ev.At.In(loc).Format("2006-01-02 15:04"), ev.Action, ev.ID)
			if ev.FromStatus != "" && ev.FromStatus != ev.ToStatus {
				fmt.Fprintf(&b, " %s → %s", ev.FromStatus, ev.ToStatus)
			}
			b.WriteString(" (" + ev.Origin + ")\n")
		}
	}
	return &CallResult{Content: b.String(), Data: map[string]any{"thread": thread, "entries": copies, "events": events}}, nil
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
	tasks, err := p.Store.Stale(d, m)
	if err != nil {
		return nil, err
	}
	var b strings.Builder
	fmt.Fprintf(&b, "## Stale tasks (first logged %d+ days ago or migrated %d+ times)\n\n", d, m)
	if len(tasks) == 0 {
		b.WriteString("_None. Nothing is being put off._\n")
	}
	for _, t := range tasks {
		fmt.Fprintf(&b, "%s · first logged %s, open %d days\n", p.entryLine(t.Entry, true), t.First, t.DaysOpen)
	}
	return &CallResult{Content: b.String(), Data: tasks}, nil
}

// ─── Rendering ──────────────────────────────────────────────────────────────

// Bullet is an entry's bullet as plain text: the paper marks.
func Bullet(e model.Entry) string {
	switch e.Status {
	case model.StatusCompleted:
		return "[x]"
	case model.StatusMigrated:
		return "[>]"
	case model.StatusScheduled:
		return "[<]"
	case model.StatusCancelled:
		return "[-]"
	}
	switch e.Type {
	case model.TypeEvent:
		return "○"
	case model.TypeNote:
		return "—"
	}
	return "[ ]"
}

var sigMark = map[string]string{model.SigPriority: "*", model.SigInspiration: "!", model.SigExplore: "?"}

// where says which page an entry is on, in a few words.
func where(e model.Entry) string {
	switch e.Scope {
	case model.ScopeMonth:
		return e.Month + " task page"
	case model.ScopeFuture:
		switch {
		case e.Date != "":
			return "future " + e.Date
		case e.Month != "":
			return "future " + e.Month
		}
		return "future, someday"
	case model.ScopeCollection:
		return "collection " + e.Collection
	}
	return e.Date
}

// entryLine renders one entry as a Markdown list item; the id is always
// shown so the model can refer back to it.
func (p *Plugin) entryLine(e model.Entry, withPage bool) string {
	var b strings.Builder
	b.WriteString("- " + Bullet(e) + " ")
	for _, s := range e.Signifiers {
		b.WriteString(sigMark[s] + " ")
	}
	if e.Time != "" {
		b.WriteString(e.Time + " ")
	}
	b.WriteString(e.Text)
	if len(e.Tags) > 0 {
		b.WriteString(" #" + strings.Join(e.Tags, " #"))
	}
	if n := p.Store.Hops(e); n > 0 {
		fmt.Fprintf(&b, " (migrated %d×)", n)
	}
	b.WriteString(" `" + e.ID + "`")
	if withPage {
		b.WriteString(" · " + where(e))
	}
	return b.String()
}

func (p *Plugin) entriesMarkdown(label string, es []model.Entry, multiDay bool) string {
	var b strings.Builder
	b.WriteString("## BuJo · " + label + "\n\n")
	if len(es) == 0 {
		b.WriteString("_No entries._\n")
		return b.String()
	}
	depth := map[string]int{}
	day := ""
	for _, e := range es {
		if multiDay && e.Date != day {
			day = e.Date
			b.WriteString("\n### " + day + "\n\n")
		}
		d := 0
		if pd, ok := depth[e.Parent]; ok && e.Parent != "" {
			d = pd + 1
		}
		depth[e.ID] = d
		b.WriteString(strings.Repeat("  ", d) + p.entryLine(e, e.Scope == model.ScopeFuture) + "\n")
	}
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

// IsArgError reports whether err is a caller's mistake in a tool's arguments.
func IsArgError(err error) bool {
	var a errArgs
	return errors.As(err, &a)
}
