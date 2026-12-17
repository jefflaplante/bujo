package export

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jefflaplante/bujo/internal/model"
	"github.com/jefflaplante/bujo/internal/store"
)

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("export did not write %s: %v", filepath.Base(path), err)
	}
	return string(data)
}

// The export keeps working on the month-sharded journal: every page of a
// small made-up journal comes out as Markdown.
func TestExportAll(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "journal")
	if _, err := store.Init(dir); err != nil {
		t.Fatal(err)
	}
	s := store.New(dir)
	s.Now = func() time.Time { return time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC) }
	cfg, _ := s.LoadConfig()
	cfg.Timezone = "UTC"
	if err := s.SaveConfig(cfg); err != nil {
		t.Fatal(err)
	}
	add := func(a store.AddSpec) *model.Entry {
		t.Helper()
		e, err := s.Add(a)
		if err != nil {
			t.Fatal(err)
		}
		return e
	}
	done := add(store.AddSpec{Text: "Call Acme about the invoice"})
	if _, err := s.Complete(done.ID); err != nil {
		t.Fatal(err)
	}
	moved := add(store.AddSpec{Text: "Order printer paper", Signifiers: []string{model.SigPriority}})
	if _, _, err := s.Migrate(moved.ID, store.MigrateSpec{ToDate: "2026-12-16"}); err != nil {
		t.Fatal(err)
	}
	add(store.AddSpec{Type: model.TypeEvent, Text: "Standup", Time: "09:30"})
	add(store.AddSpec{Text: "Renew car registration", Date: "2026-11-20"})
	add(store.AddSpec{Text: "Trip to the coast", Scope: model.ScopeFuture, Month: "2027-01"})
	if _, err := s.SetMonth("2026-12", "Ship the journal", "", "", []string{"Read two books"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateCollection("Home projects", model.KindBullets, ""); err != nil {
		t.Fatal(err)
	}
	add(store.AddSpec{Text: "Seal the deck", Collection: "Home projects"})
	if _, err := s.AddRecord("Birthdays", map[string]any{"name": "Rex", "date": "January 1"}); err != nil {
		t.Fatal(err)
	}

	out := filepath.Join(t.TempDir(), "vault")
	if err := New(s, out).ExportAll(); err != nil {
		t.Fatalf("ExportAll: %v", err)
	}
	var files []string
	_ = filepath.Walk(out, func(path string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() {
			rel, _ := filepath.Rel(out, path)
			files = append(files, rel)
		}
		return nil
	})
	all := strings.Join(files, "\n")
	for _, want := range []string{"2026-12-15", "2026-12-16", "2026-11-20", "Future Log.md", "Collections/Home projects.md", "Collections/Birthdays.md"} {
		if !strings.Contains(all, want) {
			t.Errorf("no exported file for %q in:\n%s", want, all)
		}
	}
	var day string
	for _, f := range files {
		if strings.Contains(f, "2026-12-15") {
			day = read(t, filepath.Join(out, f))
		}
	}
	for _, want := range []string{"Call Acme about the invoice", "Order printer paper", "Standup"} {
		if !strings.Contains(day, want) {
			t.Errorf("the day's page lacks %q:\n%s", want, day)
		}
	}
	if got := read(t, filepath.Join(out, "Future Log.md")); !strings.Contains(got, "Trip to the coast") {
		t.Errorf("future log:\n%s", got)
	}
	if got := read(t, filepath.Join(out, "Collections", "Home projects.md")); !strings.Contains(got, "Seal the deck") {
		t.Errorf("collection page:\n%s", got)
	}
	if got := read(t, filepath.Join(out, "Collections", "Birthdays.md")); !strings.Contains(got, "Rex") {
		t.Errorf("records page:\n%s", got)
	}
}

// ─── TODAY.md link ──────────────────────────────────────────────────────────

// exportSetup builds a journal with entries on the given dates ("" = today
// per the store's clock) and returns the store plus a fresh export dir.
func exportSetup(t *testing.T, now string, dates ...string) (*store.Store, string) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "journal")
	if _, err := store.Init(dir); err != nil {
		t.Fatal(err)
	}
	s := store.New(dir)
	n, err := time.Parse("2006-01-02", now)
	if err != nil {
		t.Fatalf("bad now %q: %v", now, err)
	}
	s.Now = func() time.Time { return n.Add(10 * time.Hour) } // 10:00 local
	cfg, _ := s.LoadConfig()
	cfg.Timezone = "UTC"
	if err := s.SaveConfig(cfg); err != nil {
		t.Fatal(err)
	}
	for _, d := range dates {
		spec := store.AddSpec{Text: "Entry from " + d}
		if d != "" {
			spec.Date = d
		}
		if _, err := s.Add(spec); err != nil {
			t.Fatal(err)
		}
	}
	return s, filepath.Join(t.TempDir(), "vault")
}

func linkTarget(t *testing.T, vault, name string) string {
	t.Helper()
	got, err := os.Readlink(filepath.Join(vault, name))
	if err != nil {
		t.Fatalf("%s is not a symlink: %v", name, err)
	}
	return got
}

// A fresh export leaves TODAY.md pointing at the current day's file,
// relatively, and the link resolves to readable content.
func TestTodayLinkFresh(t *testing.T) {
	s, vault := exportSetup(t, "2026-12-15", "2026-12-15", "2026-12-13")
	if err := New(s, vault).ExportAll(); err != nil {
		t.Fatal(err)
	}
	if got := linkTarget(t, vault, "TODAY.md"); got != "Daily/2026-12-15.md" {
		t.Errorf("TODAY.md → %q, want Daily/2026-12-15.md", got)
	}
	data, err := os.ReadFile(filepath.Join(vault, "TODAY.md"))
	if err != nil {
		t.Fatalf("TODAY.md does not resolve: %v", err)
	}
	if !strings.Contains(string(data), "Entry from 2026-12-15") {
		t.Errorf("TODAY.md resolves to the wrong page:\n%s", data)
	}
}

// A stale link left over from yesterday is corrected.
func TestTodayLinkStale(t *testing.T) {
	s, vault := exportSetup(t, "2026-12-15", "2026-12-15")
	if err := os.MkdirAll(filepath.Join(vault, "Daily"), 0755); err != nil {
		t.Fatal(err)
	}
	stale := filepath.Join(vault, "TODAY.md")
	if err := os.Symlink("Daily/2026-12-10.md", stale); err != nil {
		t.Fatal(err)
	}
	if err := New(s, vault).ExportAll(); err != nil {
		t.Fatal(err)
	}
	if got := linkTarget(t, vault, "TODAY.md"); got != "Daily/2026-12-15.md" {
		t.Errorf("stale TODAY.md → %q, want Daily/2026-12-15.md", got)
	}
}

// An already-correct link is left alone: a second export must not replace
// the file (a new inode would churn Obsidian's file watcher for nothing).
func TestTodayLinkUntouched(t *testing.T) {
	s, vault := exportSetup(t, "2026-12-15", "2026-12-15")
	ex := New(s, vault)
	if err := ex.ExportAll(); err != nil {
		t.Fatal(err)
	}
	first, err := os.Lstat(filepath.Join(vault, "TODAY.md"))
	if err != nil {
		t.Fatal(err)
	}
	if err := ex.ExportAll(); err != nil {
		t.Fatal(err)
	}
	second, err := os.Lstat(filepath.Join(vault, "TODAY.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !os.SameFile(first, second) {
		t.Error("second export replaced an already-correct TODAY.md")
	}
	if got := linkTarget(t, vault, "TODAY.md"); got != "Daily/2026-12-15.md" {
		t.Errorf("TODAY.md → %q, want Daily/2026-12-15.md", got)
	}
}

// With nothing logged today, the link falls back to the newest day file
// that exists: TODAY.md should never dangle.
func TestTodayLinkFallsBackToNewest(t *testing.T) {
	s, vault := exportSetup(t, "2026-12-15", "2026-12-10", "2026-12-12")
	if err := New(s, vault).ExportAll(); err != nil {
		t.Fatal(err)
	}
	if got := linkTarget(t, vault, "TODAY.md"); got != "Daily/2026-12-12.md" {
		t.Errorf("TODAY.md → %q, want fallback Daily/2026-12-12.md", got)
	}
}

// A plain file squatting at TODAY.md (not a symlink) is replaced.
func TestTodayLinkReplacesRegularFile(t *testing.T) {
	s, vault := exportSetup(t, "2026-12-15", "2026-12-15")
	if err := os.MkdirAll(vault, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(vault, "TODAY.md"), []byte("handmade"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := New(s, vault).ExportAll(); err != nil {
		t.Fatal(err)
	}
	if got := linkTarget(t, vault, "TODAY.md"); got != "Daily/2026-12-15.md" {
		t.Errorf("TODAY.md → %q, want Daily/2026-12-15.md", got)
	}
}

// A journal with no day entries exports fine and writes no TODAY.md —
// there is nothing to point at, and a dangling link helps nobody.
func TestTodayLinkSkipsWithNoDays(t *testing.T) {
	s, vault := exportSetup(t, "2026-12-15")
	if _, err := s.SetMonth("2026-12", "Ship the journal", "", "", nil); err != nil {
		t.Fatal(err)
	}
	if err := New(s, vault).ExportAll(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(filepath.Join(vault, "TODAY.md")); !os.IsNotExist(err) {
		t.Errorf("TODAY.md written with no day files: %v", err)
	}
}

// A target that starts with ~ is under the home directory, not a directory
// named ~ in the working directory.
func TestTildeTargetIsUnderHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	for in, want := range map[string]string{
		"~":               home,
		"~/obsidian/BuJo": filepath.Join(home, "obsidian", "BuJo"),
		"/srv/vault":      "/srv/vault",
		"vault":           "vault",
		"~other/vault":    "~other/vault",
		"":                "",
	} {
		if got := ExpandHome(in); got != want {
			t.Errorf("ExpandHome(%q) = %q, want %q", in, got, want)
		}
	}
	if got := New(nil, "~/obsidian/BuJo").OutDir; got != filepath.Join(home, "obsidian", "BuJo") {
		t.Errorf("New keeps %q", got)
	}
}
