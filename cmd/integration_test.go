// Integration tests: build the bujo binary once and run it against a
// journal in a temp directory, checking output and exit codes.
package cmd

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/jefflaplante/aegis-plugin-sdk/protocol"
	"github.com/jefflaplante/bujo/internal/conduit"
	"github.com/jefflaplante/bujo/internal/store"
)

var testBinary string

func TestMain(m *testing.M) {
	tmp, err := os.MkdirTemp("", "bujo-integration-*")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	testBinary = filepath.Join(tmp, "bujo")
	build := exec.Command("go", "build", "-o", testBinary, ".")
	build.Dir = ".."
	if out, err := build.CombinedOutput(); err != nil {
		fmt.Fprintf(os.Stderr, "failed to build bujo: %v\n%s\n", err, out)
		os.Exit(1)
	}
	code := m.Run()
	os.RemoveAll(tmp)
	os.Exit(code)
}

// run executes bujo with BUJO_DIR set and returns stdout, stderr and the
// exit code.
func run(t *testing.T, dir, stdin string, args ...string) (string, string, int) {
	t.Helper()
	cmd := exec.Command(testBinary, args...)
	cmd.Env = append(os.Environ(), "BUJO_DIR="+dir)
	cmd.Stdin = strings.NewReader(stdin)
	var stdout, stderr strings.Builder
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	code := 0
	if err := cmd.Run(); err != nil {
		exit, ok := err.(*exec.ExitError)
		if !ok {
			t.Fatalf("running bujo: %v", err)
		}
		code = exit.ExitCode()
	}
	return stdout.String(), stderr.String(), code
}

// ok runs a command that must succeed and returns its stdout.
func ok(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, errOut, code := run(t, dir, "", args...)
	if code != 0 {
		t.Fatalf("bujo %s: exit %d\n%s%s", strings.Join(args, " "), code, out, errOut)
	}
	return out
}

// fails runs a command that must fail and returns its stderr.
func fails(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, errOut, code := run(t, dir, "", args...)
	if code == 0 {
		t.Fatalf("bujo %s succeeded:\n%s", strings.Join(args, " "), out)
	}
	return errOut
}

func journal(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "journal")
	ok(t, dir, "init")
	return dir
}

// data runs a command with --json and decodes what it prints.
func data[T any](t *testing.T, dir string, args ...string) T {
	t.Helper()
	var v T
	out := ok(t, dir, append(args, "--json")...)
	if err := json.Unmarshal([]byte(out), &v); err != nil {
		t.Fatalf("bujo %s --json: %v\n%s", strings.Join(args, " "), err, out)
	}
	return v
}

type entry struct {
	ID, Thread, From, Scope, Date, Month, Type, Text, Time, Status string
	Signifiers, Tags                                               []string
}

type moved struct{ Original, Entry entry }

func has(t *testing.T, out string, wants ...string) {
	t.Helper()
	for _, w := range wants {
		if !strings.Contains(out, w) {
			t.Errorf("output lacks %q:\n%s", w, out)
		}
	}
}

func TestInit(t *testing.T) {
	dir := journal(t)
	for _, rel := range []string{"config.json", "future.json", "monthly.json", "collections.json", "trackers.json", "reviews.json", ".git"} {
		if _, err := os.Stat(filepath.Join(dir, rel)); err != nil {
			t.Errorf("%s: %v", rel, err)
		}
	}
	has(t, fails(t, dir, "init"), "already initialized")
	has(t, fails(t, filepath.Join(t.TempDir(), "none"), "list"), "bujo init")
	has(t, ok(t, dir, "version"), "bujo")
}

// Every tool is a command. This walks a day in the journal through all of
// them.
func TestEveryCommand(t *testing.T) {
	dir := journal(t)
	ok(t, dir, "config", "set", "--timezone", "UTC")

	// log and add
	cert := data[entry](t, dir, "log", "* . Renew the Acme certificate #ops")
	if cert.Type != "task" || cert.Status != "open" || len(cert.Signifiers) != 1 || cert.Tags[0] != "ops" {
		t.Fatalf("log: %+v", cert)
	}
	standup := data[entry](t, dir, "log", "o Standup @09:30")
	if standup.Type != "event" || standup.Time != "09:30" {
		t.Fatalf("log event: %+v", standup)
	}
	note := data[entry](t, dir, "log", "--text", "- Paint is in the shed", "--parent", cert.ID)
	plan := data[entry](t, dir, "add", "--type", "task", "--text", "Draft the capacity plan", "--priority", "--tags", "work,q1")
	if !(len(plan.Signifiers) == 1 && len(plan.Tags) == 2) {
		t.Fatalf("add: %+v", plan)
	}
	paper := data[entry](t, dir, "log", "Order printer paper", "--date", "yesterday")
	has(t, fails(t, dir, "log", " "), "text is required")
	has(t, fails(t, dir, "add", "--text", "x", "--type", "chore"), "type must be")

	// list and search
	out := ok(t, dir, "list")
	has(t, out, "[ ] * Renew the Acme certificate #ops", "○ 09:30 Standup", "  - — Paint is in the shed", cert.ID)
	if strings.Index(out, "Renew") > strings.Index(out, "Standup") {
		t.Errorf("the day is not in logged order:\n%s", out)
	}
	if got := data[[]entry](t, dir, "list", "--type", "task", "--status", "open"); len(got) != 2 {
		t.Errorf("open tasks today: %d, want 2", len(got))
	}
	// Yesterday is in last week on a Monday, so the week is checked with
	// today's entry and yesterday's on its own day.
	has(t, ok(t, dir, "list", "--date", "yesterday"), "Order printer paper")
	has(t, ok(t, dir, "list", "--date", "week"), "Draft the capacity plan")
	has(t, ok(t, dir, "search", "capacity"), "Draft the capacity plan")
	has(t, ok(t, dir, "search", "nothing like this"), "Nothing found")

	// complete, reopen, cancel
	has(t, ok(t, dir, "complete", plan.ID), "[x]")
	has(t, fails(t, dir, "complete", plan.ID), "not open")
	has(t, ok(t, dir, "reopen", plan.ID), "[ ]")
	has(t, ok(t, dir, "cancel", standup.ID), "[-]")
	has(t, fails(t, dir, "complete", "zzzzzzzz"), "no entry found")

	// edit and signify
	if e := data[entry](t, dir, "edit", note.ID, "--type", "task", "--text", "Find the paint in the shed"); e.Type != "task" || e.Status != "open" {
		t.Errorf("edit: %+v", e)
	}
	if e := data[entry](t, dir, "signify", plan.ID, "--signifier", "explore"); len(e.Signifiers) != 2 {
		t.Errorf("signify: %+v", e)
	}

	// migrate, schedule, pull
	m := data[moved](t, dir, "migrate", paper.ID, "--to", "today")
	if m.Original.Status != "migrated" || m.Entry.From != paper.ID || m.Entry.Status != "open" {
		t.Fatalf("migrate: %+v", m)
	}
	has(t, ok(t, dir, "list"), "Order printer paper (migrated 1×)")
	m = data[moved](t, dir, "migrate", m.Entry.ID) // default: tomorrow
	m = data[moved](t, dir, "migrate", m.Entry.ID, "--to", "month")
	if m.Entry.Scope != "month" {
		t.Fatalf("migrate to the month: %+v", m.Entry)
	}
	has(t, fails(t, dir, "migrate", m.Entry.ID, "--to", "today"), "migrated 3 times", "rewrite")
	m = data[moved](t, dir, "migrate", m.Entry.ID, "--to", "today", "--rewrite", "Order a box of A4 paper")
	if m.Entry.Text != "Order a box of A4 paper" {
		t.Fatalf("rewrite: %+v", m.Entry)
	}
	s := data[moved](t, dir, "schedule", plan.ID, "--month", "next")
	if s.Original.Status != "scheduled" || s.Entry.Scope != "future" || s.Entry.Month == "" {
		t.Fatalf("schedule: %+v", s)
	}
	pulled := data[moved](t, dir, "pull", s.Entry.ID)
	if pulled.Entry.Scope != "month" {
		t.Fatalf("pull: %+v", pulled.Entry)
	}
	if p := data[moved](t, dir, "pull", pulled.Entry.ID, "--to", "today"); p.Entry.Scope != "day" {
		t.Fatalf("pull onto today: %+v", p.Entry)
	}

	// future
	trip := data[entry](t, dir, "future", "add", "Trip to the coast", "--month", "2027-01")
	ok(t, dir, "future", "add", "Learn to sharpen knives")
	has(t, ok(t, dir, "future", "list"), "Trip to the coast", "future 2027-01", "someday")
	ok(t, dir, "future", "complete", trip.ID)
	if got := data[[]entry](t, dir, "future", "list"); len(got) != 1 {
		t.Errorf("open future items: %d, want 1", len(got))
	}

	// monthly
	ok(t, dir, "monthly", "set", "--theme", "Ship the journal", "--goals", "Finish the bujo tool,Read two books")
	has(t, ok(t, dir, "monthly", "show"), "Ship the journal", "Read two books", "Task page")
	has(t, fails(t, dir, "monthly", "set"), "at least one")

	// collections and trackers
	ok(t, dir, "collection", "create", "Home projects", "--description", "Around the house")
	ok(t, dir, "log", "Seal the deck", "--collection", "Home projects")
	has(t, ok(t, dir, "collection", "show"), "Home projects", "Birthdays")
	has(t, ok(t, dir, "collection", "show", "Home projects"), "Seal the deck")
	ok(t, dir, "collection", "add", "Birthdays", "--entry", `{"name":"Rex","date":"January 1"}`)
	has(t, ok(t, dir, "collection", "show", "Birthdays"), "Rex")
	ok(t, dir, "collection", "create", "Walk Rex", "--kind", "tracker")
	has(t, ok(t, dir, "track", "Walk Rex"), "filled")
	has(t, ok(t, dir, "track", "Walk Rex"), "cleared")
	has(t, ok(t, dir, "track", "Walk Rex", "--on"), "filled")
	has(t, ok(t, dir, "collection", "show", "Walk Rex"), "1 days marked")

	// review
	has(t, ok(t, dir, "review", "status"), "decided")
	has(t, fails(t, dir, "review", "close"), "still need a mark")
	has(t, ok(t, dir, "review", "close", "--kind", "morning"), "The day is set")
	has(t, ok(t, dir, "review", "close", "--force", "--reflection", "A long day."), "Closed", "undecided")
	has(t, ok(t, dir, "list", "--tag", "reflection"), "A long day.")
	has(t, ok(t, dir, "review", "status", "--kind", "month"), "decided")

	// stats, history, stale
	has(t, ok(t, dir, "stats"), "in numbers", "migrate", "cli")
	has(t, ok(t, dir, "history", m.Entry.ID), "migrated 4×", "Order printer paper", "Order a box of A4 paper", "open → migrated")
	has(t, ok(t, dir, "stale", "--days", "0", "--migrations", "3"), "Order a box of A4 paper")
	has(t, ok(t, dir, "stale"), "Stale tasks")

	// export and upgrade
	target := filepath.Join(t.TempDir(), "vault")
	ok(t, dir, "export", "--target", target)
	for _, rel := range []string{"Future Log.md", "Collections/Home projects.md", "Collections/Walk Rex.md"} {
		if _, err := os.Stat(filepath.Join(target, rel)); err != nil {
			t.Errorf("export: %v", err)
		}
	}
	if days, _ := filepath.Glob(filepath.Join(target, "Daily", "*.md")); len(days) == 0 {
		t.Error("export wrote no daily files")
	}
	has(t, ok(t, dir, "upgrade"), "already in the current layout")

	has(t, ok(t, dir, "config", "show"), "rewrite_after | 3", "evening_from | 17:00")
	ok(t, dir, "config", "set", "--rewrite-after", "0", "--evening-from", "18:30")
	has(t, ok(t, dir, "config", "show"), "rewrite_after | 0", "evening_from | 18:30")

	// Every command left the journal committed.
	status := exec.Command("git", "status", "--porcelain")
	status.Dir = dir
	if out, _ := status.Output(); len(out) != 0 {
		t.Errorf("the journal has uncommitted changes:\n%s", out)
	}
}

// Every tool has a command and the command list has no strays.
func TestEveryToolIsACommand(t *testing.T) {
	for _, d := range (&conduit.Journal{Store: store.New("")}).Plugin().Manifest().Tools {
		args := []string{d.Name}
		if g, rest, found := strings.Cut(d.Name, "_"); found && toolGroups[g] != "" {
			args = []string{g, rest}
		}
		out, errOut, code := run(t, t.TempDir(), "", append(args, "--help")...)
		if code != 0 || !strings.Contains(out, "Usage:") {
			t.Errorf("bujo %s --help: exit %d\n%s%s", strings.Join(args, " "), code, out, errOut)
		}
	}
}

func TestUnknownFlagsAndArguments(t *testing.T) {
	dir := journal(t)
	has(t, fails(t, dir, "list", "stray"), "takes no plain arguments")
	has(t, fails(t, dir, "log", "x", "--text", "y"), "give text once")
	has(t, fails(t, dir, "complete", "--nope"), "unknown flag")
	has(t, fails(t, dir, "collection", "add", "Birthdays", "--entry", "not json"), "JSON object")
}

func TestOldJournalMustBeUpgraded(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "journal")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"config.json":      `{"timezone":"UTC","stale_threshold_days":5,"nag_threshold_migrations":3}`,
		"daily.json":       `{"entries":[{"id":"aaaa0001","date":"2026-12-08","type":"task","text":"Replace the hallway bulb","status":"open","priority":true,"created":"2026-12-01T09:00:00Z","migrations":[{"from":"2026-12-01","to":"2026-12-08","at":"2026-12-02T08:00:00Z"}],"tags":[]}]}`,
		"future.json":      `{"items":[]}`,
		"monthly.json":     `{"months":[]}`,
		"collections.json": `{"collections":[]}`,
	}
	for rel, body := range files {
		if err := os.WriteFile(filepath.Join(dir, rel), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, args := range [][]string{{"init", "-q"}, {"add", "-A"}, {"-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-qm", "old"}} {
		c := exec.Command("git", args...)
		c.Dir = dir
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	for _, args := range [][]string{{"list"}, {"log", "x"}, {"complete", "aaaa0001"}, {"stale"}} {
		has(t, fails(t, dir, args...), "bujo upgrade")
	}
	// Over the plugin protocol the manifest still loads, tools say what to do.
	if _, errOut, code := run(t, dir, "", "conduit", "manifest"); code != 0 {
		t.Fatalf("manifest on an old journal: exit %d\n%s", code, errOut)
	}
	out, _, _ := run(t, dir, `{"protocol":1,"args":{}}`, "conduit", "call", "list")
	has(t, out, `"ok":false`, "bujo upgrade")

	has(t, ok(t, dir, "upgrade"), "Upgraded: 1 entries in 1 months (1 migrated copies written out)")
	has(t, ok(t, dir, "list", "--date", "2026-12-08"), "[ ] * Replace the hallway bulb (migrated 1×) `aaaa0001`")
	has(t, ok(t, dir, "list", "--date", "2026-12-01"), "[>] * Replace the hallway bulb")
	has(t, ok(t, dir, "upgrade"), "already")
}

// Conduit may run several calls at once and the CLI can run beside it:
// every write must land, each in its own commit.
func TestConcurrentWrites(t *testing.T) {
	dir := journal(t)
	const n = 12
	var wg sync.WaitGroup
	errs := make(chan string, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			var out, errOut string
			var code int
			if i%2 == 0 {
				out, errOut, code = run(t, dir, "", "log", fmt.Sprintf("Task %d", i))
			} else {
				req := fmt.Sprintf(`{"protocol":1,"tool":"log","args":{"text":"Task %d"},"context":{"origin":"tap","principal":"owner"}}`, i)
				out, errOut, code = run(t, dir, req, "conduit", "call", "log")
			}
			if code != 0 || strings.Contains(out, `"ok":false`) {
				errs <- fmt.Sprintf("write %d: exit %d\n%s%s", i, code, out, errOut)
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for e := range errs {
		t.Error(e)
	}
	got := data[[]entry](t, dir, "list")
	if len(got) != n {
		t.Fatalf("%d entries landed, want %d", len(got), n)
	}
	seen := map[string]bool{}
	for _, e := range got {
		seen[e.Text] = true
	}
	if len(seen) != n {
		t.Errorf("%d distinct entries, want %d", len(seen), n)
	}
	log := exec.Command("git", "log", "--oneline")
	log.Dir = dir
	out, _ := log.Output()
	if lines := strings.Count(string(out), "\n"); lines != n+1 {
		t.Errorf("%d commits, want %d (init and one per write)", lines, n+1)
	}
	has(t, ok(t, dir, "stats"), "6 cli", "6 tap")
}

// The plugin protocol end to end, as Conduit runs it: every view draws
// through the binary, and a row's action is one `conduit call`.
func TestPluginViewsAndTapsThroughTheBinary(t *testing.T) {
	dir := journal(t)
	ok(t, dir, "config", "set", "--timezone", "UTC")
	task := data[entry](t, dir, "log", "Order printer paper")
	ok(t, dir, "collection", "create", "Walk Rex", "--kind", "tracker")

	out, errOut, code := run(t, dir, "", "conduit", "manifest")
	if code != 0 {
		t.Fatalf("manifest: exit %d\n%s", code, errOut)
	}
	var m protocol.Manifest
	if err := json.Unmarshal([]byte(out), &m); err != nil {
		t.Fatal(err)
	}
	if len(m.Views) != 9 {
		t.Fatalf("%d views", len(m.Views))
	}
	for _, v := range m.Views {
		out, errOut, code := run(t, dir, "", "conduit", "view", v.Name)
		if code != 0 {
			t.Fatalf("view %s: exit %d\n%s", v.Name, code, errOut)
		}
		var res struct {
			OK    bool
			Title string
			Root  map[string]any
		}
		if err := json.Unmarshal([]byte(out), &res); err != nil || !res.OK || res.Title == "" || res.Root["type"] == nil {
			t.Fatalf("view %s: %v\n%s", v.Name, err, out)
		}
	}
	if out, _, code := run(t, dir, "", "conduit", "view", "nonsense"); code != 0 || !strings.Contains(out, `"ok":false`) {
		t.Errorf("an unknown view is the view's failure: exit %d\n%s", code, out)
	}

	// A sheet view takes its arguments on stdin, and only says what a
	// collection holds when asked for that collection.
	ok(t, dir, "collection", "create", "Gifts", "--kind", "records")
	ok(t, dir, "collection", "add", "Gifts", "--line", "who: Rex; what: A ball")
	out, _, _ = run(t, dir, `{"protocol":1,"view":"collections","supports":["surface.sheet.v1"]}`, "conduit", "view", "collections")
	has(t, out, `"sheet":{"args":{"name":"gifts"},"view":"collection"}`)
	if strings.Contains(out, "A ball") {
		t.Errorf("the collections tile shows a record:\n%s", out)
	}
	out, _, _ = run(t, dir, "", "conduit", "view", "collections")
	if strings.Contains(out, `"sheet"`) || strings.Contains(out, "A ball") {
		t.Errorf("without the capability the tile names a sheet or shows a record:\n%s", out)
	}
	out, _, _ = run(t, dir, `{"protocol":1,"view":"collection","args":{"name":"gifts"},"supports":["surface.sheet.v1"]}`, "conduit", "view", "collection")
	has(t, out, `"title":"Gifts"`, `"subtitle":"who: Rex"`, `"collection_record_remove"`)
	if _, _, code := run(t, dir, `{"protocol":1,"view":"today"}`, "conduit", "view", "collection"); code == 0 {
		t.Error("a request naming another view must be a protocol failure")
	}

	// A tap: complete, recorded with origin tap, the views to redraw named.
	req := fmt.Sprintf(`{"protocol":1,"tool":"complete","args":{"id":%q},"context":{"origin":"tap","principal":"owner"}}`, task.ID)
	out, errOut, code = run(t, dir, req, "conduit", "call", "complete")
	if code != 0 {
		t.Fatalf("call: exit %d\n%s", code, errOut)
	}
	has(t, out, `"ok":true`, `"today"`, `"ritual"`)
	out, _, _ = run(t, dir, "", "conduit", "view", "today")
	has(t, out, `"icon":"bujo-done"`, `"tap":"reopen"`)
	has(t, ok(t, dir, "stats"), "tap")

	// reflect and the future log's push, as commands.
	has(t, ok(t, dir, "reflect", "Slow start, good finish"), "Reflection saved")
	item := data[entry](t, dir, "future", "add", "Trip to the coast", "--month", "2027-01")
	has(t, ok(t, dir, "schedule", item.ID, "--month", "+1"), "Rescheduled")
	if got := data[[]entry](t, dir, "future", "list"); len(got) != 1 || got[0].Month != "2027-02" {
		t.Fatalf("pushed item: %+v", got)
	}
}

// paths names the journal a run uses and what chose it, for an initialized
// journal and for a directory with none, and takes no lock.
func TestPaths(t *testing.T) {
	dir := journal(t)
	out := ok(t, dir, "paths")
	has(t, out, "bujo", "run as: command line", dir, "chosen by: $BUJO_DIR", "config file", "git history")
	other := t.TempDir()
	out = ok(t, dir, "--dir", other, "paths")
	has(t, out, other, "chosen by: --dir", "no journal here")
	var rep struct {
		Tool  string `json:"tool"`
		Paths []struct {
			Name, Path, Source string
			Exists             bool
		} `json:"paths"`
	}
	if err := json.Unmarshal([]byte(ok(t, dir, "paths", "--json")), &rep); err != nil {
		t.Fatalf("paths --json: %v", err)
	}
	if rep.Tool != "bujo" || len(rep.Paths) == 0 || rep.Paths[0].Path != dir || !rep.Paths[0].Exists {
		t.Fatalf("paths --json: %+v", rep)
	}
	// The plugin's answer comes over the protocol.
	out = ok2(t, dir, `{"protocol":1,"args":{},"context":{"origin":"cli"}}`, "conduit", "call", "paths")
	has(t, out, `"ok":true`, "chosen by: $BUJO_DIR")
}

func ok2(t *testing.T, dir, stdin string, args ...string) string {
	t.Helper()
	out, errOut, code := run(t, dir, stdin, args...)
	if code != 0 {
		t.Fatalf("bujo %s: exit %d\n%s%s", strings.Join(args, " "), code, out, errOut)
	}
	return out
}
