package store

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jefflaplante/bujo/internal/model"
)

// The tests' journal: Tuesday 15 December 2026, 10:00, in UTC.
var testNow = time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)

const today, tomorrow, yesterday = "2026-12-15", "2026-12-16", "2026-12-14"

func newStore(t *testing.T) *Store {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "journal")
	if _, err := Init(dir); err != nil {
		t.Fatalf("Init: %v", err)
	}
	s := New(dir)
	s.Now = func() time.Time { return testNow }
	cfg, err := s.LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	cfg.Timezone = "UTC"
	if err := s.SaveConfig(cfg); err != nil {
		t.Fatal(err)
	}
	return s
}

func must[T any](v T, err error) func(t *testing.T) T {
	return func(t *testing.T) T {
		t.Helper()
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		return v
	}
}

func addTask(t *testing.T, s *Store, text, date string) *model.Entry {
	t.Helper()
	return must(s.Add(AddSpec{Text: text, Date: date}))(t)
}

func gitOut(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func commits(t *testing.T, s *Store) int {
	t.Helper()
	return len(strings.Split(gitOut(t, s.Dir, "log", "--oneline"), "\n"))
}

func TestAddPlacesEntriesOnTheirPage(t *testing.T) {
	s := newStore(t)
	must(s.CreateCollection("Home projects", "", ""))(t)
	cases := []struct {
		spec AddSpec
		page string
		file string
	}{
		{AddSpec{Text: "a"}, "day:" + today, "entries/2026-12.json"},
		{AddSpec{Text: "b", Date: "2027-01-03"}, "day:2027-01-03", "entries/2027-01.json"},
		{AddSpec{Text: "c", Scope: model.ScopeMonth}, "month:2026-12", "entries/2026-12.json"},
		{AddSpec{Text: "d", Scope: model.ScopeFuture, Month: "2027-03"}, "future", "future.json"},
		{AddSpec{Text: "e", Scope: model.ScopeFuture, Date: "2027-03-18"}, "future", "future.json"},
		{AddSpec{Text: "f", Scope: model.ScopeFuture}, "future", "future.json"},
		{AddSpec{Text: "g", Collection: "home projects"}, "collection:home-projects", "collections/home-projects.json"},
	}
	for _, c := range cases {
		e := must(s.Add(c.spec))(t)
		if e.Page() != c.page || pageFile(*e) != c.file {
			t.Errorf("%q: page %s in %s, want %s in %s", c.spec.Text, e.Page(), pageFile(*e), c.page, c.file)
		}
		if e.Thread != e.ID || e.Status != model.StatusOpen || e.Seq < 1 {
			t.Errorf("%q: thread %q status %q seq %d", c.spec.Text, e.Thread, e.Status, e.Seq)
		}
	}
	if e := must(s.Get(must(s.Add(AddSpec{Text: "e2", Scope: model.ScopeFuture, Date: "2027-03-18"}))(t).ID))(t); e.Month != "2027-03" {
		t.Errorf("future entry with a date: month %q, want 2027-03", e.Month)
	}
	for _, bad := range []AddSpec{
		{Text: " "}, {Text: "x", Type: "chore"}, {Text: "x", Time: "9am"}, {Text: "x", Date: "12/15"},
		{Text: "x", Scope: model.ScopeMonth, Month: "Dec"}, {Text: "x", Collection: "nope"},
		{Text: "x", Collection: "Birthdays"}, {Text: "x", Signifiers: []string{"urgent"}},
		{Text: "x", Scope: model.ScopeFuture, Date: "2027-03-18", Month: "2027-04"},
	} {
		if _, err := s.Add(bad); err == nil {
			t.Errorf("Add(%+v) succeeded", bad)
		}
	}
}

func TestEventsAndNotesAreLogged(t *testing.T) {
	s := newStore(t)
	ev := must(s.Add(AddSpec{Type: model.TypeEvent, Text: "Standup", Time: "09:30"}))(t)
	note := must(s.Add(AddSpec{Type: model.TypeNote, Text: "Paint is in the shed"}))(t)
	if ev.Status != model.StatusLogged || note.Status != model.StatusLogged {
		t.Fatalf("statuses %q %q, want logged", ev.Status, note.Status)
	}
	if _, err := s.Complete(note.ID); err == nil {
		t.Error("completing a note succeeded")
	}
	struck := must(s.Cancel(ev.ID))(t)
	if struck.Status != model.StatusCancelled || struck.Cancelled == nil {
		t.Errorf("cancelled event: %+v", struck)
	}
	if back := must(s.Reopen(ev.ID))(t); back.Status != model.StatusLogged || back.Cancelled != nil {
		t.Errorf("reopened event: %+v", back)
	}
}

func TestSeqKeepsLoggingOrderPerPage(t *testing.T) {
	s := newStore(t)
	a := addTask(t, s, "first", today)
	other := addTask(t, s, "another day", tomorrow)
	b := must(s.Add(AddSpec{Type: model.TypeNote, Text: "second"}))(t)
	c := addTask(t, s, "third", today)
	must(s.Complete(a.ID))(t)
	if a.Seq != 1 || b.Seq != 2 || c.Seq != 3 || other.Seq != 1 {
		t.Fatalf("seqs %d %d %d and %d, want 1 2 3 and 1", a.Seq, b.Seq, c.Seq, other.Seq)
	}
	got := must(s.List(Filter{From: today, To: today}))(t)
	var texts []string
	for _, e := range got {
		texts = append(texts, e.Text)
	}
	if want := []string{"first", "second", "third"}; !reflect.DeepEqual(texts, want) {
		t.Errorf("today in logged order: %v, want %v (a done task stays in place)", texts, want)
	}
}

func TestNesting(t *testing.T) {
	s := newStore(t)
	top := addTask(t, s, "Draft the capacity plan", today)
	child := must(s.Add(AddSpec{Type: model.TypeNote, Text: "Storage numbers are in the appendix", Parent: top.ID}))(t)
	grand := must(s.Add(AddSpec{Type: model.TypeNote, Text: "Table 3", Parent: child.ID}))(t)
	if child.Parent != top.ID || grand.Parent != child.ID {
		t.Fatalf("parents %q %q", child.Parent, grand.Parent)
	}
	if _, err := s.Add(AddSpec{Text: "too deep", Parent: grand.ID}); err == nil {
		t.Error("nesting three levels deep succeeded")
	}
	if _, err := s.Add(AddSpec{Text: "elsewhere", Date: tomorrow, Parent: top.ID}); err == nil {
		t.Error("a parent on another page was accepted")
	}
}

func TestCompleteReopenCancel(t *testing.T) {
	s := newStore(t)
	e := addTask(t, s, "Order printer paper", today)
	done := must(s.Complete(e.ID[:4]))(t) // a unique prefix works
	if done.Status != model.StatusCompleted || done.Completed == nil {
		t.Fatalf("completed: %+v", done)
	}
	for _, op := range []func(string) (*model.Entry, error){s.Complete, s.Cancel} {
		if _, err := op(e.ID); err == nil {
			t.Error("a completed task was completed or cancelled again")
		}
	}
	back := must(s.Reopen(e.ID))(t)
	if back.Status != model.StatusOpen || back.Completed != nil {
		t.Fatalf("reopened: %+v", back)
	}
	if _, err := s.Reopen(e.ID); err == nil {
		t.Error("reopening an open task succeeded")
	}
	if struck := must(s.Cancel(e.ID))(t); struck.Status != model.StatusCancelled {
		t.Fatalf("cancelled: %+v", struck)
	}
	if _, err := s.Complete("zzzz"); err == nil {
		t.Error("an unknown id was accepted")
	}
}

func TestEditAndSignify(t *testing.T) {
	s := newStore(t)
	e := must(s.Add(AddSpec{Type: model.TypeNote, Text: "Call the roofer"}))(t)
	task, text, tags := model.TypeTask, "Call the roofer about the leak", []string{"#house", "house", "money"}
	got := must(s.Edit(e.ID, EditSpec{Type: &task, Text: &text, Tags: &tags}))(t)
	if got.Type != model.TypeTask || got.Status != model.StatusOpen || got.Text != text {
		t.Fatalf("a note turned into a task: %+v", got)
	}
	if !reflect.DeepEqual(got.Tags, []string{"house", "money"}) {
		t.Errorf("tags %v", got.Tags)
	}
	if _, err := s.Edit(e.ID, EditSpec{}); err == nil {
		t.Error("an edit that changes nothing succeeded")
	}
	must(s.Complete(e.ID))(t)
	note := model.TypeNote
	if _, err := s.Edit(e.ID, EditSpec{Type: &note}); err == nil {
		t.Error("the type of a completed task was changed")
	}

	must(s.Signify(e.ID, model.SigExplore, nil))(t)
	got = must(s.Signify(e.ID, model.SigPriority, nil))(t)
	if want := []string{model.SigPriority, model.SigExplore}; !reflect.DeepEqual(got.Signifiers, want) {
		t.Errorf("signifiers %v, want %v (display order)", got.Signifiers, want)
	}
	off := false
	if got = must(s.Signify(e.ID, model.SigPriority, &off))(t); got.Has(model.SigPriority) {
		t.Error("priority was not cleared")
	}
	if got = must(s.Signify(e.ID, model.SigExplore, nil))(t); len(got.Signifiers) != 0 {
		t.Errorf("toggle did not clear: %v", got.Signifiers)
	}
	if _, err := s.Signify(e.ID, "urgent", nil); err == nil {
		t.Error("an unknown signifier was accepted")
	}
}

func TestMigrateLeavesTheOriginalAndWritesACopy(t *testing.T) {
	s := newStore(t)
	e := must(s.Add(AddSpec{Text: "Book the dentist", Date: yesterday, Signifiers: []string{model.SigPriority}, Tags: []string{"health"}}))(t)
	orig, copy, err := s.Migrate(e.ID, MigrateSpec{ToDate: today})
	if err != nil {
		t.Fatal(err)
	}
	if orig.ID != e.ID || orig.Status != model.StatusMigrated || orig.Date != yesterday {
		t.Errorf("original: %+v", orig)
	}
	if copy.ID == e.ID || copy.Thread != e.ID || copy.From != e.ID || copy.Status != model.StatusOpen || copy.Date != today {
		t.Errorf("copy: %+v", copy)
	}
	if !copy.Has(model.SigPriority) || !reflect.DeepEqual(copy.Tags, []string{"health"}) {
		t.Errorf("the copy lost its signifiers or tags: %+v", copy)
	}
	if n := s.Hops(*copy); n != 1 {
		t.Errorf("hops %d, want 1", n)
	}
	if _, _, err := s.Migrate(e.ID, MigrateSpec{ToDate: tomorrow}); err == nil {
		t.Error("a migrated task was migrated again")
	}
	if _, _, err := s.Migrate(copy.ID, MigrateSpec{ToDate: today}); err == nil {
		t.Error("migrating to the page it is on succeeded")
	}
	if _, _, err := s.Migrate(copy.ID, MigrateSpec{}); err == nil {
		t.Error("migrating to nowhere succeeded")
	}
	// To the month's task page and to a collection.
	_, onMonth, err := s.Migrate(copy.ID, MigrateSpec{ToMonth: "2026-12"})
	if err != nil || onMonth.Scope != model.ScopeMonth || onMonth.Month != "2026-12" {
		t.Fatalf("to the month: %+v %v", onMonth, err)
	}
	must(s.CreateCollection("Health", "", ""))(t)
	_, inColl, err := s.Migrate(onMonth.ID, MigrateSpec{Collection: "Health"})
	if err != nil || inColl.Scope != model.ScopeCollection || inColl.Collection != "health" {
		t.Fatalf("to a collection: %+v %v", inColl, err)
	}
	thread := must(s.Thread(inColl.ID))(t)
	if len(thread) != 4 || thread[0].ID != e.ID || thread[3].ID != inColl.ID {
		t.Errorf("thread has %d copies, want 4 oldest first", len(thread))
	}
	note := must(s.Add(AddSpec{Type: model.TypeNote, Text: "n"}))(t)
	if _, _, err := s.Migrate(note.ID, MigrateSpec{ToDate: tomorrow}); err == nil {
		t.Error("a note was migrated")
	}
}

func TestMigrateAsksForARewriteAfterThreeMoves(t *testing.T) {
	s := newStore(t)
	e := addTask(t, s, "Replace the hallway bulb", "2026-12-10")
	id := e.ID
	for _, day := range []string{"2026-12-11", "2026-12-12", "2026-12-13"} {
		_, c, err := s.Migrate(id, MigrateSpec{ToDate: day})
		if err != nil {
			t.Fatalf("move to %s: %v", day, err)
		}
		id = c.ID
	}
	_, _, err := s.Migrate(id, MigrateSpec{ToDate: yesterday})
	var rw ErrRewrite
	if !errors.As(err, &rw) || rw.Hops != 3 {
		t.Fatalf("fourth move: %v, want ErrRewrite with 3 hops", err)
	}
	if got := must(s.Get(id))(t); got.Status != model.StatusOpen {
		t.Errorf("a refused migrate changed the task: %s", got.Status)
	}
	_, c, err := s.Migrate(id, MigrateSpec{ToDate: yesterday, Rewrite: "Buy an E27 bulb and fit it in the hallway"})
	if err != nil || c.Text != "Buy an E27 bulb and fit it in the hallway" || s.Hops(*c) != 4 {
		t.Fatalf("rewritten move: %+v %v", c, err)
	}

	// Rewritten on the page it is already on: new words, no new copy.
	_, same, err := s.Migrate(c.ID, MigrateSpec{ToDate: yesterday, Rewrite: "Fit the E27 bulb"})
	if err != nil || same.ID != c.ID || same.Text != "Fit the E27 bulb" || same.Status != model.StatusOpen || s.Hops(*same) != 4 {
		t.Fatalf("rewrite in place: %+v %v", same, err)
	}
	if _, _, err := s.Migrate(c.ID, MigrateSpec{ToDate: yesterday, Rewrite: "Fit the E27 bulb"}); err == nil {
		t.Error("the same words on the same page were taken as a change")
	}

	cfg := must(s.LoadConfig())(t)
	zero := 0
	cfg.RewriteAfter = &zero
	if err := s.SaveConfig(cfg); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Migrate(c.ID, MigrateSpec{ToDate: today}); err != nil {
		t.Errorf("rewrite_after 0 still asked for a rewrite: %v", err)
	}
}

func TestScheduleAndPull(t *testing.T) {
	s := newStore(t)
	e := addTask(t, s, "Renew passport", today)
	orig, fut, err := s.Schedule(e.ID, "2027-03", "")
	if err != nil {
		t.Fatal(err)
	}
	if orig.Status != model.StatusScheduled || fut.Scope != model.ScopeFuture || fut.Month != "2027-03" || fut.Status != model.StatusOpen || fut.From != e.ID {
		t.Fatalf("schedule: %+v → %+v", orig, fut)
	}
	if _, _, err := s.Schedule(fut.ID, "2027-04", ""); err == nil {
		t.Error("a future entry was scheduled again")
	}
	someday := addTask(t, s, "Learn to sharpen knives", today)
	if _, c, err := s.Schedule(someday.ID, "", ""); err != nil || c.Month != "" || c.Date != "" {
		t.Errorf("someday: %+v %v", c, err)
	}

	left, onMonth, err := s.Pull(fut.ID, true)
	if err != nil || left.Status != model.StatusMigrated || onMonth.Scope != model.ScopeMonth || onMonth.Month != "2026-12" {
		t.Fatalf("pull into the month: %+v → %+v, %v", left, onMonth, err)
	}
	_, onDay, err := s.Pull(onMonth.ID, false)
	if err != nil || onDay.Scope != model.ScopeDay || onDay.Date != today || onDay.Thread != e.ID {
		t.Fatalf("pull onto today: %+v %v", onDay, err)
	}
	if _, _, err := s.Pull(onDay.ID, false); err == nil {
		t.Error("a day entry was pulled")
	}
}

func TestListFiltersAndSearch(t *testing.T) {
	s := newStore(t)
	addTask(t, s, "Draft the capacity plan", today)
	done := addTask(t, s, "Reply to Rex about the walk schedule", today)
	must(s.Complete(done.ID))(t)
	must(s.Add(AddSpec{Type: model.TypeEvent, Text: "Standup", Time: "09:30", Tags: []string{"work"}}))(t)
	addTask(t, s, "Plan the January trip", "2027-01-02")
	must(s.Add(AddSpec{Text: "Back up the photo library", Scope: model.ScopeMonth}))(t)
	must(s.Add(AddSpec{Text: "Trip to the coast", Scope: model.ScopeFuture, Month: "2027-01"}))(t)

	count := func(f Filter) int { return len(must(s.List(f))(t)) }
	for _, c := range []struct {
		name string
		f    Filter
		want int
	}{
		{"today", Filter{From: today, To: today}, 3},
		{"open today", Filter{From: today, To: today, Status: model.StatusOpen}, 1},
		{"events", Filter{Type: model.TypeEvent}, 1},
		{"tag", Filter{Tag: "work"}, 1},
		{"all days", Filter{}, 4},
		{"range across shards", Filter{From: today, To: "2027-01-31"}, 4},
		{"month page", Filter{Scope: model.ScopeMonth}, 1},
		{"future", Filter{Scope: model.ScopeFuture}, 1},
		{"future, other month", Filter{Scope: model.ScopeFuture, Month: "2027-02"}, 0},
	} {
		if got := count(c.f); got != c.want {
			t.Errorf("%s: %d entries, want %d", c.name, got, c.want)
		}
	}
	if got := must(s.Search("trip", ""))(t); len(got) != 2 {
		t.Errorf("search everywhere found %d, want 2", len(got))
	}
	if got := must(s.Search("TRIP", model.ScopeFuture))(t); len(got) != 1 {
		t.Errorf("search in the future log found %d, want 1", len(got))
	}
}

func TestStale(t *testing.T) {
	s := newStore(t)
	s.Now = func() time.Time { return testNow.AddDate(0, 0, -9) }
	old := addTask(t, s, "Call the roofer", "2026-12-06")
	s.Now = func() time.Time { return testNow }
	fresh := addTask(t, s, "Order printer paper", today)
	_, moved, err := s.Migrate(fresh.ID, MigrateSpec{ToDate: tomorrow})
	if err != nil {
		t.Fatal(err)
	}
	got := must(s.Stale(5, 3))(t)
	if len(got) != 1 || got[0].ID != old.ID || got[0].DaysOpen != 9 || got[0].First != "2026-12-06" {
		t.Fatalf("stale by days: %+v", got)
	}
	got = must(s.Stale(0, 1))(t)
	if len(got) != 1 || got[0].ID != moved.ID || got[0].Hops != 1 {
		t.Fatalf("stale by migrations: %+v", got)
	}
}

func TestReviewAndClose(t *testing.T) {
	s := newStore(t)
	a := addTask(t, s, "Draft the capacity plan", today)
	b := addTask(t, s, "Order printer paper", today)
	must(s.Add(AddSpec{Type: model.TypeEvent, Text: "Standup"}))(t)
	st := must(s.Review(model.ReviewDay, ""))(t)
	if st.Key != today || st.Total != 2 || st.Decided != 0 || len(st.Undecided) != 2 || st.Closed {
		t.Fatalf("status: %+v", st)
	}
	_, err := s.CloseReview(model.ReviewDay, "", "", false)
	var und ErrUndecided
	if !errors.As(err, &und) || und.Left != 2 {
		t.Fatalf("closing with open tasks: %v", err)
	}
	// The morning needs no decisions.
	if r := must(s.CloseReview(model.ReviewMorning, "", "", false))(t); r.Forced {
		t.Error("a morning review was marked forced")
	}
	must(s.Complete(a.ID))(t)
	if _, _, err := s.Migrate(b.ID, MigrateSpec{ToDate: tomorrow}); err != nil {
		t.Fatal(err)
	}
	r := must(s.CloseReview(model.ReviewDay, "", "Shipped the plan.", false))(t)
	if r.Forced || r.Reflection == "" {
		t.Fatalf("close: %+v", r)
	}
	note := must(s.Get(r.Reflection))(t)
	if note.Type != model.TypeNote || note.Date != today || !reflect.DeepEqual(note.Tags, []string{"reflection"}) {
		t.Errorf("reflection note: %+v", note)
	}
	if st = must(s.Review(model.ReviewDay, ""))(t); !st.Closed || st.Decided != 2 {
		t.Errorf("after the close: %+v", st)
	}
	// Closing again keeps one record and the reflection.
	again := must(s.CloseReview(model.ReviewDay, "", "", false))(t)
	rf := must(s.reviews())(t)
	if len(rf.Reviews) != 2 || again.Reflection != r.Reflection {
		t.Errorf("%d reviews after closing twice, reflection %q", len(rf.Reviews), again.Reflection)
	}

	// A month: its days and its task page; force closes with tasks open.
	must(s.Add(AddSpec{Text: "Back up the photo library", Scope: model.ScopeMonth}))(t)
	ms := must(s.Review(model.ReviewMonth, ""))(t)
	if ms.Key != "2026-12" || ms.Total != 4 || len(ms.Undecided) != 2 {
		t.Fatalf("month status: %+v", ms)
	}
	if _, err := s.CloseReview(model.ReviewMonth, "", "", false); err == nil {
		t.Error("a month with open tasks closed")
	}
	forced := must(s.CloseReview(model.ReviewMonth, "", "A long month.", true))(t)
	if !forced.Forced {
		t.Error("a forced close was not recorded as forced")
	}
	if n := must(s.Get(forced.Reflection))(t); n.Scope != model.ScopeMonth || n.Month != "2026-12" {
		t.Errorf("month reflection note: %+v", n)
	}
	if _, err := s.Review("week", ""); err == nil {
		t.Error("an unknown review kind was accepted")
	}
}

func TestCollectionsRecordsAndTrackers(t *testing.T) {
	s := newStore(t)
	if _, err := s.CreateCollection("Birthdays", "", ""); err == nil {
		t.Error("a duplicate collection was created")
	}
	if _, err := s.CreateCollection("Habits", "calendar", ""); err == nil {
		t.Error("an unknown kind was accepted")
	}
	if _, err := s.AddRecord("Birthdays", map[string]any{"name": "Rex", "date": "January 1"}); err != nil {
		t.Fatal(err)
	}
	meta := must(s.Collection("birthdays"))(t)
	if p := must(s.CollectionPage(meta))(t); len(p.Records) != 1 {
		t.Errorf("%d records, want 1", len(p.Records))
	}
	must(s.CreateCollection("Home projects", model.KindBullets, "Around the house"))(t)
	if _, err := s.AddRecord("Home projects", map[string]any{"a": 1}); err == nil {
		t.Error("a record was added to a bullets collection")
	}

	must(s.CreateCollection("Walk Rex", model.KindTracker, ""))(t)
	if on := must(s.Track("Walk Rex", "", nil))(t); !on {
		t.Error("toggling an empty day did not fill it")
	}
	must(s.Track("walk rex", "2026-12-13", nil))(t)
	yes := true
	must(s.Track("Walk Rex", "2026-12-13", &yes))(t) // already on: stays on, once
	if on := must(s.Track("Walk Rex", today, nil))(t); on {
		t.Error("toggling a filled day did not clear it")
	}
	days := must(s.TrackerDays("walk-rex"))(t)
	if len(days) != 1 || !days["2026-12-13"] {
		t.Errorf("tracker days %v, want only 2026-12-13", days)
	}
	if _, err := s.Track("Birthdays", "", nil); err == nil {
		t.Error("a records collection was tracked")
	}
	if _, err := s.Track("Walk Rex", "13 Dec", nil); err == nil {
		t.Error("a bad date was accepted")
	}
}

func TestMonthly(t *testing.T) {
	s := newStore(t)
	if ml := must(s.GetMonth("2026-12"))(t); ml != nil {
		t.Fatalf("an unset month: %+v", ml)
	}
	must(s.SetMonth("2026-12", "Ship the journal", "", "", []string{"Finish the bujo tool", "Read two books"}))(t)
	ml := must(s.SetMonth("2026-12", "", "Fewer open loops", "", nil))(t)
	if ml.Theme != "Ship the journal" || ml.Focus != "Fewer open loops" || len(ml.Goals) != 2 {
		t.Errorf("month: %+v", ml)
	}
	if _, err := s.SetMonth("December", "x", "", "", nil); err == nil {
		t.Error("a bad month was accepted")
	}
}

func TestEventsAndStats(t *testing.T) {
	s := newStore(t)
	s.Origin = "tap"
	e := addTask(t, s, "Draft the capacity plan", today)
	must(s.Complete(e.ID))(t)
	s.Origin = "agent"
	must(s.Reopen(e.ID))(t)
	if _, _, err := s.Migrate(e.ID, MigrateSpec{ToDate: tomorrow}); err != nil {
		t.Fatal(err)
	}
	evs := must(s.Events(func(ev model.Event) bool { return ev.Thread == e.ID }))(t)
	var got []string
	for _, ev := range evs {
		got = append(got, ev.Action+":"+string(ev.FromStatus)+">"+string(ev.ToStatus)+":"+ev.Origin)
	}
	want := []string{"add:>open:tap", "complete:open>completed:tap", "reopen:completed>open:agent",
		"migrate:open>migrated:agent", "migrate:>open:agent"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("events\n got %v\nwant %v", got, want)
	}
	if evs[0].ID != e.ID || evs[0].Scope != model.ScopeDay || evs[0].Type != model.TypeTask || evs[0].At.IsZero() {
		t.Errorf("first event: %+v", evs[0])
	}
	if _, err := os.Stat(filepath.Join(s.Dir, "events", "2026.jsonl")); err != nil {
		t.Errorf("events/2026.jsonl: %v", err)
	}
	st := must(s.MonthStats("2026-12"))(t)
	if st.Tasks != 2 || st.ByStatus[model.StatusMigrated] != 1 || st.ByStatus[model.StatusOpen] != 1 ||
		st.Actions["migrate"] != 2 || st.Origins["tap"] != 2 || st.Origins["agent"] != 3 {
		t.Errorf("stats: %+v", st)
	}
}

func TestOneCommitPerCommandTouchingOnlyItsShards(t *testing.T) {
	s := newStore(t)
	jan := addTask(t, s, "Plan the January trip", "2027-01-02")
	dec := addTask(t, s, "Order printer paper", today)
	before := commits(t, s)
	must(s.Complete(dec.ID))(t)
	if got := commits(t, s); got != before+1 {
		t.Fatalf("complete made %d commits, want 1", got-before)
	}
	files := gitOut(t, s.Dir, "show", "--name-only", "--format=", "HEAD")
	if want := "entries/2026-12.json\nevents/2026.jsonl"; files != want {
		t.Errorf("complete changed\n%s\nwant\n%s", files, want)
	}
	// A migrate across months changes both shards in one commit.
	if _, _, err := s.Migrate(jan.ID, MigrateSpec{ToDate: tomorrow}); err != nil {
		t.Fatal(err)
	}
	if got := commits(t, s); got != before+2 {
		t.Fatalf("migrate made %d commits, want 1", got-before-1)
	}
	files = gitOut(t, s.Dir, "show", "--name-only", "--format=", "HEAD")
	if want := "entries/2026-12.json\nentries/2027-01.json\nevents/2026.jsonl"; files != want {
		t.Errorf("migrate changed\n%s\nwant\n%s", files, want)
	}
	if out := gitOut(t, s.Dir, "status", "--porcelain"); out != "" {
		t.Errorf("the journal is not clean after a command:\n%s", out)
	}
	// A refused command leaves no commit and no change.
	if _, err := s.Complete(dec.ID); err == nil {
		t.Fatal("completing twice succeeded")
	}
	if got := commits(t, s); got != before+2 {
		t.Errorf("a refused command made a commit")
	}
	// A second Store sees what the first wrote.
	other := New(s.Dir)
	if e := must(other.Get(dec.ID))(t); e.Status != model.StatusCompleted {
		t.Errorf("a fresh Store reads status %q", e.Status)
	}
}

func TestOldPriorityFieldReadsAsSignifier(t *testing.T) {
	s := newStore(t)
	page := `{"month":"2026-12","entries":[{"id":"aaaa1111","thread":"aaaa1111","scope":"day","date":"2026-12-15","type":"task","text":"Renew the Acme certificate","status":"open","priority":true,"seq":1,"created":"2026-12-15T08:00:00Z"}]}`
	if err := os.MkdirAll(filepath.Join(s.Dir, "entries"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(s.Dir, "entries", "2026-12.json"), []byte(page), 0o644); err != nil {
		t.Fatal(err)
	}
	e := must(s.Get("aaaa1111"))(t)
	if !e.Has(model.SigPriority) || e.Tags == nil {
		t.Errorf("entry: %+v", e)
	}
}

func TestParseMarked(t *testing.T) {
	for _, c := range []struct {
		line string
		want AddSpec
	}{
		{"Slow start, good finish", AddSpec{Type: model.TypeNote, Text: "Slow start, good finish"}},
		{"* call Acme about the renewal", AddSpec{Type: model.TypeNote, Text: "call Acme about the renewal", Signifiers: []string{"priority"}}},
		{"! the glyphs could morph", AddSpec{Type: model.TypeNote, Text: "the glyphs could morph", Signifiers: []string{"inspiration"}}},
		{"? why was Tuesday slow", AddSpec{Type: model.TypeNote, Text: "why was Tuesday slow", Signifiers: []string{"explore"}}},
		{"*! - both, and its own bullet", AddSpec{Type: model.TypeNote, Text: "both, and its own bullet", Signifiers: []string{"priority", "inspiration"}}},
		// Another type's bullet, a time and a tag are words of the line.
		{"o what a day @9:30 #ops", AddSpec{Type: model.TypeNote, Text: "o what a day @9:30 #ops"}},
		{". * not a mark after a dot", AddSpec{Type: model.TypeNote, Text: ". * not a mark after a dot"}},
		{"what? no", AddSpec{Type: model.TypeNote, Text: "what? no"}},
		{"*", AddSpec{Type: model.TypeNote, Text: "*"}},
		{"  ", AddSpec{Type: model.TypeNote}},
	} {
		if got := ParseMarked(c.line, model.TypeNote); !reflect.DeepEqual(got, c.want) {
			t.Errorf("ParseMarked(%q)\n got %+v\nwant %+v", c.line, got, c.want)
		}
	}
}

func TestParseRapid(t *testing.T) {
	for _, c := range []struct {
		line string
		want AddSpec
	}{
		{"call the roofer", AddSpec{Type: model.TypeTask, Text: "call the roofer"}},
		{". call the roofer", AddSpec{Type: model.TypeTask, Text: "call the roofer"}},
		{"o standup @09:30", AddSpec{Type: model.TypeEvent, Text: "standup", Time: "09:30"}},
		{"o standup @9:30", AddSpec{Type: model.TypeEvent, Text: "standup", Time: "09:30"}},
		{"- paint is in the shed", AddSpec{Type: model.TypeNote, Text: "paint is in the shed"}},
		{"* . renew the cert #ops", AddSpec{Type: model.TypeTask, Text: "renew the cert", Signifiers: []string{"priority"}, Tags: []string{"ops"}}},
		{"*! - glyphs could morph", AddSpec{Type: model.TypeNote, Text: "glyphs could morph", Signifiers: []string{"priority", "inspiration"}}},
		{". ? look at cargo bikes", AddSpec{Type: model.TypeTask, Text: "look at cargo bikes", Signifiers: []string{"explore"}}},
		{"order paper", AddSpec{Type: model.TypeTask, Text: "order paper"}},
		{"o", AddSpec{Type: model.TypeTask, Text: "o"}},
		{"fix issue #123 at @home", AddSpec{Type: model.TypeTask, Text: "fix issue #123 at @home"}},
		{"what? no", AddSpec{Type: model.TypeTask, Text: "what? no"}},
		{"  ", AddSpec{Type: model.TypeTask}},
	} {
		if got := ParseRapid(c.line); !reflect.DeepEqual(got, c.want) {
			t.Errorf("ParseRapid(%q)\n got %+v\nwant %+v", c.line, got, c.want)
		}
	}
}
