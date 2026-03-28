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
	addType     string
	addText     string
	addDate     string
	addTime     string
	addPriority bool
	addTags     string
)

var addCmd = &cobra.Command{
	Use:   "add",
	Short: "Add a new entry (task, event, or note) to the daily log",
	Long: `Add a task, event, or note to the daily log.

Tasks are actionable items with a lifecycle (open → completed/cancelled/migrated).
Events are time-anchored occurrences — use --time for a specific time.
Notes are freeform observations with no actionable lifecycle.

The entry is committed to git automatically.`,
	Example: `  bujo add --type task --text "Fix the roof"
  bujo add --type task --text "Fix the roof" --date 2026-03-28 --priority --tags infra,house
  bujo add --type event --text "Team standup" --time 09:00
  bujo add --type note --text "Remember to call the contractor"
  bujo add --type task --text "Buy groceries" --json`,
	RunE: func(cmd *cobra.Command, args []string) error {
		// Validate --type
		entryType := model.EntryType(addType)
		switch entryType {
		case model.TypeTask, model.TypeEvent, model.TypeNote:
			// valid
		default:
			fmt.Fprintf(os.Stderr, "error: --type must be one of: task, event, note (got %q)\n", addType)
			os.Exit(1)
		}

		// Validate --text
		if strings.TrimSpace(addText) == "" {
			fmt.Fprintf(os.Stderr, "error: --text is required\n")
			os.Exit(1)
		}

		// Default --date to today
		date := addDate
		if date == "" {
			date = time.Now().Format("2006-01-02")
		}

		// Validate date format
		if _, err := time.Parse("2006-01-02", date); err != nil {
			fmt.Fprintf(os.Stderr, "error: --date must be YYYY-MM-DD (got %q)\n", date)
			os.Exit(1)
		}

		// Validate --time if provided
		if addTime != "" {
			if _, err := time.Parse("15:04", addTime); err != nil {
				fmt.Fprintf(os.Stderr, "error: --time must be HH:MM (got %q)\n", addTime)
				os.Exit(1)
			}
		}

		// Parse tags
		var tags []string
		if addTags != "" {
			for _, t := range strings.Split(addTags, ",") {
				t = strings.TrimSpace(t)
				if t != "" {
					tags = append(tags, t)
				}
			}
		}

		// Get store
		s := store.New(ResolveDir())
		if !s.IsInitialized() {
			fmt.Fprintln(os.Stderr, "error: bujo not initialized — run `bujo init` first")
			os.Exit(5)
		}

		entry, err := s.AddEntry(entryType, addText, date, addTime, addPriority, tags)
		if err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			os.Exit(1)
		}

		if jsonOut {
			enc := json.NewEncoder(os.Stdout)
			enc.SetIndent("", "  ")
			return enc.Encode(entry)
		}

		// Markdown output
		fmt.Println(renderEntry(entry))
		return nil
	},
}

// renderEntry formats a single Entry as a markdown line with metadata.
func renderEntry(e *model.Entry) string {
	var b strings.Builder

	// Type sigil
	switch e.Type {
	case model.TypeTask:
		switch e.Status {
		case model.StatusCompleted:
			b.WriteString("- [x] ")
		case model.StatusCancelled:
			b.WriteString("- [-] ")
		case model.StatusMigratedToFuture:
			b.WriteString("- [>] ")
		default:
			b.WriteString("- [ ] ")
		}
	case model.TypeEvent:
		b.WriteString("- ◎ ")
	case model.TypeNote:
		b.WriteString("- — ")
	}

	// Priority marker
	if e.Priority {
		b.WriteString("! ")
	}

	// Text
	b.WriteString(e.Text)

	// Time (events)
	if e.Time != "" {
		b.WriteString(fmt.Sprintf(" @ %s", e.Time))
	}

	// Tags
	if len(e.Tags) > 0 {
		b.WriteString(" [")
		b.WriteString(strings.Join(e.Tags, ", "))
		b.WriteString("]")
	}

	// Metadata line
	b.WriteString(fmt.Sprintf("\n  `id:%s` `date:%s` `status:%s`", e.ID, e.Date, e.Status))
	if len(e.Migrations) > 0 {
		b.WriteString(fmt.Sprintf(" `migrations:%d`", len(e.Migrations)))
	}

	return b.String()
}

func init() {
	addCmd.Flags().StringVar(&addType, "type", "", "entry type: task, event, or note (required)")
	addCmd.Flags().StringVar(&addText, "text", "", "entry text (required)")
	addCmd.Flags().StringVar(&addDate, "date", "", "date in YYYY-MM-DD format (default: today)")
	addCmd.Flags().StringVar(&addTime, "time", "", "time in HH:MM format (optional, mainly for events)")
	addCmd.Flags().BoolVar(&addPriority, "priority", false, "mark entry as priority")
	addCmd.Flags().StringVar(&addTags, "tags", "", "comma-separated tags (e.g. infra,house)")

	_ = addCmd.MarkFlagRequired("type")
	_ = addCmd.MarkFlagRequired("text")

	rootCmd.AddCommand(addCmd)
}
