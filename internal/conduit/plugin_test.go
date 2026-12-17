package conduit

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/jefflaplante/bujo/internal/model"
	"github.com/jefflaplante/bujo/internal/store"
)

// The tests' journal: Tuesday 15 December 2026 in UTC. All of it is made up.
var (
	morning = time.Date(2026, 12, 15, 8, 0, 0, 0, time.UTC)
	evening = time.Date(2026, 12, 15, 18, 30, 0, 0, time.UTC)
)

const today, yesterday = "2026-12-15", "2026-12-14"

type fixture struct {
	p   *Plugin
	now time.Time
	ids map[string]string // a short name → entry id
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "journal")
	if _, err := store.Init(dir); err != nil {
		t.Fatalf("Init: %v", err)
	}
	f := &fixture{now: morning, ids: map[string]string{}}
	s := store.New(dir)
	s.Now = func() time.Time { return f.now }
	cfg, err := s.LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	cfg.Timezone = "UTC"
	if err := s.SaveConfig(cfg); err != nil {
		t.Fatal(err)
	}
	f.p = &Plugin{Store: s, Version: "test"}
	return f
}

// call runs a tool and requires it to succeed.
func (f *fixture) call(t *testing.T, tool string, args map[string]any) *CallResult {
	t.Helper()
	res := f.try(t, tool, args)
	if !res.OK {
		t.Fatalf("%s %v: %s", tool, args, res.Error)
	}
	return res
}

func (f *fixture) try(t *testing.T, tool string, args map[string]any) *CallResult {
	t.Helper()
	raw, err := json.Marshal(args)
	if err != nil {
		t.Fatal(err)
	}
	res, err := f.p.Call(tool, raw, CallContext{Origin: "tap", Principal: "owner"})
	if err != nil {
		t.Fatalf("%s: protocol failure: %v", tool, err)
	}
	return res
}

func (f *fixture) add(t *testing.T, name string, a store.AddSpec) string {
	t.Helper()
	e, err := f.p.Store.Add(a)
	if err != nil {
		t.Fatalf("add %q: %v", a.Text, err)
	}
	f.ids[name] = e.ID
	return e.ID
}

// seed writes a small journal that puts something on every page.
func (f *fixture) seed(t *testing.T) {
	t.Helper()
	// Earlier days.
	f.add(t, "dentist", store.AddSpec{Text: "Book the dentist", Date: yesterday})
	f.add(t, "nov-open", store.AddSpec{Text: "Renew car registration", Date: "2026-11-20"})
	nov := f.add(t, "nov-done", store.AddSpec{Text: "File the Acme expenses", Date: "2026-11-21"})
	f.call(t, "complete", map[string]any{"id": nov})
	// A task moved three times: it must be rewritten to move again.
	bulb := f.add(t, "bulb0", store.AddSpec{Text: "Replace the hallway bulb", Date: "2026-12-11"})
	for _, to := range []string{"2026-12-12", "2026-12-13", today} {
		res := f.call(t, "migrate", map[string]any{"id": bulb, "to": to})
		bulb = res.Data.(map[string]any)["entry"].(*model.Entry).ID
	}
	f.ids["bulb"] = bulb
	// Today.
	plan := f.add(t, "plan", store.AddSpec{Text: "Draft the capacity plan", Signifiers: []string{model.SigPriority}, Tags: []string{"ops"}})
	f.add(t, "outline", store.AddSpec{Text: "Outline the sections", Parent: plan})
	f.add(t, "paper", store.AddSpec{Text: "Order printer paper"})
	inv := f.add(t, "invoice", store.AddSpec{Text: "Call Acme about the invoice"})
	f.call(t, "complete", map[string]any{"id": inv})
	f.add(t, "standup", store.AddSpec{Type: model.TypeEvent, Text: "Standup", Time: "09:30"})
	f.add(t, "note", store.AddSpec{Type: model.TypeNote, Text: "Paint colour is on the tin in the shed"})
	f.add(t, "dinner", store.AddSpec{Type: model.TypeEvent, Text: "Team dinner", Date: "2026-12-18"})
	// The month's task page and the future log.
	f.add(t, "trip", store.AddSpec{Text: "Plan the January trip", Scope: model.ScopeMonth})
	f.add(t, "cert", store.AddSpec{Text: "Renew the Acme certificate", Scope: model.ScopeFuture, Date: today})
	f.add(t, "coast", store.AddSpec{Text: "Trip to the coast", Scope: model.ScopeFuture, Month: "2027-01"})
	f.add(t, "knives", store.AddSpec{Text: "Learn to sharpen knives", Scope: model.ScopeFuture})
	f.call(t, "monthly_set", map[string]any{"theme": "Ship the journal", "focus": "fewer open loops", "goals": []string{"Finish the bujo tool", "Read two books"}})
	// Collections and a tracker.
	f.call(t, "collection_create", map[string]any{"name": "Home projects"})
	f.add(t, "deck", store.AddSpec{Text: "Seal the deck", Collection: "Home projects"})
	f.call(t, "collection_create", map[string]any{"name": "Walk Rex", "kind": "tracker"})
	f.call(t, "track", map[string]any{"tracker": "Walk Rex", "date": yesterday})
}

var wordRe = regexp.MustCompile(`^[a-z][a-z0-9_]{0,31}$`)

func TestManifest(t *testing.T) {
	m := newFixture(t).p.Manifest()
	if m.Protocol != 1 || m.Name != "bujo" || m.Guide == "" {
		t.Fatalf("manifest header: %+v", m)
	}
	tiles := 0
	for _, v := range m.Views {
		if !v.Sheet {
			tiles++
		}
	}
	if tiles == 0 || tiles > 8 {
		t.Fatalf("%d tile views: every view that is not a sheet is meant to be a tile and Conduit takes at most 8 tiles", tiles)
	}
	views := map[string]bool{}
	for _, v := range m.Views {
		if !wordRe.MatchString(v.Name) || v.Title == "" || v.Description == "" || views[v.Name] {
			t.Errorf("view %+v", v)
		}
		views[v.Name] = true
	}
	tools := map[string]bool{}
	for _, tl := range m.Tools {
		if !wordRe.MatchString(tl.Name) || tools[tl.Name] {
			t.Errorf("tool name %q", tl.Name)
		}
		tools[tl.Name] = true
		if tl.Effect != "read" && tl.Effect != "write" {
			t.Errorf("%s: effect %q", tl.Name, tl.Effect)
		}
		if tl.Description == "" || tl.InputSchema["type"] != "object" {
			t.Errorf("%s: needs a description and an object schema", tl.Name)
		}
		if tl.Effect == "read" && len(tl.Changes) > 0 {
			t.Errorf("%s: a read changes no view", tl.Name)
		}
		for _, c := range tl.Changes {
			if !views[c] {
				t.Errorf("%s changes %q, which is not a view", tl.Name, c)
			}
		}
		props, _ := tl.InputSchema["properties"].(map[string]any)
		req, _ := tl.InputSchema["required"].([]string)
		for _, r := range req {
			if _, ok := props[r]; !ok {
				t.Errorf("%s requires %q, which it does not declare", tl.Name, r)
			}
		}
	}
	if _, err := json.Marshal(m); err != nil {
		t.Fatalf("manifest does not encode: %v", err)
	}
}

// TestEveryTool calls each tool once the way Conduit does and checks the
// test covers the whole manifest.
func TestEveryTool(t *testing.T) {
	f := newFixture(t)
	f.seed(t)
	id := func(name string) string { return f.ids[name] }
	calls := []struct {
		tool string
		args map[string]any
		want string // in Content
	}{
		{"log", map[string]any{"text": "* . chase the Acme quote #ops"}, "chase the Acme quote"},
		{"add", map[string]any{"text": "Water the plants", "type": "task"}, "Water the plants"},
		{"list", map[string]any{}, "Draft the capacity plan"},
		{"search", map[string]any{"query": "acme"}, "Acme"},
		{"complete", map[string]any{"id": id("paper")}, "Completed"},
		{"reopen", map[string]any{"id": id("paper")}, "Reopened"},
		{"cancel", map[string]any{"id": id("note")}, "Struck"},
		{"edit", map[string]any{"id": id("standup"), "time": "09:45"}, "09:45"},
		{"signify", map[string]any{"id": id("paper"), "signifier": "explore"}, "Order printer paper"},
		{"migrate", map[string]any{"id": id("paper")}, "Migrated"},
		{"schedule", map[string]any{"id": id("dentist"), "month": "next"}, "Scheduled"},
		{"pull", map[string]any{"id": id("trip")}, "Plan the January trip"},
		{"future_list", map[string]any{}, "Trip to the coast"},
		{"future_add", map[string]any{"text": "Renew passport", "month": "2027-03"}, "Renew passport"},
		{"future_complete", map[string]any{"id": id("knives")}, "Completed"},
		{"monthly_show", map[string]any{}, "Ship the journal"},
		{"monthly_set", map[string]any{"focus": "one thing at a time"}, "one thing at a time"},
		{"review_status", map[string]any{}, ""},
		{"review_close", map[string]any{"kind": "morning"}, ""},
		{"reflect", map[string]any{"text": "Slow start, good finish"}, "Slow start, good finish"},
		{"collection_show", map[string]any{"name": "Home projects"}, "Seal the deck"},
		{"collection_create", map[string]any{"name": "Books to read"}, "Books to read"},
		{"collection_add", map[string]any{"name": "Birthdays", "entry": map[string]any{"name": "Rex", "date": "January 1"}}, ""},
		{"collection_record_edit", map[string]any{"name": "Birthdays", "id": "", "line": "name: Rex; date: January 2"}, "Edited"},
		{"collection_record_remove", map[string]any{"name": "Birthdays", "id": ""}, "git history"},
		{"collection_add", map[string]any{"name": "Birthdays", "entry": map[string]any{"name": "Rex", "date": "January 1"}}, ""},
		{"collection_rename", map[string]any{"name": "Books to read", "to": "Reading list"}, "Reading list"},
		{"collection_describe", map[string]any{"name": "Reading list", "description": "What to read next"}, "Reading list"},
		{"collection_delete", map[string]any{"name": "Reading list"}, "git history"},
		{"track", map[string]any{"tracker": "Walk Rex"}, ""},
		{"collection_convert", map[string]any{"name": "Birthdays", "dry_run": true, "name_field": "name"}, "Dry run: nothing written"},
		{"stats", map[string]any{}, ""},
		{"history", map[string]any{"id": id("bulb")}, "Replace the hallway bulb"},
		{"stale", map[string]any{"days": 0, "migrations": 3}, "Replace the hallway bulb"},
		{"export", map[string]any{"target": filepath.Join(t.TempDir(), "out")}, ""},
		{"upgrade", map[string]any{}, ""},
		{"paths", map[string]any{}, "data directory"},
	}
	ran := map[string]bool{}
	recordID := ""
	for _, c := range calls {
		if id, ok := c.args["id"]; ok && id == "" {
			c.args["id"] = recordID
		}
		res := f.call(t, c.tool, c.args)
		if c.tool == "collection_add" {
			recordID = store.RecordID(res.Data.(map[string]any))
			if recordID == "" {
				t.Fatalf("collection_add returned no record id: %v", res.Data)
			}
		}
		ran[c.tool] = true
		if c.want != "" && !strings.Contains(res.Content, c.want) {
			t.Errorf("%s: content lacks %q:\n%s", c.tool, c.want, res.Content)
		}
		if _, err := json.Marshal(res); err != nil {
			t.Errorf("%s: result does not encode: %v", c.tool, err)
		}
	}
	for _, d := range Tools() {
		if !ran[d.Name] {
			t.Errorf("tool %s is not covered by this test", d.Name)
		}
		if d.Effect == "write" && d.Name != "export" {
			if len(d.Changes) == 0 {
				t.Errorf("write tool %s names no view it changes", d.Name)
			}
		}
	}
	if res := f.try(t, "complete", map[string]any{"id": "nope"}); res.OK || res.Error == "" {
		t.Errorf("an unknown id must be a tool failure, got %+v", res)
	}
	if res := f.try(t, "complete", map[string]any{"id": id("plan"), "extra": 1}); res.OK {
		t.Error("an unknown argument must be refused")
	}
	if _, err := f.p.Call("nonsense", nil, CallContext{}); err == nil {
		t.Error("an unknown tool is a protocol failure")
	}
}

func TestWritesNameTheViewsTheyChange(t *testing.T) {
	f := newFixture(t)
	f.seed(t)
	has := func(res *CallResult, views ...string) {
		t.Helper()
		for _, v := range views {
			if !containsStr(res.Changed, v) {
				t.Errorf("changed %v lacks %q", res.Changed, v)
			}
		}
	}
	has(f.call(t, "complete", map[string]any{"id": f.ids["paper"]}), "today", "ritual", "stale")
	has(f.call(t, "complete", map[string]any{"id": f.ids["trip"]}), "month", "ritual")
	has(f.call(t, "schedule", map[string]any{"id": f.ids["plan"], "month": "next"}), "today", "future", "ritual")
	has(f.call(t, "complete", map[string]any{"id": f.ids["deck"]}), "collections", "collection")
	has(f.call(t, "track", map[string]any{"tracker": "Walk Rex"}), "trackers")
	has(f.call(t, "review_close", map[string]any{"kind": "morning"}), "ritual")
	if res := f.call(t, "list", map[string]any{}); len(res.Changed) != 0 {
		t.Errorf("a read changed %v", res.Changed)
	}
}

func TestScheduleInTheFutureLogMovesTheTarget(t *testing.T) {
	f := newFixture(t)
	f.seed(t)
	f.call(t, "schedule", map[string]any{"id": f.ids["coast"], "month": "+1"})
	e, _ := f.p.Store.Get(f.ids["coast"])
	if e.Month != "2027-02" || e.Status != model.StatusOpen || e.Scope != model.ScopeFuture {
		t.Fatalf("pushed a month: %+v", e)
	}
	f.call(t, "schedule", map[string]any{"id": f.ids["knives"], "month": "+1"})
	if e, _ := f.p.Store.Get(f.ids["knives"]); e.Month != "2027-01" {
		t.Fatalf("someday pushed lands next month, got %q", e.Month)
	}
	// A day task goes one month after this one, as a copy.
	f.call(t, "schedule", map[string]any{"id": f.ids["paper"], "month": "+1"})
	if e, _ := f.p.Store.Get(f.ids["paper"]); e.Status != model.StatusScheduled {
		t.Fatalf("day task: %+v", e)
	}
}

func TestReflectDoesNotCloseTheDay(t *testing.T) {
	f := newFixture(t)
	f.seed(t)
	res := f.call(t, "reflect", map[string]any{"text": "Slow start, good finish"})
	e := res.Data.(*model.Entry)
	if e.Type != model.TypeNote || !containsStr(e.Tags, "reflection") || e.Date != today {
		t.Fatalf("reflection: %+v", e)
	}
	if r, _ := f.p.Store.Reviewed(model.ReviewDay, today); r != nil {
		t.Fatal("reflect closed the day")
	}
	m := f.call(t, "reflect", map[string]any{"text": "A good month", "month": "this"}).Data.(*model.Entry)
	if m.Scope != model.ScopeMonth || m.Month != "2026-12" {
		t.Fatalf("month reflection: %+v", m)
	}
}

// ─── Views ──────────────────────────────────────────────────────────────────

// scene draws a view and returns it as Conduit will read it: decoded JSON.
func (f *fixture) scene(t *testing.T, name string) (string, map[string]any) {
	t.Helper()
	return f.sceneOf(t, ViewRequest{View: name, Supports: []string{SheetCapability}})
}

// sheet opens the sheet a row names, as Conduit does for a tap on it.
func (f *fixture) sheet(t *testing.T, r map[string]any) (string, map[string]any) {
	t.Helper()
	decl, ok := r["sheet"].(map[string]any)
	if !ok {
		t.Fatalf("row %v opens no sheet", r["id"])
	}
	args, _ := decl["args"].(map[string]any)
	return f.sceneOf(t, ViewRequest{Protocol: 1, View: decl["view"].(string), Args: args, Supports: []string{SheetCapability}})
}

// collectionSheet opens a collection's sheet by its slug.
func (f *fixture) collectionSheet(t *testing.T, slug string) (string, map[string]any) {
	t.Helper()
	_, root := f.scene(t, "collections")
	return f.sheet(t, row(t, findList(root, "bujo-collections"), slug))
}

func (f *fixture) sceneOf(t *testing.T, req ViewRequest) (string, map[string]any) {
	t.Helper()
	name := req.View
	res, err := f.p.Draw(req)
	if err != nil {
		t.Fatalf("view %s: %v", name, err)
	}
	if !res.OK {
		t.Fatalf("view %s: %s", name, res.Error)
	}
	raw, err := json.Marshal(res.Root)
	if err != nil {
		t.Fatal(err)
	}
	var root map[string]any
	if err := json.Unmarshal(raw, &root); err != nil {
		t.Fatal(err)
	}
	checkScene(t, name, root)
	return res.Title, root
}

var (
	idRe  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.\-]{0,63}$`)
	refRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.:@=\-]{0,199}$`)
	// The icons Conduit's list vocabulary knows after this work.
	listIcons = map[string]bool{"archive": true, "trash": true, "clock": true, "bell": true, "flag": true,
		"envelope": true, "envelope-open": true, "reply": true, "pin": true, "check": true, "star": true,
		"folder": true, "mute": true, "eye": true, "more": true, "undo": true, "edit": true,
		"bujo-task": true, "bujo-done": true, "bujo-migrated": true, "bujo-scheduled": true, "bujo-struck": true,
		"bujo-event": true, "bujo-note": true, "bujo-priority": true, "bujo-inspiration": true, "bujo-explore": true}
	listKeys = map[string]bool{"type": true, "id": true, "empty": true, "max_rows": true, "items": true, "actions": true,
		"leading": true, "trailing": true, "menu": true, "slider": true, "compose": true}
	itemKeys = map[string]bool{"id": true, "ref": true, "title": true, "subtitle": true, "meta": true, "badge": true,
		"icon": true, "tone": true, "detail": true, "leading": true, "trailing": true, "tap": true, "menu": true,
		"signifiers": true, "struck": true, "indent": true, "sheet": true, "input_text": true}
	actionKeys = map[string]bool{"id": true, "label": true, "icon": true, "tone": true, "effect": true,
		"pending_icon": true, "plugin": true, "options": true, "input": true, "confirm": true}
)

// checkScene applies the rules Conduit's validator applies to a plugin
// tile, so a view that would be refused there fails here.
func checkScene(t *testing.T, view string, n map[string]any) {
	t.Helper()
	tools := map[string]map[string]any{}
	for _, d := range Tools() {
		tools[d.Name], _ = d.InputSchema["properties"].(map[string]any)
	}
	checkPlugin := func(path string, raw any, templates ...string) {
		t.Helper()
		call, _ := raw.(map[string]any)
		tool, _ := call["tool"].(string)
		props, ok := tools[tool]
		if !ok {
			t.Errorf("%s %s: calls %q, which is not a tool", view, path, tool)
			return
		}
		args, _ := call["args"].(map[string]any)
		for k, val := range args {
			if _, ok := props[k]; !ok {
				t.Errorf("%s %s: tool %s takes no argument %q", view, path, tool, k)
			}
			s, isStr := val.(string)
			if !isStr {
				continue
			}
			for _, m := range regexp.MustCompile(`\{\{[^}]*\}\}`).FindAllString(s, -1) {
				if !containsStr(templates, m) {
					t.Errorf("%s %s: template %s is not allowed here", view, path, m)
				}
			}
		}
	}
	var walk func(n map[string]any, path string)
	walk = func(n map[string]any, path string) {
		typ, _ := n["type"].(string)
		switch typ {
		case "stack":
		case "text", "markdown":
			if s, _ := n["value"].(string); s == "" {
				t.Errorf("%s %s: empty text", view, path)
			}
		case "action":
			if id, _ := n["action_id"].(string); !idRe.MatchString(id) {
				t.Errorf("%s %s: action_id %q", view, path, id)
			}
			if l, _ := n["label"].(string); l == "" {
				t.Errorf("%s %s: no label", view, path)
			}
			checkPlugin(path, n["plugin"])
		case "list":
			checkList(t, view, path, n, checkPlugin)
		default:
			t.Errorf("%s %s: node type %q", view, path, typ)
		}
		kids, _ := n["children"].([]any)
		for i, k := range kids {
			walk(k.(map[string]any), fmt.Sprintf("%s.children[%d]", path, i))
		}
	}
	walk(n, "root")
}

func checkList(t *testing.T, view, path string, n map[string]any, checkPlugin func(string, any, ...string)) {
	t.Helper()
	bad := func(format string, a ...any) {
		t.Helper()
		t.Errorf("%s %s: %s", view, path, fmt.Sprintf(format, a...))
	}
	for k := range n {
		if !listKeys[k] {
			bad("unknown list property %q", k)
		}
	}
	if id, _ := n["id"].(string); !idRe.MatchString(id) {
		bad("list id %q", id)
	}
	declared := map[string]bool{}
	actions, _ := n["actions"].([]any)
	for _, raw := range actions {
		a := raw.(map[string]any)
		id, _ := a["id"].(string)
		if !idRe.MatchString(id) || declared[id] {
			bad("action id %q", id)
		}
		declared[id] = true
		for k := range a {
			if !actionKeys[k] {
				bad("action %s: unknown property %q", id, k)
			}
		}
		if icon, _ := a["icon"].(string); !listIcons[icon] {
			bad("action %s: icon %q", id, icon)
		}
		if pi, ok := a["pending_icon"].(string); ok && (!listIcons[pi] || a["effect"] != "keep") {
			bad("action %s: pending_icon %q needs effect keep", id, pi)
		}
		templates := []string{"{{item.ref}}", "{{item.id}}", "{{op_id}}"}
		if _, ok := a["input"]; ok {
			templates = append(templates, "{{input.text}}")
		}
		checkPlugin(path+".actions."+id, a["plugin"], templates...)
		opts, _ := a["options"].([]any)
		if len(opts) > 8 {
			bad("action %s: %d options, at most 8", id, len(opts))
		}
		for _, o := range opts {
			opt := o.(map[string]any)
			if l, _ := opt["label"].(string); l == "" {
				bad("action %s: option without a label", id)
			}
			call := a["plugin"].(map[string]any)
			checkPlugin(path+".actions."+id+".options", map[string]any{"tool": call["tool"], "args": opt["args"]})
		}
	}
	names := func(owner string, obj map[string]any, key string, max int) []string {
		t.Helper()
		raw, ok := obj[key].([]any)
		if !ok {
			return nil
		}
		if len(raw) > max {
			bad("%s.%s has %d ids, at most %d", owner, key, len(raw), max)
		}
		var out []string
		for _, x := range raw {
			id, _ := x.(string)
			if !declared[id] {
				bad("%s.%s names %q, which is not declared", owner, key, id)
			}
			out = append(out, id)
		}
		return out
	}
	names("list", n, "leading", 3)
	names("list", n, "trailing", 3)
	listMenu := names("list", n, "menu", 8)
	slider := names("list", n, "slider", 5)
	if c, ok := n["compose"].(map[string]any); ok {
		if p, _ := c["placeholder"].(string); p == "" {
			bad("compose without a placeholder")
		}
		checkPlugin(path+".compose", c["plugin"], "{{input.text}}")
	}
	seen := map[string]bool{}
	items, _ := n["items"].([]any)
	for _, raw := range items {
		it := raw.(map[string]any)
		id, _ := it["id"].(string)
		if !idRe.MatchString(id) || seen[id] {
			bad("item id %q", id)
		}
		seen[id] = true
		for k := range it {
			if !itemKeys[k] {
				bad("item %s: unknown property %q", id, k)
			}
		}
		if title, _ := it["title"].(string); title == "" {
			bad("item %s: no title", id)
		}
		if in, ok := it["input_text"].(string); ok && (in == "" || len([]rune(in)) > 500) {
			bad("item %s: input_text of %d characters", id, len([]rune(in)))
		}
		if sh, ok := it["sheet"]; ok {
			decl, _ := sh.(map[string]any)
			isSheet := false
			for _, v := range views() {
				if v.Name == decl["view"] && v.Sheet {
					isSheet = true
				}
			}
			if !isSheet {
				bad("item %s: sheet %v names no sheet view", id, sh)
			}
			for k, v := range decl["args"].(map[string]any) {
				if _, ok := v.(string); !ok {
					bad("item %s: sheet argument %s is not text", id, k)
				}
			}
		}
		if ref, ok := it["ref"].(string); len(actions) > 0 && (!ok || !refRe.MatchString(ref)) {
			bad("item %s: ref %q", id, ref)
		}
		if icon, ok := it["icon"].(string); ok && !listIcons[icon] {
			bad("item %s: icon %q", id, icon)
		}
		sigs, _ := it["signifiers"].([]any)
		for _, s := range sigs {
			if !listIcons[s.(string)] {
				bad("item %s: signifier %q", id, s)
			}
		}
		if ind, ok := it["indent"].(float64); ok && (ind < 0 || ind > 2) {
			bad("item %s: indent %v", id, ind)
		}
		offered := append(names("item "+id, it, "leading", 3), names("item "+id, it, "trailing", 3)...)
		if _, own := it["menu"]; own {
			offered = append(offered, names("item "+id, it, "menu", 8)...)
		} else {
			offered = append(offered, listMenu...)
		}
		if tap, ok := it["tap"].(string); ok {
			if !declared[tap] {
				bad("item %s: tap %q is not declared", id, tap)
			}
			offered = append(offered, tap)
		}
		_ = offered
	}
	_ = slider
}

// find returns the first list with the given id under n.
func findList(n map[string]any, id string) map[string]any {
	if n["type"] == "list" && n["id"] == id {
		return n
	}
	kids, _ := n["children"].([]any)
	for _, k := range kids {
		if l := findList(k.(map[string]any), id); l != nil {
			return l
		}
	}
	return nil
}

func rows(l map[string]any) []map[string]any {
	var out []map[string]any
	items, _ := l["items"].([]any)
	for _, it := range items {
		out = append(out, it.(map[string]any))
	}
	return out
}

func row(t *testing.T, l map[string]any, id string) map[string]any {
	t.Helper()
	for _, r := range rows(l) {
		if r["id"] == id {
			return r
		}
	}
	t.Fatalf("list %v has no row %s", l["id"], id)
	return nil
}

func strList(v any) []string {
	var out []string
	raw, _ := v.([]any)
	for _, x := range raw {
		out = append(out, x.(string))
	}
	return out
}

// swipe runs a row's action as Conduit does: the action's plugin call with
// the templates filled in, option args merged over it.
func (f *fixture) swipe(t *testing.T, l map[string]any, item, action string, option int, input string) *CallResult {
	t.Helper()
	r := row(t, l, item)
	for _, raw := range l["actions"].([]any) {
		a := raw.(map[string]any)
		if a["id"] != action {
			continue
		}
		call := a["plugin"].(map[string]any)
		args := map[string]any{}
		for k, v := range call["args"].(map[string]any) {
			if s, ok := v.(string); ok {
				s = strings.ReplaceAll(s, "{{item.ref}}", r["ref"].(string))
				v = strings.ReplaceAll(s, "{{input.text}}", input)
			}
			args[k] = v
		}
		if opts, ok := a["options"].([]any); ok {
			for k, v := range opts[option].(map[string]any)["args"].(map[string]any) {
				args[k] = v
			}
		}
		return f.try(t, call["tool"].(string), args)
	}
	t.Fatalf("list %v declares no action %s", l["id"], action)
	return nil
}

func TestEveryViewDraws(t *testing.T) {
	f := newFixture(t)
	// An empty journal draws too.
	for _, v := range views() {
		f.scene(t, v.Name)
	}
	f.seed(t)
	for _, now := range []time.Time{morning, evening} {
		f.now = now
		for _, v := range views() {
			title, _ := f.scene(t, v.Name)
			if title == "" {
				t.Errorf("view %s has no title", v.Name)
			}
		}
	}
	if _, err := f.p.View("nonsense"); err == nil {
		t.Error("an unknown view is a protocol failure")
	}
}

func TestTodayView(t *testing.T) {
	f := newFixture(t)
	f.seed(t)
	title, root := f.scene(t, "today")
	if title != "Tue Dec 15 · 4 open · 1 done" {
		t.Errorf("title %q", title)
	}
	l := findList(root, "bujo-today")
	// Logged order, each child after its parent, marked rows kept.
	var got []string
	for _, r := range rows(l) {
		got = append(got, r["title"].(string))
	}
	want := []string{"Replace the hallway bulb", "Draft the capacity plan", "Outline the sections", "Order printer paper",
		"Call Acme about the invoice", "Standup", "Paint colour is on the tin in the shed"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("rows:\n got %v\nwant %v", got, want)
	}
	plan := row(t, l, f.ids["plan"])
	if plan["icon"] != "bujo-task" || plan["tap"] != "done" || strList(plan["signifiers"])[0] != "bujo-priority" || plan["subtitle"] != "#ops" {
		t.Errorf("open task row: %v", plan)
	}
	if got := strList(plan["trailing"]); strings.Join(got, ",") != "tomorrow,later,strike" {
		t.Errorf("open task trailing %v", got)
	}
	if row(t, l, f.ids["outline"])["indent"] != float64(1) {
		t.Error("the nested task is not indented")
	}
	done := row(t, l, f.ids["invoice"])
	if done["icon"] != "bujo-done" || done["tap"] != "reopen" || len(strList(done["trailing"])) != 0 {
		t.Errorf("done row: %v", done)
	}
	if ev := row(t, l, f.ids["standup"]); ev["icon"] != "bujo-event" || ev["meta"] != "09:30" || ev["tap"] != nil {
		t.Errorf("event row: %v", ev)
	}
	if n := row(t, l, f.ids["note"]); n["icon"] != "bujo-note" || strings.Join(strList(n["trailing"]), ",") != "task,strike" {
		t.Errorf("note row: %v", n)
	}
	// Moved three times: tomorrow is replaced by rewrite, which asks for text.
	bulb := row(t, l, f.ids["bulb"])
	if bulb["badge"] != "3×" || strList(bulb["trailing"])[0] != "rewrite" {
		t.Errorf("thrice-migrated row: %v", bulb)
	}
	if got := strings.Join(strList(l["slider"]), ","); got != "done,tomorrow,later,strike" {
		t.Errorf("slider %q", got)
	}
	if c := l["compose"].(map[string]any); c["plugin"].(map[string]any)["tool"] != "log" {
		t.Errorf("compose: %v", c)
	}

	// Gestures: each is one tool call, and the row stays with its mark.
	if res := f.swipe(t, l, f.ids["plan"], "done", 0, ""); !res.OK {
		t.Fatal(res.Error)
	}
	if res := f.swipe(t, l, f.ids["paper"], "tomorrow", 0, ""); !res.OK {
		t.Fatal(res.Error)
	}
	if res := f.swipe(t, l, f.ids["outline"], "later", 2, ""); !res.OK { // the month after next
		t.Fatal(res.Error)
	}
	if res := f.swipe(t, l, f.ids["note"], "task", 0, ""); !res.OK {
		t.Fatal(res.Error)
	}
	if res := f.swipe(t, l, f.ids["standup"], "strike", 0, ""); !res.OK {
		t.Fatal(res.Error)
	}
	if res := f.swipe(t, l, f.ids["bulb"], "rewrite", 0, ""); res.OK {
		t.Fatal("a rewrite without text must be refused")
	}
	if res := f.swipe(t, l, f.ids["bulb"], "rewrite", 0, "Buy an E27 bulb and fit it"); !res.OK {
		t.Fatal(res.Error)
	}
	if res := f.swipe(t, l, f.ids["plan"], "priority", 0, ""); !res.OK {
		t.Fatal(res.Error)
	}
	_, root = f.scene(t, "today")
	l = findList(root, "bujo-today")
	for id, want := range map[string][2]string{
		f.ids["plan"]:    {"bujo-done", ""},
		f.ids["paper"]:   {"bujo-migrated", "→ Dec 16"},
		f.ids["outline"]: {"bujo-scheduled", "→ Feb"},
		f.ids["note"]:    {"bujo-task", ""},
		f.ids["bulb"]:    {"bujo-migrated", "→ Dec 16"},
	} {
		r := row(t, l, id)
		meta, _ := r["meta"].(string)
		if r["icon"] != want[0] || meta != want[1] {
			t.Errorf("%s after its gesture: icon %v meta %q, want %v", r["title"], r["icon"], meta, want)
		}
	}
	if ev := row(t, l, f.ids["standup"]); ev["struck"] != true || ev["icon"] != "bujo-event" {
		t.Errorf("struck event: %v", ev)
	}
	if p := row(t, l, f.ids["plan"]); p["signifiers"] != nil {
		t.Errorf("priority was toggled off: %v", p)
	}
	if moved := row(t, l, f.ids["paper"]); len(strList(moved["leading"])) != 0 || moved["tap"] != nil || len(strList(moved["menu"])) != 0 {
		t.Errorf("a migrated row offers nothing: %v", moved)
	}
	copies, _ := f.p.Store.List(store.Filter{From: "2026-12-16", To: "2026-12-16"})
	if len(copies) != 2 || copies[1].Text != "Buy an E27 bulb and fit it" {
		t.Errorf("tomorrow's page: %+v", copies)
	}

	// The capture line.
	c := l["compose"].(map[string]any)["plugin"].(map[string]any)
	f.call(t, c["tool"].(string), map[string]any{"text": "o Rex vet @10:00"})
	_, root = f.scene(t, "today")
	all := rows(findList(root, "bujo-today"))
	if last := all[len(all)-1]; last["title"] != "Rex vet" || last["icon"] != "bujo-event" || last["meta"] != "10:00" {
		t.Errorf("captured line: %v", last)
	}
}

func TestRitualView(t *testing.T) {
	f := newFixture(t)
	f.seed(t)

	// Morning, until the day is set.
	title, root := f.scene(t, "ritual")
	if title != "Morning · Tue Dec 15" {
		t.Errorf("title %q", title)
	}
	carried := findList(root, "bujo-ritual-carried")
	if r := row(t, carried, f.ids["dentist"]); r["tap"] != "today" || r["subtitle"] != "Open since Dec 14" {
		t.Errorf("carried row: %v", r)
	}
	due := findList(root, "bujo-ritual-due")
	if len(rows(due)) != 1 || row(t, due, f.ids["cert"])["tap"] != "pull" {
		t.Errorf("due from the future log: %v", rows(due))
	}
	month := findList(root, "bujo-ritual-month")
	row(t, month, f.ids["trip"])
	if findList(root, "bujo-ritual-today") == nil {
		t.Error("no today-so-far list")
	}
	if res := f.swipe(t, carried, f.ids["dentist"], "today", 0, ""); !res.OK {
		t.Fatal(res.Error)
	}
	if res := f.swipe(t, due, f.ids["cert"], "pull", 0, ""); !res.OK {
		t.Fatal(res.Error)
	}
	if res := f.swipe(t, month, f.ids["trip"], "pull", 0, ""); !res.OK {
		t.Fatal(res.Error)
	}
	_, root = f.scene(t, "ritual")
	if findList(root, "bujo-ritual-due") != nil || findList(root, "bujo-ritual-month") != nil {
		t.Error("pulled entries are still offered")
	}
	// November's open task is still carried: nothing rolls over by itself.
	if got := rows(findList(root, "bujo-ritual-carried")); len(got) != 1 || got[0]["id"] != f.ids["nov-open"] {
		t.Errorf("carried after the pull: %v", got)
	}
	var names []string
	for _, r := range rows(findList(root, "bujo-ritual-today")) {
		names = append(names, r["title"].(string))
	}
	for _, want := range []string{"Book the dentist", "Renew the Acme certificate", "Plan the January trip"} {
		if !containsStr(names, want) {
			t.Errorf("today lacks %q: %v", want, names)
		}
	}
	// "Day is set".
	set := root["children"].([]any)
	btn := set[len(set)-1].(map[string]any)
	if btn["type"] != "action" || btn["label"] != "Day is set" {
		t.Fatalf("last node: %v", btn)
	}
	call := btn["plugin"].(map[string]any)
	f.call(t, call["tool"].(string), call["args"].(map[string]any))
	_, root = f.scene(t, "ritual")
	if root["type"] != "text" || !strings.HasPrefix(root["value"].(string), "Day is set") {
		t.Errorf("after the morning: %v", root)
	}

	// Evening, until the day is closed.
	f.now = evening
	title, root = f.scene(t, "ritual")
	if title != "Evening · Tue Dec 15" {
		t.Errorf("title %q", title)
	}
	kids := root["children"].([]any)
	if head := kids[0].(map[string]any)["value"]; head != "1 of 8 decided" {
		t.Errorf("head %q", head)
	}
	l := findList(root, "bujo-ritual-evening")
	lines := findList(root, "bujo-ritual-reflection")
	if c, _ := lines["compose"].(map[string]any); c == nil || c["icon"] != "bujo-note" || l["compose"] != nil {
		t.Errorf("the reflection line is not marked as a note: %v", lines["compose"])
	}
	if len(rows(lines)) != 0 || lines["empty"] != nil {
		t.Errorf("nothing is written yet: %v", lines)
	}
	for _, r := range rows(l) {
		if r["icon"] == "bujo-event" || r["icon"] == "bujo-note" {
			t.Errorf("the evening list is tasks only: %v", r)
		}
	}
	closeBtn := kids[len(kids)-1].(map[string]any)
	if closeBtn["label"] != "Close the day · 7 left" || closeBtn["confirm"] == nil {
		t.Errorf("close button: %v", closeBtn)
	}
	// Decide everything, write the line, close.
	for _, r := range rows(l) {
		if r["icon"] != "bujo-task" {
			continue
		}
		action := "done"
		if strList(r["trailing"])[0] == "rewrite" {
			action = "strike"
		}
		if res := f.swipe(t, l, r["id"].(string), action, 0, ""); !res.OK {
			t.Fatal(res.Error)
		}
	}
	c := lines["compose"].(map[string]any)["plugin"].(map[string]any)
	f.call(t, c["tool"].(string), map[string]any{"text": "Slow start, good finish"})
	f.call(t, c["tool"].(string), map[string]any{"text": "* call Acme about the renewal"})
	_, root = f.scene(t, "ritual")
	kids = root["children"].([]any)
	if kids[0].(map[string]any)["value"] != "8 of 8 decided" {
		t.Errorf("head %v", kids[0])
	}
	// The lines are rows of notes: the mark typed first is the row's
	// signifier and not part of its words.
	written := rows(findList(root, "bujo-ritual-reflection"))
	if len(written) != 2 || written[0]["title"] != "Slow start, good finish" || written[0]["icon"] != "bujo-note" ||
		written[0]["signifiers"] != nil || written[0]["subtitle"] != nil {
		t.Fatalf("the reflection is not shown: %v", written)
	}
	if w := written[1]; w["title"] != "call Acme about the renewal" || w["icon"] != "bujo-note" ||
		strings.Join(strList(w["signifiers"]), ",") != "bujo-priority" ||
		strings.Join(strList(w["trailing"]), ",") != "strike" {
		t.Errorf("a line that starts with a mark: %v", w)
	}
	closeBtn = kids[len(kids)-1].(map[string]any)
	if closeBtn["label"] != "Close the day" || closeBtn["confirm"] != nil {
		t.Errorf("close button: %v", closeBtn)
	}
	call = closeBtn["plugin"].(map[string]any)
	f.call(t, call["tool"].(string), call["args"].(map[string]any))
	_, root = f.scene(t, "ritual")
	if root["type"] != "text" || !strings.HasPrefix(root["value"].(string), "Day closed · 7 done") {
		t.Errorf("after the close: %v", root)
	}
}

func TestMonthFutureAndMigrationViews(t *testing.T) {
	f := newFixture(t)
	f.seed(t)

	title, root := f.scene(t, "month")
	if title != "December 2026" {
		t.Errorf("month title %q", title)
	}
	if first := root["children"].([]any)[0].(map[string]any); first["value"] != "Ship the journal" {
		t.Errorf("theme: %v", first)
	}
	days := rows(findList(root, "bujo-month-days"))
	if len(days) != 2 || days[1]["title"] != "Team dinner" || days[1]["meta"] != "Fri 18" || len(strList(days[1]["trailing"])) != 0 {
		t.Errorf("coming up: %v", days)
	}
	tasks := findList(root, "bujo-month-tasks")
	if r := row(t, tasks, f.ids["trip"]); strings.Join(strList(r["trailing"]), ",") != "pull,later,strike" {
		t.Errorf("month task: %v", r)
	}
	if res := f.swipe(t, tasks, f.ids["trip"], "pull", 0, ""); !res.OK {
		t.Fatal(res.Error)
	}
	_, root = f.scene(t, "month")
	if r := row(t, findList(root, "bujo-month-tasks"), f.ids["trip"]); r["icon"] != "bujo-migrated" || r["meta"] != "→ today" {
		t.Errorf("pulled month task: %v", r)
	}

	title, root = f.scene(t, "future")
	if title != "Future log · 3" {
		t.Errorf("future title %q", title)
	}
	jan := findList(root, "bujo-future-2027-01")
	if r := row(t, jan, f.ids["coast"]); strings.Join(strList(r["leading"]), ",") != "pullmonth" {
		t.Errorf("future row: %v", r)
	}
	if res := f.swipe(t, jan, f.ids["coast"], "push", 0, ""); !res.OK {
		t.Fatal(res.Error)
	}
	if res := f.swipe(t, findList(root, "bujo-future-someday"), f.ids["knives"], "pullmonth", 0, ""); !res.OK {
		t.Fatal(res.Error)
	}
	_, root = f.scene(t, "future")
	if findList(root, "bujo-future-2027-01") != nil {
		t.Error("January still has a list after its only item was pushed")
	}
	row(t, findList(root, "bujo-future-2027-02"), f.ids["coast"])
	if l := findList(root, "bujo-future-someday"); l != nil {
		t.Errorf("someday is still drawn after its only item was pulled: %v", rows(l))
	}

	title, root = f.scene(t, "migration")
	if title != "Nov → Dec · 1 of 2" {
		t.Errorf("migration title %q", title)
	}
	l := findList(root, "bujo-migration")
	if r := row(t, l, f.ids["nov-open"]); strings.Join(strList(r["trailing"]), ",") != "month,later,strike" || r["tap"] != "done" {
		t.Errorf("migration row: %v", r)
	}
	if res := f.swipe(t, l, f.ids["nov-open"], "month", 0, ""); !res.OK {
		t.Fatal(res.Error)
	}
	title, root = f.scene(t, "migration")
	if root["type"] != "text" || !strings.Contains(root["value"].(string), "November is settled") {
		t.Errorf("settled migration: %q %v", title, root)
	}
}

func TestTrackersCollectionsAndStaleViews(t *testing.T) {
	f := newFixture(t)
	f.seed(t)

	title, root := f.scene(t, "trackers")
	if title != "Trackers · last 15 days" {
		t.Errorf("title %q", title)
	}
	kids := root["children"].([]any)
	if kids[0].(map[string]any)["value"] != "Walk Rex" {
		t.Errorf("tracker label: %v", kids[0])
	}
	squares := kids[1].(map[string]any)["children"].([]any)
	if len(squares) != 15 {
		t.Fatalf("%d squares", len(squares))
	}
	yest, last := squares[13].(map[string]any), squares[14].(map[string]any)
	if yest["on"] != true || last["on"] != nil || last["label"] != "15" || last["style"] != "square" {
		t.Errorf("squares: %v %v", yest, last)
	}
	call := last["plugin"].(map[string]any)
	f.call(t, call["tool"].(string), call["args"].(map[string]any))
	call = yest["plugin"].(map[string]any)
	f.call(t, call["tool"].(string), call["args"].(map[string]any))
	_, root = f.scene(t, "trackers")
	squares = root["children"].([]any)[1].(map[string]any)["children"].([]any)
	if squares[14].(map[string]any)["on"] != true || squares[13].(map[string]any)["on"] != nil {
		t.Error("tapping a square did not flip it")
	}

	title, root = f.scene(t, "collections")
	if title != "Collections · 4" {
		t.Errorf("title %q", title)
	}
	idx := findList(root, "bujo-collections")
	r := row(t, idx, "home-projects")
	if r["badge"] != "1" || r["meta"] != "bullets" || strings.Contains(r["detail"].(string), "Seal the deck") {
		t.Errorf("index row: %v", r)
	}
	_, sheet := f.sheet(t, r)
	page := findList(sheet, "bujo-col-home-projects")
	if res := f.swipe(t, page, f.ids["deck"], "today", 0, ""); !res.OK {
		t.Fatal(res.Error)
	}

	title, root = f.scene(t, "stale")
	if title != "Stale · 1 to face" {
		t.Errorf("title %q", title)
	}
	stale := findList(root, "bujo-stale")
	if r := row(t, stale, f.ids["bulb"]); r["badge"] != "3×" || r["subtitle"] != "Open 0 days · on today" {
		t.Errorf("stale row: %v", r)
	}

	// Sent to tomorrow, the task has been faced for today: the tile lets it
	// go, and has it back when tomorrow comes. The stale
	// tool lists it all along.
	tomorrow := morning.AddDate(0, 0, 1)
	f.call(t, "schedule", map[string]any{"id": f.ids["bulb"], "date": tomorrow.Format("2006-01-02")})
	title, root = f.scene(t, "stale")
	if got := rows(findList(root, "bujo-stale")); title != "Stale" || len(got) != 0 {
		t.Errorf("after the send to tomorrow: %q %v", title, got)
	}
	if res := f.call(t, "stale", map[string]any{"days": 0, "migrations": 3}); !strings.Contains(res.Content, "Replace the hallway bulb") {
		t.Errorf("the stale tool lost the moved task: %s", res.Content)
	}
	f.now = tomorrow
	title, root = f.scene(t, "stale")
	got := rows(findList(root, "bujo-stale"))
	if title != "Stale · 1 to face" || len(got) != 1 {
		t.Errorf("the day after: %q %v", title, got)
	}
}

func TestViewsNeedACurrentJournal(t *testing.T) {
	p := &Plugin{Store: store.New(filepath.Join(t.TempDir(), "nothing"))}
	res, err := p.View("today")
	if err != nil || res.OK || !strings.Contains(res.Error, "bujo init") {
		t.Fatalf("uninitialized: %+v %v", res, err)
	}
}

// The future log draws only what is still ahead: a row that was pulled,
// finished or struck is gone from the tile at its next draw, on the same day,
// and stays in the journal. Someday has no month to age out by.
func TestFutureViewDrawsOnlyOpenRows(t *testing.T) {
	f := newFixture(t)
	f.seed(t)
	f.add(t, "done", store.AddSpec{Text: "Oil the gate for Acme", Scope: model.ScopeFuture})
	f.add(t, "struck", store.AddSpec{Text: "Sell the old ladder", Scope: model.ScopeFuture})
	f.add(t, "open", store.AddSpec{Text: "Plan projects.alpha", Scope: model.ScopeFuture})

	title, root := f.scene(t, "future")
	someday := findList(root, "bujo-future-someday")
	for _, name := range []string{"knives", "done", "struck", "open"} {
		row(t, someday, f.ids[name])
	}
	if res := f.swipe(t, someday, f.ids["knives"], "pullmonth", 0, ""); !res.OK {
		t.Fatal(res.Error)
	}
	f.call(t, "future_complete", map[string]any{"id": f.ids["done"]})
	f.call(t, "cancel", map[string]any{"id": f.ids["struck"]})

	after, root := f.scene(t, "future")
	if title != "Future log · 6" || after != "Future log · 3" {
		t.Errorf("titles %q then %q", title, after)
	}
	someday = findList(root, "bujo-future-someday")
	if got := rows(someday); len(got) != 1 || got[0]["id"] != f.ids["open"] {
		t.Errorf("someday after three were decided: %v", got)
	}
	for _, name := range []string{"knives", "done", "struck"} {
		if _, err := f.p.Store.Get(f.ids[name]); err != nil {
			t.Errorf("%s is gone from the journal: %v", name, err)
		}
	}

	// A group left with nothing open is not drawn.
	f.call(t, "cancel", map[string]any{"id": f.ids["open"]})
	_, root = f.scene(t, "future")
	if findList(root, "bujo-future-someday") != nil {
		t.Error("someday is still drawn with nothing open")
	}
}
