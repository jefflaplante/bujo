// Package export generates Obsidian-compatible Markdown files from bujo JSON data.
package export

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/jefflaplante/bujo/internal/model"
	"github.com/jefflaplante/bujo/internal/store"
)

// Exporter writes markdown files to an Obsidian vault directory.
type Exporter struct {
	Store   *store.Store
	OutDir  string // target Obsidian directory
	Verbose bool
}

// New creates an Exporter. A target that starts with ~ is under the home
// directory: the config's default is "~/obsidian/BuJo", and a path that
// arrives from the config file or a plugin call was never through a shell.
func New(s *store.Store, outDir string) *Exporter {
	return &Exporter{Store: s, OutDir: ExpandHome(outDir)}
}

// ExpandHome turns "~" and "~/rest" into the home directory and a path
// under it. Anything else, "~user/rest" included, is returned as it is.
func ExpandHome(path string) string {
	if path != "~" && !strings.HasPrefix(path, "~/") {
		return path
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return path
	}
	return filepath.Join(home, strings.TrimPrefix(path, "~"))
}

// ExportAll generates all markdown views: daily, weekly, monthly, yearly,
// future log, and collections, then repoints the TODAY.md shortcut at the
// vault root so it always opens the current day's page.
func (e *Exporter) ExportAll() error {
	if err := e.ExportDailyLogs(); err != nil {
		return fmt.Errorf("daily export: %w", err)
	}
	if err := e.ExportWeeklyRollups(); err != nil {
		return fmt.Errorf("weekly export: %w", err)
	}
	if err := e.ExportMonthlyLogs(); err != nil {
		return fmt.Errorf("monthly export: %w", err)
	}
	if err := e.ExportYearly(); err != nil {
		return fmt.Errorf("yearly export: %w", err)
	}
	if err := e.ExportFutureLog(); err != nil {
		return fmt.Errorf("future export: %w", err)
	}
	if err := e.ExportCollections(); err != nil {
		return fmt.Errorf("collections export: %w", err)
	}
	if err := e.RefreshTodayLink(); err != nil {
		return fmt.Errorf("TODAY.md link: %w", err)
	}
	return nil
}

// writeFile creates parent dirs and writes content.
func (e *Exporter) writeFile(relPath, content string) error {
	path := filepath.Join(e.OutDir, relPath)
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	if e.Verbose {
		fmt.Printf("  → %s\n", relPath)
	}
	return os.WriteFile(path, []byte(content), 0644)
}

// ─── Daily Logs ─────────────────────────────────────────────────────────────

// ExportDailyLogs writes one markdown file per day that has entries.
// Files land in Daily/YYYY-MM-DD.md
func (e *Exporter) ExportDailyLogs() error {
	dl, err := e.daily()
	if err != nil {
		return err
	}

	// Group entries by date.
	byDate := make(map[string][]model.Entry)
	for _, entry := range dl.Entries {
		byDate[entry.Date] = append(byDate[entry.Date], entry)
	}

	for date, entries := range byDate {
		md := renderDailyMarkdown(date, entries)
		path := fmt.Sprintf("Daily/%s.md", date)
		if err := e.writeFile(path, md); err != nil {
			return err
		}
	}
	return nil
}

func renderDailyMarkdown(date string, entries []model.Entry) string {
	var b strings.Builder

	t, err := time.Parse("2006-01-02", date)
	if err == nil {
		b.WriteString(fmt.Sprintf("# %s — %s\n\n", date, t.Format("Monday")))
	} else {
		b.WriteString(fmt.Sprintf("# %s\n\n", date))
	}

	// Group by type.
	var tasks, events, notes []model.Entry
	for _, e := range entries {
		switch e.Type {
		case model.TypeTask:
			tasks = append(tasks, e)
		case model.TypeEvent:
			events = append(events, e)
		case model.TypeNote:
			notes = append(notes, e)
		}
	}

	if len(tasks) > 0 {
		b.WriteString("## Tasks\n\n")
		for _, t := range tasks {
			b.WriteString(renderTaskLine(t))
		}
		b.WriteString("\n")
	}

	if len(events) > 0 {
		b.WriteString("## Events\n\n")
		for _, ev := range events {
			line := fmt.Sprintf("- ◎ %s", ev.Text)
			if ev.Time != "" {
				line += fmt.Sprintf(" @ %s", ev.Time)
			}
			b.WriteString(line + "\n")
		}
		b.WriteString("\n")
	}

	if len(notes) > 0 {
		b.WriteString("## Notes\n\n")
		for _, n := range notes {
			b.WriteString(fmt.Sprintf("- %s\n", n.Text))
		}
		b.WriteString("\n")
	}

	return b.String()
}

func renderTaskLine(t model.Entry) string {
	check := "[ ]"
	if t.Status == model.StatusCompleted {
		check = "[x]"
	} else if t.Status == model.StatusCancelled {
		check = "[-]"
	} else if t.Status == model.StatusMigrated {
		check = "[>]"
	} else if t.Status == model.StatusScheduled {
		check = "[<]"
	}

	line := fmt.Sprintf("- %s %s", check, t.Text)
	if t.Has(model.SigPriority) {
		line += " !"
	}
	if len(t.Tags) > 0 {
		line += "  " + renderTags(t.Tags)
	}
	if t.From != "" {
		line += "  *(migrated here)*"
	}
	return line + "\n"
}

func renderTags(tags []string) string {
	parts := make([]string, len(tags))
	for i, t := range tags {
		parts[i] = "#" + t
	}
	return strings.Join(parts, " ")
}

// ─── Weekly Rollups ─────────────────────────────────────────────────────────

// ExportWeeklyRollups generates Weekly/YYYY-WNN.md for each ISO week
// that has daily entries. Aggregates task stats.
func (e *Exporter) ExportWeeklyRollups() error {
	dl, err := e.daily()
	if err != nil {
		return err
	}

	// Group entries by ISO week.
	type weekKey struct {
		year int
		week int
	}
	byWeek := make(map[weekKey][]model.Entry)
	for _, entry := range dl.Entries {
		t, err := time.Parse("2006-01-02", entry.Date)
		if err != nil {
			continue
		}
		y, w := t.ISOWeek()
		k := weekKey{y, w}
		byWeek[k] = append(byWeek[k], entry)
	}

	for k, entries := range byWeek {
		md := renderWeeklyMarkdown(k.year, k.week, entries)
		path := fmt.Sprintf("Weekly/%d-W%02d.md", k.year, k.week)
		if err := e.writeFile(path, md); err != nil {
			return err
		}
	}
	return nil
}

func renderWeeklyMarkdown(year, week int, entries []model.Entry) string {
	var b strings.Builder
	b.WriteString(fmt.Sprintf("# Week %d, %d\n\n", week, year))

	// Stats.
	var total, completed, cancelled, open, migrated int
	for _, e := range entries {
		if e.Type != model.TypeTask {
			continue
		}
		total++
		switch e.Status {
		case model.StatusCompleted:
			completed++
		case model.StatusCancelled:
			cancelled++
		case model.StatusMigrated, model.StatusScheduled:
			migrated++
		default:
			open++
		}
	}

	b.WriteString("## Summary\n\n")
	b.WriteString("| Total | Completed | Open | Cancelled | Migrated |\n")
	b.WriteString("| --- | --- | --- | --- | --- |\n")
	b.WriteString(fmt.Sprintf("| %d | %d | %d | %d | %d |\n\n", total, completed, open, cancelled, migrated))

	// Group by date.
	byDate := make(map[string][]model.Entry)
	for _, entry := range entries {
		byDate[entry.Date] = append(byDate[entry.Date], entry)
	}
	dates := make([]string, 0, len(byDate))
	for d := range byDate {
		dates = append(dates, d)
	}
	sort.Strings(dates)

	for _, date := range dates {
		dayEntries := byDate[date]
		t, _ := time.Parse("2006-01-02", date)
		b.WriteString(fmt.Sprintf("### %s — %s\n\n", date, t.Format("Monday")))
		for _, entry := range dayEntries {
			if entry.Type == model.TypeTask {
				b.WriteString(renderTaskLine(entry))
			} else if entry.Type == model.TypeEvent {
				line := fmt.Sprintf("- ◎ %s", entry.Text)
				if entry.Time != "" {
					line += fmt.Sprintf(" @ %s", entry.Time)
				}
				b.WriteString(line + "\n")
			} else {
				b.WriteString(fmt.Sprintf("- %s\n", entry.Text))
			}
		}
		b.WriteString("\n")
	}

	return b.String()
}

// ─── Monthly Logs ───────────────────────────────────────────────────────────

// ExportMonthlyLogs merges monthly.json editorial content with daily.json
// task stats. Writes Monthly/YYYY-MM.md
func (e *Exporter) ExportMonthlyLogs() error {
	mf, err := e.Store.LoadMonthly()
	if err != nil {
		return err
	}
	dl, err := e.daily()
	if err != nil {
		return err
	}

	// Find all months with either editorial content or daily entries.
	months := make(map[string]bool)
	for _, m := range mf.Months {
		months[m.Month] = true
	}
	for _, entry := range dl.Entries {
		if len(entry.Date) >= 7 {
			months[entry.Date[:7]] = true
		}
	}

	for month := range months {
		var ml *model.MonthlyLog
		for i := range mf.Months {
			if mf.Months[i].Month == month {
				ml = &mf.Months[i]
				break
			}
		}

		// Count tasks for this month.
		var total, completed, open, cancelled int
		for _, entry := range dl.Entries {
			if entry.Type != model.TypeTask {
				continue
			}
			if len(entry.Date) >= 7 && entry.Date[:7] == month {
				total++
				switch entry.Status {
				case model.StatusCompleted:
					completed++
				case model.StatusCancelled:
					cancelled++
				default:
					open++
				}
			}
		}

		md := renderMonthlyMarkdown(month, ml, total, completed, open, cancelled)
		path := fmt.Sprintf("Monthly/%s.md", month)
		if err := e.writeFile(path, md); err != nil {
			return err
		}
	}
	return nil
}

func renderMonthlyMarkdown(month string, ml *model.MonthlyLog, total, completed, open, cancelled int) string {
	var b strings.Builder

	t, err := time.Parse("2006-01", month)
	if err == nil {
		b.WriteString(fmt.Sprintf("# %s\n\n", t.Format("January 2006")))
	} else {
		b.WriteString(fmt.Sprintf("# %s\n\n", month))
	}

	if ml != nil {
		if ml.Theme != "" {
			b.WriteString(fmt.Sprintf("**Theme:** %s\n\n", ml.Theme))
		}
		if ml.Focus != "" {
			b.WriteString(fmt.Sprintf("**Focus:** %s\n\n", ml.Focus))
		}
		if len(ml.Goals) > 0 {
			b.WriteString("## Goals\n\n")
			for _, g := range ml.Goals {
				b.WriteString(fmt.Sprintf("- %s\n", g))
			}
			b.WriteString("\n")
		}
	}

	if total > 0 {
		b.WriteString("## Task Summary\n\n")
		b.WriteString("| Total | Completed | Open | Cancelled |\n")
		b.WriteString("| --- | --- | --- | --- |\n")
		b.WriteString(fmt.Sprintf("| %d | %d | %d | %d |\n\n", total, completed, open, cancelled))
	}

	if ml != nil && ml.Reflection != "" {
		b.WriteString("## Reflection\n\n")
		b.WriteString(ml.Reflection + "\n\n")
	}

	return b.String()
}

// ─── Yearly ─────────────────────────────────────────────────────────────────

// ExportYearly generates Yearly/YYYY.md from monthly entries.
func (e *Exporter) ExportYearly() error {
	mf, err := e.Store.LoadMonthly()
	if err != nil {
		return err
	}
	dl, err := e.daily()
	if err != nil {
		return err
	}

	// Discover all years.
	years := make(map[string]bool)
	for _, m := range mf.Months {
		if len(m.Month) >= 4 {
			years[m.Month[:4]] = true
		}
	}
	for _, entry := range dl.Entries {
		if len(entry.Date) >= 4 {
			years[entry.Date[:4]] = true
		}
	}

	for year := range years {
		var b strings.Builder
		b.WriteString(fmt.Sprintf("# %s\n\n", year))

		// Monthly summaries.
		b.WriteString("## Monthly Overview\n\n")
		b.WriteString("| Month | Theme | Tasks | Completed |\n")
		b.WriteString("| --- | --- | --- | --- |\n")

		for m := 1; m <= 12; m++ {
			month := fmt.Sprintf("%s-%02d", year, m)
			var ml *model.MonthlyLog
			for i := range mf.Months {
				if mf.Months[i].Month == month {
					ml = &mf.Months[i]
					break
				}
			}

			var total, completed int
			for _, entry := range dl.Entries {
				if entry.Type == model.TypeTask && len(entry.Date) >= 7 && entry.Date[:7] == month {
					total++
					if entry.Status == model.StatusCompleted {
						completed++
					}
				}
			}

			if ml == nil && total == 0 {
				continue
			}

			t, _ := time.Parse("2006-01", month)
			theme := ""
			if ml != nil {
				theme = ml.Theme
			}
			b.WriteString(fmt.Sprintf("| %s | %s | %d | %d |\n", t.Format("January"), theme, total, completed))
		}
		b.WriteString("\n")

		path := fmt.Sprintf("Yearly/%s.md", year)
		if err := e.writeFile(path, b.String()); err != nil {
			return err
		}
	}
	return nil
}

// ─── Future Log ─────────────────────────────────────────────────────────────

// daily returns every day entry, in day then logging order.
func (e *Exporter) daily() (*struct{ Entries []model.Entry }, error) {
	es, err := e.Store.List(store.Filter{})
	if err != nil {
		return nil, err
	}
	return &struct{ Entries []model.Entry }{es}, nil
}

// ExportFutureLog writes Future Log.md
func (e *Exporter) ExportFutureLog() error {
	items, err := e.Store.List(store.Filter{Scope: model.ScopeFuture})
	if err != nil {
		return err
	}
	var b strings.Builder
	b.WriteString("# Future Log\n\n")
	month := "-"
	for _, item := range items {
		if item.Month != month {
			if month != "-" {
				b.WriteString("\n")
			}
			month = item.Month
			if t, err := time.Parse("2006-01", month); err == nil {
				b.WriteString(fmt.Sprintf("## %s\n\n", t.Format("January 2006")))
			} else {
				b.WriteString("## Someday\n\n")
			}
		}
		b.WriteString(renderTaskLine(item))
	}
	if len(items) > 0 {
		b.WriteString("\n")
	}
	return e.writeFile("Future Log.md", b.String())
}

// ─── Collections ────────────────────────────────────────────────────────────

// ExportCollections writes Collections/<name>.md for each collection.
func (e *Exporter) ExportCollections() error {
	idx, err := e.Store.Collections()
	if err != nil {
		return err
	}
	for _, meta := range idx.Collections {
		meta := meta
		var b strings.Builder
		b.WriteString(fmt.Sprintf("# %s\n\n", meta.Name))
		if meta.Description != "" {
			b.WriteString(fmt.Sprintf("*%s*\n\n", meta.Description))
		}
		switch meta.Kind {
		case model.KindTracker:
			days, err := e.Store.TrackerDays(meta.Slug)
			if err != nil {
				return err
			}
			list := make([]string, 0, len(days))
			for d := range days {
				list = append(list, d)
			}
			sort.Strings(list)
			for _, d := range list {
				b.WriteString("- [x] " + d + "\n")
			}
		default:
			page, err := e.Store.CollectionPage(&meta)
			if err != nil {
				return fmt.Errorf("loading collection %q: %w", meta.Name, err)
			}
			for _, entry := range page.Entries {
				b.WriteString(renderTaskLine(entry))
			}
			b.WriteString(renderRecords(page.Records))
			if len(page.Entries) == 0 && len(page.Records) == 0 {
				b.WriteString("*No entries yet.*\n")
			}
		}
		if err := e.writeFile(fmt.Sprintf("Collections/%s.md", meta.Name), b.String()); err != nil {
			return err
		}
	}
	return nil
}

// renderRecords renders freeform records as a Markdown table.
func renderRecords(records []map[string]any) string {
	if len(records) == 0 {
		return ""
	}
	var b strings.Builder
	headerSet := make(map[string]bool)
	var headers []string
	for _, entry := range records {
		for k := range entry {
			if k != store.RecordIDKey && !headerSet[k] {
				headerSet[k] = true
				headers = append(headers, k)
			}
		}
	}
	sort.Strings(headers)
	b.WriteString("| " + strings.Join(headers, " | ") + " |\n")
	seps := make([]string, len(headers))
	for i := range seps {
		seps[i] = "---"
	}
	b.WriteString("| " + strings.Join(seps, " | ") + " |\n")
	for _, entry := range records {
		row := make([]string, len(headers))
		for i, h := range headers {
			if v, ok := entry[h]; ok {
				row[i] = fmt.Sprintf("%v", v)
			}
		}
		b.WriteString("| " + strings.Join(row, " | ") + " |\n")
	}
	b.WriteString("\n")
	return b.String()
}
