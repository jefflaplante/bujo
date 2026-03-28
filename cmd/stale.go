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
	staleDays       int
	staleMigrations int
)

var staleCmd = &cobra.Command{
	Use:   "stale",
	Short: "Show open tasks that have gone stale",
	Long: `Find open tasks that have exceeded the stale threshold (days open) or the
nag threshold (number of migrations). Thresholds default to values in config.json
(StaleThresholdDays, NagThresholdMigrations) and can be overridden with flags.

Exit code is always 0 — stale tasks are informational, not an error.`,
	Example: `  bujo stale
  bujo stale --days 7
  bujo stale --migrations 2
  bujo stale --days 3 --migrations 1
  bujo stale --json`,
	RunE: func(cmd *cobra.Command, args []string) error {
		s := store.New(ResolveDir())
		if !s.IsInitialized() {
			fmt.Fprintln(os.Stderr, "error: bujo is not initialized — run `bujo init` first")
			os.Exit(5)
		}

		// Load config for defaults; flags override.
		cfg, err := s.LoadConfig()
		if err != nil {
			return fmt.Errorf("loading config: %w", err)
		}

		threshDays := cfg.StaleThresholdDays
		if threshDays == 0 {
			threshDays = 5 // hard fallback if config is zero
		}
		threshMigrations := cfg.NagThresholdMigrations
		if threshMigrations == 0 {
			threshMigrations = 3 // hard fallback
		}

		if cmd.Flags().Changed("days") {
			threshDays = staleDays
		}
		if cmd.Flags().Changed("migrations") {
			threshMigrations = staleMigrations
		}

		entries, err := s.StaleEntries(threshDays, threshMigrations)
		if err != nil {
			return fmt.Errorf("fetching stale entries: %w", err)
		}

		if jsonOut {
			type staleJSON struct {
				ThresholdDays       int           `json:"threshold_days"`
				ThresholdMigrations int           `json:"threshold_migrations"`
				Count               int           `json:"count"`
				Entries             []model.Entry `json:"entries"`
			}
			out := staleJSON{
				ThresholdDays:       threshDays,
				ThresholdMigrations: threshMigrations,
				Count:               len(entries),
				Entries:             entries,
			}
			enc := json.NewEncoder(os.Stdout)
			enc.SetIndent("", "  ")
			return enc.Encode(out)
		}

		printStaleMarkdown(entries, threshDays, threshMigrations)
		return nil
	},
}

func init() {
	staleCmd.Flags().IntVar(&staleDays, "days", 0, "override stale threshold (days open)")
	staleCmd.Flags().IntVar(&staleMigrations, "migrations", 0, "override nag threshold (migration count)")
	rootCmd.AddCommand(staleCmd)
}

func printStaleMarkdown(entries []model.Entry, threshDays, threshMigrations int) {
	fmt.Printf("## Stale Tasks  (≥%d days open or ≥%d migrations)\n\n", threshDays, threshMigrations)

	if len(entries) == 0 {
		fmt.Println("✅ No stale tasks found.")
		return
	}

	fmt.Printf("_%d stale task(s) need attention_\n\n", len(entries))

	// Header
	idW, textW, daysW, migW, lastW := 8, 40, 10, 6, 12
	header := fmt.Sprintf("%-*s  %-*s  %-*s  %-*s  %-*s",
		idW, "ID",
		textW, "Task",
		daysW, "Days Open",
		migW, "Migs",
		lastW, "Last Migrated",
	)
	sep := strings.Repeat("-", len(header))
	fmt.Println(header)
	fmt.Println(sep)

	now := time.Now()
	for _, e := range entries {
		daysOpen := int(now.Sub(e.Created).Hours() / 24)
		migCount := e.MigrationCount()

		lastMig := "—"
		if migCount > 0 {
			lastMig = e.Migrations[migCount-1].At.Format("2006-01-02")
		}

		text := e.Text
		if len(text) > textW {
			text = text[:textW-3] + "..."
		}

		// Flag entries that exceed BOTH thresholds with a marker
		marker := " "
		if daysOpen >= threshDays && migCount >= threshMigrations {
			marker = "!"
		}

		fmt.Printf("%s%-*s  %-*s  %-*d  %-*d  %-*s\n",
			marker,
			idW, e.ID[:6],
			textW, text,
			daysW, daysOpen,
			migW, migCount,
			lastW, lastMig,
		)
	}

	fmt.Println()
	fmt.Println("_! = exceeds both thresholds_")
}
