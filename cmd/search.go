package cmd

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/jefflaplante/bujo/internal/model"
	"github.com/jefflaplante/bujo/internal/store"
	"github.com/spf13/cobra"
)

var searchScope string

var searchCmd = &cobra.Command{
	Use:   "search <query>",
	Short: "Search entries across daily and future logs",
	Long: `Case-insensitive text search across daily and/or future log entries.

Scope controls which logs are searched:
  all         daily + future (default)
  daily       daily log only
  future      future log only
  collections not yet supported (reserved for future use)

Results are grouped by source (Daily, Future).`,
	Example: `  bujo search "dentist"
  bujo search "infra" --scope daily
  bujo search "conference" --scope future
  bujo search "deploy" --json`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		s := store.New(ResolveDir())
		if !s.IsInitialized() {
			fmt.Fprintln(os.Stderr, "error: bujo is not initialized — run `bujo init` first")
			os.Exit(5)
		}

		query := args[0]

		var dailyResults []model.Entry
		var futureResults []model.FutureEntry
		var errs []string

		searchDaily := searchScope == "all" || searchScope == "daily"
		searchFuture := searchScope == "all" || searchScope == "future"

		if searchScope == "collections" {
			fmt.Fprintln(os.Stderr, "note: collections search is not yet supported")
			os.Exit(1)
		}

		if searchScope != "all" && searchScope != "daily" && searchScope != "future" && searchScope != "collections" {
			return fmt.Errorf("unknown scope %q — use: all, daily, future", searchScope)
		}

		if searchDaily {
			results, err := s.SearchEntries(query)
			if err != nil {
				errs = append(errs, fmt.Sprintf("daily: %v", err))
			} else {
				dailyResults = results
			}
		}

		if searchFuture {
			results, err := s.SearchFuture(query)
			if err != nil {
				errs = append(errs, fmt.Sprintf("future: %v", err))
			} else {
				futureResults = results
			}
		}

		if len(errs) > 0 {
			return fmt.Errorf("search errors: %s", strings.Join(errs, "; "))
		}

		if jsonOut {
			out := map[string]interface{}{
				"query":  query,
				"daily":  dailyResults,
				"future": futureResults,
			}
			enc := json.NewEncoder(os.Stdout)
			enc.SetIndent("", "  ")
			return enc.Encode(out)
		}

		printSearchResults(query, dailyResults, futureResults)
		return nil
	},
}

func init() {
	searchCmd.Flags().StringVar(&searchScope, "scope", "all", "scope to search: all, daily, future")
	rootCmd.AddCommand(searchCmd)
}

func printSearchResults(query string, daily []model.Entry, future []model.FutureEntry) {
	total := len(daily) + len(future)
	fmt.Printf("## Search: \"%s\"  (%d result", query, total)
	if total != 1 {
		fmt.Print("s")
	}
	fmt.Print(")\n\n")

	if total == 0 {
		fmt.Println("_No matching entries found._")
		return
	}

	if len(daily) > 0 {
		fmt.Printf("### Daily Log  (%d)\n\n", len(daily))
		for _, e := range daily {
			sig := entrySignifier(e)
			tags := ""
			if len(e.Tags) > 0 {
				tags = "  `" + strings.Join(e.Tags, "` `") + "`"
			}
			fmt.Printf("%s %s  (%s) — %s%s\n", sig, e.Text, e.ID[:6], e.Date, tags)
		}
		fmt.Println()
	}

	if len(future) > 0 {
		fmt.Printf("### Future Log  (%d)\n\n", len(future))
		for _, e := range future {
			marker := "- [ ]"
			if e.Status == model.StatusCompleted {
				marker = "- [x]"
			} else if e.Status == model.StatusCancelled {
				marker = "- [-]"
			}
			target := ""
			if e.TargetDate != "" {
				target = " → " + e.TargetDate
			} else if e.TargetMonth != "" {
				target = " → " + e.TargetMonth
			}
			tags := ""
			if len(e.Tags) > 0 {
				tags = "  `" + strings.Join(e.Tags, "` `") + "`"
			}
			fmt.Printf("%s %s  (%s)%s%s\n", marker, e.Text, e.ID[:6], target, tags)
		}
		fmt.Println()
	}
}

// entrySignifier returns the appropriate BuJo markdown signifier for any entry type.
func entrySignifier(e model.Entry) string {
	switch e.Type {
	case model.TypeTask:
		return taskSignifier(e.Status)
	case model.TypeEvent:
		return "- ○"
	case model.TypeNote:
		return "- —"
	default:
		return "-"
	}
}
