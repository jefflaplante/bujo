package conduit

import (
	"fmt"
	"strings"

	"github.com/jefflaplante/bujo/internal/model"
)

func views() []View {
	return []View{
		{Name: "today", Title: "Today",
			Description: "Today's log: open tasks to swipe done, move to tomorrow or cancel, plus events and notes."},
		{Name: "stale", Title: "Stale tasks",
			Description: "Open tasks that keep being put off, to finish, reschedule or drop."},
	}
}

// View draws the named view as a surface scene. Row actions name the
// plugin's own tools; Conduit runs them when the user swipes a row.
func (p *Plugin) View(name string) (*ViewResult, error) {
	if !p.Store.IsInitialized() {
		return &ViewResult{OK: false, Error: "bujo is not initialized: run `bujo init` first"}, nil
	}
	switch name {
	case "today":
		return p.viewToday()
	case "stale":
		return p.viewStale()
	}
	return nil, fmt.Errorf("unknown view %q", name)
}

// pluginAction is a list row action handled by one of this plugin's tools.
func pluginAction(id, label, icon, tone, tool string, args map[string]any) map[string]any {
	return map[string]any{
		"id": id, "label": label, "icon": icon, "tone": tone, "effect": "remove",
		"plugin": map[string]any{"tool": tool, "args": args},
	}
}

var refArg = map[string]any{"id": "{{item.ref}}"}

func taskActions() []any {
	return []any{
		pluginAction("done", "Done", "check", "ok", "complete", refArg),
		pluginAction("tomorrow", "Tomorrow", "clock", "info", "migrate", refArg),
		pluginAction("cancel", "Cancel", "trash", "muted", "cancel", refArg),
	}
}

const actionInstructions = "Rows are bullet journal entries; ref is the entry id. done completes the task, tomorrow migrates it to the next day, cancel cancels it."

func (p *Plugin) viewToday() (*ViewResult, error) {
	today := p.today()
	entries, err := p.Store.ListEntries(today, today, "", "", "")
	if err != nil {
		return nil, err
	}
	sortEntries(entries)
	var items []any
	open, done := 0, 0
	for _, e := range entries {
		switch {
		case e.Type == model.TypeTask && e.Status == model.StatusOpen:
			open++
			items = append(items, p.taskItem(e))
		case e.Type == model.TypeTask:
			if e.Status == model.StatusCompleted {
				done++
			}
		default:
			items = append(items, p.logItem(e))
		}
	}
	title := fmt.Sprintf("Today · %d open", open)
	if done > 0 {
		title += fmt.Sprintf(" · %d done", done)
	}
	return &ViewResult{OK: true, Title: title, Root: listNode("bujo-today", "Nothing on today's log", items)}, nil
}

func (p *Plugin) viewStale() (*ViewResult, error) {
	d, m := p.staleThresholds(nil, nil)
	entries, err := p.Store.StaleEntries(d, m)
	if err != nil {
		return nil, err
	}
	sortEntries(entries)
	items := make([]any, 0, len(entries))
	for _, e := range entries {
		it := p.taskItem(e)
		it["subtitle"] = fmt.Sprintf("Open %d days · migrated %d×", p.daysOpen(e), len(e.Migrations))
		items = append(items, it)
	}
	title := fmt.Sprintf("Stale · %d", len(items))
	return &ViewResult{OK: true, Title: title, Root: listNode("bujo-stale", "Nothing is being put off", items)}, nil
}

func listNode(id, empty string, items []any) map[string]any {
	if items == nil {
		items = []any{}
	}
	return map[string]any{
		"type": "list", "id": id, "empty": empty, "max_rows": 12,
		"actions":             taskActions(),
		"leading":             []string{"done"},
		"trailing":            []string{"tomorrow", "cancel"},
		"action_instructions": actionInstructions,
		"items":               items,
	}
}

func (p *Plugin) taskItem(e model.Entry) map[string]any {
	it := map[string]any{
		"id": e.ID, "ref": e.ID, "title": e.Text,
		"flagged": e.Priority,
		"detail":  entryDetail(e),
	}
	if sub := tagLine(e.Tags); sub != "" {
		it["subtitle"] = sub
	}
	if n := len(e.Migrations); n > 0 {
		it["badge"] = fmt.Sprintf("%d×", n)
	}
	return it
}

// logItem is an event or note: shown, with no actions.
func (p *Plugin) logItem(e model.Entry) map[string]any {
	it := map[string]any{
		"id": e.ID, "ref": e.ID, "title": e.Text,
		"detail": entryDetail(e), "tone": "muted",
		"leading": []string{}, "trailing": []string{},
	}
	if e.Type == model.TypeEvent {
		it["icon"] = "clock"
		if e.Time != "" {
			it["meta"] = e.Time
		}
	} else {
		it["icon"] = "pin"
	}
	if sub := tagLine(e.Tags); sub != "" {
		it["subtitle"] = sub
	}
	return it
}

func tagLine(tags []string) string {
	if len(tags) == 0 {
		return ""
	}
	return "#" + strings.Join(tags, " #")
}

func entryDetail(e model.Entry) string {
	var b strings.Builder
	b.WriteString("**" + e.Text + "**\n\n")
	fmt.Fprintf(&b, "- %s, %s\n", e.Type, strings.ReplaceAll(string(e.Status), "_", " "))
	b.WriteString("- Day: " + e.Date + "\n")
	if e.Time != "" {
		b.WriteString("- Time: " + e.Time + "\n")
	}
	if e.Priority {
		b.WriteString("- Priority\n")
	}
	if len(e.Tags) > 0 {
		b.WriteString("- Tags: " + strings.Join(e.Tags, ", ") + "\n")
	}
	for _, m := range e.Migrations {
		b.WriteString("- Migrated " + m.From + " → " + m.To + "\n")
	}
	b.WriteString("- Id: `" + e.ID + "`\n")
	return b.String()
}
