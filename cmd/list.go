package cmd

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/jefflaplante/bujo/internal/model"
	"github.com/jefflaplante/bujo/internal/store"
	"github.com/spf13/cobra"
)

var (
	listDate   string
	listRange  string
	listStatus string
	listType   string
	listTag    string
)

var listCmd = &cobra.Command{
	Use:   "list",
	Short: "List daily log entries",
	Long: `List entries from the daily log, optionally filtered by date, range, status, type, or tag.

Defaults to today's entries. Entries are grouped by type in BuJo order:
Tasks (with signifiers), Events, then Notes.

BuJo signifiers:
  - [ ]  open task
  - [x]  completed task
  - [-]  cancelled task
  - [>]  migrated to future
  - ○    event
  - —    note`,
	Example: `  bujo list
  bujo list --date yesterday
  bujo list --date week
  bujo list --range 2026-03-24:2026-03-28
  bujo list --status open
  bujo list --type task --tag infra
  bujo list --json`,
	RunE: func(cmd *cobra.Command, args []string) error {
		s := store.New(ResolveDir())
		if !s.IsInitialized() {
			fmt.Fprintln(os.Stderr, "error: bujo is not initialized — run `bujo init` first")
			os.Exit(5)
		}

		dateFrom, dateTo, err := resolveDateRange(listRange, listDate)
		if err != nil {
			return fmt.Errorf("invalid date/range: %w", err)
		}

		status := model.EntryStatus(listStatus)
		entryType := model.EntryType(listType)

		entries, err := s.ListEntries(dateFrom, dateTo, status, entryType, listTag)
		if err != nil {
			return fmt.Errorf("listing entries: %w", err)
		}

		if jsonOut {
			enc := json.NewEncoder(os.Stdout)
			enc.SetIndent("", "  ")
			return enc.Encode(entries)
		}

		printEntriesMarkdown(entries, dateFrom, dateTo)
		return nil
	},
}

func init() {
	listCmd.Flags().StringVar(&listDate, "date", "today", `date to list: "today", "yesterday", "week", or YYYY-MM-DD`)
	listCmd.Flags().StringVar(&listRange, "range", "", "explicit date range YYYY-MM-DD:YYYY-MM-DD (overrides --date)")
	listCmd.Flags().StringVar(&listStatus, "status", "", "filter by status: open, completed, cancelled, migrated_to_future, logged")
	listCmd.Flags().StringVar(&listType, "type", "", "filter by type: task, event, note")
	listCmd.Flags().StringVar(&listTag, "tag", "", "filter by tag")
	rootCmd.AddCommand(listCmd)
}

// resolveDateRange converts --range or --date flags into (dateFrom, dateTo) strings.
func resolveDateRange(rangeFlag, dateFlag string) (string, string, error) {
	today := time.Now().Format("2006-01-02")

	if rangeFlag != "" {
		parts := strings.SplitN(rangeFlag, ":", 2)
		if len(parts) != 2 {
			return "", "", fmt.Errorf("range must be YYYY-MM-DD:YYYY-MM-DD, got %q", rangeFlag)
		}
		if _, err := time.Parse("2006-01-02", parts[0]); err != nil {
			return "", "", fmt.Errorf("invalid start date %q", parts[0])
		}
		if _, err := time.Parse("2006-01-02", parts[1]); err != nil {
			return "", "", fmt.Errorf("invalid end date %q", parts[1])
		}
		return parts[0], parts[1], nil
	}

	switch dateFlag {
	case "today", "":
		return today, today, nil
	case "yesterday":
		yest := time.Now().AddDate(0, 0, -1).Format("2006-01-02")
		return yest, yest, nil
	case "week":
		now := time.Now()
		// Monday of the current ISO week
		weekday := int(now.Weekday())
		if weekday == 0 {
			weekday = 7 // Sunday → treat as day 7
		}
		monday := now.AddDate(0, 0, -(weekday - 1))
		sunday := monday.AddDate(0, 0, 6)
		return monday.Format("2006-01-02"), sunday.Format("2006-01-02"), nil
	default:
		// Explicit YYYY-MM-DD
		if _, err := time.Parse("2006-01-02", dateFlag); err != nil {
			return "", "", fmt.Errorf("unrecognised date %q (use YYYY-MM-DD, today, yesterday, or week)", dateFlag)
		}
		return dateFlag, dateFlag, nil
	}
}

// taskSignifier returns the BuJo markdown signifier for a task status.
func taskSignifier(status model.EntryStatus) string {
	switch status {
	case model.StatusCompleted:
		return "- [x]"
	case model.StatusCancelled:
		return "- [-]"
	case model.StatusMigratedToFuture:
		return "- [>]"
	default:
		return "- [ ]"
	}
}

// printEntriesMarkdown renders entries grouped by type in BuJo order.
func printEntriesMarkdown(entries []model.Entry, dateFrom, dateTo string) {
	label := dateFrom
	if dateTo != "" && dateTo != dateFrom {
		label = dateFrom + " → " + dateTo
	}

	fmt.Printf("## BuJo — %s\n\n", label)

	tasks := filterByType(entries, model.TypeTask)
	events := filterByType(entries, model.TypeEvent)
	notes := filterByType(entries, model.TypeNote)

	if len(tasks) == 0 && len(events) == 0 && len(notes) == 0 {
		fmt.Println("_No entries found._")
		return
	}

	if len(tasks) > 0 {
		fmt.Print("### Tasks\n\n")
		for _, e := range tasks {
			sig := taskSignifier(e.Status)
			priority := ""
			if e.Priority {
				priority = " !"
			}
			tags := ""
			if len(e.Tags) > 0 {
				tags = "  `" + strings.Join(e.Tags, "` `") + "`"
			}
			fmt.Printf("%s %s%s  (%s)%s\n", sig, e.Text, priority, e.ID[:6], tags)
		}
		fmt.Println()
	}

	if len(events) > 0 {
		fmt.Print("### Events\n\n")
		for _, e := range events {
			timeStr := ""
			if e.Time != "" {
				timeStr = " @ " + e.Time
			}
			tags := ""
			if len(e.Tags) > 0 {
				tags = "  `" + strings.Join(e.Tags, "` `") + "`"
			}
			fmt.Printf("- ○ %s%s  (%s)%s\n", e.Text, timeStr, e.ID[:6], tags)
		}
		fmt.Println()
	}

	if len(notes) > 0 {
		fmt.Print("### Notes\n\n")
		for _, e := range notes {
			tags := ""
			if len(e.Tags) > 0 {
				tags = "  `" + strings.Join(e.Tags, "` `") + "`"
			}
			fmt.Printf("- — %s  (%s)%s\n", e.Text, e.ID[:6], tags)
		}
		fmt.Println()
	}
}

func filterByType(entries []model.Entry, t model.EntryType) []model.Entry {
	var out []model.Entry
	for _, e := range entries {
		if e.Type == t {
			out = append(out, e)
		}
	}
	return out
}
