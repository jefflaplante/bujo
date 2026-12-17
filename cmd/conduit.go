package cmd

import (
	"os"

	"github.com/jefflaplante/bujo/internal/conduit"
	"github.com/jefflaplante/bujo/internal/store"
	"github.com/spf13/cobra"
)

var conduitCmd = &cobra.Command{
	Use:   "conduit",
	Short: "Conduit plugin protocol (manifest, call, view)",
	Long: `Serve the Conduit plugin protocol, version 1. Conduit runs these commands
itself; they print JSON and are not meant for daily use.

  bujo conduit manifest      describe the tools and views
  bujo conduit call <tool>   run a tool: JSON request on stdin, JSON result on stdout
  bujo conduit view <name>   draw a view as a Conduit surface scene; a sheet view
                             takes its arguments as a JSON request on stdin

A tool that fails for a reason the caller can fix (bad arguments, an unknown
id) prints {"ok": false, "error": ...} and exits 0. A non-zero exit means the
request itself could not be served, or the journal could not be read or written.`,
	Example: `  bujo conduit manifest
  echo '{"protocol":1,"args":{"text":"Water plants"}}' | bujo conduit call add
  bujo conduit view today
  echo '{"protocol":1,"args":{"name":"home-projects"}}' | bujo conduit view collection`,
}

// openJournal is the journal this run uses, as the plugin serves it.
func openJournal() *conduit.Journal {
	return &conduit.Journal{Store: store.New(ResolveDir()), Version: Version, DirFlag: bujoDir}
}

// serve answers one protocol request: the verb and its name are args.
func serve(args ...string) error {
	return openJournal().Plugin().Main(args, os.Stdin, os.Stdout)
}

var conduitManifestCmd = &cobra.Command{
	Use:          "manifest",
	Short:        "Print the plugin manifest",
	Args:         cobra.NoArgs,
	SilenceUsage: true,
	RunE:         func(cmd *cobra.Command, args []string) error { return serve("manifest") },
}

var conduitCallCmd = &cobra.Command{
	Use:          "call <tool>",
	Short:        "Run a tool with a JSON request on stdin",
	Args:         cobra.ExactArgs(1),
	SilenceUsage: true,
	RunE:         func(cmd *cobra.Command, args []string) error { return serve("call", args[0]) },
}

var conduitViewCmd = &cobra.Command{
	Use:          "view <name>",
	Short:        "Draw a view as a Conduit surface scene",
	Args:         cobra.ExactArgs(1),
	SilenceUsage: true,
	RunE:         func(cmd *cobra.Command, args []string) error { return serve("view", args[0]) },
}

func init() {
	conduitCmd.AddCommand(conduitManifestCmd, conduitCallCmd, conduitViewCmd)
	rootCmd.AddCommand(conduitCmd)
}
