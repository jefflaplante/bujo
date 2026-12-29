package conduit

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/jefflaplante/aegis-plugin-sdk/pathsreport"
	"github.com/jefflaplante/aegis-plugin-sdk/plugin"
	"github.com/jefflaplante/aegis-plugin-sdk/protocol"
	"github.com/jefflaplante/aegis-plugin-sdk/schema"
	"github.com/jefflaplante/bujo/internal/export"
	"github.com/jefflaplante/bujo/internal/model"
	"github.com/jefflaplante/bujo/internal/store"
)

// Journal is one journal served as a Conduit plugin. Every tool is also a
// CLI command (cmd/tools.go builds the commands from the plugin's tools),
// so the command line, the agent and a tap on a tile all run the same code.
type Journal struct {
	Store   *store.Store
	Version string
	// DirFlag is the --dir flag the journal's directory came from, empty
	// when none was given, for the paths report.
	DirFlag string
}

// Plugin is the journal's side of the Conduit plugin protocol.
func (j *Journal) Plugin() *plugin.Plugin {
	return &plugin.Plugin{
		Name:        "bujo",
		Version:     j.Version,
		Description: "Bullet journal: daily log, monthly log, future log, collections, trackers and the daily and monthly reflection.",
		Guide:       forPerson(guide),
		Tools:       j.tools(),
		Views:       j.views(),
		Check:       j.check,
		// The journal is locked for every call and view; paths takes no lock.
		Open:    j.open,
		Refused: refused,
		Paths:   func() *pathsreport.Report { return PathsReport(j.DirFlag, j.Version) },
	}
}

// check fails the load, not every later call: Conduit then reports the
// plugin as not loaded with this message, and the agent (which has no
// shell) never gets tools that cannot work. Nothing is created here, so a
// mistyped BUJO_DIR is not silently a new, empty journal. A journal in the
// old layout still loads: its tools then say "run bujo upgrade", and the
// upgrade tool does it.
func (j *Journal) check() error {
	if protocol.InstanceMember() != "" {
		return nil // open makes a member's journal
	}
	if !j.Store.IsInitialized() {
		return fmt.Errorf("no bujo journal in %s: run `bujo init --dir %s`, or point BUJO_DIR at your journal", j.Store.Dir, j.Store.Dir)
	}
	return nil
}

// open locks the journal for one call or view. A household member's own
// instance starts with an empty private directory and nobody to run `bujo
// init` in it, so the journal is made here, once.
func (j *Journal) open() (func(), error) {
	unlock, err := j.Store.Lock()
	if err != nil {
		return nil, err
	}
	if protocol.InstanceMember() != "" && !j.Store.IsInitialized() {
		if _, err := store.InitPrivate(j.Store.Dir); err != nil {
			unlock()
			return nil, err
		}
	}
	return unlock, nil
}

// refused says which of the store's errors the caller can fix: those are
// a tool failure. Any other (a file that cannot be read or written, one
// that does not parse, a failed commit) is a protocol failure.
func refused(err error) (string, bool) {
	if store.IsInvalid(err) {
		return err.Error(), true
	}
	return "", false
}

// handler runs one tool over the journal.
type handler func(j *Journal, c *plugin.Call) (*plugin.Result, error)

// toolDef is one tool with its handler.
type toolDef struct {
	plugin.Tool
	run handler
}

// forPerson words a text for whose journal it is: the texts say "the
// owner", which in a household member's instance would be somebody else.
func forPerson(text string) string {
	if protocol.InstanceMember() == "" {
		return text
	}
	return strings.ReplaceAll(text, "the owner", "the user")
}

// tools is every tool, each run by adapt. A household member has no
// export: it writes to a folder outside the journal.
func (j *Journal) tools() []plugin.Tool {
	defs := toolDefs()
	out := make([]plugin.Tool, 0, len(defs))
	for _, d := range defs {
		if d.Name == "export" && protocol.InstanceMember() != "" {
			continue
		}
		t := d.Tool
		t.Description = forPerson(t.Description)
		t.Run = j.adapt(t.Name, d.run)
		out = append(out, t)
	}
	return out
}

// adapt runs a handler for one call: the call's origin goes on the events
// the journal records, and every tool but upgrade needs a journal in the
// current layout.
func (j *Journal) adapt(name string, run handler) plugin.Handler {
	return func(c *plugin.Call) (*plugin.Result, error) {
		j.Store.Origin = c.Origin()
		if name != "upgrade" {
			if err := j.Store.Ready(); err != nil {
				return nil, err
			}
		}
		res, err := run(j, c)
		if err != nil {
			return nil, err
		}
		res.OK = true
		return res, nil
	}
}

func (j *Journal) now() time.Time { return j.Store.Clock() }

func (j *Journal) today() string { return j.Store.Today() }

// resolveDate accepts today, tomorrow, yesterday or YYYY-MM-DD; "" is def.
func (j *Journal) resolveDate(s, def string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "":
		return def, nil
	case "today":
		return j.today(), nil
	case "tomorrow":
		return j.now().AddDate(0, 0, 1).Format("2006-01-02"), nil
	case "yesterday":
		return j.now().AddDate(0, 0, -1).Format("2006-01-02"), nil
	}
	if _, err := time.Parse("2006-01-02", s); err != nil {
		return "", plugin.Refuse("date %q: use YYYY-MM-DD, today, tomorrow or yesterday", s)
	}
	return s, nil
}

// resolveMonth accepts YYYY-MM, this, next or last; "" is def.
func (j *Journal) resolveMonth(s, def string) (string, error) {
	first := time.Date(j.now().Year(), j.now().Month(), 1, 0, 0, 0, 0, j.now().Location())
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
		return "", plugin.Refuse("month %q: use YYYY-MM, this, next or last", s)
	}
	return s, nil
}

func required(name, v string) error {
	if strings.TrimSpace(v) == "" {
		return plugin.Refuse("%s is required", name)
	}
	return nil
}

// ─── Schemas ────────────────────────────────────────────────────────────────

var (
	idArg    = schema.String("Entry id, or a unique prefix of it (as shown in list output)")
	dateArg  = "YYYY-MM-DD, today, tomorrow or yesterday"
	monthArg = "YYYY-MM, this, next or last"
	scopeArg = schema.String("Which page: day (default), month (the month's task page), future (the future log) or collection", "day", "month", "future", "collection")
	sigNames = []string{model.SigPriority, model.SigInspiration, model.SigExplore}
	statuses = []string{"open", "completed", "migrated", "scheduled", "cancelled", "logged"}
)

// count is a whole number of at least 0.
func count(desc string) map[string]any { return schema.With(schema.Integer(desc), "minimum", 0) }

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

// toolDefs lists every tool. paths is the SDK's (Plugin.Paths).
func toolDefs() []toolDef {
	placeProps := func(props map[string]any) map[string]any {
		props["scope"] = scopeArg
		props["date"] = schema.String("Day (" + dateArg + "; default today), or a future entry's target day")
		props["month"] = schema.String("Month page or future target month (" + monthArg + ")")
		props["collection"] = schema.String("Collection name: write the entry on that collection's page")
		props["parent"] = schema.String("Id of the entry on the same page to nest this one under")
		return props
	}
	return []toolDef{
		{plugin.Tool{Name: "log", Effect: plugin.Write, Changes: entryViews,
			Description: "Rapid logging: write one line. A leading `.` makes a task (the default), `o` an event, `-` a note; leading `*` `!` `?` mark priority, inspiration, explore; `@HH:MM` sets the time and `#tag` words become tags.",
			Input: schema.Object(placeProps(map[string]any{
				"text": schema.String("The line, e.g. `* . renew the Acme certificate #ops` or `o standup @09:30`"),
			}), "text"), Arg: "text"}, toolLog},
		{plugin.Tool{Name: "add", Effect: plugin.Write, Changes: entryViews,
			Description: "Add a task, event or note with each field given separately (log is shorter).",
			Input: schema.Object(placeProps(map[string]any{
				"text":       schema.String("What to write"),
				"type":       schema.String("Entry type (default task)", "task", "event", "note"),
				"time":       schema.String("HH:MM, mainly for events"),
				"priority":   schema.Boolean("Mark as priority"),
				"signifiers": schema.Array("Signifiers", map[string]any{"type": "string", "enum": sigNames}),
				"tags":       schema.Strings("Tags"),
			}), "text")}, toolAdd},
		{plugin.Tool{Name: "list", Effect: plugin.Read,
			Description: "List a page in the order it was logged: a day or range of days (default today), a month's task page, the future log or a collection.",
			Input: schema.Object(map[string]any{
				"scope":      scopeArg,
				"date":       schema.String("Day: " + dateArg + ", or week (default today). Ignored when from/to are given"),
				"from":       schema.String("Range start, YYYY-MM-DD"),
				"to":         schema.String("Range end, YYYY-MM-DD"),
				"month":      schema.String("Month page or future target month (" + monthArg + ")"),
				"collection": schema.String("Collection name"),
				"status":     schema.String("Only entries with this status", statuses...),
				"type":       schema.String("Only entries of this type", "task", "event", "note"),
				"tag":        schema.String("Only entries with this tag"),
			})}, toolList},
		{plugin.Tool{Name: "search", Effect: plugin.Read,
			Description: "Search entries by text (case-insensitive substring) on every page, or one kind of page.",
			Input: schema.Object(map[string]any{
				"query": schema.String("Text to find"),
				"scope": schema.String("Where to look (default all)", "all", "day", "month", "future", "collection"),
			}, "query"), Arg: "query"}, toolSearch},
		{plugin.Tool{Name: "complete", Effect: plugin.Write, Changes: entryViews,
			Description: "Mark an open task done.",
			Input:       schema.Object(map[string]any{"id": idArg}, "id"), Arg: "id"}, entryTool("Completed", (*store.Store).Complete)},
		{plugin.Tool{Name: "reopen", Effect: plugin.Write, Changes: entryViews,
			Description: "Take back a complete or a cancel: the entry is open (or logged) again.",
			Input:       schema.Object(map[string]any{"id": idArg}, "id"), Arg: "id"}, entryTool("Reopened", (*store.Store).Reopen)},
		{plugin.Tool{Name: "cancel", Effect: plugin.Write, Changes: entryViews,
			Description: "Strike an entry: a task no longer worth doing, an event that did not happen, a note that was wrong. It stays on its page, struck through.",
			Input:       schema.Object(map[string]any{"id": idArg}, "id"), Arg: "id"}, entryTool("Struck", (*store.Store).Cancel)},
		{plugin.Tool{Name: "edit", Effect: plugin.Write, Changes: entryViews,
			Description: "Change an entry's text, time, type or tags. Only the fields given change; a note that turns out to be a task takes type task.",
			Input: schema.Object(map[string]any{
				"id":   idArg,
				"text": schema.String("New text"),
				"time": schema.String("HH:MM, or empty to clear"),
				"type": schema.String("New type", "task", "event", "note"),
				"tags": schema.Strings("Tags (replaces the list)"),
			}, "id"), Arg: "id"}, toolEdit},
		{plugin.Tool{Name: "signify", Effect: plugin.Write, Changes: entryViews,
			Description: "Set, clear or toggle a signifier in an entry's margin: priority, inspiration or explore.",
			Input: schema.Object(map[string]any{
				"id":        idArg,
				"signifier": schema.String("Which signifier", sigNames...),
				"on":        schema.Boolean("true sets it, false clears it; leave out to toggle"),
			}, "id", "signifier"), Arg: "id"}, toolSignify},
		{plugin.Tool{Name: "migrate", Effect: plugin.Write, Changes: entryViews,
			Description: "Move an open task forward. The task stays on its page marked migrated and an open copy is written on the target: a day (default tomorrow), `month` for this month's task page, or a collection. A task already migrated `rewrite_after` times (default 3) is refused unless `rewrite` gives its text written out again; ask the owner whether it is still worth doing before you rewrite.",
			Input: schema.Object(map[string]any{
				"id":         idArg,
				"to":         schema.String("Target: a day (" + dateArg + "; default tomorrow), or `month` / YYYY-MM for a month's task page"),
				"collection": schema.String("Collection name: migrate into this collection instead"),
				"rewrite":    schema.String("The task rewritten; the copy takes this text"),
			}, "id"), Arg: "id"}, toolMigrate},
		{plugin.Tool{Name: "schedule", Effect: plugin.Write, Changes: entryViews,
			Description: "Send an open task to the future log. The task stays on its page marked scheduled and an open copy is written in the future log for a month or a day; with neither it is someday. An entry already in the future log only gets the new target.",
			Input: schema.Object(map[string]any{
				"id":    idArg,
				"month": schema.String("Target month (" + monthArg + ", or +1 for one month later than now)"),
				"date":  schema.String("Target day, YYYY-MM-DD"),
			}, "id"), Arg: "id"}, toolSchedule},
		{plugin.Tool{Name: "pull", Effect: plugin.Write, Changes: entryViews,
			Description: "Bring a future-log or month-page entry nearer: it is marked migrated and an open copy is written on today, or on this month's task page with to month.",
			Input: schema.Object(map[string]any{
				"id": idArg,
				"to": schema.String("Where the copy goes (default: this month for a future entry, today for a month entry)", "today", "month"),
			}, "id"), Arg: "id"}, toolPull},
		{plugin.Tool{Name: "future_list", Effect: plugin.Read,
			Description: "List the future log: items for later months and someday.",
			Input: schema.Object(map[string]any{
				"month":  schema.String("Only this month (" + monthArg + ")"),
				"status": schema.String("Only this status (default open)", "open", "completed", "cancelled", "migrated", "all"),
			})}, toolFutureList},
		{plugin.Tool{Name: "future_add", Effect: plugin.Write, Changes: futureViews,
			Description: "Add an item to the future log for a month or a day; with neither it is someday.",
			Input: schema.Object(map[string]any{
				"text":     schema.String("What to write (rapid-logging marks work as in log)"),
				"month":    schema.String("Target month (" + monthArg + ")"),
				"date":     schema.String("Target day, YYYY-MM-DD"),
				"priority": schema.Boolean("Mark as priority"),
				"tags":     schema.Strings("Tags"),
			}, "text"), Arg: "text"}, toolFutureAdd},
		{plugin.Tool{Name: "future_complete", Effect: plugin.Write, Changes: futureViews,
			Description: "Mark a future log item done (the same as complete).",
			Input:       schema.Object(map[string]any{"id": idArg}, "id"), Arg: "id"}, entryTool("Completed", (*store.Store).Complete)},
		{plugin.Tool{Name: "monthly_show", Effect: plugin.Read,
			Description: "Show a month's theme, goals, focus and reflection, and its task page.",
			Input:       schema.Object(map[string]any{"month": schema.String(monthArg + " (default this month)")})}, toolMonthlyShow},
		{plugin.Tool{Name: "monthly_set", Effect: plugin.Write, Changes: []string{"month"},
			Description: "Set a month's theme, goals, focus or reflection. Only the fields given change; goals replaces the whole list.",
			Input: schema.Object(map[string]any{
				"month":      schema.String(monthArg + " (default this month)"),
				"theme":      schema.String("Theme"),
				"goals":      schema.Strings("Goals (replaces the list)"),
				"focus":      schema.String("Focus"),
				"reflection": schema.String("End-of-month reflection"),
			})}, toolMonthlySet},
		{plugin.Tool{Name: "review_status", Effect: plugin.Read,
			Description: "What is still undecided on a day or in a month: the open tasks that need a mark (done, migrated, scheduled or struck) before it can be closed. Nothing rolls over by itself.",
			Input: schema.Object(map[string]any{
				"kind":  schema.String("day (default) or month", "day", "month"),
				"date":  schema.String("The day (" + dateArg + "; default today)"),
				"month": schema.String("The month (" + monthArg + "; default this month)"),
			})}, toolReviewStatus},
		{plugin.Tool{Name: "review_close", Effect: plugin.Write, Changes: []string{"today", "ritual", "month", "migration"},
			Description: "Close a day or a month, or with kind morning say the day is set. A day or month with undecided tasks is refused unless force. reflection is saved as a note tagged reflection.",
			Input: schema.Object(map[string]any{
				"kind":       schema.String("day (default), month or morning", "day", "month", "morning"),
				"date":       schema.String("The day (" + dateArg + "; default today)"),
				"month":      schema.String("The month (" + monthArg + "; default this month)"),
				"reflection": schema.String("One line about the day or month"),
				"force":      schema.Boolean("Close although tasks are undecided"),
			})}, toolReviewClose},
		{plugin.Tool{Name: "reflect", Effect: plugin.Write, Changes: []string{"today", "ritual", "month"},
			Description: "Write one line about a day (default today) or a month: a note tagged reflection. * ! ? at its start are signifiers, as in log. It does not close the day; review_close does.",
			Input: schema.Object(map[string]any{
				"text":  schema.String("The reflection"),
				"date":  schema.String("The day (" + dateArg + "; default today)"),
				"month": schema.String("Reflect on a month instead (" + monthArg + ")"),
			}, "text"), Arg: "text"}, toolReflect},
		{plugin.Tool{Name: "collection_show", Effect: plugin.Read,
			Description: "Without name: the index of collections. With name: that collection's page (bullets), records or tracker marks.",
			Input:       schema.Object(map[string]any{"name": schema.String("Collection name")}), Arg: "name"}, toolCollectionShow},
		{plugin.Tool{Name: "collection_create", Effect: plugin.Write, Changes: []string{"collections", "trackers"},
			Description: "Create a collection: bullets (a page of entries, the default), records (freeform objects such as birthdays) or tracker (one mark per day, such as a habit).",
			Input: schema.Object(map[string]any{
				"name":        schema.String("Collection name"),
				"kind":        schema.String("Kind (default bullets)", "bullets", "records", "tracker"),
				"description": schema.String("What it is for"),
				"line":        schema.String("Instead of name and kind: the collection as typed on a tile, a name, or `records:` or `tracker:` before it for those kinds"),
			}), Arg: "name"}, toolCollectionCreate},
		{plugin.Tool{Name: "collection_add", Effect: plugin.Write, Changes: recordViews,
			Description: "Add a record (a JSON object of fields) to a records collection. For a bullets collection use log with collection.",
			Input: schema.Object(map[string]any{
				"name":  schema.String("Collection name"),
				"entry": schema.AnyObject("The record's fields"),
				"line":  schema.String("Instead of entry: the record as typed, `key: value; key: value`, or plain text (stored as text)"),
			}, "name"), Arg: "name"}, toolCollectionAdd},
		{plugin.Tool{Name: "collection_record_edit", Effect: plugin.Write, Changes: recordViews,
			Description: "Replace the fields of one record of a records collection. The record is named by its id (the `_id` collection_show prints, or a unique prefix of it).",
			Input: schema.Object(map[string]any{
				"name":  schema.String("Collection name"),
				"id":    schema.String("The record's id"),
				"entry": schema.AnyObject("The record's new fields, all of them"),
				"line":  schema.String("Instead of entry: the record as typed, `key: value; key: value`, or plain text"),
			}, "name", "id"), Arg: "name"}, toolRecordEdit},
		{plugin.Tool{Name: "collection_record_remove", Effect: plugin.Write, Changes: recordViews,
			Description: "Remove one record from a records collection, by its id. The record is gone from the journal's files; the journal's git history still has it.",
			Input: schema.Object(map[string]any{
				"name": schema.String("Collection name"),
				"id":   schema.String("The record's id"),
			}, "name", "id"), Arg: "name"}, toolRecordRemove},
		{plugin.Tool{Name: "collection_rename", Effect: plugin.Write, Changes: allViews,
			Description: "Give a collection a new name. Its entries, records or marks stay with it.",
			Input: schema.Object(map[string]any{
				"name": schema.String("The collection's current name"),
				"to":   schema.String("Its new name"),
			}, "name", "to"), Arg: "name"}, toolCollectionRename},
		{plugin.Tool{Name: "collection_describe", Effect: plugin.Write, Changes: recordViews,
			Description: "Set what a collection is for: the line under its name in the index. An empty description clears it.",
			Input: schema.Object(map[string]any{
				"name":        schema.String("Collection name"),
				"description": schema.String("What it is for"),
			}, "name"), Arg: "name"}, toolCollectionDescribe},
		{plugin.Tool{Name: "collection_delete", Effect: plugin.Write, Changes: allViews,
			Description: "Delete a collection and everything in it: its entries, records or marks. Nothing of it stays in the journal's files; the journal's git history still has it (`git revert` the delete's commit brings it back). Ask the owner before calling this.",
			Input:       schema.Object(map[string]any{"name": schema.String("Collection name")}, "name"), Arg: "name"}, toolCollectionDelete},
		{plugin.Tool{Name: "collection_convert", Effect: plugin.Write, Changes: []string{"collections", "trackers"},
			Description: "Turn a records collection of habits into trackers: one tracker per distinct name, marked on the days its records hold. The records collection is left as it is; run it again and nothing changes. Use dry_run first to see what it would make.",
			Input: schema.Object(map[string]any{
				"name":        schema.String("The records collection"),
				"to":          schema.String("What to turn it into", "tracker"),
				"dry_run":     schema.Boolean("Only say what it would make"),
				"name_field":  schema.String("The record field naming each habit (default: name, habit, title, tracker or text)"),
				"dates_field": schema.String("The record field holding the days it was done (default: the one field that holds days)"),
			}, "name"), Arg: "name"}, toolCollectionConvert},
		{plugin.Tool{Name: "track", Effect: plugin.Write, Changes: []string{"trackers", "collections", "collection"},
			Description: "Mark a tracker's day: on true fills it, false clears it, left out toggles.",
			Input: schema.Object(map[string]any{
				"tracker": schema.String("Tracker name"),
				"date":    schema.String("The day (" + dateArg + "; default today)"),
				"on":      schema.Boolean("true fills the day, false clears it; leave out to toggle"),
			}, "tracker"), Arg: "tracker"}, toolTrack},
		{plugin.Tool{Name: "stats", Effect: plugin.Read,
			Description: "A month in numbers: tasks by what became of them, events, notes, and the month's changes by command and by origin (cli, tap, agent).",
			Input:       schema.Object(map[string]any{"month": schema.String(monthArg + " (default this month)")})}, toolStats},
		{plugin.Tool{Name: "history", Effect: plugin.Read,
			Description: "One task's whole thread: every copy it left as it was migrated or scheduled, and every change made to them.",
			Input:       schema.Object(map[string]any{"id": idArg}, "id"), Arg: "id"}, toolHistory},
		{plugin.Tool{Name: "stale", Effect: plugin.Read,
			Description: "Open tasks that keep being put off: first logged many days ago or migrated many times.",
			Input: schema.Object(map[string]any{
				"days":       count("Days since first logged (default from bujo config)"),
				"migrations": count("Times migrated (default from bujo config)"),
			})}, toolStale},
		{plugin.Tool{Name: "export", Effect: plugin.Write,
			Description: "Write the journal as Markdown files for Obsidian, to the configured export path.",
			Input:       schema.Object(map[string]any{"target": schema.String("Directory to write to (default: obsidian_export_path from bujo config)")})}, toolExport},
		{plugin.Tool{Name: "upgrade", Effect: plugin.Write, Changes: entryViews,
			Description: "Bring a journal up to date, in place: convert the old single-file layout to the current one, and give an id to every record written before records had ids. Does nothing to a journal that is already current.",
			Input:       schema.None()}, toolUpgrade},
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

func (j *Journal) placed(spec store.AddSpec, a placeArgs) (store.AddSpec, error) {
	var err error
	spec.Scope, spec.Collection, spec.Parent = model.Scope(a.Scope), a.Collection, a.Parent
	if spec.Date, err = j.resolveDate(a.Date, ""); err != nil {
		return spec, err
	}
	if spec.Month, err = j.resolveMonth(a.Month, ""); err != nil {
		return spec, err
	}
	return spec, nil
}

func (j *Journal) added(spec store.AddSpec) (*plugin.Result, error) {
	e, err := j.Store.Add(spec)
	if err != nil {
		return nil, err
	}
	return &plugin.Result{Content: "Added:\n" + j.entryLine(*e, true), Data: e, Changed: changedBy(e)}, nil
}

func toolLog(j *Journal, c *plugin.Call) (*plugin.Result, error) {
	var a struct {
		Text string `json:"text"`
		placeArgs
	}
	if err := c.Decode(&a); err != nil {
		return nil, err
	}
	spec, err := j.placed(store.ParseRapid(a.Text), a.placeArgs)
	if err != nil {
		return nil, err
	}
	return j.added(spec)
}

func toolAdd(j *Journal, c *plugin.Call) (*plugin.Result, error) {
	var a struct {
		Text       string   `json:"text"`
		Type       string   `json:"type"`
		Time       string   `json:"time"`
		Priority   bool     `json:"priority"`
		Signifiers []string `json:"signifiers"`
		Tags       []string `json:"tags"`
		placeArgs
	}
	if err := c.Decode(&a); err != nil {
		return nil, err
	}
	spec := store.AddSpec{Type: model.EntryType(a.Type), Text: a.Text, Time: a.Time, Signifiers: a.Signifiers, Tags: a.Tags}
	if a.Priority {
		spec.Signifiers = append([]string{model.SigPriority}, spec.Signifiers...)
	}
	spec, err := j.placed(spec, a.placeArgs)
	if err != nil {
		return nil, err
	}
	return j.added(spec)
}

// entryTool is a tool that takes an id and changes that one entry.
func entryTool(verb string, op func(*store.Store, string) (*model.Entry, error)) handler {
	return func(j *Journal, c *plugin.Call) (*plugin.Result, error) {
		var a struct{ ID string }
		if err := c.Decode(&a); err != nil {
			return nil, err
		}
		if err := required("id", a.ID); err != nil {
			return nil, err
		}
		e, err := op(j.Store, a.ID)
		if err != nil {
			return nil, err
		}
		return &plugin.Result{Content: verb + ":\n" + j.entryLine(*e, true), Data: e, Changed: changedBy(e)}, nil
	}
}

func toolEdit(j *Journal, c *plugin.Call) (*plugin.Result, error) {
	var a struct {
		ID   string    `json:"id"`
		Text *string   `json:"text"`
		Time *string   `json:"time"`
		Type *string   `json:"type"`
		Tags *[]string `json:"tags"`
	}
	if err := c.Decode(&a); err != nil {
		return nil, err
	}
	spec := store.EditSpec{Text: a.Text, Time: a.Time, Tags: a.Tags}
	if a.Type != nil {
		t := model.EntryType(*a.Type)
		spec.Type = &t
	}
	e, err := j.Store.Edit(a.ID, spec)
	if err != nil {
		return nil, err
	}
	return &plugin.Result{Content: "Edited:\n" + j.entryLine(*e, true), Data: e, Changed: changedBy(e)}, nil
}

func toolSignify(j *Journal, c *plugin.Call) (*plugin.Result, error) {
	var a struct {
		ID        string `json:"id"`
		Signifier string `json:"signifier"`
		On        *bool  `json:"on"`
	}
	if err := c.Decode(&a); err != nil {
		return nil, err
	}
	e, err := j.Store.Signify(a.ID, a.Signifier, a.On)
	if err != nil {
		return nil, err
	}
	return &plugin.Result{Content: "Marked:\n" + j.entryLine(*e, true), Data: e, Changed: changedBy(e)}, nil
}

// moved reports an entry that left a copy behind.
func (j *Journal) moved(verb string, orig, copy *model.Entry, err error) (*plugin.Result, error) {
	if err != nil {
		return nil, err
	}
	content := fmt.Sprintf("%s:\n%s\nNow:\n%s", verb, j.entryLine(*orig, true), j.entryLine(*copy, true))
	return &plugin.Result{Content: content, Data: map[string]any{"original": orig, "entry": copy}, Changed: changedBy(orig, copy)}, nil
}

func toolMigrate(j *Journal, c *plugin.Call) (*plugin.Result, error) {
	var a struct {
		ID         string `json:"id"`
		To         string `json:"to"`
		Collection string `json:"collection"`
		Rewrite    string `json:"rewrite"`
	}
	if err := c.Decode(&a); err != nil {
		return nil, err
	}
	spec := store.MigrateSpec{Collection: a.Collection, Rewrite: a.Rewrite}
	to := strings.ToLower(strings.TrimSpace(a.To))
	switch {
	case a.Collection != "":
		if to != "" {
			return nil, plugin.Refuse("give either to or collection, not both")
		}
	case to == "month":
		spec.ToMonth = j.Store.ThisMonth()
	case len(to) == 7 || to == "this" || to == "next":
		m, err := j.resolveMonth(to, "")
		if err != nil {
			return nil, err
		}
		spec.ToMonth = m
	default:
		d, err := j.resolveDate(to, j.now().AddDate(0, 0, 1).Format("2006-01-02"))
		if err != nil {
			return nil, err
		}
		spec.ToDate = d
	}
	orig, copy, err := j.Store.Migrate(a.ID, spec)
	return j.moved("Migrated", orig, copy, err)
}

func toolSchedule(j *Journal, c *plugin.Call) (*plugin.Result, error) {
	var a struct{ ID, Month, Date string }
	if err := c.Decode(&a); err != nil {
		return nil, err
	}
	if err := required("id", a.ID); err != nil {
		return nil, err
	}
	e, err := j.Store.Get(a.ID)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(a.Month) == "+1" {
		// One month after the entry's own target, or after this month.
		base := j.Store.ThisMonth()
		if e.Scope == model.ScopeFuture && e.Month != "" {
			base = e.Month
		}
		t, err := time.Parse("2006-01", base)
		if err != nil {
			return nil, plugin.Refuse("month %q cannot be pushed", base)
		}
		a.Month, a.Date = t.AddDate(0, 1, 0).Format("2006-01"), ""
	}
	month, err := j.resolveMonth(a.Month, "")
	if err != nil {
		return nil, err
	}
	date, err := j.resolveDate(a.Date, "")
	if err != nil {
		return nil, err
	}
	if e.Scope == model.ScopeFuture {
		// Already in the future log: only its target moves.
		got, err := j.Store.Reschedule(a.ID, month, date)
		if err != nil {
			return nil, err
		}
		return &plugin.Result{Content: "Rescheduled:\n" + j.entryLine(*got, true), Data: map[string]any{"entry": got}, Changed: changedBy(got)}, nil
	}
	orig, copy, err := j.Store.Schedule(a.ID, month, date)
	return j.moved("Scheduled", orig, copy, err)
}

func toolReflect(j *Journal, c *plugin.Call) (*plugin.Result, error) {
	var a struct{ Text, Date, Month string }
	if err := c.Decode(&a); err != nil {
		return nil, err
	}
	if err := required("text", a.Text); err != nil {
		return nil, err
	}
	spec := store.Reflection(a.Text)
	if a.Month != "" {
		m, err := j.resolveMonth(a.Month, "")
		if err != nil {
			return nil, err
		}
		spec.Scope, spec.Month = model.ScopeMonth, m
	} else {
		d, err := j.resolveDate(a.Date, j.today())
		if err != nil {
			return nil, err
		}
		spec.Date = d
	}
	e, err := j.Store.Add(spec)
	if err != nil {
		return nil, err
	}
	return &plugin.Result{Content: "Reflection saved:\n" + j.entryLine(*e, true), Data: e, Changed: changedBy(e)}, nil
}

func toolPull(j *Journal, c *plugin.Call) (*plugin.Result, error) {
	var a struct{ ID, To string }
	if err := c.Decode(&a); err != nil {
		return nil, err
	}
	e, err := j.Store.Get(a.ID)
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
		return nil, plugin.Refuse("to must be today or month")
	}
	orig, copy, err := j.Store.Pull(a.ID, toMonth)
	return j.moved("Pulled", orig, copy, err)
}

func toolFutureAdd(j *Journal, c *plugin.Call) (*plugin.Result, error) {
	var a struct {
		Text     string   `json:"text"`
		Month    string   `json:"month"`
		Date     string   `json:"date"`
		Priority bool     `json:"priority"`
		Tags     []string `json:"tags"`
	}
	if err := c.Decode(&a); err != nil {
		return nil, err
	}
	spec := store.ParseRapid(a.Text)
	spec.Tags = append(spec.Tags, a.Tags...)
	if a.Priority {
		spec.Signifiers = append(spec.Signifiers, model.SigPriority)
	}
	spec, err := j.placed(spec, placeArgs{Scope: "future", Date: a.Date, Month: a.Month})
	if err != nil {
		return nil, err
	}
	return j.added(spec)
}

func toolMonthlySet(j *Journal, c *plugin.Call) (*plugin.Result, error) {
	var a struct {
		Month      string   `json:"month"`
		Theme      string   `json:"theme"`
		Goals      []string `json:"goals"`
		Focus      string   `json:"focus"`
		Reflection string   `json:"reflection"`
	}
	if err := c.Decode(&a); err != nil {
		return nil, err
	}
	month, err := j.resolveMonth(a.Month, j.Store.ThisMonth())
	if err != nil {
		return nil, err
	}
	if a.Theme == "" && a.Goals == nil && a.Focus == "" && a.Reflection == "" {
		return nil, plugin.Refuse("give at least one of theme, goals, focus or reflection")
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
	ml, err := j.Store.SetMonth(month, a.Theme, a.Focus, a.Reflection, goals)
	if err != nil {
		return nil, err
	}
	return &plugin.Result{Content: monthMarkdown(*ml), Data: ml}, nil
}

func (j *Journal) reviewKey(kind, date, month string) (string, error) {
	if kind == model.ReviewMonth {
		return j.resolveMonth(month, j.Store.ThisMonth())
	}
	return j.resolveDate(date, j.today())
}

func toolReviewClose(j *Journal, c *plugin.Call) (*plugin.Result, error) {
	var a struct {
		Kind, Date, Month, Reflection string
		Force                         bool
	}
	if err := c.Decode(&a); err != nil {
		return nil, err
	}
	if a.Kind == "" {
		a.Kind = model.ReviewDay
	}
	key, err := j.reviewKey(a.Kind, a.Date, a.Month)
	if err != nil {
		return nil, err
	}
	r, err := j.Store.CloseReview(a.Kind, key, a.Reflection, a.Force)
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
	return &plugin.Result{Content: content, Data: r}, nil
}

func toolCollectionCreate(j *Journal, c *plugin.Call) (*plugin.Result, error) {
	var a struct{ Name, Kind, Description, Line string }
	if err := c.Decode(&a); err != nil {
		return nil, err
	}
	if a.Line != "" {
		if a.Name != "" || a.Kind != "" {
			return nil, plugin.Refuse("give line, or name and kind, not both")
		}
		a.Name, a.Kind = store.ParseCollectionLine(a.Line)
	}
	if strings.TrimSpace(a.Name) == "" {
		return nil, plugin.Refuse("name is required")
	}
	meta, err := j.Store.CreateCollection(a.Name, a.Kind, a.Description)
	if err != nil {
		return nil, err
	}
	return &plugin.Result{Content: fmt.Sprintf("Created the %s collection **%s**.", meta.Kind, meta.Name), Data: meta}, nil
}

func toolCollectionAdd(j *Journal, c *plugin.Call) (*plugin.Result, error) {
	var a struct {
		Name  string         `json:"name"`
		Entry map[string]any `json:"entry"`
		Line  string         `json:"line"`
	}
	if err := c.Decode(&a); err != nil {
		return nil, err
	}
	if a.Line != "" {
		if len(a.Entry) > 0 {
			return nil, plugin.Refuse("give entry or line, not both")
		}
		rec, err := store.ParseRecordLine(a.Line)
		if err != nil {
			return nil, err
		}
		a.Entry = rec
	}
	if len(a.Entry) == 0 {
		return nil, plugin.Refuse("entry must be a non-empty object")
	}
	rec, err := j.Store.AddRecord(a.Name, a.Entry)
	if err != nil {
		return nil, err
	}
	return &plugin.Result{Content: "Added to " + a.Name + ".", Data: rec}, nil
}

func toolRecordEdit(j *Journal, c *plugin.Call) (*plugin.Result, error) {
	var a struct {
		Name  string         `json:"name"`
		ID    string         `json:"id"`
		Entry map[string]any `json:"entry"`
		Line  string         `json:"line"`
	}
	if err := c.Decode(&a); err != nil {
		return nil, err
	}
	if err := required("id", a.ID); err != nil {
		return nil, err
	}
	var rec map[string]any
	var err error
	switch {
	case a.Line != "" && len(a.Entry) > 0:
		return nil, plugin.Refuse("give entry or line, not both")
	case a.Line != "":
		rec, err = j.Store.EditRecordLine(a.Name, a.ID, a.Line)
	case len(a.Entry) > 0:
		rec, err = j.Store.EditRecord(a.Name, a.ID, a.Entry)
	default:
		return nil, plugin.Refuse("entry must be a non-empty object")
	}
	if err != nil {
		return nil, err
	}
	return &plugin.Result{Content: "Edited the record in " + a.Name + ".", Data: rec}, nil
}

func toolRecordRemove(j *Journal, c *plugin.Call) (*plugin.Result, error) {
	var a struct{ Name, ID string }
	if err := c.Decode(&a); err != nil {
		return nil, err
	}
	if err := required("id", a.ID); err != nil {
		return nil, err
	}
	rec, err := j.Store.RemoveRecord(a.Name, a.ID)
	if err != nil {
		return nil, err
	}
	return &plugin.Result{Content: "Removed the record from " + a.Name + ". The journal's git history still has it.", Data: rec}, nil
}

func toolCollectionRename(j *Journal, c *plugin.Call) (*plugin.Result, error) {
	var a struct{ Name, To string }
	if err := c.Decode(&a); err != nil {
		return nil, err
	}
	meta, err := j.Store.RenameCollection(a.Name, a.To)
	if err != nil {
		return nil, err
	}
	return &plugin.Result{Content: fmt.Sprintf("Renamed to **%s**.", meta.Name), Data: meta}, nil
}

func toolCollectionDescribe(j *Journal, c *plugin.Call) (*plugin.Result, error) {
	var a struct{ Name, Description string }
	if err := c.Decode(&a); err != nil {
		return nil, err
	}
	meta, err := j.Store.DescribeCollection(a.Name, a.Description)
	if err != nil {
		return nil, err
	}
	return &plugin.Result{Content: fmt.Sprintf("Described **%s**.", meta.Name), Data: meta}, nil
}

func toolCollectionDelete(j *Journal, c *plugin.Call) (*plugin.Result, error) {
	var a struct{ Name string }
	if err := c.Decode(&a); err != nil {
		return nil, err
	}
	meta, err := j.Store.DeleteCollection(a.Name)
	if err != nil {
		return nil, err
	}
	return &plugin.Result{Content: fmt.Sprintf("Deleted the %s collection **%s**. The journal's git history still has it.", meta.Kind, meta.Name), Data: meta}, nil
}

func toolCollectionConvert(j *Journal, c *plugin.Call) (*plugin.Result, error) {
	var a struct {
		Name       string `json:"name"`
		To         string `json:"to"`
		DryRun     bool   `json:"dry_run"`
		NameField  string `json:"name_field"`
		DatesField string `json:"dates_field"`
	}
	if err := c.Decode(&a); err != nil {
		return nil, err
	}
	if a.To != "" && a.To != model.KindTracker {
		return nil, plugin.Refuse("to must be tracker")
	}
	plan, err := j.Store.ConvertToTrackers(a.Name, store.ConvertOptions{NameField: a.NameField, DatesField: a.DatesField, DryRun: a.DryRun})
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
	res := &plugin.Result{Content: b.String(), Data: plan}
	if a.DryRun || !plan.Changed {
		res.Changed = []string{}
	}
	return res, nil
}

func toolTrack(j *Journal, c *plugin.Call) (*plugin.Result, error) {
	var a struct {
		Tracker string `json:"tracker"`
		Date    string `json:"date"`
		On      *bool  `json:"on"`
	}
	if err := c.Decode(&a); err != nil {
		return nil, err
	}
	date, err := j.resolveDate(a.Date, j.today())
	if err != nil {
		return nil, err
	}
	on, err := j.Store.Track(a.Tracker, date, a.On)
	if err != nil {
		return nil, err
	}
	state := "cleared"
	if on {
		state = "filled"
	}
	return &plugin.Result{Content: fmt.Sprintf("%s %s: %s.", a.Tracker, date, state),
		Data: map[string]any{"tracker": a.Tracker, "date": date, "on": on}}, nil
}

func toolExport(j *Journal, c *plugin.Call) (*plugin.Result, error) {
	var a struct{ Target string }
	if err := c.Decode(&a); err != nil {
		return nil, err
	}
	target := a.Target
	if target == "" {
		cfg, err := j.Store.LoadConfig()
		if err != nil {
			return nil, err
		}
		target = cfg.ObsidianExportPath
	}
	if target == "" {
		return nil, plugin.Refuse("no export target: set obsidian_export_path in the bujo config or give target")
	}
	if err := export.New(j.Store, target).ExportAll(); err != nil {
		return nil, err
	}
	return &plugin.Result{Content: "Exported to " + target + ".", Data: map[string]any{"target": target}}, nil
}

func toolUpgrade(j *Journal, c *plugin.Call) (*plugin.Result, error) {
	if err := c.Decode(&struct{}{}); err != nil {
		return nil, err
	}
	rep, err := j.Store.Upgrade()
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
		return &plugin.Result{Content: "This journal is already in the current layout." + tidied, Data: rep, Changed: changed}, nil
	}
	content := fmt.Sprintf("Upgraded: %d entries in %d months (%d migrated copies written out), %d future items, %d collections.",
		rep.Entries, rep.Months, rep.Copies, rep.Future, rep.Collections) + tidied
	return &plugin.Result{Content: content, Data: rep}, nil
}

// ─── Handlers: reading ──────────────────────────────────────────────────────

func toolList(j *Journal, c *plugin.Call) (*plugin.Result, error) {
	var a struct {
		Scope, Date, From, To, Month, Collection, Status, Type, Tag string
	}
	if err := c.Decode(&a); err != nil {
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
		if f.From, f.To, err = j.listRange(a.Date, a.From, a.To); err != nil {
			return nil, err
		}
		if label = f.From; f.To != f.From {
			label = f.From + " → " + f.To
		}
	case model.ScopeMonth:
		if f.Month, err = j.resolveMonth(a.Month, j.Store.ThisMonth()); err != nil {
			return nil, err
		}
		label = f.Month + " task page"
	case model.ScopeFuture:
		if f.Month, err = j.resolveMonth(a.Month, ""); err != nil {
			return nil, err
		}
		label = "future log"
	default:
		label = a.Collection
	}
	entries, err := j.Store.List(f)
	if err != nil {
		return nil, err
	}
	return &plugin.Result{Content: j.entriesMarkdown(label, entries, f.From != f.To), Data: entries}, nil
}

func (j *Journal) listRange(date, from, to string) (string, string, error) {
	if from != "" || to != "" {
		f, err := j.resolveDate(from, j.today())
		if err != nil {
			return "", "", err
		}
		t, err := j.resolveDate(to, f)
		if err != nil {
			return "", "", err
		}
		if t < f {
			return "", "", plugin.Refuse("to (%s) is before from (%s)", t, f)
		}
		return f, t, nil
	}
	if strings.EqualFold(date, "week") {
		now := j.now()
		wd := int(now.Weekday())
		if wd == 0 {
			wd = 7
		}
		mon := now.AddDate(0, 0, 1-wd)
		return mon.Format("2006-01-02"), mon.AddDate(0, 0, 6).Format("2006-01-02"), nil
	}
	d, err := j.resolveDate(date, j.today())
	return d, d, err
}

func toolSearch(j *Journal, c *plugin.Call) (*plugin.Result, error) {
	var a struct{ Query, Scope string }
	if err := c.Decode(&a); err != nil {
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
		return nil, plugin.Refuse("scope must be all, day, month, future or collection")
	}
	found, err := j.Store.Search(a.Query, scope)
	if err != nil {
		return nil, err
	}
	var b strings.Builder
	fmt.Fprintf(&b, "## Search: %q\n\n", a.Query)
	if len(found) == 0 {
		b.WriteString("_Nothing found._\n")
	}
	for _, e := range found {
		b.WriteString(j.entryLine(e, true) + "\n")
	}
	return &plugin.Result{Content: b.String(), Data: found}, nil
}

func toolFutureList(j *Journal, c *plugin.Call) (*plugin.Result, error) {
	var a struct{ Month, Status string }
	if err := c.Decode(&a); err != nil {
		return nil, err
	}
	month, err := j.resolveMonth(a.Month, "")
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
		return nil, plugin.Refuse("status must be open, completed, cancelled, migrated or all")
	}
	items, err := j.Store.List(f)
	if err != nil {
		return nil, err
	}
	return &plugin.Result{Content: j.entriesMarkdown("future log", items, false), Data: items}, nil
}

func toolMonthlyShow(j *Journal, c *plugin.Call) (*plugin.Result, error) {
	var a struct{ Month string }
	if err := c.Decode(&a); err != nil {
		return nil, err
	}
	month, err := j.resolveMonth(a.Month, j.Store.ThisMonth())
	if err != nil {
		return nil, err
	}
	ml, err := j.Store.GetMonth(month)
	if err != nil {
		return nil, err
	}
	tasks, err := j.Store.List(store.Filter{Scope: model.ScopeMonth, Month: month})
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
			b.WriteString(j.entryLine(e, false) + "\n")
		}
	}
	return &plugin.Result{Content: b.String(), Data: map[string]any{"month": month, "log": ml, "tasks": tasks}}, nil
}

func toolReviewStatus(j *Journal, c *plugin.Call) (*plugin.Result, error) {
	var a struct{ Kind, Date, Month string }
	if err := c.Decode(&a); err != nil {
		return nil, err
	}
	if a.Kind == "" {
		a.Kind = model.ReviewDay
	}
	if a.Kind != model.ReviewDay && a.Kind != model.ReviewMonth {
		return nil, plugin.Refuse("kind must be day or month")
	}
	key, err := j.reviewKey(a.Kind, a.Date, a.Month)
	if err != nil {
		return nil, err
	}
	st, err := j.Store.Review(a.Kind, key)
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
		b.WriteString(j.entryLine(e, a.Kind == model.ReviewMonth) + "\n")
	}
	return &plugin.Result{Content: b.String(), Data: st}, nil
}

func toolCollectionShow(j *Journal, c *plugin.Call) (*plugin.Result, error) {
	var a struct{ Name string }
	if err := c.Decode(&a); err != nil {
		return nil, err
	}
	if a.Name == "" {
		idx, err := j.Store.Collections()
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
		return &plugin.Result{Content: b.String(), Data: idx.Collections}, nil
	}
	meta, err := j.Store.Collection(a.Name)
	if err != nil {
		return nil, err
	}
	switch meta.Kind {
	case model.KindTracker:
		days, err := j.Store.TrackerDays(meta.Slug)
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
		return &plugin.Result{Content: content, Data: map[string]any{"collection": meta, "days": list}}, nil
	case model.KindBullets:
		entries, err := j.Store.List(store.Filter{Scope: model.ScopeCollection, Collection: meta.Name})
		if err != nil {
			return nil, err
		}
		return &plugin.Result{Content: j.entriesMarkdown(meta.Name, entries, false), Data: map[string]any{"collection": meta, "entries": entries}}, nil
	}
	page, err := j.Store.CollectionPage(meta)
	if err != nil {
		return nil, err
	}
	records := page.Records
	if records == nil {
		records = []map[string]any{}
	}
	out, _ := json.MarshalIndent(records, "", "  ")
	content := fmt.Sprintf("## %s (%d records)\n\n```json\n%s\n```\n", meta.Name, len(records), out)
	return &plugin.Result{Content: content, Data: map[string]any{"collection": meta, "records": records}}, nil
}

func toolStats(j *Journal, c *plugin.Call) (*plugin.Result, error) {
	var a struct{ Month string }
	if err := c.Decode(&a); err != nil {
		return nil, err
	}
	month, err := j.resolveMonth(a.Month, j.Store.ThisMonth())
	if err != nil {
		return nil, err
	}
	st, err := j.Store.MonthStats(month)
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
	return &plugin.Result{Content: b.String(), Data: st}, nil
}

func toolHistory(j *Journal, c *plugin.Call) (*plugin.Result, error) {
	var a struct{ ID string }
	if err := c.Decode(&a); err != nil {
		return nil, err
	}
	copies, err := j.Store.Thread(a.ID)
	if err != nil {
		return nil, err
	}
	thread := copies[0].Thread
	events, err := j.Store.Events(func(ev model.Event) bool { return ev.Thread == thread })
	if err != nil {
		return nil, err
	}
	var b strings.Builder
	fmt.Fprintf(&b, "## History of %q (migrated %d×)\n\n", copies[len(copies)-1].Text, len(copies)-1)
	for _, e := range copies {
		b.WriteString(j.entryLine(e, true) + "\n")
	}
	if len(events) > 0 {
		b.WriteString("\n### Changes\n\n")
		loc := j.Store.Location()
		for _, ev := range events {
			fmt.Fprintf(&b, "- %s %s `%s`", ev.At.In(loc).Format("2006-01-02 15:04"), ev.Action, ev.ID)
			if ev.FromStatus != "" && ev.FromStatus != ev.ToStatus {
				fmt.Fprintf(&b, " %s → %s", ev.FromStatus, ev.ToStatus)
			}
			b.WriteString(" (" + ev.Origin + ")\n")
		}
	}
	return &plugin.Result{Content: b.String(), Data: map[string]any{"thread": thread, "entries": copies, "events": events}}, nil
}

func (j *Journal) staleThresholds(days, migrations *int) (int, int) {
	d, m := 5, 3
	if cfg, err := j.Store.LoadConfig(); err == nil {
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

func toolStale(j *Journal, c *plugin.Call) (*plugin.Result, error) {
	var a struct {
		Days       *int `json:"days"`
		Migrations *int `json:"migrations"`
	}
	if err := c.Decode(&a); err != nil {
		return nil, err
	}
	d, m := j.staleThresholds(a.Days, a.Migrations)
	tasks, err := j.Store.Stale(d, m)
	if err != nil {
		return nil, err
	}
	var b strings.Builder
	fmt.Fprintf(&b, "## Stale tasks (first logged %d+ days ago or migrated %d+ times)\n\n", d, m)
	if len(tasks) == 0 {
		b.WriteString("_None. Nothing is being put off._\n")
	}
	for _, t := range tasks {
		fmt.Fprintf(&b, "%s · first logged %s, open %d days\n", j.entryLine(t.Entry, true), t.First, t.DaysOpen)
	}
	return &plugin.Result{Content: b.String(), Data: tasks}, nil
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
func (j *Journal) entryLine(e model.Entry, withPage bool) string {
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
	if n := j.Store.Hops(e); n > 0 {
		fmt.Fprintf(&b, " (migrated %d×)", n)
	}
	b.WriteString(" `" + e.ID + "`")
	if withPage {
		b.WriteString(" · " + where(e))
	}
	return b.String()
}

func (j *Journal) entriesMarkdown(label string, es []model.Entry, multiDay bool) string {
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
		b.WriteString(strings.Repeat("  ", d) + j.entryLine(e, e.Scope == model.ScopeFuture) + "\n")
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
