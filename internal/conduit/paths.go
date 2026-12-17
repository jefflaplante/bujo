package conduit

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"github.com/jefflaplante/bujo/internal/pathsreport"
)

// DefaultDir is the journal's directory when nothing names another: ~/.bujo.
func DefaultDir() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ".bujo"
	}
	return filepath.Join(home, ".bujo")
}

// PathsReport says which journal a run uses and what chose it: dir is the
// data directory in effect, source what named it (--dir, $BUJO_DIR, the
// default). It opens, locks and creates nothing.
func PathsReport(dir, source, version string) *pathsreport.Report {
	r := pathsreport.New("bujo", version)
	if source == "" {
		source = "given by the caller"
	}
	r.Add("data directory", dir, source)
	cfg := r.Add("config file", filepath.Join(dir, "config.json"), "")
	if !cfg.Exists {
		cfg.Note = "no journal here: run `bujo init`"
	}
	r.Add("entries", filepath.Join(dir, "entries"), "")
	r.Add("event log", filepath.Join(dir, "events"), "")
	git := r.Add("git history", filepath.Join(dir, ".git"), "")
	if !git.Exists && cfg.Exists {
		git.Note = "this journal is not a git repository: changes are not committed"
	}
	// The export target is a setting in the journal's own config file.
	if data, err := os.ReadFile(filepath.Join(dir, "config.json")); err == nil {
		var c struct {
			Export string `json:"obsidian_export_path"`
		}
		if json.Unmarshal(data, &c) == nil && c.Export != "" {
			e := r.Add("Markdown export", c.Export, "obsidian_export_path in config.json")
			if !filepath.IsAbs(c.Export) {
				abs, _ := filepath.Abs(c.Export)
				e.Note = "a relative path: from this working directory it is " + abs
				if strings.HasPrefix(c.Export, "~") {
					r.Warn("The export path %q starts with ~, which bujo does not expand: `bujo export` writes to a directory literally named ~ under the working directory (%s). Set an absolute path with `bujo config set`.", c.Export, abs)
				}
			}
		} else {
			r.None("Markdown export", "none set (obsidian_export_path in config.json)")
		}
	}
	r.AddEnv("BUJO_DIR", "CONDUIT_PLUGIN_DATA", "CONDUIT_DATA_DIR")

	cands := []pathsreport.Candidate{{Path: DefaultDir(), Why: "default location"}}
	if d := os.Getenv("BUJO_DIR"); d != "" {
		cands = append(cands, pathsreport.Candidate{Path: d, Why: "$BUJO_DIR"})
	}
	cands = append(cands, pathsreport.ConduitCandidates("bujo")...)
	r.AddOthers(dir, cands, []string{"config.json", "entries"}, func(p string) string {
		return "bujo --dir " + p + " <command>, or set BUJO_DIR=" + p
	})
	if r.RunAs != "conduit plugin" {
		r.Note("bujo does not read $CONDUIT_PLUGIN_DATA: the Conduit plugin uses the BUJO_DIR in its config entry's env, else ~/.bujo of the user the gateway runs as. `conduit plugins call bujo paths` shows the plugin's own answer.")
	}
	return r
}

func toolPaths(p *Plugin, raw json.RawMessage) (*CallResult, error) {
	if err := decode(raw, &struct{}{}); err != nil {
		return nil, err
	}
	r := PathsReport(p.Store.Dir, p.DirSource, p.Version)
	return &CallResult{Content: r.Text(), Data: r}, nil
}
