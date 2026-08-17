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

// newMarkStaleCommand creates the mark-stale subcommand, which tombstones a
// pane whose occupant has gone.
func newMarkStaleCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "mark-stale <session-id>",
		Short: "Mark a session stale, optionally forwarding to where it moved",
		Long: `Mark a session stale, optionally forwarding to where its occupant moved.

When a session dies, iTerm2 restores its id as a shell. A stale pane and a
healthy idle pane then look identical, both in 'session list' and to anything
about to send text, so messages meant for an agent get typed into a bash
prompt and answered with syntax errors.

Marking a session stale sets a badge and records a tombstone. Afterwards:

  - 'send-text' to the stale id fails with the forwarding address in the
    error instead of typing into the prompt
  - '--require not-stale' fails the same way, before anything is sent

Clear the marker with --clear when a pane is reused for real work.

Tombstones live in ~/.it2/sessions/<session-id>/tombstone.json.`,
		Example: cmdutil.Doc(`
			# Mark a pane stale and say where its conversation went
			$ it2 session mark-stale 9CD7B6A2 --moved-to 20917074

			# Mark stale with a reason and no forwarding address
			$ it2 session mark-stale 9CD7B6A2 --reason 'agent relaunched elsewhere'

			# Clear the marker
			$ it2 session mark-stale 9CD7B6A2 --clear

			# List every stale session
			$ it2 session mark-stale --list
		`),
		Args: cobra.MaximumNArgs(1),
		RunE: runMarkStale,
	}

	cmd.Flags().String("moved-to", "", "Session the occupant moved to, reported by later sends")
	cmd.Flags().String("reason", "", "Why the session is stale")
	cmd.Flags().Bool("clear", false, "Remove the stale marker instead of setting one")
	cmd.Flags().Bool("list", false, "List every stale session")
	cmd.Flags().Bool("no-badge", false, "Do not set a badge on the stale session")
	cmd.Flags().BoolP("quiet", "q", false, "Quiet mode - no output unless error")

	cmd.ValidArgsFunction = completion.SessionIDCompletion
	cmd.RegisterFlagCompletionFunc("moved-to", completion.SessionIDCompletion)

	return cmd
}

func runMarkStale(cmd *cobra.Command, args []string) error {
	list, _ := cmd.Flags().GetBool("list")
	if list {
		return listTombstones(cmd)
	}
	if len(args) == 0 {
		return fmt.Errorf("session-id is required (or use --list)")
	}

	clear, _ := cmd.Flags().GetBool("clear")
	movedTo, _ := cmd.Flags().GetString("moved-to")
	reason, _ := cmd.Flags().GetString("reason")
	noBadge, _ := cmd.Flags().GetBool("no-badge")
	quiet, _ := cmd.Flags().GetBool("quiet")

	ctx, cancel := cmdcore.CreateContext(cmdcore.GetTimeout(cmd))
	defer cancel()

	c, err := cmdcore.ConnectClient(ctx, cmdcore.GetURL(cmd))
	if err != nil {
		return fmt.Errorf("failed to connect: %w", err)
	}
	defer c.Close()

	sessionID, err := c.ResolveSessionID(ctx, args[0])
	if err != nil {
		return fmt.Errorf("failed to resolve session ID: %w", err)
	}

	if clear {
		removed, err := registry.ClearTombstone(sessionID)
		if err != nil {
			return err
		}
		if !noBadge {
			// Best effort: the badge is cosmetic and the session may be gone.
			_ = c.ClearSessionBadge(ctx, sessionID)
		}
		if quiet {
			return nil
		}
		if !removed {
			fmt.Printf("Session %s was not marked stale\n", shortID(sessionID))
			return nil
		}
		fmt.Printf("Cleared stale marker on %s\n", shortID(sessionID))
		return nil
	}

	if movedTo != "" {
		movedTo, err = c.ResolveSessionID(ctx, movedTo)
		if err != nil {
			return fmt.Errorf("failed to resolve --moved-to session ID: %w", err)
		}
		if movedTo == sessionID {
			return fmt.Errorf("--moved-to names the session being marked stale")
		}
	}

	tombstone := &registry.Tombstone{SessionID: sessionID, MovedTo: movedTo, Reason: reason}
	if err := registry.SaveTombstone(tombstone); err != nil {
		return err
	}

	if !noBadge {
		badge := "STALE"
		if movedTo != "" {
			badge = "STALE\n-> " + shortID(movedTo)
		}
		if err := c.SetSessionBadge(ctx, sessionID, badge); err != nil {
			fmt.Fprintf(os.Stderr, "warning: failed to set badge: %v\n", err)
		}
	}

	if quiet {
		return nil
	}
	fmt.Println(tombstone.Forwarding())
	return nil
}

func listTombstones(cmd *cobra.Command) error {
	tombstones, err := registry.Tombstones()
	if err != nil {
		return err
	}

	format, _ := cmd.Flags().GetString("format")
	if format == "json" {
		return formatting.PrintJSON(tombstones)
	}
	if len(tombstones) == 0 {
		fmt.Fprintln(os.Stderr, "No sessions marked stale.")
		return nil
	}

	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "SESSION\tMOVED TO\tMARKED\tREASON")
	for _, t := range tombstones {
		movedTo := "-"
		if t.MovedTo != "" {
			movedTo = shortID(t.MovedTo)
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", shortID(t.SessionID), movedTo, t.MarkedAt.Format(time.RFC3339), t.Reason)
	}
	return w.Flush()
}
