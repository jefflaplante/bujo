package cmd

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/jefflaplante/bujo/internal/store"
	"github.com/spf13/cobra"
)

var collectionCmd = &cobra.Command{
	Use:   "collection",
	Short: "Manage named collections (freeform JSON entry lists)",
	Long: `Collections are named lists of freeform JSON entries — useful for reference
data like birthdays, bills, reading lists, or any structured records you want
to keep alongside your journal.`,
}

var collectionListCmd = &cobra.Command{
	Use:   "list",
	Short: "List all collections",
	Example: `  bujo collection list
  bujo collection list --json`,
	RunE: func(cmd *cobra.Command, args []string) error {
		s := store.New(ResolveDir())
		if !s.IsInitialized() {
			fmt.Fprintln(os.Stderr, "error: bujo not initialized — run `bujo init` first")
			os.Exit(5)
		}

		ci, err := s.LoadCollectionsIndex()
		if err != nil {
			return fmt.Errorf("loading collections: %w", err)
		}

		if jsonOut {
			data, _ := json.MarshalIndent(ci, "", "  ")
			fmt.Println(string(data))
			return nil
		}

		if len(ci.Collections) == 0 {
			fmt.Printf("No collections found. Create one with:\n\n  bujo collection create <name>\n")
			return nil
		}

		fmt.Print("## Collections\n\n")
		fmt.Printf("| Name | Description | Created |\n")
		fmt.Printf("|------|-------------|---------|\n")
		for _, c := range ci.Collections {
			desc := c.Description
			if desc == "" {
				desc = "—"
			}
			fmt.Printf("| %s | %s | %s |\n", c.Name, desc, c.Created.Format("2006-01-02"))
		}
		return nil
	},
}

var collectionShowCmd = &cobra.Command{
	Use:   "show <name>",
	Short: "Show entries in a collection as a markdown table",
	Example: `  bujo collection show Birthdays
  bujo collection show "Bills & Subscriptions"
  bujo collection show Birthdays --json`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		s := store.New(ResolveDir())
		if !s.IsInitialized() {
			fmt.Fprintln(os.Stderr, "error: bujo not initialized — run `bujo init` first")
			os.Exit(5)
		}

		meta, err := s.FindCollectionByName(args[0])
		if err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			os.Exit(2)
		}

		coll, err := s.LoadCollection(meta.File)
		if err != nil {
			return fmt.Errorf("loading collection %q: %w", args[0], err)
		}

		if jsonOut {
			data, _ := json.MarshalIndent(coll, "", "  ")
			fmt.Println(string(data))
			return nil
		}

		fmt.Printf("## %s\n", coll.Name)
		if meta.Description != "" {
			fmt.Printf("*%s*\n", meta.Description)
		}
		fmt.Println()

		if len(coll.Entries) == 0 {
			fmt.Print("No entries yet. Add one with:\n\n")
			fmt.Printf("  bujo collection add %q --entry '{\"key\":\"value\"}'\n", args[0])
			return nil
		}

		// Auto-detect column headers from all entries (preserve insertion order
		// by using first entry's keys, then add any missing keys from later entries).
		headers := collectHeaders(coll.Entries)

		// Print markdown table.
		fmt.Printf("| %s |\n", strings.Join(headers, " | "))
		seps := make([]string, len(headers))
		for i := range seps {
			seps[i] = "---"
		}
		fmt.Printf("| %s |\n", strings.Join(seps, " | "))
		for _, entry := range coll.Entries {
			row := make([]string, len(headers))
			for i, h := range headers {
				v, ok := entry[h]
				if !ok {
					row[i] = ""
				} else {
					row[i] = fmt.Sprintf("%v", v)
				}
			}
			fmt.Printf("| %s |\n", strings.Join(row, " | "))
		}
		return nil
	},
}

var collectionCreateCmd = &cobra.Command{
	Use:   "create <name>",
	Short: "Create a new collection",
	Example: `  bujo collection create "Reading List"
  bujo collection create "Reading List" --description "Books I want to read"`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		s := store.New(ResolveDir())
		if !s.IsInitialized() {
			fmt.Fprintln(os.Stderr, "error: bujo not initialized — run `bujo init` first")
			os.Exit(5)
		}

		if err := s.CreateCollection(args[0], collectionFlagDescription); err != nil {
			return fmt.Errorf("creating collection: %w", err)
		}

		if !quiet {
			fmt.Printf("✅ Created collection %q\n", args[0])
		}
		return nil
	},
}

var collectionAddCmd = &cobra.Command{
	Use:   "add <name>",
	Short: "Add a freeform JSON entry to a collection",
	Example: `  bujo collection add Birthdays --entry '{"name":"Alice","date":"Jun 15","notes":"likes coffee"}'
  bujo collection add "Reading List" --entry '{"title":"Dune","author":"Herbert","status":"unread"}'`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		if collectionFlagEntry == "" {
			return fmt.Errorf("--entry is required (JSON object)")
		}

		s := store.New(ResolveDir())
		if !s.IsInitialized() {
			fmt.Fprintln(os.Stderr, "error: bujo not initialized — run `bujo init` first")
			os.Exit(5)
		}

		var entry map[string]interface{}
		if err := json.Unmarshal([]byte(collectionFlagEntry), &entry); err != nil {
			return fmt.Errorf("parsing --entry JSON: %w", err)
		}

		if err := s.AddCollectionEntry(args[0], entry); err != nil {
			return fmt.Errorf("adding entry to collection: %w", err)
		}

		if !quiet {
			fmt.Printf("✅ Added entry to %q\n", args[0])
		}
		return nil
	},
}

// collectHeaders returns column headers from a slice of JSON entries.
// Keys from the first entry come first (preserving their iteration order as
// returned by Go's map range — deterministic enough in practice), then any
// extra keys from subsequent entries are appended in sorted order.
func collectHeaders(entries []map[string]interface{}) []string {
	if len(entries) == 0 {
		return nil
	}

	seen := make(map[string]bool)
	var headers []string

	// First pass: keys from all entries, in sorted order for stability.
	allKeys := make(map[string]bool)
	for _, e := range entries {
		for k := range e {
			allKeys[k] = true
		}
	}

	// Sort for a stable, predictable column order.
	sorted := make([]string, 0, len(allKeys))
	for k := range allKeys {
		sorted = append(sorted, k)
	}
	sort.Strings(sorted)

	for _, k := range sorted {
		if !seen[k] {
			headers = append(headers, k)
			seen[k] = true
		}
	}
	return headers
}

var (
	collectionFlagDescription string
	collectionFlagEntry       string
)

func init() {
	collectionCreateCmd.Flags().StringVar(&collectionFlagDescription, "description", "", "optional description")
	collectionAddCmd.Flags().StringVar(&collectionFlagEntry, "entry", "", "JSON object to add as an entry")

	collectionCmd.AddCommand(collectionListCmd)
	collectionCmd.AddCommand(collectionShowCmd)
	collectionCmd.AddCommand(collectionCreateCmd)
	collectionCmd.AddCommand(collectionAddCmd)
	rootCmd.AddCommand(collectionCmd)
}
