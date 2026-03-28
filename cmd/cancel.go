package cmd

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/jefflaplante/bujo/internal/store"
	"github.com/spf13/cobra"
)

var cancelCmd = &cobra.Command{
	Use:   "cancel <id-or-prefix>",
	Short: "Mark a task as cancelled",
	Long: `Mark a task as cancelled by its ID or unique ID prefix.

The task must be of type "task" and have status "open". Completed and already-
cancelled tasks cannot be cancelled. The change is committed to git automatically.`,
	Example: `  bujo cancel a1b2c3d4
  bujo cancel a1b2           # unique prefix match
  bujo cancel a1b2c3d4 --json`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		idOrPrefix := args[0]

		s := store.New(ResolveDir())
		if !s.IsInitialized() {
			fmt.Fprintln(os.Stderr, "error: bujo not initialized — run `bujo init` first")
			os.Exit(5)
		}

		entry, err := s.CancelEntry(idOrPrefix)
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

		// Markdown confirmation — strikethrough via ~~text~~
		var b strings.Builder
		b.WriteString("🚫 Cancelled\n\n")
		b.WriteString(renderEntry(entry))
		fmt.Println(b.String())
		return nil
	},
}

func init() {
	rootCmd.AddCommand(cancelCmd)
}
