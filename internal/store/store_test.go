package store

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/jefflaplante/bujo/internal/model"
)

// setupTestStore creates a temp dir with an initialized bujo repo and returns a Store.
func setupTestStore(t *testing.T) *Store {
	t.Helper()
	dir := t.TempDir()

	// Create directory structure.
	os.MkdirAll(filepath.Join(dir, "collections"), 0755)

	// Seed JSON files (minimal valid content).
	seeds := map[string]string{
		"daily.json":                 `{"entries":[]}`,
		"monthly.json":               `{"months":[]}`,
		"future.json":                `{"items":[]}`,
		"collections.json":           `{"collections":[{"name":"Birthdays","description":"Family and friends birthdays","file":"collections/birthdays.json","created":"2026-01-01T00:00:00Z"}]}`,
		"collections/birthdays.json": `{"name":"Birthdays","entries":[]}`,
		"config.json":                `{"obsidian_export_path":"/tmp/test-obsidian","auto_export_on_commit":false,"stale_threshold_days":5,"nag_threshold_migrations":3,"daily_log_time":"06:00","timezone":"America/Los_Angeles"}`,
	}
	for name, content := range seeds {
		os.WriteFile(filepath.Join(dir, name), []byte(content+"\n"), 0644)
	}

	// Init git repo.
	gitInit := exec.Command("git", "init")
	gitInit.Dir = dir
	gitInit.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=test", "GIT_AUTHOR_EMAIL=test@test",
		"GIT_COMMITTER_NAME=test", "GIT_COMMITTER_EMAIL=test@test",
	)
	gitInit.Run()

	gitAdd := exec.Command("git", "add", "-A")
	gitAdd.Dir = dir
	gitAdd.Env = gitInit.Env
	gitAdd.Run()

	gitCommit := exec.Command("git", "commit", "-m", "test init")
	gitCommit.Dir = dir
	gitCommit.Env = gitInit.Env
	gitCommit.Run()

	return New(dir)
}

// ── Daily CRUD ──

func TestAddEntry(t *testing.T) {
	s := setupTestStore(t)

	entry, err := s.AddEntry(model.TypeTask, "Fix the sprinkler", "2026-03-28", "", false, nil)
	if err != nil {
		t.Fatalf("AddEntry: %v", err)
	}
	if entry.ID == "" {
		t.Fatal("expected non-empty ID")
	}
	if entry.Text != "Fix the sprinkler" {
		t.Errorf("text = %q, want %q", entry.Text, "Fix the sprinkler")
	}
	if entry.Status != model.StatusOpen {
		t.Errorf("status = %q, want %q", entry.Status, model.StatusOpen)
	}
	if entry.Type != model.TypeTask {
		t.Errorf("type = %q, want %q", entry.Type, model.TypeTask)
	}

	// Verify persisted.
	dl, err := s.LoadDaily()
	if err != nil {
		t.Fatalf("LoadDaily: %v", err)
	}
	if len(dl.Entries) != 1 {
		t.Fatalf("expected 1 entry, got %d", len(dl.Entries))
	}
	if dl.Entries[0].ID != entry.ID {
		t.Errorf("persisted ID = %q, want %q", dl.Entries[0].ID, entry.ID)
	}
}

func TestAddEvent_StatusLogged(t *testing.T) {
	s := setupTestStore(t)

	entry, err := s.AddEntry(model.TypeEvent, "Dentist", "2026-03-30", "14:00", false, nil)
	if err != nil {
		t.Fatalf("AddEntry: %v", err)
	}
	if entry.Status != model.StatusLogged {
		t.Errorf("event status = %q, want %q", entry.Status, model.StatusLogged)
	}
	if entry.Time != "14:00" {
		t.Errorf("time = %q, want %q", entry.Time, "14:00")
	}
}

func TestAddEntry_WithTags(t *testing.T) {
	s := setupTestStore(t)

	tags := []string{"home", "urgent"}
	entry, err := s.AddEntry(model.TypeTask, "Tag test", "2026-03-28", "", true, tags)
	if err != nil {
		t.Fatalf("AddEntry: %v", err)
	}
	if !entry.Priority {
		t.Error("expected priority=true")
	}
	if len(entry.Tags) != 2 {
		t.Errorf("expected 2 tags, got %d", len(entry.Tags))
	}
}

func TestCompleteEntry(t *testing.T) {
	s := setupTestStore(t)

	entry, _ := s.AddEntry(model.TypeTask, "Completable", "2026-03-28", "", false, nil)
	completed, err := s.CompleteEntry(entry.ID)
	if err != nil {
		t.Fatalf("CompleteEntry: %v", err)
	}
	if completed.Status != model.StatusCompleted {
		t.Errorf("status = %q, want %q", completed.Status, model.StatusCompleted)
	}
	if completed.Completed == nil {
		t.Error("expected non-nil Completed timestamp")
	}
}

func TestCompleteEntry_AlreadyCompleted(t *testing.T) {
	s := setupTestStore(t)

	entry, _ := s.AddEntry(model.TypeTask, "Done", "2026-03-28", "", false, nil)
	s.CompleteEntry(entry.ID)

	_, err := s.CompleteEntry(entry.ID)
	if err == nil {
		t.Error("expected error completing already-completed task")
	}
}

func TestCompleteEntry_Event_Fails(t *testing.T) {
	s := setupTestStore(t)

	entry, _ := s.AddEntry(model.TypeEvent, "Meeting", "2026-03-28", "10:00", false, nil)
	_, err := s.CompleteEntry(entry.ID)
	if err == nil {
		t.Error("expected error completing an event")
	}
}

func TestCancelEntry(t *testing.T) {
	s := setupTestStore(t)

	entry, _ := s.AddEntry(model.TypeTask, "Cancellable", "2026-03-28", "", false, nil)
	cancelled, err := s.CancelEntry(entry.ID)
	if err != nil {
		t.Fatalf("CancelEntry: %v", err)
	}
	if cancelled.Status != model.StatusCancelled {
		t.Errorf("status = %q, want %q", cancelled.Status, model.StatusCancelled)
	}
	if cancelled.Cancelled == nil {
		t.Error("expected non-nil Cancelled timestamp")
	}
}

func TestCancelEntry_AlreadyCancelled(t *testing.T) {
	s := setupTestStore(t)

	entry, _ := s.AddEntry(model.TypeTask, "Gone", "2026-03-28", "", false, nil)
	s.CancelEntry(entry.ID)

	_, err := s.CancelEntry(entry.ID)
	if err == nil {
		t.Error("expected error cancelling already-cancelled task")
	}
}

// ── Migration ──

func TestMigrateEntry(t *testing.T) {
	s := setupTestStore(t)

	entry, _ := s.AddEntry(model.TypeTask, "Migrate me", "2026-03-28", "", false, nil)
	migrated, err := s.MigrateEntry(entry.ID, "2026-03-29")
	if err != nil {
		t.Fatalf("MigrateEntry: %v", err)
	}
	if migrated.Date != "2026-03-29" {
		t.Errorf("date = %q, want %q", migrated.Date, "2026-03-29")
	}
	if len(migrated.Migrations) != 1 {
		t.Fatalf("expected 1 migration, got %d", len(migrated.Migrations))
	}
	if migrated.Migrations[0].From != "2026-03-28" {
		t.Errorf("migration from = %q, want %q", migrated.Migrations[0].From, "2026-03-28")
	}
	if migrated.Migrations[0].To != "2026-03-29" {
		t.Errorf("migration to = %q, want %q", migrated.Migrations[0].To, "2026-03-29")
	}
}

func TestMigrateEntry_MultipleTimes(t *testing.T) {
	s := setupTestStore(t)

	entry, _ := s.AddEntry(model.TypeTask, "Chronic migrator", "2026-03-25", "", false, nil)
	s.MigrateEntry(entry.ID, "2026-03-26")
	s.MigrateEntry(entry.ID, "2026-03-27")
	migrated, err := s.MigrateEntry(entry.ID, "2026-03-28")
	if err != nil {
		t.Fatalf("MigrateEntry: %v", err)
	}
	if migrated.MigrationCount() != 3 {
		t.Errorf("migration count = %d, want 3", migrated.MigrationCount())
	}
}

func TestMigrateToFuture(t *testing.T) {
	s := setupTestStore(t)

	entry, _ := s.AddEntry(model.TypeTask, "Future task", "2026-03-28", "", false, nil)
	fe, err := s.MigrateToFuture(entry.ID, "2026-04", "", "")
	if err != nil {
		t.Fatalf("MigrateToFuture: %v", err)
	}
	if fe.Text != "Future task" {
		t.Errorf("text = %q, want %q", fe.Text, "Future task")
	}
	if fe.TargetMonth != "2026-04" {
		t.Errorf("target month = %q, want %q", fe.TargetMonth, "2026-04")
	}

	// Original entry should be migrated_to_future.
	dl, _ := s.LoadDaily()
	found := false
	for _, e := range dl.Entries {
		if e.ID == entry.ID {
			found = true
			if e.Status != model.StatusMigratedToFuture {
				t.Errorf("original status = %q, want %q", e.Status, model.StatusMigratedToFuture)
			}
		}
	}
	if !found {
		t.Error("original entry not found in daily")
	}
}

// ── List & Search ──

func TestListEntries_ByDate(t *testing.T) {
	s := setupTestStore(t)

	s.AddEntry(model.TypeTask, "Day 1", "2026-03-27", "", false, nil)
	s.AddEntry(model.TypeTask, "Day 2", "2026-03-28", "", false, nil)
	s.AddEntry(model.TypeTask, "Day 3", "2026-03-29", "", false, nil)

	results, err := s.ListEntries("2026-03-28", "2026-03-28", "", "", "")
	if err != nil {
		t.Fatalf("ListEntries: %v", err)
	}
	if len(results) != 1 {
		t.Errorf("expected 1 result, got %d", len(results))
	}
}

func TestListEntries_ByDateRange(t *testing.T) {
	s := setupTestStore(t)

	s.AddEntry(model.TypeTask, "Day 1", "2026-03-27", "", false, nil)
	s.AddEntry(model.TypeTask, "Day 2", "2026-03-28", "", false, nil)
	s.AddEntry(model.TypeTask, "Day 3", "2026-03-29", "", false, nil)

	results, err := s.ListEntries("2026-03-27", "2026-03-28", "", "", "")
	if err != nil {
		t.Fatalf("ListEntries: %v", err)
	}
	if len(results) != 2 {
		t.Errorf("expected 2 results, got %d", len(results))
	}
}

func TestListEntries_ByStatus(t *testing.T) {
	s := setupTestStore(t)

	e1, _ := s.AddEntry(model.TypeTask, "Open", "2026-03-28", "", false, nil)
	s.AddEntry(model.TypeTask, "Also open", "2026-03-28", "", false, nil)
	s.CompleteEntry(e1.ID)

	results, err := s.ListEntries("", "", model.StatusOpen, "", "")
	if err != nil {
		t.Fatalf("ListEntries: %v", err)
	}
	if len(results) != 1 {
		t.Errorf("expected 1 open task, got %d", len(results))
	}
}

func TestListEntries_ByTag(t *testing.T) {
	s := setupTestStore(t)

	s.AddEntry(model.TypeTask, "Tagged", "2026-03-28", "", false, []string{"home"})
	s.AddEntry(model.TypeTask, "Untagged", "2026-03-28", "", false, nil)

	results, err := s.ListEntries("", "", "", "", "home")
	if err != nil {
		t.Fatalf("ListEntries: %v", err)
	}
	if len(results) != 1 {
		t.Errorf("expected 1 tagged result, got %d", len(results))
	}
}

func TestSearchEntries(t *testing.T) {
	s := setupTestStore(t)

	s.AddEntry(model.TypeTask, "Fix the sprinkler zone 3", "2026-03-28", "", false, nil)
	s.AddEntry(model.TypeTask, "Buy groceries", "2026-03-28", "", false, nil)

	results, err := s.SearchEntries("sprinkler")
	if err != nil {
		t.Fatalf("SearchEntries: %v", err)
	}
	if len(results) != 1 {
		t.Errorf("expected 1 result, got %d", len(results))
	}
	if results[0].Text != "Fix the sprinkler zone 3" {
		t.Errorf("wrong result: %q", results[0].Text)
	}
}

func TestStaleEntries(t *testing.T) {
	s := setupTestStore(t)

	entry, _ := s.AddEntry(model.TypeTask, "Chronic punt", "2026-03-25", "", false, nil)
	// Migrate 3 times to hit the migration threshold.
	s.MigrateEntry(entry.ID, "2026-03-26")
	s.MigrateEntry(entry.ID, "2026-03-27")
	s.MigrateEntry(entry.ID, "2026-03-28")

	stale, err := s.StaleEntries(999, 3) // only migration threshold
	if err != nil {
		t.Fatalf("StaleEntries: %v", err)
	}
	if len(stale) != 1 {
		t.Errorf("expected 1 stale entry, got %d", len(stale))
	}
}

// ── Prefix matching ──

func TestFindEntry_PrefixMatch(t *testing.T) {
	s := setupTestStore(t)

	entry, _ := s.AddEntry(model.TypeTask, "Prefix test", "2026-03-28", "", false, nil)
	prefix := entry.ID[:4]

	dl, _ := s.LoadDaily()
	found, _, err := s.FindEntry(dl, prefix)
	if err != nil {
		t.Fatalf("FindEntry with prefix %q: %v", prefix, err)
	}
	if found.ID != entry.ID {
		t.Errorf("found ID = %q, want %q", found.ID, entry.ID)
	}
}

func TestFindEntry_NotFound(t *testing.T) {
	s := setupTestStore(t)

	dl, _ := s.LoadDaily()
	_, _, err := s.FindEntry(dl, "nonexistent")
	if err == nil {
		t.Error("expected error for nonexistent entry")
	}
}

// ── Monthly ──

func TestSetMonth_Create(t *testing.T) {
	s := setupTestStore(t)

	ml, err := s.SetMonth("2026-03", "Ship it", "Deep work", "", []string{"Launch v1", "Write docs"})
	if err != nil {
		t.Fatalf("SetMonth: %v", err)
	}
	if ml.Month != "2026-03" {
		t.Errorf("month = %q, want %q", ml.Month, "2026-03")
	}
	if ml.Theme != "Ship it" {
		t.Errorf("theme = %q, want %q", ml.Theme, "Ship it")
	}
	if len(ml.Goals) != 2 {
		t.Errorf("expected 2 goals, got %d", len(ml.Goals))
	}
}

func TestSetMonth_Update(t *testing.T) {
	s := setupTestStore(t)

	s.SetMonth("2026-03", "Ship it", "Deep work", "", nil)
	ml, err := s.SetMonth("2026-03", "", "", "Good month overall", nil)
	if err != nil {
		t.Fatalf("SetMonth update: %v", err)
	}
	// Theme should be preserved from first call.
	if ml.Theme != "Ship it" {
		t.Errorf("theme = %q, want preserved %q", ml.Theme, "Ship it")
	}
	if ml.Reflection != "Good month overall" {
		t.Errorf("reflection = %q", ml.Reflection)
	}
}

func TestGetMonth_NotFound(t *testing.T) {
	s := setupTestStore(t)

	ml, err := s.GetMonth("2099-01")
	if err != nil {
		t.Fatalf("GetMonth: %v", err)
	}
	if ml != nil {
		t.Error("expected nil for nonexistent month")
	}
}

// ── Future ──

func TestAddFutureEntry(t *testing.T) {
	s := setupTestStore(t)

	fe, err := s.AddFutureEntry("Plan team offsite", "2026-06", "", "travel", false, nil)
	if err != nil {
		t.Fatalf("AddFutureEntry: %v", err)
	}
	if fe.Text != "Plan team offsite" {
		t.Errorf("text = %q", fe.Text)
	}
	if fe.TargetMonth != "2026-06" {
		t.Errorf("target month = %q", fe.TargetMonth)
	}

	fl, _ := s.LoadFuture()
	if len(fl.Items) != 1 {
		t.Errorf("expected 1 future item, got %d", len(fl.Items))
	}
}

func TestCompleteFutureEntry(t *testing.T) {
	s := setupTestStore(t)

	fe, _ := s.AddFutureEntry("Done future", "2026-04", "", "", false, nil)
	completed, err := s.CompleteFutureEntry(fe.ID)
	if err != nil {
		t.Fatalf("CompleteFutureEntry: %v", err)
	}
	if completed.Status != model.StatusCompleted {
		t.Errorf("status = %q, want %q", completed.Status, model.StatusCompleted)
	}
}

func TestCancelFutureEntry(t *testing.T) {
	s := setupTestStore(t)

	fe, _ := s.AddFutureEntry("Cancel future", "2026-04", "", "", false, nil)
	cancelled, err := s.CancelFutureEntry(fe.ID)
	if err != nil {
		t.Fatalf("CancelFutureEntry: %v", err)
	}
	if cancelled.Status != model.StatusCancelled {
		t.Errorf("status = %q, want %q", cancelled.Status, model.StatusCancelled)
	}
}

func TestListFutureEntries(t *testing.T) {
	s := setupTestStore(t)

	s.AddFutureEntry("April task", "2026-04", "", "", false, nil)
	s.AddFutureEntry("May task", "2026-05", "", "", false, nil)

	results, err := s.ListFutureEntries("2026-04", "")
	if err != nil {
		t.Fatalf("ListFutureEntries: %v", err)
	}
	if len(results) != 1 {
		t.Errorf("expected 1, got %d", len(results))
	}
}

func TestSearchFuture(t *testing.T) {
	s := setupTestStore(t)

	s.AddFutureEntry("Team offsite planning", "2026-06", "", "", false, nil)
	s.AddFutureEntry("Dentist appointment", "2026-04", "", "", false, nil)

	results, err := s.SearchFuture("offsite")
	if err != nil {
		t.Fatalf("SearchFuture: %v", err)
	}
	if len(results) != 1 {
		t.Errorf("expected 1, got %d", len(results))
	}
}

// ── Collections ──

func TestCreateCollection(t *testing.T) {
	s := setupTestStore(t)

	err := s.CreateCollection("Wishlist", "Things I want")
	if err != nil {
		t.Fatalf("CreateCollection: %v", err)
	}

	idx, _ := s.LoadCollectionsIndex()
	found := false
	for _, c := range idx.Collections {
		if c.Name == "Wishlist" {
			found = true
			if c.Description != "Things I want" {
				t.Errorf("description = %q", c.Description)
			}
		}
	}
	if !found {
		t.Error("Wishlist not found in index")
	}
}

func TestCreateCollection_Duplicate(t *testing.T) {
	s := setupTestStore(t)

	s.CreateCollection("Wishlist", "v1")
	err := s.CreateCollection("Wishlist", "v2")
	if err == nil {
		t.Error("expected error creating duplicate collection")
	}
}

func TestAddCollectionEntry(t *testing.T) {
	s := setupTestStore(t)

	err := s.AddCollectionEntry("Birthdays", map[string]interface{}{
		"name": "Alice",
		"date": "2025-06-15",
	})
	if err != nil {
		t.Fatalf("AddCollectionEntry: %v", err)
	}

	coll, _ := s.LoadCollection("collections/birthdays.json")
	if len(coll.Entries) != 1 {
		t.Fatalf("expected 1 entry, got %d", len(coll.Entries))
	}
	if coll.Entries[0]["name"] != "Alice" {
		t.Errorf("name = %v", coll.Entries[0]["name"])
	}
}

// ── Config ──

func TestLoadAndSaveConfig(t *testing.T) {
	s := setupTestStore(t)

	cfg, err := s.LoadConfig()
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if cfg.StaleThresholdDays != 5 {
		t.Errorf("stale days = %d, want 5", cfg.StaleThresholdDays)
	}

	cfg.StaleThresholdDays = 7
	if err := s.SaveConfig(cfg); err != nil {
		t.Fatalf("SaveConfig: %v", err)
	}

	cfg2, _ := s.LoadConfig()
	if cfg2.StaleThresholdDays != 7 {
		t.Errorf("after save: stale days = %d, want 7", cfg2.StaleThresholdDays)
	}
}

// ── IsInitialized ──

func TestIsInitialized(t *testing.T) {
	s := setupTestStore(t)
	if !s.IsInitialized() {
		t.Error("expected initialized store to return true")
	}

	s2 := New(t.TempDir())
	if s2.IsInitialized() {
		t.Error("expected uninitialized dir to return false")
	}
}
