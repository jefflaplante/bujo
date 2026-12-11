package cmd

import (
	"fmt"
	"os"

	"github.com/jefflaplante/bujo/internal/export"
	"github.com/jefflaplante/bujo/internal/store"
	"github.com/spf13/cobra"
)

var exportCmd = &cobra.Command{
	Use:   "export",
	Short: "Export bujo data as Obsidian-compatible Markdown",
	Long: `Generate Markdown files from bujo JSON data and write them to the
configured Obsidian vault directory (or a custom target via --target).

Creates the following directory structure:
  Daily/YYYY-MM-DD.md       — one file per day
  Weekly/YYYY-WNN.md        — weekly rollup with task stats
  Monthly/YYYY-MM.md        — monthly log with goals + stats
  Yearly/YYYY.md            — yearly overview
  Future Log.md             — future log grouped by month
  Collections/<name>.md     — one file per collection

Also maintains root shortcut symlinks: TODAY.md, WEEK.md, and MONTH.md
always point at the current day/week/month files (stale links are
re-pointed; real files are never replaced; no dangling links are created).`,
	Example: `  bujo export
  bujo export --target /tmp/obsidian-test
  bujo export --verbose`,
	RunE: func(cmd *cobra.Command, args []string) error {
		dir := ResolveDir()
		s := store.New(dir)
		if !s.IsInitialized() {
			fmt.Fprintln(os.Stderr, "bujo not initialized — run 'bujo init' first")
			os.Exit(4)
		}

		target, _ := cmd.Flags().GetString("target")
		if target == "" {
			cfg, err := s.LoadConfig()
			if err != nil {
				return fmt.Errorf("loading config: %w", err)
			}
			target = cfg.ObsidianExportPath
		}

		if target == "" {
			return fmt.Errorf("no export target — set obsidian_export_path in config or use --target")
		}

		verbose, _ := cmd.Flags().GetBool("verbose")

		exp := export.New(s, target)
		exp.Verbose = verbose

		if !quiet {
			fmt.Printf("Exporting to %s ...\n", target)
		}

		if err := exp.ExportAll(); err != nil {
			return err
		}

		if !quiet {
			fmt.Println("✅ Export complete")
		}
		return nil
	},
}

func init() {
	exportCmd.Flags().String("target", "", "override export directory (default: from config)")
	rootCmd.AddCommand(exportCmd)
}
