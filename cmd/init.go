package cmd

import (
	"fmt"

	"github.com/jefflaplante/bujo/internal/store"
	"github.com/spf13/cobra"
)

var initCmd = &cobra.Command{
	Use:   "init",
	Short: "Initialize a new bujo data directory",
	Long: `Seed a new bujo data directory with empty JSON files and an initial git repo.

The directory is resolved via --dir flag, BUJO_DIR env var, or ~/.bujo (default).
If the directory is already initialized, the command exits with an error.`,
	Example: `  bujo init
  bujo init --dir ~/my-journal`,
	SilenceUsage: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		dir := ResolveDir()
		made, err := store.Init(dir)
		if err != nil {
			return err
		}
		fmt.Printf("✅ Initialized bujo at %s\n\nCreated:\n", dir)
		for _, rel := range made {
			fmt.Printf("- %s\n", rel)
		}
		return nil
	},
}

func init() {
	rootCmd.AddCommand(initCmd)
}
