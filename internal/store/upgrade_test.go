package store

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jefflaplante/bujo/internal/git"
	"github.com/jefflaplante/bujo/internal/model"
)

// oldJournal writes a journal as bujo 701ac6c left it: one daily.json.
func oldJournal(t *testing.T) *Store {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "journal")
	files := map[string]string{
		"config.json": `{"obsidian_export_path":"","auto_export_on_commit":false,"stale_threshold_days":5,"nag_threshold_migrations":3,"daily_log_time":"06:00","timezone":"UTC"}`,
		"daily.json": `{"entries":[
 {"id":"aaaa0001","date":"2026-11-30","type":"task","text":"Renew the Acme certificate","status":"completed","priority":true,"created":"2026-11-30T09:00:00Z","completed":"2026-11-30T17:00:00Z","migrations":[],"tags":["ops"]},
 {"id":"aaaa0002","date":"2026-12-08","type":"task","text":"Replace the hallway bulb","status":"open","priority":false,"created":"2026-11-22T09:00:00Z","migrations":[
   {"from":"2026-11-22","to":"2026-11-25","at":"2026-11-23T08:00:00Z"},
   {"from":"2026-11-25","to":"2026-12-01","at":"2026-11-26T08:00:00Z"},
   {"from":"2026-12-01","to":"2026-12-08","at":"2026-12-02T08:00:00Z"}],"tags":[]},
 {"id":"aaaa0003","date":"2026-12-08","type":"event","text":"Standup","time":"09:30","status":"logged","priority":false,"created":"2026-12-08T09:00:00Z","migrations":[],"tags":[]},
 {"id":"aaaa0004","date":"2026-12-08","type":"task","text":"Renew passport","status":"migrated_to_future","priority":false,"created":"2026-12-08T09:05:00Z","migrations":[],"tags":[]},
 {"id":"aaaa0005","date":"2026-12-08","type":"note","text":"Paint is in the shed","status":"logged","priority":false,"created":"2026-12-08T09:06:00Z","migrations":[],"tags":[]}
]}`,
		"future.json": `{"items":[
 {"id":"ffff0001","text":"Renew passport","target_month":"2027-03","priority":false,"status":"open","created":"2026-12-08T10:00:00Z","migrated_from_daily":"2026-12-08","tags":[]},
 {"id":"ffff0002","text":"Conference","target_month":"2027-03","target_date":"2027-03-18","priority":true,"status":"open","created":"2026-12-01T10:00:00Z","category":"work","tags":["travel"]},
 {"id":"ffff0003","text":"Learn to sharpen knives","priority":false,"status":"cancelled","created":"2026-12-01T10:00:00Z","tags":[]}
]}`,
		"monthly.json":               `{"months":[{"month":"2026-12","theme":"Ship the journal","created":"2026-12-01T00:00:00Z","updated":"2026-12-01T00:00:00Z"}]}`,
		"collections.json":           `{"collections":[{"name":"Birthdays","description":"Family and friends","file":"collections/birthdays.json","created":"2026-01-01T00:00:00Z"}]}`,
		"collections/birthdays.json": `{"name":"Birthdays","entries":[{"name":"Rex","date":"January 1"}]}`,
	}
	for rel, body := range files {
		path := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := git.Init(dir); err != nil {
		t.Fatal(err)
	}
	if err := git.Commit(dir, "init"); err != nil {
		t.Fatal(err)
	}
	s := New(dir)
	s.Now = func() time.Time { return testNow }
	return s
}

func TestOldLayoutIsRefusedUntilUpgraded(t *testing.T) {
	s := oldJournal(t)
	if !s.NeedsUpgrade() {
		t.Fatal("an old journal does not need an upgrade")
	}
	if err := s.Ready(); !errors.Is(err, ErrOldLayout) {
		t.Fatalf("Ready: %v, want ErrOldLayout", err)
	}
}

func TestUpgrade(t *testing.T) {
	s := oldJournal(t)
	before := commits(t, s)
	rep := must(s.Upgrade())(t)
	if rep.Already || rep.Entries != 5 || rep.Copies != 3 || rep.Future != 3 || rep.Months != 2 || rep.Collections != 1 {
		t.Fatalf("report: %+v", rep)
	}
	if got := commits(t, s); got != before+1 {
		t.Errorf("the upgrade made %d commits, want 1", got-before)
	}
	if out := gitOut(t, s.Dir, "status", "--porcelain"); out != "" {
		t.Errorf("not clean after the upgrade:\n%s", out)
	}
	if _, err := os.Stat(filepath.Join(s.Dir, "daily.json")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("daily.json is still there: %v", err)
	}
	for _, rel := range []string{"entries/2026-11.json", "entries/2026-12.json", "trackers.json", "reviews.json"} {
		if _, err := os.Stat(filepath.Join(s.Dir, rel)); err != nil {
			t.Errorf("%s: %v", rel, err)
		}
	}

	s = New(s.Dir) // read it back from the files
	s.Now = func() time.Time { return testNow }
	if err := s.Ready(); err != nil {
		t.Fatalf("Ready after the upgrade: %v", err)
	}

	// The migrated task: three migrated copies on the days it left, and the
	// live copy, which keeps its id, on its current day.
	live := must(s.Get("aaaa0002"))(t)
	if live.Status != model.StatusOpen || live.Date != "2026-12-08" || s.Hops(*live) != 3 {
		t.Fatalf("live copy: %+v (hops %d)", live, s.Hops(*live))
	}
	thread := must(s.Thread("aaaa0002"))(t)
	if len(thread) != 4 {
		t.Fatalf("thread has %d copies, want 4", len(thread))
	}
	wantDays := []string{"2026-11-22", "2026-11-25", "2026-12-01", "2026-12-08"}
	for i, c := range thread {
		if c.Date != wantDays[i] || c.Thread != thread[0].ID {
			t.Errorf("copy %d: day %s thread %s", i, c.Date, c.Thread)
		}
		if i < 3 && c.Status != model.StatusMigrated {
			t.Errorf("copy %d has status %s, want migrated", i, c.Status)
		}
		if i > 0 && c.From != thread[i-1].ID {
			t.Errorf("copy %d is from %q, want %q", i, c.From, thread[i-1].ID)
		}
	}
	// The rewrite rule applies to it at once.
	var rw ErrRewrite
	if _, _, err := s.Migrate("aaaa0002", MigrateSpec{ToDate: today}); !errors.As(err, &rw) {
		t.Errorf("migrating the upgraded task: %v, want ErrRewrite", err)
	}

	done := must(s.Get("aaaa0001"))(t)
	if done.Status != model.StatusCompleted || !done.Has(model.SigPriority) || done.Completed == nil || done.Thread != done.ID {
		t.Errorf("completed task: %+v", done)
	}
	// Sent to the future log: scheduled, and the future item joins its thread.
	sent := must(s.Get("aaaa0004"))(t)
	fut := must(s.Get("ffff0001"))(t)
	if sent.Status != model.StatusScheduled || fut.Scope != model.ScopeFuture || fut.Thread != sent.ID || fut.From != sent.ID || fut.Month != "2027-03" {
		t.Errorf("scheduled pair: %+v → %+v", sent, fut)
	}
	conf := must(s.Get("ffff0002"))(t)
	if conf.Date != "2027-03-18" || !conf.Has(model.SigPriority) || !containsTag(conf.Tags, "work") || !containsTag(conf.Tags, "travel") {
		t.Errorf("future item: %+v", conf)
	}
	if e := must(s.Get("ffff0003"))(t); e.Status != model.StatusCancelled {
		t.Errorf("cancelled future item: %+v", e)
	}
	// Day order is kept.
	day := must(s.List(Filter{From: "2026-12-08", To: "2026-12-08"}))(t)
	if len(day) != 4 || day[0].ID != "aaaa0002" || day[3].ID != "aaaa0005" {
		t.Errorf("2026-12-08 has %d entries in the wrong order", len(day))
	}
	meta := must(s.Collection("Birthdays"))(t)
	if p := must(s.CollectionPage(meta))(t); meta.Kind != model.KindRecords || len(p.Records) != 1 || p.Records[0]["name"] != "Rex" {
		t.Errorf("collection: %+v %+v", meta, p)
	}
	if ml := must(s.GetMonth("2026-12"))(t); ml == nil || ml.Theme != "Ship the journal" {
		t.Errorf("monthly log: %+v", ml)
	}

	// Running it again changes nothing.
	n := commits(t, s)
	if rep := must(s.Upgrade())(t); !rep.Already {
		t.Errorf("a second upgrade: %+v", rep)
	}
	if commits(t, s) != n {
		t.Error("a second upgrade made a commit")
	}
}

func TestUpgradeGivesTheSameIdsEveryTime(t *testing.T) {
	a, b := oldJournal(t), oldJournal(t)
	must(a.Upgrade())(t)
	must(b.Upgrade())(t)
	ta, tb := must(a.Thread("aaaa0002"))(t), must(b.Thread("aaaa0002"))(t)
	for i := range ta {
		if ta[i].ID != tb[i].ID {
			t.Errorf("copy %d: %s and %s", i, ta[i].ID, tb[i].ID)
		}
	}
}
