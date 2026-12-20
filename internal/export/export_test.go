package export

import (
	"fmt"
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

// ─── Shortcut symlinks ──────────────────────────────────────────────────────

// linkTarget returns where the symlink <vault>/<name> points.
func linkTarget(t *testing.T, vault, name string) string {
	t.Helper()
	got, err := os.Readlink(filepath.Join(vault, name))
	if err != nil {
		t.Fatalf("%s is not a symlink: %v", name, err)
	}
	return got
}

// shortcutSetup builds a journal pinned to 2026-12-15 10:00 UTC with an
// entry logged today, plus a fresh export dir.
func shortcutSetup(t *testing.T) (*store.Store, string) {
	t.Helper()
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
	if _, err := s.Add(store.AddSpec{Text: "Today task"}); err != nil {
		t.Fatal(err)
	}
	vault := filepath.Join(t.TempDir(), "vault")
	if err := os.MkdirAll(vault, 0755); err != nil {
		t.Fatal(err)
	}
	return s, vault
}

// shortcutTargets are the expected TODAY/WEEK/MONTH destinations for the
// store's pinned clock.
func shortcutTargets(t *testing.T, s *store.Store) (today, week, month string) {
	t.Helper()
	now := s.Clock()
	y, w := now.ISOWeek()
	return filepath.Join("Daily", now.Format("2006-01-02")+".md"),
		filepath.Join("Weekly", fmt.Sprintf("%d-W%02d.md", y, w)),
		filepath.Join("Monthly", now.Format("2006-01")+".md")
}

// TestShortcutsCreatedAfterExportAll: ExportAll leaves all three shortcut
// links pointing at the current day/week/month files, relatively, and
// TODAY.md resolves to today's page.
func TestShortcutsCreatedAfterExportAll(t *testing.T) {
	s, vault := shortcutSetup(t)
	if err := New(s, vault).ExportAll(); err != nil {
		t.Fatal(err)
	}
	todayT, weekT, monthT := shortcutTargets(t, s)
	for name, want := range map[string]string{"TODAY.md": todayT, "WEEK.md": weekT, "MONTH.md": monthT} {
		if got := linkTarget(t, vault, name); got != want {
			t.Errorf("%s → %q, want %q", name, got, want)
		}
	}
	data, err := os.ReadFile(filepath.Join(vault, "TODAY.md"))
	if err != nil {
		t.Fatalf("TODAY.md does not resolve: %v", err)
	}
	if !strings.Contains(string(data), "Today task") {
		t.Errorf("TODAY.md resolves to the wrong page:\n%s", data)
	}
}

// TestShortcutsRepointStaleLinks: pre-create stale WEEK.md and MONTH.md
// symlinks; ExportAll re-points them at the current week/month files.
func TestShortcutsRepointStaleLinks(t *testing.T) {
	s, vault := shortcutSetup(t)
	if err := os.Symlink("Weekly/2026-W01.md", filepath.Join(vault, "WEEK.md")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("Monthly/2026-01.md", filepath.Join(vault, "MONTH.md")); err != nil {
		t.Fatal(err)
	}
	if err := New(s, vault).ExportAll(); err != nil {
		t.Fatal(err)
	}
	_, weekT, monthT := shortcutTargets(t, s)
	if got := linkTarget(t, vault, "WEEK.md"); got != weekT {
		t.Errorf("WEEK.md → %q, want %q", got, weekT)
	}
	if got := linkTarget(t, vault, "MONTH.md"); got != monthT {
		t.Errorf("MONTH.md → %q, want %q", got, monthT)
	}
}

// TestShortcutsMissingTargetLeavesStaleLink: with nothing logged this
// month, a stale MONTH.md symlink is left untouched and no dangling
// TODAY.md is created — with day files but none from today, TODAY.md
// falls back to the newest day file instead.
func TestShortcutsMissingTargetLeavesStaleLink(t *testing.T) {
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
	if _, err := s.Add(store.AddSpec{Text: "Old task", Date: "2026-03-28"}); err != nil {
		t.Fatal(err)
	}
	vault := filepath.Join(t.TempDir(), "vault")
	if err := os.MkdirAll(vault, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("Monthly/1999-01.md", filepath.Join(vault, "MONTH.md")); err != nil {
		t.Fatal(err)
	}
	if err := New(s, vault).ExportAll(); err != nil {
		t.Fatalf("ExportAll should not fail on shortcut refresh: %v", err)
	}
	if got := linkTarget(t, vault, "MONTH.md"); got != "Monthly/1999-01.md" {
		t.Errorf("stale MONTH.md was touched: → %q, want Monthly/1999-01.md", got)
	}
	if got := linkTarget(t, vault, "TODAY.md"); got != "Daily/2026-03-28.md" {
		t.Errorf("TODAY.md → %q, want fallback Daily/2026-03-28.md", got)
	}
}

// TestShortcutsRegularFileUntouched: a regular file at the TODAY.md path
// is never clobbered, and ExportAll still succeeds.
func TestShortcutsRegularFileUntouched(t *testing.T) {
	s, vault := shortcutSetup(t)
	if err := os.WriteFile(filepath.Join(vault, "TODAY.md"), []byte("handmade note\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := New(s, vault).ExportAll(); err != nil {
		t.Fatalf("ExportAll should not fail when a shortcut path is a regular file: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(vault, "TODAY.md"))
	if err != nil {
		t.Fatalf("regular TODAY.md missing: %v", err)
	}
	if string(data) != "handmade note\n" {
		t.Errorf("regular file TODAY.md was clobbered: %q", string(data))
	}
	fi, err := os.Lstat(filepath.Join(vault, "TODAY.md"))
	if err != nil || fi.Mode()&os.ModeSymlink != 0 {
		t.Errorf("regular TODAY.md was replaced (mode %v, err %v)", fi.Mode(), err)
	}
}

// TestShortcutsIdempotent: a second export leaves all three links with the
// same inodes (a replaced file churns Obsidian's watcher for nothing).
func TestShortcutsIdempotent(t *testing.T) {
	s, vault := shortcutSetup(t)
	ex := New(s, vault)
	if err := ex.ExportAll(); err != nil {
		t.Fatal(err)
	}
	names := []string{"TODAY.md", "WEEK.md", "MONTH.md"}
	var first []os.FileInfo
	for _, n := range names {
		fi, err := os.Lstat(filepath.Join(vault, n))
		if err != nil {
			t.Fatal(err)
		}
		first = append(first, fi)
	}
	if err := ex.ExportAll(); err != nil {
		t.Fatal(err)
	}
	todayT, weekT, monthT := shortcutTargets(t, s)
	for i, n := range names {
		fi, err := os.Lstat(filepath.Join(vault, n))
		if err != nil {
			t.Fatal(err)
		}
		if !os.SameFile(first[i], fi) {
			t.Errorf("second export replaced %s", n)
		}
	}
	for name, want := range map[string]string{"TODAY.md": todayT, "WEEK.md": weekT, "MONTH.md": monthT} {
		if got := linkTarget(t, vault, name); got != want {
			t.Errorf("%s → %q, want %q", name, got, want)
		}
	}
}

// TestShortcutsInvalidTimezoneNoError: an invalid timezone string must not
// fail the export.
func TestShortcutsInvalidTimezoneNoError(t *testing.T) {
	s, vault := shortcutSetup(t)
	cfg, err := s.LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	cfg.Timezone = "Not/AZone"
	if err := s.SaveConfig(cfg); err != nil {
		t.Fatal(err)
	}
	if err := New(s, vault).ExportAll(); err != nil {
		t.Fatalf("ExportAll with invalid timezone: %v", err)
	}
}

// TestShortcutsRotateAcrossBoundaries: a vault last exported on an earlier
// day has all three links left stale. The next export, run after the clock
// has crossed a day, ISO-week or month boundary, re-points each link at the
// current day/week/month file. WEEK.md and MONTH.md cross only on their own
// boundaries; TODAY.md on every one.
func TestShortcutsRotateAcrossBoundaries(t *testing.T) {
	// Sunday 2026-12-13 is ISO week 50; Monday 2026-12-14 starts week 51.
	// 2027-01-01 is a Friday in ISO week 53 of 2026.
	cases := []struct {
		name string
		// The clock the vault was last exported at.
		was time.Time
		// The clock at the next export.
		now time.Time
		// Which links must have moved.
		moved map[string]bool
	}{
		{name: "new day, same week and month",
			was:   time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC),
			now:   time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC),
			moved: map[string]bool{"TODAY.md": true}},
		{name: "ISO week boundary",
			was:   time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC), // Sun, W50
			now:   time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC), // Mon, W51
			moved: map[string]bool{"TODAY.md": true, "WEEK.md": true}},
		{name: "month boundary",
			was:   time.Date(2026, 12, 31, 10, 0, 0, 0, time.UTC),
			now:   time.Date(2027, 1, 1, 10, 0, 0, 0, time.UTC),
			moved: map[string]bool{"TODAY.md": true, "MONTH.md": true}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s, vault := shortcutSetup(t)
			// Log an entry on every day the test will point at, so each
			// target file exists and the missing-target safety is not
			// what keeps a link in place.
			for _, d := range []time.Time{tc.was, tc.now} {
				if _, err := s.Add(store.AddSpec{Text: "Task " + d.Format("2006-01-02"), Date: d.Format("2006-01-02")}); err != nil {
					t.Fatal(err)
				}
			}

			// First export at the earlier clock: leaves the links there.
			s.Now = func() time.Time { return tc.was }
			if err := New(s, vault).ExportAll(); err != nil {
				t.Fatal(err)
			}
			stale := map[string]string{}
			for _, n := range []string{"TODAY.md", "WEEK.md", "MONTH.md"} {
				stale[n] = linkTarget(t, vault, n)
			}

			// Next export after the clock has moved on.
			s.Now = func() time.Time { return tc.now }
			if err := New(s, vault).ExportAll(); err != nil {
				t.Fatal(err)
			}
			want := map[string]string{}
			todayT, weekT, monthT := shortcutTargets(t, s)
			want["TODAY.md"], want["WEEK.md"], want["MONTH.md"] = todayT, weekT, monthT

			for _, n := range []string{"TODAY.md", "WEEK.md", "MONTH.md"} {
				got := linkTarget(t, vault, n)
				if got != want[n] {
					t.Errorf("%s → %q, want %q (was %q)", n, got, want[n], stale[n])
				}
				if moved := stale[n] != got; moved != tc.moved[n] {
					t.Errorf("%s moved = %v (was %q, now %q), want %v", n, moved, stale[n], got, tc.moved[n])
				}
				// The link must resolve to a real exported page.
				if _, err := os.Stat(filepath.Join(vault, n)); err != nil {
					t.Errorf("%s does not resolve: %v", n, err)
				}
				// The atomic swap leaves no temporary link behind.
				if _, err := os.Lstat(filepath.Join(vault, n+".tmp")); !os.IsNotExist(err) {
					t.Errorf("%s.tmp left behind (err %v)", n, err)
				}
			}
		})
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
