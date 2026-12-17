package cmd

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jefflaplante/aegis-plugin-sdk/plugintest"
	"github.com/jefflaplante/bujo/internal/store"
)

// The plugin end to end through a stand-in gateway: the built binary, the
// gateway's small environment, its checks on every answer.
func TestThroughTheGateway(t *testing.T) {
	bin := plugintest.Build(t, "..")
	home := t.TempDir()
	gateway := func(dir string) *plugintest.Gateway {
		return &plugintest.Gateway{Path: bin, Name: "bujo", Env: map[string]string{"BUJO_DIR": dir, "HOME": home}}
	}

	// No journal: the manifest fails, so the gateway does not load the plugin.
	var perr *plugintest.Error
	if _, err := gateway(filepath.Join(t.TempDir(), "none")).Manifest(); !errors.As(err, &perr) || !strings.Contains(err.Error(), "bujo init") {
		t.Fatalf("manifest without a journal: %v", err)
	}

	dir := filepath.Join(t.TempDir(), "journal")
	if _, err := store.Init(dir); err != nil {
		t.Fatal(err)
	}
	g := gateway(dir)

	// The agent logs a task.
	res, err := g.Agent("log", map[string]any{"text": "Order printer paper"}, true)
	if err != nil || !res.OK || !strings.Contains(res.Content, "Order printer paper") || !contains(res.Changed, "today") {
		t.Fatalf("agent log: %+v %v", res, err)
	}
	var e struct{ ID string }
	if err := json.Unmarshal(res.Data, &e); err != nil || e.ID == "" {
		t.Fatalf("log data: %s %v", res.Data, err)
	}

	// The owner taps it done.
	res, err = g.Tap("complete", map[string]any{"id": e.ID})
	if err != nil || !res.OK || !contains(res.Changed, "ritual") {
		t.Fatalf("tap complete: %+v %v", res, err)
	}

	// Refusals are tool failures: an id that is not there, an argument the
	// tool does not take.
	res, err = g.Agent("complete", map[string]any{"id": "zzzzzzzz"}, true)
	if err != nil || res.OK || !strings.Contains(res.Error, "no entry found") {
		t.Fatalf("unknown id: %+v %v", res, err)
	}
	res, err = g.Agent("list", map[string]any{"nope": 1}, true)
	if err != nil || res.OK || res.Error != `unknown argument "nope"` {
		t.Fatalf("unknown argument: %+v %v", res, err)
	}

	// paths: the plugin's own answer.
	res, err = g.Agent("paths", nil, true)
	if err != nil || !res.OK || !strings.Contains(res.Content, "run as: conduit plugin (CONDUIT_PLUGIN=bujo)") ||
		!strings.Contains(res.Content, "chosen by: $BUJO_DIR") {
		t.Fatalf("paths: %+v %v", res, err)
	}

	// A current gateway's collections tile opens sheets; a legacy one's does not.
	v, err := g.View("collections", nil)
	if err != nil || !v.OK {
		t.Fatalf("collections view: %+v %v", v, err)
	}
	if raw, _ := json.Marshal(v.Root); !strings.Contains(string(raw), `"sheet":{"args":{"name":"birthdays"},"view":"collection"}`) {
		t.Errorf("a current gateway's collections tile opens no sheet:\n%s", raw)
	}
	legacy := gateway(dir)
	legacy.Legacy = true
	v, err = legacy.View("collections", nil)
	if err != nil || !v.OK {
		t.Fatalf("legacy collections view: %+v %v", v, err)
	}
	if raw, _ := json.Marshal(v.Root); strings.Contains(string(raw), `"sheet"`) {
		t.Errorf("a legacy gateway's tile names a sheet:\n%s", raw)
	}
	if v, err = legacy.View("today", nil); err != nil || !v.OK || !strings.Contains(v.Title, "1 done") {
		t.Fatalf("legacy today view: %+v %v", v, err)
	}

	// A journal file that does not parse is a fault: a protocol failure,
	// which a device would retry, not a refusal.
	if err := os.WriteFile(filepath.Join(dir, "future.json"), []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if res, err := g.Agent("future_list", nil, true); !errors.As(err, &perr) || !strings.Contains(err.Error(), "parsing future.json") {
		t.Fatalf("corrupt file: %+v %v", res, err)
	}
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}
