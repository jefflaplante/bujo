package cmd

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"

	"github.com/jefflaplante/bujo/internal/conduit"
	"github.com/jefflaplante/bujo/internal/store"
	"github.com/spf13/cobra"
)

// maxRequest bounds what `conduit call` reads from stdin.
const maxRequest = 1 << 20

var conduitCmd = &cobra.Command{
	Use:   "conduit",
	Short: "Conduit plugin protocol (manifest, call, view)",
	Long: `Serve the Conduit plugin protocol, version 1. Conduit runs these commands
itself; they print JSON and are not meant for daily use.

  bujo conduit manifest      describe the tools and views
  bujo conduit call <tool>   run a tool: JSON request on stdin, JSON result on stdout
  bujo conduit view <name>   draw a view as a Conduit surface scene; a sheet view
                             takes its arguments as a JSON request on stdin

A tool that fails (bad arguments, unknown id) prints {"ok": false, "error": ...}
and exits 0. A non-zero exit means the request itself could not be served.`,
	Example: `  bujo conduit manifest
  echo '{"protocol":1,"args":{"text":"Water plants"}}' | bujo conduit call add
  bujo conduit view today
  echo '{"protocol":1,"args":{"name":"home-projects"}}' | bujo conduit view collection`,
}

func conduitPlugin() *conduit.Plugin {
	dir, source := ResolveDirSource()
	return &conduit.Plugin{Store: store.New(dir), Version: Version, DirSource: source}
}

func writeJSON(v any) error {
	enc := json.NewEncoder(os.Stdout)
	enc.SetEscapeHTML(false)
	return enc.Encode(v)
}

var conduitManifestCmd = &cobra.Command{
	Use:          "manifest",
	Short:        "Print the plugin manifest",
	Args:         cobra.NoArgs,
	SilenceUsage: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		// Fail the load, not every later call: Conduit then reports the
		// plugin as not loaded with this message, and the agent (which has
		// no shell) never gets tools that cannot work. Nothing is created
		// here, so a mistyped BUJO_DIR is not silently a new, empty journal.
		// A journal in the old layout still loads: its tools then say
		// "run bujo upgrade", and the upgrade tool does it.
		p := conduitPlugin()
		if !p.Store.IsInitialized() {
			return fmt.Errorf("no bujo journal in %s: run `bujo init --dir %s`, or point BUJO_DIR at your journal", p.Store.Dir, p.Store.Dir)
		}
		return writeJSON(p.Manifest())
	},
}

var conduitCallCmd = &cobra.Command{
	Use:          "call <tool>",
	Short:        "Run a tool with a JSON request on stdin",
	Args:         cobra.ExactArgs(1),
	SilenceUsage: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		data, err := io.ReadAll(io.LimitReader(os.Stdin, maxRequest+1))
		if err != nil {
			return fmt.Errorf("reading request: %w", err)
		}
		if len(data) > maxRequest {
			return fmt.Errorf("request is larger than %d bytes", maxRequest)
		}
		var req conduit.CallRequest
		if len(data) > 0 {
			if err := json.Unmarshal(data, &req); err != nil {
				return fmt.Errorf("parsing request: %w", err)
			}
		}
		if req.Protocol != 0 && req.Protocol != conduit.ProtocolVersion {
			return fmt.Errorf("protocol %d is not supported (this plugin speaks %d)", req.Protocol, conduit.ProtocolVersion)
		}
		if req.Tool != "" && req.Tool != args[0] {
			return fmt.Errorf("request names tool %q but the command names %q", req.Tool, args[0])
		}
		res, err := conduitPlugin().Call(args[0], req.Args, req.Context)
		if err != nil {
			return err
		}
		return writeJSON(res)
	},
}

var conduitViewCmd = &cobra.Command{
	Use:          "view <name>",
	Short:        "Draw a view as a Conduit surface scene",
	Args:         cobra.ExactArgs(1),
	SilenceUsage: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		req, err := readViewRequest()
		if err != nil {
			return err
		}
		if req.View != "" && req.View != args[0] {
			return fmt.Errorf("request names view %q but the command names %q", req.View, args[0])
		}
		req.View = args[0]
		res, err := conduitPlugin().Draw(req)
		if err != nil {
			return err
		}
		return writeJSON(res)
	},
}

// readViewRequest reads the optional request of `conduit view`. A terminal
// or an empty stdin (an older Conduit) is no request.
func readViewRequest() (conduit.ViewRequest, error) {
	var req conduit.ViewRequest
	if st, err := os.Stdin.Stat(); err != nil || st.Mode()&os.ModeCharDevice != 0 {
		return req, nil
	}
	data, err := io.ReadAll(io.LimitReader(os.Stdin, maxRequest+1))
	if err != nil {
		return req, fmt.Errorf("reading request: %w", err)
	}
	if len(data) > maxRequest {
		return req, fmt.Errorf("request is larger than %d bytes", maxRequest)
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return req, nil
	}
	if err := json.Unmarshal(data, &req); err != nil {
		return req, fmt.Errorf("parsing request: %w", err)
	}
	if req.Protocol != 0 && req.Protocol != conduit.ProtocolVersion {
		return req, fmt.Errorf("protocol %d is not supported (this plugin speaks %d)", req.Protocol, conduit.ProtocolVersion)
	}
	return req, nil
}

func init() {
	conduitCmd.AddCommand(conduitManifestCmd, conduitCallCmd, conduitViewCmd)
	rootCmd.AddCommand(conduitCmd)
}
