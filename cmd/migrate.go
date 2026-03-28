package cmd

import (
	"encoding/json"
	"fmt"
	"os"
	"time"

	"github.com/jefflaplante/bujo/internal/store"
	"github.com/spf13/cobra"
)

var (
	migrateTo         string
	migrateFuture     bool
	migrateMonth      string
	migrateTargetDate string
	migrateCategory   string
)

var migrateCmd = &cobra.Command{
	Use:   "migrate <id-or-prefix>",
	Short: "Migrate a task to a new date or to the future log",
	Long: `Migrate an open task to a different date (daily migration) or to the
future log (future migration).

Daily migration (--to):
  Moves the task to a new date within the daily log. The task's date is updated
  and a migration record is appended. Use this for tasks that slip by a day or two.

Future migration (--future):
  Moves the task out of the daily log and into the future log. Requires --month.
  Optionally specify --target-date for a specific date within that month and
  --category to organize future entries.

Both modes require the task to be "open". The change is committed to git.`,
	Example: `  # Daily migration: move to a specific date
  bujo migrate a1b2c3d4 --to 2026-03-30

  # Future migration: defer to a future month
  bujo migrate a1b2c3d4 --future --month 2026-06
  bujo migrate a1b2c3d4 --future --month 2026-06 --target-date 2026-06-15 --category travel

  # JSON output
  bujo migrate a1b2c3d4 --to 2026-03-30 --json`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		idOrPrefix := args[0]

		// Validate: must specify exactly one mode
		if !migrateFuture && migrateTo == "" {
			fmt.Fprintln(os.Stderr, "error: specify --to <date> for daily migration or --future --month <YYYY-MM> for future migration")
			os.Exit(1)
		}
		if migrateFuture && migrateTo != "" {
			fmt.Fprintln(os.Stderr, "error: --to and --future are mutually exclusive")
			os.Exit(1)
		}

		s := store.New(ResolveDir())
		if !s.IsInitialized() {
			fmt.Fprintln(os.Stderr, "error: bujo not initialized — run `bujo init` first")
			os.Exit(5)
		}

		if migrateFuture {
			return runMigrateToFuture(s, idOrPrefix)
		}
		return runMigrateToDate(s, idOrPrefix)
	},
}

func runMigrateToDate(s *store.Store, idOrPrefix string) error {
	// Validate --to date
	if _, err := time.Parse("2006-01-02", migrateTo); err != nil {
		fmt.Fprintf(os.Stderr, "error: --to must be YYYY-MM-DD (got %q)\n", migrateTo)
		os.Exit(1)
	}

	entry, err := s.MigrateEntry(idOrPrefix, migrateTo)
	if err != nil {
		exitCode := exitCodeForError(err)
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(exitCode)
	}

	if jsonOut {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(entry)
	}

	// Determine from-date (last migration's From, or original date before this one)
	fromDate := "?"
	if len(entry.Migrations) > 0 {
		fromDate = entry.Migrations[len(entry.Migrations)-1].From
	}

	fmt.Printf("📅 Migrated\n\n%s\n\n  %s → %s  (migration #%d)\n",
		renderEntry(entry),
		fromDate,
		entry.Date,
		len(entry.Migrations),
	)
	return nil
}

func runMigrateToFuture(s *store.Store, idOrPrefix string) error {
	// --month is required for future migration
	if migrateMonth == "" {
		fmt.Fprintln(os.Stderr, "error: --month is required with --future (e.g. --month 2026-06)")
		os.Exit(1)
	}

	// Validate --month format
	if _, err := time.Parse("2006-01", migrateMonth); err != nil {
		fmt.Fprintf(os.Stderr, "error: --month must be YYYY-MM (got %q)\n", migrateMonth)
		os.Exit(1)
	}

	// Validate --target-date if provided
	if migrateTargetDate != "" {
		if _, err := time.Parse("2006-01-02", migrateTargetDate); err != nil {
			fmt.Fprintf(os.Stderr, "error: --target-date must be YYYY-MM-DD (got %q)\n", migrateTargetDate)
			os.Exit(1)
		}
	}

	fe, err := s.MigrateToFuture(idOrPrefix, migrateMonth, migrateTargetDate, migrateCategory)
	if err != nil {
		exitCode := exitCodeForError(err)
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(exitCode)
	}

	if jsonOut {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(fe)
	}

	// Markdown confirmation
	dest := migrateMonth
	if migrateTargetDate != "" {
		dest = migrateTargetDate
	}
	cat := ""
	if fe.Category != "" {
		cat = fmt.Sprintf(" [%s]", fe.Category)
	}
	fmt.Printf("🔮 Migrated to future log\n\n- [ ] %s%s\n  `id:%s` `target:%s` `from:%s`\n",
		fe.Text,
		cat,
		fe.ID,
		dest,
		fe.MigratedFromDaily,
	)
	return nil
}

func init() {
	migrateCmd.Flags().StringVar(&migrateTo, "to", "", "target date in YYYY-MM-DD format (daily migration)")
	migrateCmd.Flags().BoolVar(&migrateFuture, "future", false, "migrate to the future log instead of a daily date")
	migrateCmd.Flags().StringVar(&migrateMonth, "month", "", "target month YYYY-MM (required with --future)")
	migrateCmd.Flags().StringVar(&migrateTargetDate, "target-date", "", "specific target date YYYY-MM-DD within the future month")
	migrateCmd.Flags().StringVar(&migrateCategory, "category", "", "category label for the future log entry")

	rootCmd.AddCommand(migrateCmd)
}
