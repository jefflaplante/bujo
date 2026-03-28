package export

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jefflaplante/bujo/internal/model"
	"github.com/jefflaplante/bujo/internal/store"
)

// setupExportTest creates a temp bujo dir with seeded data and a temp export dir.
func setupExportTest(t *testing.T) (*store.Store, string) {
	t.Helper()
	bujoDir := t.TempDir()
	exportDir := t.TempDir()

	os.MkdirAll(filepath.Join(bujoDir, "collections"), 0755)

	seeds := map[string]string{
		"daily.json":                `{"entries":[]}`,
		"monthly.json":              `{"months":[]}`,
		"future.json":               `{"items":[]}`,
		"collections.json":          `{"collections":[{"name":"Birthdays","description":"Family and friends birthdays","file":"collections/birthdays.json","created":"2026-01-01T00:00:00Z"}]}`,
		"collections/birthdays.json": `{"name":"Birthdays","entries":[{"name":"Alice","date":"Jun 15"}]}`,
		"config.json":               `{"obsidian_export_path":"` + exportDir + `","auto_export_on_commit":false,"stale_threshold_days":5,"nag_threshold_migrations":3,"daily_log_time":"06:00","timezone":"America/Los_Angeles"}`,
	}
	for name, content := range seeds {
		os.WriteFile(filepath.Join(bujoDir, name), []byte(content+"\n"), 0644)
	}

	// Init git.
	env := append(os.Environ(),
		"GIT_AUTHOR_NAME=test", "GIT_AUTHOR_EMAIL=test@test",
		"GIT_COMMITTER_NAME=test", "GIT_COMMITTER_EMAIL=test@test",
	)
	for _, args := range [][]string{{"init"}, {"add", "-A"}, {"commit", "-m", "test init"}} {
		c := exec.Command("git", args...)
		c.Dir = bujoDir
		c.Env = env
		c.Run()
	}

	return store.New(bujoDir), exportDir
}

func TestExportDailyLogs(t *testing.T) {
	s, exportDir := setupExportTest(t)

	// Add entries on two different dates.
	s.AddEntry(model.TypeTask, "Fix the roof", "2026-03-28", "", true, []string{"home"})
	s.AddEntry(model.TypeEvent, "Dentist", "2026-03-28", "14:00", false, nil)
	s.AddEntry(model.TypeNote, "Remember to call contractor", "2026-03-28", "", false, nil)
	s.AddEntry(model.TypeTask, "Buy groceries", "2026-03-29", "", false, nil)

	e := New(s, exportDir)
	if err := e.ExportDailyLogs(); err != nil {
		t.Fatalf("ExportDailyLogs: %v", err)
	}

	// Check files exist.
	for _, date := range []string{"2026-03-28", "2026-03-29"} {
		path := filepath.Join(exportDir, "Daily", date+".md")
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("missing daily export for %s: %v", date, err)
		}
		content := string(data)
		if !strings.Contains(content, "# "+date) {
			t.Errorf("daily %s missing date header", date)
		}
	}

	// Check content of Mar 28.
	data, _ := os.ReadFile(filepath.Join(exportDir, "Daily", "2026-03-28.md"))
	content := string(data)
	if !strings.Contains(content, "Fix the roof") {
		t.Error("missing task text")
	}
	if !strings.Contains(content, "!") {
		t.Error("missing priority marker")
	}
	if !strings.Contains(content, "Dentist") {
		t.Error("missing event")
	}
	if !strings.Contains(content, "@ 14:00") {
		t.Error("missing event time")
	}
	if !strings.Contains(content, "Remember to call contractor") {
		t.Error("missing note")
	}
	if !strings.Contains(content, "#home") {
		t.Error("missing tag")
	}
	if !strings.Contains(content, "## Tasks") {
		t.Error("missing Tasks section")
	}
	if !strings.Contains(content, "## Events") {
		t.Error("missing Events section")
	}
	if !strings.Contains(content, "## Notes") {
		t.Error("missing Notes section")
	}
}

func TestExportDailyLogs_Empty(t *testing.T) {
	s, exportDir := setupExportTest(t)

	e := New(s, exportDir)
	if err := e.ExportDailyLogs(); err != nil {
		t.Fatalf("ExportDailyLogs empty: %v", err)
	}

	// Should create no files.
	entries, _ := os.ReadDir(filepath.Join(exportDir, "Daily"))
	if len(entries) != 0 {
		t.Errorf("expected 0 daily files, got %d", len(entries))
	}
}

func TestExportWeeklyRollups(t *testing.T) {
	s, exportDir := setupExportTest(t)

	// Add entries in the same ISO week.
	s.AddEntry(model.TypeTask, "Task A", "2026-03-23", "", false, nil) // Monday W13
	s.AddEntry(model.TypeTask, "Task B", "2026-03-25", "", false, nil) // Wednesday W13
	CompleteEntry_ForTest(t, s, "Task A")

	e := New(s, exportDir)
	if err := e.ExportWeeklyRollups(); err != nil {
		t.Fatalf("ExportWeeklyRollups: %v", err)
	}

	// Find the weekly file.
	files, _ := os.ReadDir(filepath.Join(exportDir, "Weekly"))
	if len(files) != 1 {
		t.Fatalf("expected 1 weekly file, got %d", len(files))
	}

	data, _ := os.ReadFile(filepath.Join(exportDir, "Weekly", files[0].Name()))
	content := string(data)
	if !strings.Contains(content, "## Summary") {
		t.Error("missing Summary section")
	}
	if !strings.Contains(content, "Task A") {
		t.Error("missing Task A")
	}
	if !strings.Contains(content, "Task B") {
		t.Error("missing Task B")
	}
}

func TestExportMonthlyLogs(t *testing.T) {
	s, exportDir := setupExportTest(t)

	s.SetMonth("2026-03", "Ship it", "Delivery", "", []string{"Finish bujo", "Write tests"})
	s.AddEntry(model.TypeTask, "Test task", "2026-03-28", "", false, nil)

	e := New(s, exportDir)
	if err := e.ExportMonthlyLogs(); err != nil {
		t.Fatalf("ExportMonthlyLogs: %v", err)
	}

	files, _ := os.ReadDir(filepath.Join(exportDir, "Monthly"))
	if len(files) != 1 {
		t.Fatalf("expected 1 monthly file, got %d", len(files))
	}

	data, _ := os.ReadFile(filepath.Join(exportDir, "Monthly", files[0].Name()))
	content := string(data)
	if !strings.Contains(content, "Ship it") {
		t.Error("missing theme")
	}
	if !strings.Contains(content, "Delivery") {
		t.Error("missing focus")
	}
	if !strings.Contains(content, "Finish bujo") {
		t.Error("missing goal")
	}
}

func TestExportYearly(t *testing.T) {
	s, exportDir := setupExportTest(t)

	s.AddEntry(model.TypeTask, "Q1 task", "2026-03-28", "", false, nil)

	e := New(s, exportDir)
	if err := e.ExportYearly(); err != nil {
		t.Fatalf("ExportYearly: %v", err)
	}

	files, _ := os.ReadDir(filepath.Join(exportDir, "Yearly"))
	if len(files) != 1 {
		t.Fatalf("expected 1 yearly file, got %d", len(files))
	}

	data, _ := os.ReadFile(filepath.Join(exportDir, "Yearly", files[0].Name()))
	content := string(data)
	if !strings.Contains(content, "2026") {
		t.Error("missing year header")
	}
}

func TestExportFutureLog(t *testing.T) {
	s, exportDir := setupExportTest(t)

	s.AddFutureEntry("Team offsite planning", "2026-06", "", "travel", true, []string{"vacation"})
	s.AddFutureEntry("Renew passport", "2026-05", "2026-05-15", "", false, nil)

	e := New(s, exportDir)
	if err := e.ExportFutureLog(); err != nil {
		t.Fatalf("ExportFutureLog: %v", err)
	}

	path := filepath.Join(exportDir, "Future Log.md")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("missing future log file: %v", err)
	}
	content := string(data)
	if !strings.Contains(content, "Team offsite planning") {
		t.Error("missing future entry text")
	}
	if !strings.Contains(content, "Renew passport") {
		t.Error("missing future entry text")
	}
}

func TestExportCollections(t *testing.T) {
	s, exportDir := setupExportTest(t)

	e := New(s, exportDir)
	if err := e.ExportCollections(); err != nil {
		t.Fatalf("ExportCollections: %v", err)
	}

	path := filepath.Join(exportDir, "Collections", "Birthdays.md")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("missing collection file: %v", err)
	}
	content := string(data)
	if !strings.Contains(content, "Birthdays") {
		t.Error("missing collection name")
	}
	if !strings.Contains(content, "Alice") {
		t.Error("missing collection entry")
	}
}

func TestExportAll(t *testing.T) {
	s, exportDir := setupExportTest(t)

	// Seed some data across all stores.
	s.AddEntry(model.TypeTask, "Daily task", "2026-03-28", "", false, nil)
	s.SetMonth("2026-03", "Theme", "", "", nil)
	s.AddFutureEntry("Future item", "2026-06", "", "", false, nil)

	e := New(s, exportDir)
	if err := e.ExportAll(); err != nil {
		t.Fatalf("ExportAll: %v", err)
	}

	// Verify at least one file in each expected subdirectory.
	for _, dir := range []string{"Daily", "Weekly", "Monthly", "Yearly", "Collections"} {
		path := filepath.Join(exportDir, dir)
		entries, err := os.ReadDir(path)
		if err != nil {
			t.Errorf("missing %s directory: %v", dir, err)
			continue
		}
		if len(entries) == 0 {
			t.Errorf("%s directory is empty", dir)
		}
	}

	// Check Future Log.md exists (written to root, not a subdir).
	if _, err := os.Stat(filepath.Join(exportDir, "Future Log.md")); err != nil {
		t.Errorf("missing Future Log.md: %v", err)
	}
}

func TestExportTaskStatuses(t *testing.T) {
	s, exportDir := setupExportTest(t)

	s.AddEntry(model.TypeTask, "Open task", "2026-03-28", "", false, nil)
	s.AddEntry(model.TypeTask, "Done task", "2026-03-28", "", false, nil)
	s.AddEntry(model.TypeTask, "Nope task", "2026-03-28", "", false, nil)

	// Complete and cancel via store.
	dl, _ := s.LoadDaily()
	s.CompleteEntry(dl.Entries[1].ID)
	s.CancelEntry(dl.Entries[2].ID)

	e := New(s, exportDir)
	e.ExportDailyLogs()

	data, _ := os.ReadFile(filepath.Join(exportDir, "Daily", "2026-03-28.md"))
	content := string(data)
	if !strings.Contains(content, "[ ]") {
		t.Error("missing open task checkbox")
	}
	if !strings.Contains(content, "[x]") {
		t.Error("missing completed task checkbox")
	}
	if !strings.Contains(content, "[-]") {
		t.Error("missing cancelled task checkbox")
	}
}

// CompleteEntry_ForTest is a test helper that finds and completes an entry by text.
func CompleteEntry_ForTest(t *testing.T, s *store.Store, text string) {
	t.Helper()
	dl, err := s.LoadDaily()
	if err != nil {
		t.Fatalf("LoadDaily: %v", err)
	}
	for _, e := range dl.Entries {
		if e.Text == text {
			_, err := s.CompleteEntry(e.ID)
			if err != nil {
				t.Fatalf("CompleteEntry %q: %v", text, err)
			}
			return
		}
	}
	t.Fatalf("entry %q not found", text)
}
