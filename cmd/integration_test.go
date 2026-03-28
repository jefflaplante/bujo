// Package cmd contains integration tests that exercise the bujo CLI binary
// end-to-end. Each test builds the binary, runs it against a temp data dir,
// and validates stdout, stderr, and exit codes.
package cmd

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// testBinary builds the bujo binary once per test run into a temp dir.
var testBinary string

func TestMain(m *testing.M) {
	// Build the binary.
	tmp, err := os.MkdirTemp("", "bujo-integration-*")
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to create temp dir: %v\n", err)
		os.Exit(1)
	}
	defer os.RemoveAll(tmp)

	testBinary = filepath.Join(tmp, "bujo")
	build := exec.Command("go", "build", "-o", testBinary, ".")
	build.Dir = filepath.Join(getBujoRoot())
	build.Env = append(os.Environ(), "CGO_ENABLED=0")
	out, err := build.CombinedOutput()
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to build bujo: %v\n%s\n", err, out)
		os.Exit(1)
	}

	os.Exit(m.Run())
}

func getBujoRoot() string {
	// Walk up from cmd/ to find project root.
	dir, _ := os.Getwd()
	if filepath.Base(dir) == "cmd" {
		return filepath.Dir(dir)
	}
	return dir
}

// runBujo executes the bujo binary with the given args and BUJO_DIR set.
// Returns stdout, stderr, and the exit code.
func runBujo(t *testing.T, bujoDir string, args ...string) (string, string, int) {
	t.Helper()
	cmd := exec.Command(testBinary, args...)
	cmd.Env = append(os.Environ(),
		"BUJO_DIR="+bujoDir,
		"GIT_AUTHOR_NAME=test",
		"GIT_AUTHOR_EMAIL=test@test",
		"GIT_COMMITTER_NAME=test",
		"GIT_COMMITTER_EMAIL=test@test",
	)
	var stdout, stderr strings.Builder
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	exitCode := 0
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			exitCode = exitErr.ExitCode()
		} else {
			t.Fatalf("failed to run bujo: %v", err)
		}
	}
	return stdout.String(), stderr.String(), exitCode
}

// initBujoDir creates and initializes a bujo data dir for testing.
func initBujoDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	stdout, stderr, code := runBujo(t, dir, "init")
	if code != 0 {
		t.Fatalf("bujo init failed (code %d):\nstdout: %s\nstderr: %s", code, stdout, stderr)
	}
	return dir
}

// ── Init ──

func TestIntegration_Init(t *testing.T) {
	dir := t.TempDir()
	stdout, _, code := runBujo(t, dir, "init")
	if code != 0 {
		t.Fatalf("init exit code = %d, want 0", code)
	}
	if !strings.Contains(stdout, "Initialized bujo") {
		t.Errorf("init output missing confirmation: %s", stdout)
	}
	// Verify seed files exist.
	for _, f := range []string{"daily.json", "monthly.json", "future.json", "config.json", "collections.json"} {
		if _, err := os.Stat(filepath.Join(dir, f)); err != nil {
			t.Errorf("missing seed file %s: %v", f, err)
		}
	}
}

func TestIntegration_InitAlreadyInitialized(t *testing.T) {
	dir := initBujoDir(t)
	_, stderr, code := runBujo(t, dir, "init")
	if code == 0 {
		t.Error("expected non-zero exit code for double init")
	}
	if !strings.Contains(stderr, "already initialized") {
		t.Errorf("expected 'already initialized' error, got: %s", stderr)
	}
}

// ── Version ──

func TestIntegration_Version(t *testing.T) {
	dir := initBujoDir(t)
	stdout, _, code := runBujo(t, dir, "version")
	if code != 0 {
		t.Fatalf("version exit code = %d", code)
	}
	if !strings.Contains(stdout, "bujo") {
		t.Errorf("version output missing 'bujo': %s", stdout)
	}
}

func TestIntegration_VersionJSON(t *testing.T) {
	dir := initBujoDir(t)
	stdout, _, code := runBujo(t, dir, "version", "--json")
	if code != 0 {
		t.Fatalf("version --json exit code = %d", code)
	}
	var v map[string]string
	if err := json.Unmarshal([]byte(stdout), &v); err != nil {
		t.Fatalf("version --json not valid JSON: %v\nOutput: %s", err, stdout)
	}
	if _, ok := v["version"]; !ok {
		t.Error("version JSON missing 'version' key")
	}
}

// ── Add + List Workflow ──

func TestIntegration_AddAndList(t *testing.T) {
	dir := initBujoDir(t)

	// Add a task.
	stdout, _, code := runBujo(t, dir, "add", "--type", "task", "--text", "Fix the sprinkler", "--priority", "--tags", "home,urgent")
	if code != 0 {
		t.Fatalf("add task exit code = %d", code)
	}
	if !strings.Contains(stdout, "Fix the sprinkler") {
		t.Errorf("add output missing text: %s", stdout)
	}
	if !strings.Contains(stdout, "!") {
		t.Errorf("add output missing priority marker: %s", stdout)
	}

	// Add an event with time.
	stdout, _, code = runBujo(t, dir, "add", "--type", "event", "--text", "Dentist", "--time", "14:00")
	if code != 0 {
		t.Fatalf("add event exit code = %d", code)
	}
	if !strings.Contains(stdout, "Dentist") {
		t.Errorf("add event output missing text: %s", stdout)
	}

	// Add a note.
	_, _, code = runBujo(t, dir, "add", "--type", "note", "--text", "Remember contractor")
	if code != 0 {
		t.Fatalf("add note exit code = %d", code)
	}

	// List today.
	stdout, _, code = runBujo(t, dir, "list")
	if code != 0 {
		t.Fatalf("list exit code = %d", code)
	}
	if !strings.Contains(stdout, "Fix the sprinkler") {
		t.Errorf("list missing task: %s", stdout)
	}
	if !strings.Contains(stdout, "Dentist") {
		t.Errorf("list missing event: %s", stdout)
	}
	if !strings.Contains(stdout, "Remember contractor") {
		t.Errorf("list missing note: %s", stdout)
	}
}

func TestIntegration_AddJSON(t *testing.T) {
	dir := initBujoDir(t)

	stdout, _, code := runBujo(t, dir, "add", "--type", "task", "--text", "JSON test", "--json")
	if code != 0 {
		t.Fatalf("add --json exit code = %d", code)
	}

	var entry map[string]interface{}
	if err := json.Unmarshal([]byte(stdout), &entry); err != nil {
		t.Fatalf("add --json not valid JSON: %v\nOutput: %s", err, stdout)
	}
	if entry["text"] != "JSON test" {
		t.Errorf("JSON text = %v, want 'JSON test'", entry["text"])
	}
	if entry["type"] != "task" {
		t.Errorf("JSON type = %v, want 'task'", entry["type"])
	}
	if entry["status"] != "open" {
		t.Errorf("JSON status = %v, want 'open'", entry["status"])
	}
}

func TestIntegration_AddMissingFlags(t *testing.T) {
	dir := initBujoDir(t)

	// Missing --type.
	_, stderr, code := runBujo(t, dir, "add", "--text", "no type")
	if code == 0 {
		t.Error("expected error for missing --type")
	}
	if !strings.Contains(stderr, "type") {
		t.Errorf("error should mention 'type': %s", stderr)
	}

	// Missing --text.
	_, stderr, code = runBujo(t, dir, "add", "--type", "task")
	if code == 0 {
		t.Error("expected error for missing --text")
	}
	if !strings.Contains(stderr, "text") {
		t.Errorf("error should mention 'text': %s", stderr)
	}
}

// ── Complete + Cancel ──

func TestIntegration_CompleteAndCancel(t *testing.T) {
	dir := initBujoDir(t)

	// Add two tasks.
	out1, _, _ := runBujo(t, dir, "add", "--type", "task", "--text", "Complete me", "--json")
	out2, _, _ := runBujo(t, dir, "add", "--type", "task", "--text", "Cancel me", "--json")

	var e1, e2 map[string]interface{}
	json.Unmarshal([]byte(out1), &e1)
	json.Unmarshal([]byte(out2), &e2)

	id1 := e1["id"].(string)
	id2 := e2["id"].(string)

	// Complete first task.
	stdout, _, code := runBujo(t, dir, "complete", id1)
	if code != 0 {
		t.Fatalf("complete exit code = %d", code)
	}
	if !strings.Contains(stdout, "Completed") {
		t.Errorf("complete output missing confirmation: %s", stdout)
	}

	// Cancel second task.
	stdout, _, code = runBujo(t, dir, "cancel", id2)
	if code != 0 {
		t.Fatalf("cancel exit code = %d", code)
	}
	if !strings.Contains(stdout, "Cancelled") {
		t.Errorf("cancel output missing confirmation: %s", stdout)
	}

	// Verify via list --json.
	stdout, _, _ = runBujo(t, dir, "list", "--json")
	var entries []map[string]interface{}
	json.Unmarshal([]byte(stdout), &entries)

	for _, e := range entries {
		switch e["id"] {
		case id1:
			if e["status"] != "completed" {
				t.Errorf("task %s status = %v, want completed", id1, e["status"])
			}
		case id2:
			if e["status"] != "cancelled" {
				t.Errorf("task %s status = %v, want cancelled", id2, e["status"])
			}
		}
	}
}

func TestIntegration_CompleteNonexistent(t *testing.T) {
	dir := initBujoDir(t)

	_, stderr, code := runBujo(t, dir, "complete", "deadbeef")
	if code == 0 {
		t.Error("expected non-zero exit code")
	}
	if !strings.Contains(stderr, "no entry found") {
		t.Errorf("error should mention 'no entry found': %s", stderr)
	}
}

// ── Migrate ──

func TestIntegration_MigrateDaily(t *testing.T) {
	dir := initBujoDir(t)

	out, _, _ := runBujo(t, dir, "add", "--type", "task", "--text", "Migrate me", "--json")
	var e map[string]interface{}
	json.Unmarshal([]byte(out), &e)
	id := e["id"].(string)

	stdout, _, code := runBujo(t, dir, "migrate", id, "--to", "2026-04-01")
	if code != 0 {
		t.Fatalf("migrate exit code = %d", code)
	}
	if !strings.Contains(stdout, "Migrated") {
		t.Errorf("migrate output missing confirmation: %s", stdout)
	}

	// Verify the entry moved to the new date via --json list.
	listOut, _, _ := runBujo(t, dir, "list", "--date", "2026-04-01", "--json")
	var entries []map[string]interface{}
	json.Unmarshal([]byte(listOut), &entries)

	found := false
	for _, entry := range entries {
		if entry["id"] == id {
			found = true
			if entry["date"] != "2026-04-01" {
				t.Errorf("migrated entry date = %v, want 2026-04-01", entry["date"])
			}
		}
	}
	if !found {
		t.Error("migrated entry not found on target date")
	}
}

func TestIntegration_MigrateToFuture(t *testing.T) {
	dir := initBujoDir(t)

	out, _, _ := runBujo(t, dir, "add", "--type", "task", "--text", "Defer me", "--json")
	var e map[string]interface{}
	json.Unmarshal([]byte(out), &e)
	id := e["id"].(string)

	stdout, _, code := runBujo(t, dir, "migrate", id, "--future", "--month", "2026-06")
	if code != 0 {
		t.Fatalf("migrate --future exit code = %d", code)
	}
	if !strings.Contains(stdout, "future") || !strings.Contains(stdout, "Migrated") {
		t.Errorf("migrate --future output missing confirmation: %s", stdout)
	}

	// Verify it appears in future list.
	futOut, _, _ := runBujo(t, dir, "future", "list", "--json")
	var items []map[string]interface{}
	json.Unmarshal([]byte(futOut), &items)
	found := false
	for _, item := range items {
		if item["text"] == "Defer me" {
			found = true
		}
	}
	if !found {
		t.Errorf("migrated entry not in future log")
	}
}

// ── Search ──

func TestIntegration_Search(t *testing.T) {
	dir := initBujoDir(t)

	runBujo(t, dir, "add", "--type", "task", "--text", "Fix the sprinkler system")
	runBujo(t, dir, "add", "--type", "note", "--text", "Call the plumber about sprinkler")
	runBujo(t, dir, "add", "--type", "task", "--text", "Buy groceries")

	stdout, _, code := runBujo(t, dir, "search", "sprinkler")
	if code != 0 {
		t.Fatalf("search exit code = %d", code)
	}
	if !strings.Contains(stdout, "Fix the sprinkler system") {
		t.Errorf("search missing task result: %s", stdout)
	}
	if !strings.Contains(stdout, "Call the plumber") {
		t.Errorf("search missing note result: %s", stdout)
	}
	if strings.Contains(stdout, "Buy groceries") {
		t.Error("search should not include unmatched entries")
	}
}

func TestIntegration_SearchJSON(t *testing.T) {
	dir := initBujoDir(t)

	runBujo(t, dir, "add", "--type", "task", "--text", "Searchable item")

	stdout, _, code := runBujo(t, dir, "search", "Searchable", "--json")
	if code != 0 {
		t.Fatalf("search --json exit code = %d", code)
	}

	var result map[string]interface{}
	if err := json.Unmarshal([]byte(stdout), &result); err != nil {
		t.Fatalf("search --json not valid JSON: %v", err)
	}
	daily := result["daily"].([]interface{})
	if len(daily) != 1 {
		t.Errorf("expected 1 daily result, got %d", len(daily))
	}
}

// ── Stale ──

func TestIntegration_Stale(t *testing.T) {
	dir := initBujoDir(t)

	// Add an open task (Created=now, so use --days 0 to consider any task stale).
	runBujo(t, dir, "add", "--type", "task", "--text", "Ancient task")

	// With --days 0, any open task is stale.
	stdout, _, code := runBujo(t, dir, "stale", "--days", "0")
	if code != 0 {
		t.Fatalf("stale exit code = %d", code)
	}
	if !strings.Contains(stdout, "Ancient task") {
		t.Errorf("stale output missing task: %s", stdout)
	}
}

// ── Monthly ──

func TestIntegration_Monthly(t *testing.T) {
	dir := initBujoDir(t)

	// Set monthly.
	stdout, _, code := runBujo(t, dir, "monthly", "set", "--month", "2026-03", "--theme", "Ship it", "--goals", "Finish bujo,Write tests", "--focus", "Delivery")
	if code != 0 {
		t.Fatalf("monthly set exit code = %d", code)
	}
	if !strings.Contains(stdout, "Ship it") {
		t.Errorf("monthly set output missing theme: %s", stdout)
	}

	// Show monthly.
	stdout, _, code = runBujo(t, dir, "monthly", "show", "--month", "2026-03")
	if code != 0 {
		t.Fatalf("monthly show exit code = %d", code)
	}
	if !strings.Contains(stdout, "Ship it") {
		t.Errorf("monthly show missing theme: %s", stdout)
	}
	if !strings.Contains(stdout, "Delivery") {
		t.Errorf("monthly show missing focus: %s", stdout)
	}
}

// ── Future ──

func TestIntegration_Future(t *testing.T) {
	dir := initBujoDir(t)

	// Add future entry.
	stdout, _, code := runBujo(t, dir, "future", "add", "--text", "Conference prep", "--month", "2026-06", "--priority", "--category", "travel", "--tags", "vacation,fun")
	if code != 0 {
		t.Fatalf("future add exit code = %d", code)
	}
	if !strings.Contains(stdout, "Conference prep") {
		t.Errorf("future add output missing text: %s", stdout)
	}

	// List future.
	stdout, _, code = runBujo(t, dir, "future", "list")
	if code != 0 {
		t.Fatalf("future list exit code = %d", code)
	}
	if !strings.Contains(stdout, "Conference prep") {
		t.Errorf("future list missing entry: %s", stdout)
	}

	// Complete future entry.
	jsonOut, _, _ := runBujo(t, dir, "future", "list", "--json")
	var items []map[string]interface{}
	json.Unmarshal([]byte(jsonOut), &items)
	if len(items) == 0 {
		t.Fatal("no future items to complete")
	}
	fid := items[0]["id"].(string)

	stdout, _, code = runBujo(t, dir, "future", "complete", fid)
	if code != 0 {
		t.Fatalf("future complete exit code = %d", code)
	}
	if !strings.Contains(stdout, "Completed") || !strings.Contains(stdout, "Conference prep") {
		t.Errorf("future complete missing confirmation: %s", stdout)
	}
}

// ── Collection ──

func TestIntegration_Collection(t *testing.T) {
	dir := initBujoDir(t)

	// Create collection.
	stdout, _, code := runBujo(t, dir, "collection", "create", "Books", "--description", "Reading list")
	if code != 0 {
		t.Fatalf("collection create exit code = %d", code)
	}
	if !strings.Contains(stdout, "Created") {
		t.Errorf("collection create missing confirmation: %s", stdout)
	}

	// Add entry.
	stdout, _, code = runBujo(t, dir, "collection", "add", "Books", "--entry", `{"title":"Dune","author":"Herbert"}`)
	if code != 0 {
		t.Fatalf("collection add exit code = %d", code)
	}
	if !strings.Contains(stdout, "Added") {
		t.Errorf("collection add missing confirmation: %s", stdout)
	}

	// Show collection.
	stdout, _, code = runBujo(t, dir, "collection", "show", "Books")
	if code != 0 {
		t.Fatalf("collection show exit code = %d", code)
	}
	if !strings.Contains(stdout, "Dune") {
		t.Errorf("collection show missing entry: %s", stdout)
	}
	if !strings.Contains(stdout, "Herbert") {
		t.Errorf("collection show missing author: %s", stdout)
	}

	// List all collections.
	stdout, _, code = runBujo(t, dir, "collection", "list")
	if code != 0 {
		t.Fatalf("collection list exit code = %d", code)
	}
	if !strings.Contains(stdout, "Books") {
		t.Errorf("collection list missing collection: %s", stdout)
	}
}

// ── Config ──

func TestIntegration_Config(t *testing.T) {
	dir := initBujoDir(t)

	// Show config.
	stdout, _, code := runBujo(t, dir, "config", "show")
	if code != 0 {
		t.Fatalf("config show exit code = %d", code)
	}
	if !strings.Contains(stdout, "stale") || !strings.Contains(stdout, "timezone") {
		t.Errorf("config show missing expected fields: %s", stdout)
	}

	// Set config using actual flags.
	stdout, _, code = runBujo(t, dir, "config", "set", "--nag-days", "10")
	if code != 0 {
		t.Fatalf("config set exit code = %d", code)
	}

	// Verify change.
	stdout, _, _ = runBujo(t, dir, "config", "show", "--json")
	var cfg map[string]interface{}
	json.Unmarshal([]byte(stdout), &cfg)
	if val, ok := cfg["stale_threshold_days"]; ok {
		if val != float64(10) {
			t.Errorf("stale_threshold_days = %v, want 10", val)
		}
	}
}

// ── Export ──

func TestIntegration_Export(t *testing.T) {
	dir := initBujoDir(t)
	exportDir := t.TempDir()

	// Add some data.
	runBujo(t, dir, "add", "--type", "task", "--text", "Export test task")
	runBujo(t, dir, "future", "add", "--text", "Future export item", "--month", "2026-06")

	// Run export.
	stdout, _, code := runBujo(t, dir, "export", "--target", exportDir)
	if code != 0 {
		t.Fatalf("export exit code = %d", code)
	}
	_ = stdout

	// Verify files exist.
	dailyFiles, _ := filepath.Glob(filepath.Join(exportDir, "Daily", "*.md"))
	if len(dailyFiles) == 0 {
		t.Error("export produced no daily files")
	}
}

// ── Not Initialized ──

func TestIntegration_NotInitialized(t *testing.T) {
	dir := t.TempDir() // NOT initialized

	_, stderr, code := runBujo(t, dir, "add", "--type", "task", "--text", "should fail")
	if code != 5 {
		t.Errorf("expected exit code 5 (not initialized), got %d", code)
	}
	if !strings.Contains(stderr, "not initialized") {
		t.Errorf("error should mention 'not initialized': %s", stderr)
	}
}

// ── Full Lifecycle Workflow ──

func TestIntegration_FullLifecycle(t *testing.T) {
	dir := initBujoDir(t)

	// 1. Add tasks.
	out1, _, _ := runBujo(t, dir, "add", "--type", "task", "--text", "Buy milk", "--json")
	out2, _, _ := runBujo(t, dir, "add", "--type", "task", "--text", "Fix fence", "--priority", "--json")
	out3, _, _ := runBujo(t, dir, "add", "--type", "task", "--text", "Plan vacation", "--json")
	runBujo(t, dir, "add", "--type", "event", "--text", "Dentist", "--time", "09:00")
	runBujo(t, dir, "add", "--type", "note", "--text", "Remember to call Mom")

	var e1, e2, e3 map[string]interface{}
	json.Unmarshal([]byte(out1), &e1)
	json.Unmarshal([]byte(out2), &e2)
	json.Unmarshal([]byte(out3), &e3)

	// 2. Complete one, cancel one, migrate one to future.
	runBujo(t, dir, "complete", e1["id"].(string))
	runBujo(t, dir, "cancel", e2["id"].(string))
	runBujo(t, dir, "migrate", e3["id"].(string), "--future", "--month", "2026-07", "--category", "travel")

	// 3. Set monthly theme.
	runBujo(t, dir, "monthly", "set", "--theme", "Integration test month")

	// 4. Create collection and add entry.
	runBujo(t, dir, "collection", "create", "Wines")
	runBujo(t, dir, "collection", "add", "Wines", "--entry", `{"name":"Chateau Margaux","year":"2015"}`)

	// 5. List and verify all statuses.
	listOut, _, _ := runBujo(t, dir, "list", "--json")
	var entries []map[string]interface{}
	json.Unmarshal([]byte(listOut), &entries)

	statusMap := make(map[string]string)
	for _, e := range entries {
		if id, ok := e["id"].(string); ok {
			statusMap[id] = e["status"].(string)
		}
	}

	if statusMap[e1["id"].(string)] != "completed" {
		t.Error("Buy milk should be completed")
	}
	if statusMap[e2["id"].(string)] != "cancelled" {
		t.Error("Fix fence should be cancelled")
	}
	if statusMap[e3["id"].(string)] != "migrated_to_future" {
		t.Error("Plan vacation should be migrated_to_future")
	}

	// 6. Verify future log.
	futOut, _, _ := runBujo(t, dir, "future", "list", "--json")
	var futItems []map[string]interface{}
	json.Unmarshal([]byte(futOut), &futItems)
	found := false
	for _, item := range futItems {
		if item["text"] == "Plan vacation" {
			found = true
			if item["category"] != "travel" {
				t.Errorf("future entry category = %v, want 'travel'", item["category"])
			}
		}
	}
	if !found {
		t.Error("Plan vacation not in future log")
	}

	// 7. Export.
	exportDir := t.TempDir()
	_, _, code := runBujo(t, dir, "export", "--target", exportDir)
	if code != 0 {
		t.Fatalf("export failed with code %d", code)
	}
	dailyFiles, _ := filepath.Glob(filepath.Join(exportDir, "Daily", "*.md"))
	if len(dailyFiles) == 0 {
		t.Error("export produced no daily files")
	}

	// 8. Search.
	searchOut, _, _ := runBujo(t, dir, "search", "milk")
	if !strings.Contains(searchOut, "Buy milk") {
		t.Error("search for 'milk' should find 'Buy milk'")
	}
}

