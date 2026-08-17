package session

import (
	"fmt"
	"os"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"
	"github.com/tmc/it2/internal/cmdcore"
	"github.com/tmc/it2/internal/cmdutil"
	"github.com/tmc/it2/internal/completion"
	"github.com/tmc/it2/internal/formatting"
	"github.com/tmc/it2/internal/registry"
)

// newAliasCommand creates the alias subcommand, which binds durable names to
// sessions.
func newAliasCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "alias",
		Short: "Bind durable names to sessions",
		Long: `Bind durable names to sessions.

A pane id is a location, not an identity: a conversation holds one for a while
and then moves, and an id copied out of an old transcript addresses wherever
that peer used to be. An alias is resolved every time it is used, so it keeps
pointing at the session across re-homing, restarts, and renumbering.

Anywhere a session id is accepted, "@name" names an alias:

    it2 session alias set reviewer 9CD7B6A2
    it2 session send-text @reviewer 'ready for the next diff'

Aliases are stored in ~/.it2/aliases.json.`,
		Example: cmdutil.Doc(`
			# Bind a name to a session
			$ it2 session alias set reviewer 9CD7B6A2

			# Bind a name to the current session
			$ it2 session alias set me

			# Use it
			$ it2 session send-text @reviewer 'ready'

			# See what a name points at right now
			$ it2 session alias get reviewer

			# List every binding, flagging the ones that no longer resolve
			$ it2 session alias list

			# Drop a binding
			$ it2 session alias remove reviewer
		`),
	}

	cmd.AddCommand(newAliasSetCommand(), newAliasGetCommand(), newAliasListCommand(), newAliasRemoveCommand())
	return cmd
}

func newAliasSetCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "set <name> [session-id]",
		Short: "Bind a name to a session",
		Long: `Bind a name to a session.

The session defaults to the current one. The session id is resolved once, at
binding time, so that the alias records a session rather than a prefix.`,
		Args: cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			name := args[0]
			target := ""
			if len(args) > 1 {
				target = args[1]
			}
			note, _ := cmd.Flags().GetString("note")

			ctx, cancel := cmdcore.CreateContext(cmdcore.GetTimeout(cmd))
			defer cancel()

			c, err := cmdcore.ConnectClient(ctx, cmdcore.GetURL(cmd))
			if err != nil {
				return fmt.Errorf("failed to connect: %w", err)
			}
			defer c.Close()

			sessionID, err := c.ResolveSessionID(ctx, target)
			if err != nil {
				return fmt.Errorf("failed to resolve session ID: %w", err)
			}

			alias, err := registry.SetAlias(name, sessionID, note)
			if err != nil {
				return err
			}

			if quiet, _ := cmd.Flags().GetBool("quiet"); quiet {
				return nil
			}
			fmt.Printf("Bound @%s to %s\n", alias.Name, alias.SessionID)
			return nil
		},
	}

	cmd.Flags().String("note", "", "Note recorded with the binding")
	cmd.Flags().BoolP("quiet", "q", false, "Quiet mode - no output unless error")
	cmd.ValidArgsFunction = func(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
		if len(args) == 1 {
			return completion.SessionIDCompletion(cmd, args, toComplete)
		}
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	return cmd
}

func newAliasGetCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "get <name>",
		Short: "Print the session a name is bound to",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			alias, ok, err := registry.LookupAlias(args[0])
			if err != nil {
				return err
			}
			if !ok {
				return fmt.Errorf("no session alias named %q", registry.TrimAlias(args[0]))
			}

			format, _ := cmd.Flags().GetString("format")
			if format == "json" {
				return formatting.PrintJSON(alias)
			}
			fmt.Println(alias.SessionID)
			return nil
		},
		ValidArgsFunction: aliasNameCompletion,
	}
	return cmd
}

func newAliasListCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "list",
		Aliases: []string{"ls"},
		Short:   "List every alias and whether it still resolves",
		Long: `List every alias.

Each binding is checked against the live session list, so a name whose session
has gone is reported as dangling rather than silently returning a dead id.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			aliases, err := registry.Aliases()
			if err != nil {
				return err
			}

			live := map[string]bool{}
			ctx, cancel := cmdcore.CreateContext(cmdcore.GetTimeout(cmd))
			defer cancel()
			if c, err := cmdcore.ConnectClient(ctx, cmdcore.GetURL(cmd)); err == nil {
				defer c.Close()
				if sessions, err := c.ListSessions(ctx); err == nil {
					for _, s := range sessions {
						live[s.SessionID] = true
					}
				}
			}

			type row struct {
				registry.Alias
				Live bool `json:"live"`
			}
			rows := make([]row, len(aliases))
			for i, a := range aliases {
				rows[i] = row{Alias: a, Live: live[a.SessionID]}
			}

			format, _ := cmd.Flags().GetString("format")
			if format == "json" {
				return formatting.PrintJSON(rows)
			}
			if len(rows) == 0 {
				fmt.Fprintln(os.Stderr, "No aliases. Bind one with 'it2 session alias set <name> [session-id]'.")
				return nil
			}

			w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
			fmt.Fprintln(w, "NAME\tSESSION\tSTATE\tUPDATED\tNOTE")
			for _, r := range rows {
				state := "dangling"
				if r.Live {
					state = "live"
				}
				fmt.Fprintf(w, "@%s\t%s\t%s\t%s\t%s\n",
					r.Name, shortID(r.SessionID), state, r.UpdatedAt.Format(time.RFC3339), r.Note)
			}
			return w.Flush()
		},
	}
	return cmd
}

func newAliasRemoveCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:               "remove <name>",
		Aliases:           []string{"rm", "unset"},
		Short:             "Drop a binding",
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: aliasNameCompletion,
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := registry.RemoveAlias(args[0]); err != nil {
				return err
			}
			if quiet, _ := cmd.Flags().GetBool("quiet"); quiet {
				return nil
			}
			fmt.Printf("Removed @%s\n", registry.TrimAlias(args[0]))
			return nil
		},
	}
	cmd.Flags().BoolP("quiet", "q", false, "Quiet mode - no output unless error")
	return cmd
}

// aliasNameCompletion completes bound alias names.
func aliasNameCompletion(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
	if len(args) > 0 {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	aliases, err := registry.Aliases()
	if err != nil {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	names := make([]string, len(aliases))
	for i, a := range aliases {
		names[i] = a.Name
	}
	return names, cobra.ShellCompDirectiveNoFileComp
}

// shortID abbreviates a session id for display.
func shortID(sessionID string) string {
	if len(sessionID) > 8 {
		return sessionID[:8]
	}
	return sessionID
}
