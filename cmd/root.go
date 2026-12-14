package cmd

import (
	"fmt"
	"os"

	"github.com/jefflaplante/bujo/internal/store"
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
	PersistentPreRunE: lockJournal,
	// Execute prints the error once; cobra would print it a second time.
	SilenceErrors: true,
}

// unlockJournal releases the lock lockJournal took; Execute calls it.
var unlockJournal = func() {}

// lockJournal holds the data directory's lock for the whole command, so a
// read-change-write by one bujo process (the CLI, or a Conduit tool call)
// never interleaves with another's. Commands that do not read the journal
// skip it.
func lockJournal(cmd *cobra.Command, args []string) error {
	switch cmd.Name() {
	case "init", "version", "help", "manifest", "completion":
		return nil
	}
	unlock, err := store.New(ResolveDir()).Lock()
	if err != nil {
		return err
	}
	unlockJournal = unlock
	return nil
}

// Execute runs the root command.
func Execute() {
	err := rootCmd.Execute()
	unlockJournal()
	if err != nil {
		fmt.Fprintln(os.Stderr, "Error:", err)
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
