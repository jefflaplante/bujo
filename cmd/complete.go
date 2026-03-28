package cmd

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/jefflaplante/bujo/internal/store"
	"github.com/spf13/cobra"
)

var completeCmd = &cobra.Command{
	Use:   "complete <id-or-prefix>",
	Short: "Mark a task as completed",
	Long: `Mark a task as completed by its ID or unique ID prefix.

The task must be of type "task" and have status "open". Completed and cancelled
tasks cannot be completed again. The change is committed to git automatically.`,
	Example: `  bujo complete a1b2c3d4
  bujo complete a1b2           # unique prefix match
  bujo complete a1b2c3d4 --json`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		idOrPrefix := args[0]

		s := store.New(ResolveDir())
		if !s.IsInitialized() {
			fmt.Fprintln(os.Stderr, "error: bujo not initialized — run `bujo init` first")
			os.Exit(5)
		}

		entry, err := s.CompleteEntry(idOrPrefix)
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

		// Markdown confirmation
		var b strings.Builder
		b.WriteString("✅ Completed\n\n")
		b.WriteString(renderEntry(entry))
		fmt.Println(b.String())
		return nil
	},
}

// exitCodeForError maps store error messages to appropriate exit codes.
func exitCodeForError(err error) int {
	if err == nil {
		return 0
	}
	msg := err.Error()
	if strings.Contains(msg, "no entry found") {
		return 2
	}
	if strings.Contains(msg, "ambiguous") {
		return 3
	}
	return 1
}

func init() {
	rootCmd.AddCommand(completeCmd)
}
