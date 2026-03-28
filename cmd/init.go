package cmd

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/jefflaplante/bujo/internal/model"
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
	RunE: func(cmd *cobra.Command, args []string) error {
		dir := ResolveDir()

		// Guard: already initialized?
		if _, err := os.Stat(filepath.Join(dir, "daily.json")); err == nil {
			fmt.Fprintf(os.Stderr, "bujo already initialized at %s\n", dir)
			os.Exit(1)
		}

		// Create directory (and parents).
		if err := os.MkdirAll(dir, 0755); err != nil {
			return fmt.Errorf("creating directory %s: %w", dir, err)
		}
		if err := os.MkdirAll(filepath.Join(dir, "collections"), 0755); err != nil {
			return fmt.Errorf("creating collections directory: %w", err)
		}

		now := time.Now().UTC()

		// Seed files: ordered list of relative path + value to marshal.
		type seedFile struct {
			path  string
			value interface{}
		}

		seeds := []seedFile{
			{
				path:  "daily.json",
				value: model.DailyLog{Entries: []model.Entry{}},
			},
			{
				path:  "monthly.json",
				value: model.MonthlyFile{Months: []model.MonthlyLog{}},
			},
			{
				path:  "future.json",
				value: model.FutureLog{Items: []model.FutureEntry{}},
			},
			{
				path: "collections.json",
				value: model.CollectionsIndex{
					Collections: []model.CollectionMeta{
						{
							Name:        "Birthdays",
							Description: "Family and friends birthdays",
							File:        "collections/birthdays.json",
							Created:     now,
						},
						{
							Name:        "Bills & Subscriptions",
							Description: "Recurring bills, autopay status, statement dates",
							File:        "collections/bills.json",
							Created:     now,
						},
					},
				},
			},
			{
				path:  "collections/birthdays.json",
				value: model.Collection{Name: "Birthdays", Entries: []map[string]interface{}{}},
			},
			{
				path:  "collections/bills.json",
				value: model.Collection{Name: "Bills & Subscriptions", Entries: []map[string]interface{}{}},
			},
			{
				path: "config.json",
				value: model.Config{
					ObsidianExportPath:     "~/obsidian/BuJo",
					AutoExportOnCommit:     true,
					StaleThresholdDays:     5,
					NagThresholdMigrations: 3,
					DailyLogTime:           "06:00",
					Timezone:               "America/Los_Angeles",
				},
			},
		}

		for _, s := range seeds {
			data, err := json.MarshalIndent(s.value, "", "  ")
			if err != nil {
				return fmt.Errorf("marshaling %s: %w", s.path, err)
			}
			dest := filepath.Join(dir, s.path)
			if err := os.WriteFile(dest, append(data, '\n'), 0644); err != nil {
				return fmt.Errorf("writing %s: %w", s.path, err)
			}
		}

		// Git init + initial commit.
		gitEnv := append(os.Environ(),
			"GIT_AUTHOR_NAME=bujo",
			"GIT_AUTHOR_EMAIL=bujo@local",
			"GIT_COMMITTER_NAME=bujo",
			"GIT_COMMITTER_EMAIL=bujo@local",
		)

		runGit := func(gitArgs ...string) error {
			c := exec.Command("git", gitArgs...)
			c.Dir = dir
			c.Env = gitEnv
			out, err := c.CombinedOutput()
			if err != nil {
				return fmt.Errorf("git %v: %w\n%s", gitArgs, err, out)
			}
			return nil
		}

		if err := runGit("init"); err != nil {
			return err
		}
		if err := runGit("add", "-A"); err != nil {
			return err
		}
		if err := runGit("commit", "-m", "bujo: init"); err != nil {
			return err
		}

		// Success output.
		fmt.Printf("✅ Initialized bujo at %s\n\nCreated:\n", dir)
		for _, s := range seeds {
			fmt.Printf("- %s\n", s.path)
		}

		return nil
	},
}

func init() {
	rootCmd.AddCommand(initCmd)
}
