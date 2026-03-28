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

var monthlyCmd = &cobra.Command{
	Use:   "monthly",
	Short: "Manage monthly log entries (themes, goals, focus, reflection)",
	Long: `View and set editorial content for a given month.

Monthly logs capture the high-level intent and reflection for a month:
theme, goals, focus area, and end-of-month reflection.`,
}

var monthlyShowCmd = &cobra.Command{
	Use:   "show",
	Short: "Show a month's log",
	Example: `  bujo monthly show
  bujo monthly show --month 2026-03
  bujo monthly show --json`,
	RunE: func(cmd *cobra.Command, args []string) error {
		s := store.New(ResolveDir())
		if !s.IsInitialized() {
			fmt.Fprintln(os.Stderr, "error: bujo not initialized — run `bujo init` first")
			os.Exit(5)
		}

		month := monthlyFlagMonth
		if month == "" {
			month = time.Now().Format("2006-01")
		}

		ml, err := s.GetMonth(month)
		if err != nil {
			return fmt.Errorf("loading monthly log: %w", err)
		}

		if ml == nil {
			if jsonOut {
				fmt.Printf("{\"month\":%q,\"found\":false}\n", month)
				os.Exit(2)
			}
			fmt.Printf("No monthly log for %s. Create one with:\n\n  bujo monthly set --month %s --theme \"...\"\n", month, month)
			os.Exit(2)
		}

		if jsonOut {
			data, err := json.MarshalIndent(ml, "", "  ")
			if err != nil {
				return err
			}
			fmt.Println(string(data))
			return nil
		}

		printMonthlyMarkdown(ml)
		return nil
	},
}

var monthlySetCmd = &cobra.Command{
	Use:   "set",
	Short: "Create or update a month's log",
	Example: `  bujo monthly set --month 2026-03 --theme "Ship it"
  bujo monthly set --month 2026-03 --goals "Finish feature X,Write tests" --focus "Delivery"
  bujo monthly set --month 2026-03 --reflection "Strong month, good team cadence"`,
	RunE: func(cmd *cobra.Command, args []string) error {
		s := store.New(ResolveDir())
		if !s.IsInitialized() {
			fmt.Fprintln(os.Stderr, "error: bujo not initialized — run `bujo init` first")
			os.Exit(5)
		}

		month := monthlyFlagMonth
		if month == "" {
			month = time.Now().Format("2006-01")
		}

		// Parse goals: comma-separated string → []string
		var goals []string
		if monthlyFlagGoals != "" {
			for _, g := range strings.Split(monthlyFlagGoals, ",") {
				g = strings.TrimSpace(g)
				if g != "" {
					goals = append(goals, g)
				}
			}
		}

		ml, err := s.SetMonth(month, monthlyFlagTheme, monthlyFlagFocus, monthlyFlagReflection, goals)
		if err != nil {
			return fmt.Errorf("setting monthly log: %w", err)
		}

		if jsonOut {
			data, err := json.MarshalIndent(ml, "", "  ")
			if err != nil {
				return err
			}
			fmt.Println(string(data))
			return nil
		}

		if !quiet {
			fmt.Printf("✅ Monthly log updated for %s\n\n", month)
			printMonthlyMarkdown(ml)
		}
		return nil
	},
}

// printMonthlyMarkdown renders a MonthlyLog as clean markdown.
func printMonthlyMarkdown(ml *model.MonthlyLog) {
	fmt.Printf("## %s\n\n", ml.Month)
	if ml.Theme != "" {
		fmt.Printf("**Theme:** %s\n\n", ml.Theme)
	}
	if len(ml.Goals) > 0 {
		fmt.Println("**Goals:**")
		for _, g := range ml.Goals {
			fmt.Printf("- %s\n", g)
		}
		fmt.Println()
	}
	if ml.Focus != "" {
		fmt.Printf("**Focus:** %s\n\n", ml.Focus)
	}
	if ml.Reflection != "" {
		fmt.Printf("**Reflection:** %s\n\n", ml.Reflection)
	}
	fmt.Printf("*Created: %s | Updated: %s*\n",
		ml.Created.Format("2006-01-02"),
		ml.Updated.Format("2006-01-02"))
}

var (
	monthlyFlagMonth      string
	monthlyFlagTheme      string
	monthlyFlagGoals      string
	monthlyFlagFocus      string
	monthlyFlagReflection string
)

func init() {
	// show flags
	monthlyShowCmd.Flags().StringVar(&monthlyFlagMonth, "month", "", "month to show (YYYY-MM, default: current month)")

	// set flags
	monthlySetCmd.Flags().StringVar(&monthlyFlagMonth, "month", "", "month to set (YYYY-MM, default: current month)")
	monthlySetCmd.Flags().StringVar(&monthlyFlagTheme, "theme", "", "monthly theme")
	monthlySetCmd.Flags().StringVar(&monthlyFlagGoals, "goals", "", "comma-separated goals")
	monthlySetCmd.Flags().StringVar(&monthlyFlagFocus, "focus", "", "focus area")
	monthlySetCmd.Flags().StringVar(&monthlyFlagReflection, "reflection", "", "end-of-month reflection")

	monthlyCmd.AddCommand(monthlyShowCmd)
	monthlyCmd.AddCommand(monthlySetCmd)
	rootCmd.AddCommand(monthlyCmd)
}
