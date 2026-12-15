package conduit

import (
	"encoding/json"
	"fmt"
	"sort"
	"testing"

	"github.com/jefflaplante/bujo/internal/model"
	"github.com/jefflaplante/bujo/internal/store"
)

// drawAll draws every view and returns each as JSON, to compare.
func (f *fixture) drawAll(t *testing.T) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, v := range views() {
		res, err := f.p.View(v.Name)
		if err != nil || !res.OK {
			t.Fatalf("view %s: %v %v", v.Name, err, res)
		}
		raw, err := json.Marshal(res)
		if err != nil {
			t.Fatal(err)
		}
		out[v.Name] = string(raw)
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
			before := f.drawAll(t)
			res := f.try(t, c.tool, args)
			if !res.OK {
				t.Fatalf("%s %v: %s", c.tool, args, res.Error)
			}
			after := f.drawAll(t)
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
