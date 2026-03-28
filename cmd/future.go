package cmd

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/jefflaplante/bujo/internal/model"
	"github.com/jefflaplante/bujo/internal/store"
	"github.com/spf13/cobra"
)

var futureCmd = &cobra.Command{
	Use:   "future",
	Short: "Manage the future log (scheduled tasks and intentions)",
	Long: `The future log holds tasks and intentions that don't belong in today's daily log.
Items can target a specific month or date, carry a priority flag, category, and tags.`,
}

var futureAddCmd = &cobra.Command{
	Use:   "add",
	Short: "Add an item to the future log",
	Example: `  bujo future add --text "File taxes"
  bujo future add --text "File taxes" --month 2026-04 --date 2026-04-15
  bujo future add --text "Call dentist" --priority --category health --tags dental,appointment`,
	RunE: func(cmd *cobra.Command, args []string) error {
		if futureFlagText == "" {
			return fmt.Errorf("--text is required")
		}

		s := store.New(ResolveDir())
		if !s.IsInitialized() {
			fmt.Fprintln(os.Stderr, "error: bujo not initialized — run `bujo init` first")
			os.Exit(5)
		}

		var tags []string
		if futureFlagTags != "" {
			for _, t := range strings.Split(futureFlagTags, ",") {
				t = strings.TrimSpace(t)
				if t != "" {
					tags = append(tags, t)
				}
			}
		}
		if tags == nil {
			tags = []string{}
		}

		fe, err := s.AddFutureEntry(futureFlagText, futureFlagMonth, futureFlagDate, futureFlagCategory, futureFlagPriority, tags)
		if err != nil {
			return fmt.Errorf("adding future entry: %w", err)
		}

		if jsonOut {
			data, _ := json.MarshalIndent(fe, "", "  ")
			fmt.Println(string(data))
			return nil
		}

		if !quiet {
			priority := ""
			if fe.Priority {
				priority = " ⚡"
			}
			fmt.Printf("✅ Added future entry [%s]%s: %s\n", fe.ID, priority, fe.Text)
		}
		return nil
	},
}

var futureListCmd = &cobra.Command{
	Use:   "list",
	Short: "List future log items",
	Example: `  bujo future list
  bujo future list --month 2026-04
  bujo future list --status open
  bujo future list --month 2026-04 --status open`,
	RunE: func(cmd *cobra.Command, args []string) error {
		s := store.New(ResolveDir())
		if !s.IsInitialized() {
			fmt.Fprintln(os.Stderr, "error: bujo not initialized — run `bujo init` first")
			os.Exit(5)
		}

		var status model.EntryStatus
		if futureFlagStatus != "" {
			status = model.EntryStatus(futureFlagStatus)
		}

		items, err := s.ListFutureEntries(futureFlagMonth, status)
		if err != nil {
			return fmt.Errorf("listing future entries: %w", err)
		}

		if jsonOut {
			data, _ := json.MarshalIndent(items, "", "  ")
			fmt.Println(string(data))
			return nil
		}

		if len(items) == 0 {
			fmt.Println("No future log items found.")
			return nil
		}

		printFutureMarkdown(items)
		return nil
	},
}

var futureCompleteCmd = &cobra.Command{
	Use:   "complete <id-or-prefix>",
	Short: "Mark a future log item as completed",
	Example: `  bujo future complete abc12345
  bujo future complete abc1`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		s := store.New(ResolveDir())
		if !s.IsInitialized() {
			fmt.Fprintln(os.Stderr, "error: bujo not initialized — run `bujo init` first")
			os.Exit(5)
		}

		fe, err := s.CompleteFutureEntry(args[0])
		if err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			os.Exit(2)
		}

		if jsonOut {
			data, _ := json.MarshalIndent(fe, "", "  ")
			fmt.Println(string(data))
			return nil
		}

		if !quiet {
			fmt.Printf("✅ Completed [%s]: %s\n", fe.ID, fe.Text)
		}
		return nil
	},
}

var futureCancelCmd = &cobra.Command{
	Use:   "cancel <id-or-prefix>",
	Short: "Cancel a future log item",
	Example: `  bujo future cancel abc12345
  bujo future cancel abc1`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		s := store.New(ResolveDir())
		if !s.IsInitialized() {
			fmt.Fprintln(os.Stderr, "error: bujo not initialized — run `bujo init` first")
			os.Exit(5)
		}

		fe, err := s.CancelFutureEntry(args[0])
		if err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			os.Exit(2)
		}

		if jsonOut {
			data, _ := json.MarshalIndent(fe, "", "  ")
			fmt.Println(string(data))
			return nil
		}

		if !quiet {
			fmt.Printf("🚫 Cancelled [%s]: %s\n", fe.ID, fe.Text)
		}
		return nil
	},
}

// printFutureMarkdown renders future entries grouped by target month.
func printFutureMarkdown(items []model.FutureEntry) {
	// Group by target month (unscheduled items go under "Unscheduled").
	groups := make(map[string][]model.FutureEntry)
	var monthOrder []string
	seen := make(map[string]bool)

	for _, fe := range items {
		key := fe.TargetMonth
		if key == "" {
			key = "Unscheduled"
		}
		if !seen[key] {
			monthOrder = append(monthOrder, key)
			seen[key] = true
		}
		groups[key] = append(groups[key], fe)
	}

	// Sort months chronologically; keep "Unscheduled" at end.
	sort.Slice(monthOrder, func(i, j int) bool {
		a, b := monthOrder[i], monthOrder[j]
		if a == "Unscheduled" {
			return false
		}
		if b == "Unscheduled" {
			return true
		}
		return a < b
	})

	for _, month := range monthOrder {
		fmt.Printf("### %s\n\n", month)
		for _, fe := range groups[month] {
			priority := " "
			if fe.Priority {
				priority = "⚡"
			}
			status := statusGlyph(fe.Status)
			date := ""
			if fe.TargetDate != "" {
				date = fmt.Sprintf(" *(due %s)*", fe.TargetDate)
			}
			category := ""
			if fe.Category != "" {
				category = fmt.Sprintf(" `%s`", fe.Category)
			}
			tags := ""
			if len(fe.Tags) > 0 {
				tags = fmt.Sprintf(" [%s]", strings.Join(fe.Tags, ", "))
			}
			fmt.Printf("%s %s `%s` %s%s%s%s\n", status, priority, fe.ID, fe.Text, date, category, tags)
		}
		fmt.Println()
	}
}

// statusGlyph returns a bullet/glyph for the entry status.
func statusGlyph(s model.EntryStatus) string {
	switch s {
	case model.StatusCompleted:
		return "✅"
	case model.StatusCancelled:
		return "~~❌~~"
	default:
		return "•"
	}
}

var (
	futureFlagText     string
	futureFlagMonth    string
	futureFlagDate     string
	futureFlagPriority bool
	futureFlagCategory string
	futureFlagTags     string
	futureFlagStatus   string
)

func init() {
	// add flags
	futureAddCmd.Flags().StringVar(&futureFlagText, "text", "", "text of the future item (required)")
	futureAddCmd.Flags().StringVar(&futureFlagMonth, "month", "", "target month (YYYY-MM)")
	futureAddCmd.Flags().StringVar(&futureFlagDate, "date", "", "target date (YYYY-MM-DD)")
	futureAddCmd.Flags().BoolVar(&futureFlagPriority, "priority", false, "mark as priority")
	futureAddCmd.Flags().StringVar(&futureFlagCategory, "category", "", "category label")
	futureAddCmd.Flags().StringVar(&futureFlagTags, "tags", "", "comma-separated tags")

	// list flags
	futureListCmd.Flags().StringVar(&futureFlagMonth, "month", "", "filter by target month (YYYY-MM)")
	futureListCmd.Flags().StringVar(&futureFlagStatus, "status", "", "filter by status (open, completed, cancelled)")

	futureCmd.AddCommand(futureAddCmd)
	futureCmd.AddCommand(futureListCmd)
	futureCmd.AddCommand(futureCompleteCmd)
	futureCmd.AddCommand(futureCancelCmd)
	rootCmd.AddCommand(futureCmd)
}
