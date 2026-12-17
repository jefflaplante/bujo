package cmd

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/jefflaplante/aegis-plugin-sdk/protocol"
	"github.com/jefflaplante/bujo/internal/conduit"
	"github.com/jefflaplante/bujo/internal/store"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// Every Conduit plugin tool is also a command: `bujo complete <id>` runs the
// same code as the agent's bujo_complete and a tap on a tile. The commands
// are built from the tools' definitions, so the two cannot drift apart:
// each property of a tool's input schema is a flag, and the tool's main
// property may also be given as a plain argument.

// toolGroups are name prefixes that become a parent command:
// future_add is `bujo future add`.
var toolGroups = map[string]string{
	"future":     "The future log: later months and someday",
	"monthly":    "A month's theme, goals, focus and reflection",
	"collection": "Collections: pages by topic, records and trackers",
	"review":     "The daily and monthly reflection",
}

func init() {
	// The tools as the manifest has them, the SDK's paths among them; the
	// journal is opened only when a command runs.
	p := (&conduit.Journal{Store: store.New(""), Version: Version}).Plugin()
	args := map[string]string{}
	for _, t := range p.Tools {
		args[t.Name] = t.Arg
	}
	groups := map[string]*cobra.Command{}
	for _, d := range p.Manifest().Tools {
		parent, use := rootCmd, d.Name
		if g, rest, ok := strings.Cut(d.Name, "_"); ok && toolGroups[g] != "" {
			if groups[g] == nil {
				groups[g] = &cobra.Command{Use: g, Short: toolGroups[g]}
				rootCmd.AddCommand(groups[g])
			}
			parent, use = groups[g], rest
		}
		parent.AddCommand(toolCommand(d, args[d.Name], use))
	}
}

// toolCommand is the command for one tool; arg names the property it also
// takes as plain arguments.
func toolCommand(d protocol.Tool, arg, use string) *cobra.Command {
	props, _ := d.InputSchema["properties"].(map[string]any)
	names := make([]string, 0, len(props))
	for name := range props {
		names = append(names, name)
	}
	sort.Strings(names)
	short, _, _ := strings.Cut(d.Description, ". ")
	c := &cobra.Command{
		Use:          use,
		Short:        strings.TrimSuffix(short, "."),
		Long:         d.Description,
		SilenceUsage: true,
	}
	if arg != "" {
		c.Use += " [" + arg + "]"
	}
	// --dry-run and --dry_run are the same flag: a property's name has
	// underscores, people type hyphens.
	c.Flags().SetNormalizeFunc(func(_ *pflag.FlagSet, name string) pflag.NormalizedName {
		return pflag.NormalizedName(strings.ReplaceAll(name, "-", "_"))
	})
	kinds := map[string]string{}
	for _, name := range names {
		prop, _ := props[name].(map[string]any)
		desc, _ := prop["description"].(string)
		if vals, ok := prop["enum"].([]string); ok {
			desc += " (" + strings.Join(vals, ", ") + ")"
		}
		kind, _ := prop["type"].(string)
		kinds[name] = kind
		switch kind {
		case "boolean":
			c.Flags().Bool(name, false, desc)
		case "integer":
			c.Flags().Int(name, 0, desc)
		case "array":
			c.Flags().StringSlice(name, nil, desc+" (comma-separated)")
		case "object":
			c.Flags().String(name, "", desc+" (a JSON object)")
		default:
			c.Flags().String(name, "", desc)
		}
	}
	c.RunE = func(cmd *cobra.Command, args []string) error {
		call := map[string]any{}
		for _, name := range names {
			if !cmd.Flags().Changed(name) {
				continue
			}
			switch kinds[name] {
			case "boolean":
				call[name], _ = cmd.Flags().GetBool(name)
			case "integer":
				call[name], _ = cmd.Flags().GetInt(name)
			case "array":
				call[name], _ = cmd.Flags().GetStringSlice(name)
			case "object":
				text, _ := cmd.Flags().GetString(name)
				var v map[string]any
				if err := json.Unmarshal([]byte(text), &v); err != nil {
					return fmt.Errorf("--%s must be a JSON object: %w", name, err)
				}
				call[name] = v
			default:
				call[name], _ = cmd.Flags().GetString(name)
			}
		}
		if len(args) > 0 {
			if arg == "" {
				return fmt.Errorf("%s takes no plain arguments: use its flags", cmd.CommandPath())
			}
			if _, dup := call[arg]; dup {
				return fmt.Errorf("give %s once: as an argument or as --%s", arg, arg)
			}
			call[arg] = strings.Join(args, " ")
		}
		raw, err := json.Marshal(call)
		if err != nil {
			return err
		}
		res, err := openJournal().Plugin().Call(d.Name, raw, protocol.CallContext{Origin: protocol.OriginCLI, Principal: protocol.PrincipalOwner})
		if err != nil {
			return err
		}
		if !res.OK {
			return errors.New(res.Error)
		}
		if jsonOut {
			enc := json.NewEncoder(os.Stdout)
			enc.SetIndent("", "  ")
			enc.SetEscapeHTML(false)
			return enc.Encode(res.Data)
		}
		if !quiet {
			fmt.Println(strings.TrimRight(res.Content, "\n"))
		}
		return nil
	}
	return c
}
