package conduit

import (
	"encoding/json"
	"os"
	"path/filepath"

	"github.com/jefflaplante/aegis-plugin-sdk/datadir"
	"github.com/jefflaplante/aegis-plugin-sdk/pathsreport"
	"github.com/jefflaplante/bujo/internal/export"
)

// Dirs is where bujo keeps its journal: --dir, else $BUJO_DIR, else
// ~/.bujo. It is one home: bujo never reads $CONDUIT_PLUGIN_DATA, so the
// command line and the Conduit plugin use the same journal whenever they
// run as the same user. The exception is a household member's own instance
// (protocol.InstanceMember): datadir then gives the member's private
// directory and nothing else, so it can never be the owner's journal.
func Dirs() datadir.Spec {
	return datadir.Spec{Tool: "bujo", Env: "BUJO_DIR", Default: DefaultDir(), PluginData: false}
}

// DefaultDir is the journal's directory when nothing names another: ~/.bujo.
func DefaultDir() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ".bujo"
	}
	return filepath.Join(home, ".bujo")
}

// PathsReport says which journal a run uses and what chose it, given the
// --dir flag (empty when it was not given). It opens, locks and creates
// nothing.
func PathsReport(dirFlag, version string) *pathsreport.Report {
	r := Dirs().Report(dirFlag, version, "config.json", "entries")
	dir := r.Paths[0].Path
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
			target := export.ExpandHome(c.Export)
			source := "obsidian_export_path in config.json"
			if target != c.Export {
				source += " (" + c.Export + ")"
			}
			e := r.Add("Markdown export", target, source)
			if !filepath.IsAbs(target) {
				abs, _ := filepath.Abs(target)
				e.Note = "a relative path: from this working directory it is " + abs
			}
		} else {
			r.None("Markdown export", "none set (obsidian_export_path in config.json)")
		}
	}
	return r
}
