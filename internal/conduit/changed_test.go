package conduit

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"testing"
	"time"

	"github.com/jefflaplante/aegis-plugin-sdk/protocol"
	"github.com/jefflaplante/bujo/internal/model"
	"github.com/jefflaplante/bujo/internal/store"
)

// slugs lists the journal's collections.
func (f *fixture) slugs(t *testing.T) []string {
	t.Helper()
	idx, err := f.j.Store.Collections()
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, c := range idx.Collections {
		out = append(out, c.Slug)
	}
	return out
}

// drawAll draws every view and returns each as JSON, to compare. The
// collection view is drawn once for each of the given collections: every
// sheet that could be open.
func (f *fixture) drawAll(t *testing.T, slugs []string) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, v := range f.p.Views {
		reqs := []protocol.ViewRequest{{View: v.Name, Supports: []string{protocol.CapSheet}}}
		if v.Sheet {
			reqs = nil
			for _, slug := range slugs {
				reqs = append(reqs, protocol.ViewRequest{View: v.Name, Args: map[string]any{"name": slug}, Supports: []string{protocol.CapSheet}})
			}
		}
		for _, req := range reqs {
			res, err := f.p.View(req)
			if err != nil || !res.OK {
				t.Fatalf("view %s: %v %v", v.Name, err, res)
			}
			raw, err := json.Marshal(res)
			if err != nil {
				t.Fatal(err)
			}
			out[v.Name] += string(raw)
		}
	}
	return out
}

// staleFixture is the seeded journal plus one task of each scope written
// a month ago and still open, so each of them is on the Stale tile too.
func staleFixture(t *testing.T) *fixture {
	t.Helper()
	f := newFixture(t)
	f.seed(t)
	f.now = morning.AddDate(0, 0, -30)
	f.add(t, "old-day", store.AddSpec{Text: "Fix the garden gate"})
	f.add(t, "old-month", store.AddSpec{Text: "Sort the photo backup", Scope: model.ScopeMonth})
	f.add(t, "old-future", store.AddSpec{Text: "Learn the projects.alpha codebase", Scope: model.ScopeFuture})
	f.add(t, "old-col", store.AddSpec{Text: "Sand the shed door", Collection: "Home projects"})
	f.now = morning
	f.call(t, "collection_create", map[string]any{"name": "Gifts given", "kind": "records"})
	res := f.call(t, "collection_add", map[string]any{"name": "Gifts given", "line": "who: Rex; what: A ball"})
	f.ids["gift"] = store.RecordID(res.Data.(map[string]any))
	return f
}

// TestChangedNamesEveryViewThatChanged runs every write tool, on an entry of
// each scope where it takes one, and compares every view drawn before and
// after: each view that differs must be in the call's changed, or Conduit
// keeps drawing the old tile (and offering its actions) until it refreshes.
func TestChangedNamesEveryViewThatChanged(t *testing.T) {
	type tc struct {
		tool string
		args func(t *testing.T, f *fixture) map[string]any
	}
	id := func(name string) func(*testing.T, *fixture) map[string]any {
		return func(_ *testing.T, f *fixture) map[string]any { return map[string]any{"id": f.ids[name]} }
	}
	with := func(name string, extra map[string]any) func(*testing.T, *fixture) map[string]any {
		return func(_ *testing.T, f *fixture) map[string]any {
			a := map[string]any{"id": f.ids[name]}
			for k, v := range extra {
				a[k] = v
			}
			return a
		}
	}
	fixed := func(a map[string]any) func(*testing.T, *fixture) map[string]any {
		return func(*testing.T, *fixture) map[string]any { return a }
	}
	cases := []tc{
		{"log", fixed(map[string]any{"text": ". Call Rex's vet"})},
		{"add", fixed(map[string]any{"text": "Book the venue", "scope": "month"})},
		{"future_add", fixed(map[string]any{"text": "Visit the coast", "month": "2027-03"})},
		{"monthly_set", fixed(map[string]any{"theme": "Rest"})},
		{"review_close", fixed(map[string]any{"kind": "morning"})},
		{"review_close", fixed(map[string]any{"kind": "day", "force": true})},
		{"reflect", fixed(map[string]any{"text": "A slow day"})},
		{"collection_create", fixed(map[string]any{"name": "Reading list"})},
		{"collection_add", func(t *testing.T, f *fixture) map[string]any {
			f.call(t, "collection_create", map[string]any{"name": "Books read", "kind": "records"})
			return map[string]any{"name": "Books read", "entry": map[string]any{"title": "A synthetic novel"}}
		}},
		{"track", fixed(map[string]any{"tracker": "Walk Rex"})},
		{"collection_create", fixed(map[string]any{"line": "tracker: Stretch"})},
		{"collection_create", fixed(map[string]any{"line": "records: Gifts"})},
		{"collection_create", fixed(map[string]any{"line": "Packing list"})},
		{"collection_add", func(t *testing.T, f *fixture) map[string]any {
			f.call(t, "collection_create", map[string]any{"name": "Books read", "kind": "records"})
			return map[string]any{"name": "Books read", "line": "title: A synthetic novel; by: Acme"}
		}},
		{"log", func(t *testing.T, f *fixture) map[string]any {
			f.call(t, "collection_create", map[string]any{"name": "Empty page"})
			return map[string]any{"text": "- First line", "collection": "Empty page"}
		}},
		{"collection_convert", func(t *testing.T, f *fixture) map[string]any {
			f.call(t, "collection_create", map[string]any{"name": "Habit log", "kind": "records"})
			f.call(t, "collection_add", map[string]any{"name": "Habit log", "entry": map[string]any{"habit": "Read", "days": []any{"2026-12-01"}}})
			return map[string]any{"name": "Habit log"}
		}},
		{"collection_record_edit", func(t *testing.T, f *fixture) map[string]any {
			return map[string]any{"name": "Gifts given", "id": f.ids["gift"], "line": "who: Rex; what: A rope"}
		}},
		{"collection_record_remove", func(t *testing.T, f *fixture) map[string]any {
			return map[string]any{"name": "Gifts given", "id": f.ids["gift"]}
		}},
		{"collection_rename", fixed(map[string]any{"name": "Home projects", "to": "House"})},
		{"collection_rename", fixed(map[string]any{"name": "Walk Rex", "to": "Walk the dog"})},
		{"collection_describe", fixed(map[string]any{"name": "Home projects", "description": "Jobs around the house"})},
		{"collection_delete", fixed(map[string]any{"name": "Home projects"})},
		{"collection_delete", fixed(map[string]any{"name": "Walk Rex"})},
		{"collection_delete", fixed(map[string]any{"name": "Gifts given"})},
		{"upgrade", func(t *testing.T, f *fixture) map[string]any {
			f.stripRecordIDs(t, "gifts-given")
			return map[string]any{}
		}},
		{"future_complete", id("old-future")},
		{"pull", with("old-future", map[string]any{"to": "today"})},
		{"pull", with("old-future", map[string]any{"to": "month"})},
	}
	for _, e := range []string{"old-day", "old-month", "old-future", "old-col", "paper", "trip", "deck"} {
		cases = append(cases,
			tc{"complete", id(e)},
			tc{"cancel", id(e)},
			tc{"signify", with(e, map[string]any{"signifier": "priority"})},
			tc{"edit", with(e, map[string]any{"text": "Renamed task"})},
		)
		if e != "old-future" {
			cases = append(cases,
				tc{"migrate", with(e, map[string]any{"to": "tomorrow"})},
				tc{"schedule", with(e, map[string]any{"month": "next"})},
			)
		}
	}
	for i, c := range cases {
		t.Run(fmt.Sprintf("%02d_%s", i, c.tool), func(t *testing.T) {
			t.Parallel()
			f := staleFixture(t)
			args := c.args(t, f)
			slugs := f.slugs(t)
			before := f.drawAll(t, slugs)
			res := f.try(t, c.tool, args)
			if !res.OK {
				t.Fatalf("%s %v: %s", c.tool, args, res.Error)
			}
			after := f.drawAll(t, slugs)
			var missing []string
			for v := range after {
				if after[v] != before[v] && !containsStr(res.Changed, v) {
					missing = append(missing, v)
				}
			}
			sort.Strings(missing)
			if len(missing) > 0 {
				t.Errorf("%s %v: changed %v, but %v changed too", c.tool, args, res.Changed, missing)
			}
		})
	}
}

// TestCancelFromTheStaleTile is the tap that was left on screen: striking a
// stale task names the Stale view, and the task is gone from it.
func TestCancelFromTheStaleTile(t *testing.T) {
	f := staleFixture(t)
	_, root := f.scene(t, "stale")
	l := findList(root, "bujo-stale")
	row(t, l, f.ids["old-future"])
	res := f.swipe(t, l, f.ids["old-future"], "strike", 0, "")
	if !res.OK {
		t.Fatal(res.Error)
	}
	if !containsStr(res.Changed, "stale") {
		t.Fatalf("changed %v lacks stale", res.Changed)
	}
	_, root = f.scene(t, "stale")
	for _, r := range rows(findList(root, "bujo-stale")) {
		if r["id"] == f.ids["old-future"] || r["ref"] == f.ids["old-future"] {
			t.Fatalf("struck task still on the Stale tile: %v", r)
		}
	}
}

// TestStaleTileDropsATaskPutOff: a stale task moved to tomorrow or to next
// month leaves the Stale tile, and is back on it when its day has come.
func TestStaleTileDropsATaskPutOff(t *testing.T) {
	f := staleFixture(t)
	onTile := func(text string) bool {
		_, root := f.scene(t, "stale")
		for _, r := range rows(findList(root, "bujo-stale")) {
			if r["title"] == text {
				return true
			}
		}
		return false
	}
	if !onTile("Fix the garden gate") || !onTile("Sort the photo backup") {
		t.Fatal("the fixture's old tasks are not on the Stale tile")
	}
	res := f.call(t, "migrate", map[string]any{"id": f.ids["old-day"], "to": "tomorrow"})
	if !containsStr(res.Changed, "stale") {
		t.Fatalf("changed %v lacks stale", res.Changed)
	}
	f.call(t, "schedule", map[string]any{"id": f.ids["old-month"], "month": "next"})
	if onTile("Fix the garden gate") {
		t.Error("a task moved to tomorrow is still on the Stale tile")
	}
	if onTile("Sort the photo backup") {
		t.Error("a task scheduled for next month is still on the Stale tile")
	}
	if !onTile("Learn the projects.alpha codebase") {
		t.Error("a someday task left the Stale tile")
	}
	f.now = f.now.AddDate(0, 0, 1)
	if !onTile("Fix the garden gate") {
		t.Error("the task is not back on the Stale tile on its day")
	}
}

// stripRecordIDs rewrites a records collection as one written before
// records had ids.
func (f *fixture) stripRecordIDs(t *testing.T, slug string) {
	t.Helper()
	path := filepath.Join(f.j.Store.Dir, "collections", slug+".json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var page map[string]any
	if err := json.Unmarshal(raw, &page); err != nil {
		t.Fatal(err)
	}
	recs, _ := page["records"].([]any)
	for _, r := range recs {
		delete(r.(map[string]any), store.RecordIDKey)
	}
	out, err := json.MarshalIndent(page, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, out, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := exec.Command("git", "-C", f.j.Store.Dir, "-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-qam", "test: records without ids").Run(); err != nil {
		t.Fatal(err)
	}
	// A store reads each file once: start again from what is on disk.
	f.j.Store = store.New(f.j.Store.Dir)
	f.j.Store.Now = func() time.Time { return f.now }
}
