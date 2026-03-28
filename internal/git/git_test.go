package git_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jefflaplante/bujo/internal/git"
)

// initRepo initialises a git repo in dir and configures the minimal local
// options needed for commits to succeed (user.email / user.name are not
// strictly required because we override them via GIT_AUTHOR_*, but git may
// still refuse to commit on some hosts without a valid identity — the bujoEnv
// vars cover that, so no extra local config is needed here).
func initRepo(t *testing.T, dir string) {
	t.Helper()
	if err := git.Init(dir); err != nil {
		t.Fatalf("Init failed: %v", err)
	}
}

// writeFile creates or overwrites a file inside dir.
func writeFile(t *testing.T, dir, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
		t.Fatalf("writeFile %s: %v", name, err)
	}
}

// ─────────────────────────────────────────────────────────────────────────────
// IsRepo
// ─────────────────────────────────────────────────────────────────────────────

func TestIsRepo_FalseForPlainDir(t *testing.T) {
	dir := t.TempDir()
	if git.IsRepo(dir) {
		t.Fatalf("expected IsRepo=false for a plain temp dir")
	}
}

func TestIsRepo_TrueAfterInit(t *testing.T) {
	dir := t.TempDir()
	initRepo(t, dir)
	if !git.IsRepo(dir) {
		t.Fatalf("expected IsRepo=true after Init")
	}
}

// ─────────────────────────────────────────────────────────────────────────────
// Init
// ─────────────────────────────────────────────────────────────────────────────

func TestInit_CreatesRepo(t *testing.T) {
	dir := t.TempDir()
	if err := git.Init(dir); err != nil {
		t.Fatalf("Init returned error: %v", err)
	}
	dotGit := filepath.Join(dir, ".git")
	info, err := os.Stat(dotGit)
	if err != nil {
		t.Fatalf(".git does not exist after Init: %v", err)
	}
	if !info.IsDir() {
		t.Fatalf(".git is not a directory")
	}
}

func TestInit_Idempotent(t *testing.T) {
	dir := t.TempDir()
	if err := git.Init(dir); err != nil {
		t.Fatalf("first Init failed: %v", err)
	}
	if err := git.Init(dir); err != nil {
		t.Fatalf("second Init failed (should be no-op): %v", err)
	}
}

// ─────────────────────────────────────────────────────────────────────────────
// Commit
// ─────────────────────────────────────────────────────────────────────────────

func TestCommit_WithChanges(t *testing.T) {
	dir := t.TempDir()
	initRepo(t, dir)

	writeFile(t, dir, "daily.json", `{"entries":[]}`)

	if err := git.Commit(dir, "add daily log"); err != nil {
		t.Fatalf("Commit failed: %v", err)
	}

	// There should now be exactly 1 commit.
	entries, err := git.Log(dir, 10)
	if err != nil {
		t.Fatalf("Log failed: %v", err)
	}
	if len(entries) != 1 {
		t.Fatalf("expected 1 log entry, got %d", len(entries))
	}

	// Message must carry the "bujo: " prefix.
	if !strings.HasPrefix(entries[0].Message, "bujo: ") {
		t.Fatalf("expected message to start with 'bujo: ', got %q", entries[0].Message)
	}
	if entries[0].Message != "bujo: add daily log" {
		t.Fatalf("expected message %q, got %q", "bujo: add daily log", entries[0].Message)
	}
}

func TestCommit_NoChangesIsNoOp(t *testing.T) {
	dir := t.TempDir()
	initRepo(t, dir)

	// Make a first commit so the repo has a HEAD.
	writeFile(t, dir, "seed.json", `{}`)
	if err := git.Commit(dir, "seed"); err != nil {
		t.Fatalf("seed commit failed: %v", err)
	}

	// Calling Commit again with nothing changed must return nil.
	if err := git.Commit(dir, "should be no-op"); err != nil {
		t.Fatalf("Commit on clean tree returned error: %v", err)
	}

	// Log should still show exactly 1 entry.
	entries, err := git.Log(dir, 10)
	if err != nil {
		t.Fatalf("Log failed: %v", err)
	}
	if len(entries) != 1 {
		t.Fatalf("expected 1 log entry after no-op Commit, got %d", len(entries))
	}
}

func TestCommit_MessagePrefix(t *testing.T) {
	dir := t.TempDir()
	initRepo(t, dir)
	writeFile(t, dir, "future.json", `{"entries":[]}`)

	if err := git.Commit(dir, "update future log"); err != nil {
		t.Fatalf("Commit failed: %v", err)
	}

	entries, err := git.Log(dir, 1)
	if err != nil {
		t.Fatalf("Log failed: %v", err)
	}
	if len(entries) == 0 {
		t.Fatal("expected at least 1 log entry")
	}
	want := "bujo: update future log"
	if entries[0].Message != want {
		t.Fatalf("message: got %q, want %q", entries[0].Message, want)
	}
}

// ─────────────────────────────────────────────────────────────────────────────
// Status
// ─────────────────────────────────────────────────────────────────────────────

func TestStatus_CleanAfterCommit(t *testing.T) {
	dir := t.TempDir()
	initRepo(t, dir)
	writeFile(t, dir, "daily.json", `{}`)
	if err := git.Commit(dir, "initial"); err != nil {
		t.Fatalf("Commit failed: %v", err)
	}

	status, err := git.Status(dir)
	if err != nil {
		t.Fatalf("Status failed: %v", err)
	}
	if status != "" {
		t.Fatalf("expected clean status, got %q", status)
	}
}

func TestStatus_DirtyWithUntracked(t *testing.T) {
	dir := t.TempDir()
	initRepo(t, dir)
	writeFile(t, dir, "untracked.json", `{}`)

	status, err := git.Status(dir)
	if err != nil {
		t.Fatalf("Status failed: %v", err)
	}
	if status == "" {
		t.Fatal("expected non-empty status for untracked file")
	}
	if !strings.Contains(status, "untracked.json") {
		t.Fatalf("expected status to mention 'untracked.json', got %q", status)
	}
}

// ─────────────────────────────────────────────────────────────────────────────
// Log
// ─────────────────────────────────────────────────────────────────────────────

func TestLog_EmptyRepo(t *testing.T) {
	dir := t.TempDir()
	initRepo(t, dir)

	// A freshly-initialised repo has no commits; Log should return empty slice,
	// not an error.
	entries, err := git.Log(dir, 10)
	if err != nil {
		t.Fatalf("Log on empty repo returned error: %v", err)
	}
	if len(entries) != 0 {
		t.Fatalf("expected 0 entries, got %d", len(entries))
	}
}

func TestLog_ReturnsCorrectEntries(t *testing.T) {
	dir := t.TempDir()
	initRepo(t, dir)

	// Create three commits.
	messages := []string{"first entry", "second entry", "third entry"}
	for i, msg := range messages {
		writeFile(t, dir, "file.json", strings.Repeat("x", i+1))
		if err := git.Commit(dir, msg); err != nil {
			t.Fatalf("Commit %d failed: %v", i, err)
		}
	}

	entries, err := git.Log(dir, 10)
	if err != nil {
		t.Fatalf("Log failed: %v", err)
	}
	if len(entries) != 3 {
		t.Fatalf("expected 3 log entries, got %d", len(entries))
	}

	// git log returns newest-first.
	wantMessages := []string{
		"bujo: third entry",
		"bujo: second entry",
		"bujo: first entry",
	}
	for i, want := range wantMessages {
		if entries[i].Message != want {
			t.Errorf("entry[%d].Message = %q, want %q", i, entries[i].Message, want)
		}
		if entries[i].Hash == "" {
			t.Errorf("entry[%d].Hash is empty", i)
		}
		if entries[i].Timestamp.IsZero() {
			t.Errorf("entry[%d].Timestamp is zero", i)
		}
	}
}

func TestLog_LimitN(t *testing.T) {
	dir := t.TempDir()
	initRepo(t, dir)

	for i := 0; i < 5; i++ {
		writeFile(t, dir, "data.json", strings.Repeat("y", i+1))
		if err := git.Commit(dir, "commit "+strings.Repeat("0", i)); err != nil {
			t.Fatalf("Commit %d failed: %v", i, err)
		}
	}

	entries, err := git.Log(dir, 3)
	if err != nil {
		t.Fatalf("Log failed: %v", err)
	}
	if len(entries) != 3 {
		t.Fatalf("expected 3 entries with n=3, got %d", len(entries))
	}
}
