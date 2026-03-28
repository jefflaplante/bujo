package cmd

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"
)

var (
	bujoDir string
	jsonOut bool
	quiet   bool
	verbose bool
)

var rootCmd = &cobra.Command{
	Use:   "bujo",
	Short: "A CLI bullet journal - JSON source of truth, Markdown export for Obsidian",
	Long: `bujo is a command-line bullet journal tool that stores data as structured JSON
and exports to Markdown for Obsidian sync.

Every mutation auto-commits to the local git repository. Output is rendered as
Markdown by default; use --json for machine-readable output.

Data directory defaults to ~/.bujo (override with --dir or BUJO_DIR env var).`,
}

// Execute runs the root command.
func Execute() {
	if err := rootCmd.Execute(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func init() {
	rootCmd.PersistentFlags().StringVar(&bujoDir, "dir", "", "bujo data directory (default: ~/.bujo, or BUJO_DIR env)")
	rootCmd.PersistentFlags().BoolVar(&jsonOut, "json", false, "output as JSON instead of Markdown")
	rootCmd.PersistentFlags().BoolVarP(&quiet, "quiet", "q", false, "suppress non-essential output")
	rootCmd.PersistentFlags().BoolVarP(&verbose, "verbose", "v", false, "verbose output")
}

// ResolveDir returns the bujo data directory, checking flag > env > default.
func ResolveDir() string {
	if bujoDir != "" {
		return bujoDir
	}
	if env := os.Getenv("BUJO_DIR"); env != "" {
		return env
	}
	home, err := os.UserHomeDir()
	if err != nil {
		fmt.Fprintln(os.Stderr, "error: cannot determine home directory")
		os.Exit(1)
	}
	return home + "/.bujo"
}
