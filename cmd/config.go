package cmd

import (
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"time"

	"github.com/jefflaplante/bujo/internal/store"
	"github.com/spf13/cobra"
)

var configCmd = &cobra.Command{
	Use:   "config",
	Short: "View and update bujo configuration",
	Long: `Show or modify bujo's configuration settings.

Settings control Obsidian export path, auto-export behavior, stale task
thresholds, migration nag limits, and timezone.`,
}

var configShowCmd = &cobra.Command{
	Use:   "show",
	Short: "Display current bujo config",
	Example: `  bujo config show
  bujo config show --json`,
	RunE: func(cmd *cobra.Command, args []string) error {
		s := store.New(ResolveDir())
		if !s.IsInitialized() {
			fmt.Fprintln(os.Stderr, "error: bujo not initialized — run `bujo init` first")
			os.Exit(5)
		}

		cfg, err := s.LoadConfig()
		if err != nil {
			return fmt.Errorf("loading config: %w", err)
		}

		if jsonOut {
			data, _ := json.MarshalIndent(cfg, "", "  ")
			fmt.Println(string(data))
			return nil
		}

		autoExport := "no"
		if cfg.AutoExportOnCommit {
			autoExport = "yes"
		}

		fmt.Print("## bujo config\n\n")
		fmt.Printf("| Key | Value |\n")
		fmt.Printf("|-----|-------|\n")
		fmt.Printf("| export_path | %s |\n", cfg.ObsidianExportPath)
		fmt.Printf("| auto_export | %s |\n", autoExport)
		fmt.Printf("| stale_days | %d |\n", cfg.StaleThresholdDays)
		fmt.Printf("| nag_migrations | %d |\n", cfg.NagThresholdMigrations)
		fmt.Printf("| daily_log_time | %s |\n", cfg.DailyLogTime)
		fmt.Printf("| timezone | %s |\n", cfg.Timezone)
		fmt.Printf("| rewrite_after | %d |\n", cfg.RewriteLimit())
		fmt.Printf("| evening_from | %s |\n", cfg.Evening())
		return nil
	},
}

var configSetCmd = &cobra.Command{
	Use:   "set",
	Short: "Update one or more config values",
	Example: `  bujo config set --export-path /mnt/obsidian/BuJo
  bujo config set --auto-export true --nag-days 7
  bujo config set --timezone America/New_York`,
	RunE: func(cmd *cobra.Command, args []string) error {
		s := store.New(ResolveDir())
		if !s.IsInitialized() {
			fmt.Fprintln(os.Stderr, "error: bujo not initialized — run `bujo init` first")
			os.Exit(5)
		}

		cfg, err := s.LoadConfig()
		if err != nil {
			return fmt.Errorf("loading config: %w", err)
		}

		changed := false

		if cmd.Flags().Changed("export-path") {
			cfg.ObsidianExportPath = configFlagExportPath
			changed = true
		}
		if cmd.Flags().Changed("nag-days") {
			cfg.StaleThresholdDays = configFlagNagDays
			changed = true
		}
		if cmd.Flags().Changed("nag-migrations") {
			cfg.NagThresholdMigrations = configFlagNagMigrations
			changed = true
		}
		if cmd.Flags().Changed("auto-export") {
			val, err := strconv.ParseBool(configFlagAutoExport)
			if err != nil {
				return fmt.Errorf("--auto-export must be true or false: %w", err)
			}
			cfg.AutoExportOnCommit = val
			changed = true
		}
		if cmd.Flags().Changed("timezone") {
			cfg.Timezone = configFlagTimezone
			changed = true
		}

		if cmd.Flags().Changed("rewrite-after") {
			if configFlagRewriteAfter < 0 {
				return fmt.Errorf("--rewrite-after must be 0 (never ask) or more")
			}
			cfg.RewriteAfter = &configFlagRewriteAfter
			changed = true
		}
		if cmd.Flags().Changed("evening-from") {
			if _, err := time.Parse("15:04", configFlagEveningFrom); err != nil {
				return fmt.Errorf("--evening-from must be HH:MM")
			}
			cfg.EveningFrom = configFlagEveningFrom
			changed = true
		}

		if !changed {
			fmt.Fprintln(os.Stderr, "no flags provided — nothing to update (see `bujo config set --help`)")
			os.Exit(1)
		}

		if err := s.SaveConfig(cfg); err != nil {
			return fmt.Errorf("saving config: %w", err)
		}

		if !quiet {
			fmt.Print("✅ Config updated\n\n")
			// Re-show the config for confirmation.
			autoExport := "no"
			if cfg.AutoExportOnCommit {
				autoExport = "yes"
			}
			fmt.Print("## bujo config\n\n")
			fmt.Printf("| Key | Value |\n")
			fmt.Printf("|-----|-------|\n")
			fmt.Printf("| export_path | %s |\n", cfg.ObsidianExportPath)
			fmt.Printf("| auto_export | %s |\n", autoExport)
			fmt.Printf("| stale_days | %d |\n", cfg.StaleThresholdDays)
			fmt.Printf("| nag_migrations | %d |\n", cfg.NagThresholdMigrations)
			fmt.Printf("| daily_log_time | %s |\n", cfg.DailyLogTime)
			fmt.Printf("| timezone | %s |\n", cfg.Timezone)
			fmt.Printf("| rewrite_after | %d |\n", cfg.RewriteLimit())
			fmt.Printf("| evening_from | %s |\n", cfg.Evening())
		}
		return nil
	},
}

var (
	configFlagExportPath    string
	configFlagNagDays       int
	configFlagNagMigrations int
	configFlagAutoExport    string
	configFlagTimezone      string
	configFlagRewriteAfter  int
	configFlagEveningFrom   string
)

func init() {
	configSetCmd.Flags().StringVar(&configFlagExportPath, "export-path", "", "Obsidian export path")
	configSetCmd.Flags().IntVar(&configFlagNagDays, "nag-days", 0, "stale task threshold in days")
	configSetCmd.Flags().IntVar(&configFlagNagMigrations, "nag-migrations", 0, "migration nag threshold")
	configSetCmd.Flags().StringVar(&configFlagAutoExport, "auto-export", "", "auto-export on commit (true|false)")
	configSetCmd.Flags().StringVar(&configFlagTimezone, "timezone", "", "timezone (e.g. America/Los_Angeles)")

	configSetCmd.Flags().IntVar(&configFlagRewriteAfter, "rewrite-after", 3, "migrations after which a task must be rewritten to move again (0 = never)")
	configSetCmd.Flags().StringVar(&configFlagEveningFrom, "evening-from", "17:00", "when the ritual view turns to the evening reflection (HH:MM)")

	configCmd.AddCommand(configShowCmd)
	configCmd.AddCommand(configSetCmd)
	rootCmd.AddCommand(configCmd)
}
