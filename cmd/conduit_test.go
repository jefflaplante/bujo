package cmd

import (
	"encoding/json"
	"os"
	"os/exec"
	"strings"
	"testing"
)

// runConduit runs `bujo conduit <args>` with stdin, as Conduit does.
func runConduit(t *testing.T, dir, stdin string, args ...string) (string, string, int) {
	t.Helper()
	cmd := exec.Command(testBinary, append([]string{"conduit"}, args...)...)
	cmd.Env = append(os.Environ(), "BUJO_DIR="+dir,
		"GIT_AUTHOR_NAME=test", "GIT_AUTHOR_EMAIL=test@test",
		"GIT_COMMITTER_NAME=test", "GIT_COMMITTER_EMAIL=test@test")
	cmd.Stdin = strings.NewReader(stdin)
	var stdout, stderr strings.Builder
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	code := 0
	if err := cmd.Run(); err != nil {
		ee, ok := err.(*exec.ExitError)
		if !ok {
			t.Fatalf("run: %v", err)
		}
		code = ee.ExitCode()
	}
	return stdout.String(), stderr.String(), code
}

func TestIntegration_ConduitProtocol(t *testing.T) {
	dir := initBujoDir(t)

	out, _, code := runConduit(t, dir, "", "manifest")
	var m struct {
		Protocol int
		Name     string
		Tools    []struct{ Name string }
	}
	if code != 0 || json.Unmarshal([]byte(out), &m) != nil || m.Protocol != 1 || m.Name != "bujo" || len(m.Tools) == 0 {
		t.Fatalf("manifest (exit %d): %s", code, out)
	}

	out, _, code = runConduit(t, dir, `{"protocol":1,"tool":"add","args":{"text":"Water plants"}}`, "call", "add")
	var res struct {
		OK      bool
		Content string
		Error   string
		Data    struct{ ID string }
	}
	if code != 0 || json.Unmarshal([]byte(out), &res) != nil || !res.OK || res.Data.ID == "" {
		t.Fatalf("call add (exit %d): %s", code, out)
	}

	// A tool-level failure is ok:false with exit status 0.
	out, _, code = runConduit(t, dir, `{"args":{"id":"zzzz"}}`, "call", "complete")
	if code != 0 || !strings.Contains(out, `"ok":false`) {
		t.Fatalf("call complete unknown id (exit %d): %s", code, out)
	}

	// Protocol failures exit non-zero with the reason on stderr.
	for _, tc := range []struct {
		stdin string
		args  []string
		want  string
	}{
		{`{}`, []string{"call", "nope"}, "unknown tool"},
		{`{"protocol":2}`, []string{"call", "list"}, "not supported"},
		{`{"tool":"add"}`, []string{"call", "list"}, "names tool"},
		{`not json`, []string{"call", "list"}, "parsing request"},
		{``, []string{"view", "nope"}, "unknown view"},
	} {
		_, stderr, code := runConduit(t, dir, tc.stdin, tc.args...)
		if code == 0 || !strings.Contains(stderr, tc.want) {
			t.Errorf("%v: exit %d stderr %q, want %q", tc.args, code, stderr, tc.want)
		}
	}

	out, _, code = runConduit(t, dir, "", "view", "today")
	if code != 0 || !strings.Contains(out, "Water plants") || !strings.Contains(out, `"type":"list"`) {
		t.Fatalf("view today (exit %d): %s", code, out)
	}
}

// Conduit runs a model's parallel tool calls as parallel processes: every
// add must land, and the journal must stay valid JSON.
func TestIntegration_ConduitConcurrentCalls(t *testing.T) {
	dir := initBujoDir(t)
	const n = 8
	errs := make(chan string, n)
	for i := 0; i < n; i++ {
		go func(i int) {
			req := `{"protocol":1,"tool":"add","args":{"text":"Task ` + string(rune('A'+i)) + `"}}`
			out, stderr, code := runConduit(t, dir, req, "call", "add")
			if code != 0 || !strings.Contains(out, `"ok":true`) {
				errs <- out + stderr
				return
			}
			errs <- ""
		}(i)
	}
	for i := 0; i < n; i++ {
		if e := <-errs; e != "" {
			t.Errorf("concurrent add failed: %s", e)
		}
	}
	out, _, code := runConduit(t, dir, `{"protocol":1,"tool":"list","args":{}}`, "call", "list")
	var res struct {
		OK   bool
		Data []struct{ Text string }
	}
	if code != 0 || json.Unmarshal([]byte(out), &res) != nil || !res.OK {
		t.Fatalf("list after concurrent adds (exit %d): %s", code, out)
	}
	if len(res.Data) != n {
		t.Fatalf("got %d entries after %d concurrent adds: %s", len(res.Data), n, out)
	}
}

// An uninitialized journal fails the manifest, so Conduit reports the plugin
// as not loaded instead of offering tools that cannot work; nothing is created.
func TestIntegration_ConduitManifestUninitialized(t *testing.T) {
	dir := t.TempDir() + "/journal"
	out, stderr, code := runConduit(t, dir, "", "manifest")
	if code == 0 || out != "" || !strings.Contains(stderr, "bujo init --dir "+dir) {
		t.Fatalf("manifest on missing journal: exit %d, stdout %q, stderr %q", code, out, stderr)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("manifest created %s (err %v)", dir, err)
	}
}
