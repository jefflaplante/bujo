package export

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// todayLinkName is the Obsidian shortcut file at the vault root.
const todayLinkName = "TODAY.md"

// RefreshTodayLink repoints <vault>/TODAY.md at the current day's export,
// so an Obsidian link to it always opens "today".
//
// Choice on a missing day file: if nothing is logged today, the link falls
// back to the newest day file that exists. TODAY.md should never dangle —
// a broken link in the vault is worse than a link to yesterday. A journal
// with no day files at all gets no TODAY.md; there is nothing to point at.
//
// The update is atomic (symlink to a temp name, then rename over the
// target) and idempotent: a link that already points at the right file is
// left alone, so repeated exports do not churn the file watcher.
func (e *Exporter) RefreshTodayLink() error {
	today := e.Store.Today()
	want := fmt.Sprintf("Daily/%s.md", today)
	if _, err := os.Stat(filepath.Join(e.OutDir, want)); err != nil {
		// No file for today: fall back to the newest day file present.
		days, err := e.dayFiles()
		if err != nil {
			return err
		}
		if len(days) == 0 {
			return nil // nothing to point at; skip entirely
		}
		want = "Daily/" + days[len(days)-1]
	}
	link := filepath.Join(e.OutDir, todayLinkName)
	if cur, err := os.Readlink(link); err == nil && cur == want {
		return nil // already correct: leave the inode untouched
	}
	tmp := link + ".tmp"
	_ = os.Remove(tmp)
	if err := os.Symlink(want, tmp); err != nil {
		return err
	}
	if err := os.Rename(tmp, link); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if e.Verbose {
		fmt.Printf("  → %s -> %s\n", todayLinkName, want)
	}
	return nil
}

// dayFiles lists the exported day file names (not paths), sorted oldest to
// newest — plain YYYY-MM-DD sorts chronologically.
func (e *Exporter) dayFiles() ([]string, error) {
	ents, err := os.ReadDir(filepath.Join(e.OutDir, "Daily"))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var days []string
	for _, ent := range ents {
		name := ent.Name()
		if ent.IsDir() || !strings.HasSuffix(name, ".md") {
			continue
		}
		stem := strings.TrimSuffix(name, ".md")
		if _, err := time.Parse("2006-01-02", stem); err != nil {
			continue // not a day file; leave it out of the fallback pool
		}
		days = append(days, name)
	}
	sort.Strings(days)
	return days, nil
}
