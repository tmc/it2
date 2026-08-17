package session

import (
	"fmt"
	"time"

	"github.com/spf13/cobra"
	"github.com/tmc/it2/internal/cmdcore"
	"github.com/tmc/it2/internal/cmdutil"
	"github.com/tmc/it2/internal/completion"
	"github.com/tmc/it2/internal/formatting"
	"github.com/tmc/it2/internal/registry"
)

func newUnmoveCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "unmove <session-id>",
		Short: "Send a moved session back where it came from",
		Long: `Send a moved session back where it came from.

Every 'it2 session move' records the source's window, tab, and a neighbouring
pane before moving it. Undo aims at the neighbour rather than the tab id,
because ids are recycled and renumbered while a live pane is a real anchor.

If the neighbour is gone, the original tab is tried instead. If that is gone
too, there is nowhere to return to and the recorded origin is reported so the
placement can be chosen by hand.`,
		Example: cmdutil.Doc(`
			# Put a session back
			$ it2 session unmove sess_abc123

			# See where it would go
			$ it2 session unmove sess_abc123 --dry-run

			# Show the recorded origin without moving anything
			$ it2 session unmove sess_abc123 --show

			# Forget the recorded origin
			$ it2 session unmove sess_abc123 --forget
		`),
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: completion.SessionIDCompletion,
		RunE:              runUnmove,
	}

	cmd.Flags().Bool("dry-run", false, "Report where the session would go without moving it")
	cmd.Flags().Bool("show", false, "Print the recorded origin and stop")
	cmd.Flags().Bool("forget", false, "Discard the recorded origin without moving anything")
	cmd.Flags().Bool("json", false, "Output result as JSON")
	cmd.Flags().BoolP("quiet", "q", false, "Quiet mode - minimal output")

	return cmd
}

func runUnmove(cmd *cobra.Command, args []string) error {
	dryRun, _ := cmd.Flags().GetBool("dry-run")
	show, _ := cmd.Flags().GetBool("show")
	forget, _ := cmd.Flags().GetBool("forget")
	jsonOutput, _ := cmd.Flags().GetBool("json")
	quiet, _ := cmd.Flags().GetBool("quiet")

	timeout, _ := cmd.Flags().GetDuration("timeout")
	if timeout == 0 {
		timeout = 15 * time.Second
	}

	ctx, cancel := cmdcore.CreateContext(timeout)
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

	origin, err := registry.LoadOrigin(sessionID)
	if err != nil {
		return err
	}
	if origin == nil {
		return fmt.Errorf("no move recorded for session %s", shortID(sessionID))
	}

	if forget {
		if _, err := registry.ClearOrigin(sessionID); err != nil {
			return err
		}
		if !quiet {
			fmt.Printf("Forgot where %s came from\n", shortID(sessionID))
		}
		return nil
	}

	if show {
		if jsonOutput {
			return formatting.PrintJSON(origin)
		}
		fmt.Printf("Session %s came from %s at %s\n",
			shortID(sessionID), origin.Describe(), origin.MovedAt.Format(time.RFC3339))
		return nil
	}

	sessions, err := c.ListSessions(ctx)
	if err != nil {
		return fmt.Errorf("failed to list sessions: %w", err)
	}

	// The neighbour first; the tab it lived in second.
	anchor := ""
	via := ""
	if origin.NeighborID != "" && findSession(sessions, origin.NeighborID) != nil {
		anchor, via = origin.NeighborID, "its former neighbour"
	} else if origin.TabID != "" {
		for _, s := range sessions {
			if s.SessionID != sessionID && s.TabID == origin.TabID && s.WindowID == origin.WindowID {
				anchor, via = s.SessionID, "its former tab"
				break
			}
		}
	}
	if anchor == "" {
		return fmt.Errorf("nothing left of where %s came from (%s); place it by hand, then run 'it2 session unmove %s --forget'",
			shortID(sessionID), origin.Describe(), shortID(sessionID))
	}

	// The recorded direction is how the session was placed when it left, so
	// undo puts it back on the same side it came from.
	result := moveResult{
		Source:      sessionID,
		Destination: anchor,
		Vertical:    origin.Vertical,
		Before:      origin.Before,
		DryRun:      dryRun,
		Placement:   fmt.Sprintf("%s %s (%s)", placementWord(origin.Vertical, origin.Before), shortID(anchor), via),
		Origin:      origin.Describe(),
	}

	if dryRun {
		result.Success = true
		return reportMove(result, jsonOutput, quiet)
	}

	if err := c.MoveSession(ctx, sessionID, anchor, origin.Vertical, origin.Before); err != nil {
		return fmt.Errorf("failed to move session back: %w", err)
	}
	if _, err := registry.ClearOrigin(sessionID); err != nil {
		return err
	}

	result.Success = true
	result.Origin = ""
	return reportMove(result, jsonOutput, quiet)
}
