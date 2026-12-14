package conduit

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/jefflaplante/bujo/internal/model"
	"github.com/jefflaplante/bujo/internal/store"
)

// fixedNow is 2026-03-28 23:30 in Los Angeles, already 2026-03-29 in UTC:
// "today" must follow the journal's time zone, not the process's.
var fixedNow = time.Date(2026, 3, 29, 6, 30, 0, 0, time.UTC)

func setup(t *testing.T) *Plugin {
	t.Helper()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "collections"), 0o755); err != nil {
		t.Fatal(err)
	}
	seeds := map[string]string{
		"daily.json":                 `{"entries":[]}`,
		"monthly.json":               `{"months":[]}`,
		"future.json":                `{"items":[]}`,
		"collections.json":           `{"collections":[{"name":"Birthdays","file":"collections/birthdays.json","created":"2026-01-01T00:00:00Z"}]}`,
		"collections/birthdays.json": `{"name":"Birthdays","entries":[]}`,
		"config.json":                `{"stale_threshold_days":5,"nag_threshold_migrations":3,"timezone":"America/Los_Angeles"}`,
	}
	for name, content := range seeds {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	env := append(os.Environ(), "GIT_AUTHOR_NAME=test", "GIT_AUTHOR_EMAIL=test@test",
		"GIT_COMMITTER_NAME=test", "GIT_COMMITTER_EMAIL=test@test")
	for _, args := range [][]string{{"init", "-q"}, {"add", "-A"}, {"commit", "-qm", "init"}} {
		c := exec.Command("git", args...)
		c.Dir, c.Env = dir, env
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	t.Setenv("GIT_AUTHOR_NAME", "test")
	t.Setenv("GIT_AUTHOR_EMAIL", "test@test")
	t.Setenv("GIT_COMMITTER_NAME", "test")
	t.Setenv("GIT_COMMITTER_EMAIL", "test@test")
	return &Plugin{Store: store.New(dir), Version: "test", Now: func() time.Time { return fixedNow }}
}

func call(t *testing.T, p *Plugin, tool, args string) *CallResult {
	t.Helper()
	res, err := p.Call(tool, json.RawMessage(args))
	if err != nil {
		t.Fatalf("%s: protocol error: %v", tool, err)
	}
	return res
}

func mustOK(t *testing.T, p *Plugin, tool, args string) *CallResult {
	t.Helper()
	res := call(t, p, tool, args)
	if !res.OK {
		t.Fatalf("%s %s: %s", tool, args, res.Error)
	}
	return res
}

func addTask(t *testing.T, p *Plugin, text string) model.Entry {
	t.Helper()
	res := mustOK(t, p, "add", `{"text":`+jsonString(text)+`}`)
	return *res.Data.(*model.Entry)
}

func jsonString(s string) string { b, _ := json.Marshal(s); return string(b) }

var namePattern = regexp.MustCompile(`^[a-z][a-z0-9_]{0,31}$`)

func TestManifest(t *testing.T) {
	m := setup(t).Manifest()
	if m.Protocol != ProtocolVersion || m.Name != "bujo" || m.Guide == "" {
		t.Fatalf("manifest header: %+v", m)
	}
	views := map[string]bool{}
	for _, v := range m.Views {
		views[v.Name] = true
	}
	seen := map[string]bool{}
	for _, tool := range m.Tools {
		if !namePattern.MatchString(tool.Name) || seen[tool.Name] {
			t.Errorf("bad or duplicate tool name %q", tool.Name)
		}
		seen[tool.Name] = true
		if tool.Effect != "read" && tool.Effect != "write" {
			t.Errorf("%s: effect %q", tool.Name, tool.Effect)
		}
		if tool.InputSchema["type"] != "object" || tool.Description == "" {
			t.Errorf("%s: schema or description missing", tool.Name)
		}
		for _, c := range tool.Changes {
			if !views[c] {
				t.Errorf("%s changes unknown view %q", tool.Name, c)
			}
		}
	}
	if _, err := json.Marshal(m); err != nil {
		t.Fatal(err)
	}
}

func TestAddUsesJournalTimeZone(t *testing.T) {
	p := setup(t)
	e := addTask(t, p, "Water plants")
	if e.Date != "2026-03-28" {
		t.Fatalf("date = %s, want 2026-03-28 (Los Angeles), not the UTC day", e.Date)
	}
	tomorrow := mustOK(t, p, "add", `{"text":"Call Acme","date":"tomorrow","type":"event","time":"09:00"}`).Data.(*model.Entry)
	if tomorrow.Date != "2026-03-29" || tomorrow.Status != model.StatusLogged {
		t.Fatalf("event: %+v", tomorrow)
	}
}

func TestArgumentErrorsAreToolFailures(t *testing.T) {
	p := setup(t)
	for _, tc := range []struct{ tool, args, want string }{
		{"add", `{}`, "text is required"},
		{"add", `{"text":"x","txt":"y"}`, "unknown field"},
		{"add", `{"text":"x","type":"todo"}`, "type must be"},
		{"add", `{"text":"x","date":"next week"}`, "use YYYY-MM-DD"},
		{"add", `{"text":"x","time":"9am"}`, "HH:MM"},
		{"complete", `{"id":"zzzz"}`, "no entry found"},
		{"migrate", `{"id":"a","future":true,"to":"tomorrow"}`, "not both"},
		{"monthly_set", `{}`, "at least one"},
		{"collection_add", `{"name":"Nope","entry":{"a":1}}`, "not found"},
	} {
		res := call(t, p, tc.tool, tc.args)
		if res.OK || !strings.Contains(res.Error, tc.want) {
			t.Errorf("%s %s: ok=%v error=%q, want %q", tc.tool, tc.args, res.OK, res.Error, tc.want)
		}
	}
	if _, err := p.Call("nope", nil); err == nil {
		t.Error("unknown tool must be a protocol error")
	}
}

func TestTaskLifecycle(t *testing.T) {
	p := setup(t)
	a := addTask(t, p, "Fix sprinkler")
	b := addTask(t, p, "Renew passport")
	c := addTask(t, p, "Old idea")

	res := mustOK(t, p, "complete", `{"id":"`+a.ID[:5]+`"}`)
	if got := res.Data.(*model.Entry); got.Status != model.StatusCompleted {
		t.Fatalf("complete: %+v", got)
	}
	if strings.Join(res.Changed, ",") != "today,stale" {
		t.Errorf("changed = %v", res.Changed)
	}
	m := mustOK(t, p, "migrate", `{"id":"`+b.ID+`"}`).Data.(*model.Entry)
	if m.Date != "2026-03-29" || len(m.Migrations) != 1 {
		t.Fatalf("migrate to tomorrow: %+v", m)
	}
	mustOK(t, p, "cancel", `{"id":"`+c.ID+`"}`)

	list := mustOK(t, p, "list", `{"date":"today"}`)
	if !strings.Contains(list.Content, "[x] Fix sprinkler") || !strings.Contains(list.Content, "[-] Old idea") {
		t.Errorf("list content:\n%s", list.Content)
	}
	open := mustOK(t, p, "list", `{"from":"2026-03-28","to":"2026-03-29","status":"open"}`)
	if es := open.Data.([]model.Entry); len(es) != 1 || es[0].ID != b.ID {
		t.Errorf("open in range: %+v", es)
	}

	fe := mustOK(t, p, "migrate", `{"id":"`+b.ID+`","future":true,"month":"2026-05","category":"admin"}`)
	if !strings.Contains(fe.Content, "Renew passport · 2026-05 · admin") {
		t.Errorf("future migrate: %s", fe.Content)
	}
	fl := mustOK(t, p, "future_list", `{}`)
	if items := fl.Data.([]model.FutureEntry); len(items) != 1 {
		t.Errorf("future list: %+v", items)
	}
}

func TestSearchStaleMonthlyCollections(t *testing.T) {
	p := setup(t)
	addTask(t, p, "Buy sprinkler heads")
	mustOK(t, p, "future_add", `{"text":"Sprinkler winterize","date":"2026-10-15"}`)
	s := mustOK(t, p, "search", `{"query":"SPRINKLER"}`)
	if !strings.Contains(s.Content, "Buy sprinkler heads") || !strings.Contains(s.Content, "Sprinkler winterize · 2026-10-15") {
		t.Errorf("search:\n%s", s.Content)
	}

	st := mustOK(t, p, "stale", `{"days":0}`)
	if es := st.Data.([]model.Entry); len(es) != 1 {
		t.Errorf("stale days 0: %+v", es)
	}

	mustOK(t, p, "monthly_set", `{"theme":"Ship it","goals":["One"," ","Two"]}`)
	ms := mustOK(t, p, "monthly_show", `{}`)
	if ml := ms.Data.(*model.MonthlyLog); ml.Month != "2026-03" || strings.Join(ml.Goals, ",") != "One,Two" {
		t.Errorf("monthly: %+v", ml)
	}

	mustOK(t, p, "collection_add", `{"name":"birthdays","entry":{"name":"Rex","date":"January 1"}}`)
	cs := mustOK(t, p, "collection_show", `{"name":"Birthdays"}`)
	if !strings.Contains(cs.Content, `"Rex"`) {
		t.Errorf("collection:\n%s", cs.Content)
	}
}

func TestViewToday(t *testing.T) {
	p := setup(t)
	a := addTask(t, p, "Fix sprinkler")
	done := addTask(t, p, "Already done")
	mustOK(t, p, "complete", `{"id":"`+done.ID+`"}`)
	mustOK(t, p, "add", `{"text":"Standup","type":"event","time":"09:00"}`)
	mustOK(t, p, "add", `{"text":"Tomorrow's thing","date":"tomorrow"}`)

	v, err := p.View("today")
	if err != nil || !v.OK {
		t.Fatalf("view: %v %+v", err, v)
	}
	if v.Title != "Today · 1 open · 1 done" {
		t.Errorf("title = %q", v.Title)
	}
	root := v.Root.(map[string]any)
	items := root["items"].([]any)
	if len(items) != 2 {
		t.Fatalf("items = %d, want the open task and the event", len(items))
	}
	task := items[0].(map[string]any)
	if task["id"] != a.ID || task["ref"] != a.ID {
		t.Errorf("task item: %+v", task)
	}
	event := items[1].(map[string]any)
	if event["meta"] != "09:00" || len(event["trailing"].([]string)) != 0 {
		t.Errorf("event item must show its time and offer no actions: %+v", event)
	}
	for _, act := range root["actions"].([]any) {
		h := act.(map[string]any)["plugin"].(map[string]any)
		if _, err := p.Call(h["tool"].(string), json.RawMessage(`{"id":"x"}`)); err != nil {
			t.Errorf("action names unknown tool: %v", err)
		}
	}
	if _, err := json.Marshal(v); err != nil {
		t.Fatal(err)
	}
	if _, err := p.View("nope"); err == nil {
		t.Error("unknown view must be a protocol error")
	}
}

func TestNotInitialized(t *testing.T) {
	p := &Plugin{Store: store.New(t.TempDir())}
	res, err := p.Call("list", nil)
	if err != nil || res.OK || !strings.Contains(res.Error, "bujo init") {
		t.Fatalf("got %+v, %v", res, err)
	}
}
