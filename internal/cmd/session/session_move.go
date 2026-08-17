package session

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/spf13/cobra"
	"github.com/tmc/it2/internal/client"
	"github.com/tmc/it2/internal/cmdcore"
	"github.com/tmc/it2/internal/cmdutil"
	"github.com/tmc/it2/internal/completion"
	"github.com/tmc/it2/internal/formatting"
	"github.com/tmc/it2/internal/registry"
	"github.com/tmc/it2/internal/sessionvars"
	pb "github.com/tmc/it2/proto"
)

func newMoveCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "move <source-session-id> [destination-session-id]",
		Short: "Move a session next to another, or into a tab or window",
		Long: `Move a session somewhere else.

With a destination session, the source becomes a split pane of that session's
pane. That was once the only destination available, which made consolidation
self-defeating: every move turned a clean tab into a bigger split grid, so
collapsing a sprawl of windows meant trading it for a sprawl of splits.

The other destinations do not split anything:

  --new-tab [--in-window <id>]  a tab of its own, in the source's window or
                                the named one
  --new-window                  a window of its own

And two name a place instead of a pane, splitting a pane already there:

  --to-tab <tab-id>             into that tab
  --to-window <window-id>       into that window

Every move records where the source came from, so 'it2 session unmove' can
send it back. Use --dry-run first to see what a move would do.

The move will fail if:
  - Either session ID is invalid
  - Sessions are not compatible (e.g., tmux vs non-tmux)
  - Either session has no tab
  - Either session is locked
  - Panes are maximized (will auto-unmaximize)`,
		Example: cmdutil.Doc(`
			# Move current session below another session (horizontal split)
			$ it2 session move $ITERM_SESSION_ID sess_abc123

			# Move session above the destination (horizontal split before)
			$ it2 session move sess_abc123 sess_def456 --before

			# Move session to the left of destination (vertical split before)
			$ it2 session move sess_abc123 sess_def456 --vertical --before

			# Give a session its own tab, without splitting anything
			$ it2 session move sess_abc123 --new-tab

			# ... in a particular window
			$ it2 session move sess_abc123 --new-tab --in-window 2

			# Give a session its own window
			$ it2 session move sess_abc123 --new-window

			# Move into an existing tab or window, splitting a pane there
			$ it2 session move sess_abc123 --to-tab 7
			$ it2 session move sess_abc123 --to-window 2

			# See what would happen without doing it
			$ it2 session move sess_abc123 --new-window --dry-run

			# Put it back where it was
			$ it2 session unmove sess_abc123

			# Move with JSON output for scripting
			$ it2 session move sess_abc123 sess_def456 --json

			# Quiet mode - no output unless error
			$ it2 session move sess_abc123 sess_def456 --quiet
		`),
		Args: cobra.RangeArgs(1, 2),
		RunE: runMove,
	}

	cmd.Flags().BoolP("vertical", "v", false, "Split destination left/right instead of top/bottom")
	cmd.Flags().BoolP("before", "b", false, "Place source above (or left of) destination instead of below (or right of) it")
	cmd.Flags().String("to-tab", "", "Move into this tab, splitting a pane already there")
	cmd.Flags().String("to-window", "", "Move into this window, splitting a pane already there")
	cmd.Flags().Bool("new-tab", false, "Move into a tab of its own")
	cmd.Flags().String("in-window", "", "Window to create --new-tab in (default: the source's window)")
	cmd.Flags().Bool("new-window", false, "Move into a window of its own")
	cmd.Flags().Bool("dry-run", false, "Report what the move would do without doing it")
	cmd.Flags().Bool("json", false, "Output result as JSON")
	cmd.Flags().BoolP("quiet", "q", false, "Quiet mode - minimal output")

	cmd.ValidArgsFunction = completion.SessionIDCompletion
	cmd.RegisterFlagCompletionFunc("to-tab", completion.TabIDCompletion)
	cmd.RegisterFlagCompletionFunc("to-window", completion.WindowIDCompletion)
	cmd.RegisterFlagCompletionFunc("in-window", completion.WindowIDCompletion)

	return cmd
}

// moveResult describes a completed or contemplated move.
type moveResult struct {
	Success     bool   `json:"success"`
	DryRun      bool   `json:"dry_run,omitempty"`
	Source      string `json:"source"`
	Destination string `json:"destination,omitempty"`
	Placement   string `json:"placement"`
	Vertical    bool   `json:"vertical,omitempty"`
	Before      bool   `json:"before,omitempty"`
	Origin      string `json:"origin,omitempty"`
}

func runMove(cmd *cobra.Command, args []string) error {
	sourceID := args[0]
	destArg := ""
	if len(args) > 1 {
		destArg = args[1]
	}

	vertical, _ := cmd.Flags().GetBool("vertical")
	before, _ := cmd.Flags().GetBool("before")
	toTab, _ := cmd.Flags().GetString("to-tab")
	toWindow, _ := cmd.Flags().GetString("to-window")
	newTab, _ := cmd.Flags().GetBool("new-tab")
	inWindow, _ := cmd.Flags().GetString("in-window")
	newWindow, _ := cmd.Flags().GetBool("new-window")
	dryRun, _ := cmd.Flags().GetBool("dry-run")
	jsonOutput, _ := cmd.Flags().GetBool("json")
	quiet, _ := cmd.Flags().GetBool("quiet")

	// Exactly one destination.
	var chosen []string
	if destArg != "" {
		chosen = append(chosen, "a destination session")
	}
	if toTab != "" {
		chosen = append(chosen, "--to-tab")
	}
	if toWindow != "" {
		chosen = append(chosen, "--to-window")
	}
	if newTab {
		chosen = append(chosen, "--new-tab")
	}
	if newWindow {
		chosen = append(chosen, "--new-window")
	}
	switch len(chosen) {
	case 1:
	case 0:
		return fmt.Errorf("no destination: give a destination session, or one of --to-tab, --to-window, --new-tab, --new-window")
	default:
		return fmt.Errorf("more than one destination given (%s); pick one", joinWords(chosen))
	}
	if inWindow != "" && !newTab {
		return fmt.Errorf("--in-window only applies to --new-tab")
	}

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

	sourceID, err = c.ResolveSessionID(ctx, sourceID)
	if err != nil {
		return fmt.Errorf("failed to resolve source session ID: %w", err)
	}

	sessions, err := c.ListSessions(ctx)
	if err != nil {
		return fmt.Errorf("failed to list sessions: %w", err)
	}
	source := findSession(sessions, sourceID)
	if source == nil {
		return fmt.Errorf("source session %s is not in the session list", shortID(sourceID))
	}
	origin := originOf(source, sessions, vertical, before)

	result := moveResult{
		Source:   sourceID,
		Vertical: vertical,
		Before:   before,
		DryRun:   dryRun,
		Origin:   origin.Describe(),
	}

	switch {
	case destArg != "":
		destID, err := c.ResolveSessionID(ctx, destArg)
		if err != nil {
			return fmt.Errorf("failed to resolve destination session ID: %w", err)
		}
		if destID == sourceID {
			return fmt.Errorf("source and destination are the same session")
		}
		result.Destination = destID
		result.Placement = fmt.Sprintf("%s %s", placementWord(vertical, before), shortID(destID))

	case toTab != "", toWindow != "":
		anchor, where, err := anchorIn(ctx, c, sessions, sourceID, toTab, toWindow)
		if err != nil {
			return err
		}
		result.Destination = anchor
		result.Placement = fmt.Sprintf("%s %s, in %s", placementWord(vertical, before), shortID(anchor), where)

	case newTab:
		result.Placement = "a new tab"
		if inWindow != "" {
			windowID, err := c.ResolveWindowID(ctx, inWindow)
			if err != nil {
				return fmt.Errorf("failed to resolve --in-window: %w", err)
			}
			result.Placement = fmt.Sprintf("a new tab in window %s", inWindow)
			inWindow = windowID
		} else {
			inWindow = source.WindowID
		}

	case newWindow:
		result.Placement = "a new window"
	}

	if dryRun {
		result.Success = true
		return reportMove(result, jsonOutput, quiet)
	}

	// A fresh tab or window is reached by moving into the placeholder session
	// it opens with, then closing that placeholder. iTerm2 offers no API to
	// move a pane straight to a tab, and the placeholder makes the composite
	// operation observable: if the move fails, the placeholder is closed and
	// the source has not been touched.
	if newTab || newWindow {
		destID, cleanup, err := openPlaceholder(ctx, c, newWindow, inWindow, profileOf(ctx, c, sourceID))
		if err != nil {
			return err
		}
		if err := c.MoveSession(ctx, sourceID, destID, vertical, before); err != nil {
			cleanup()
			return fmt.Errorf("failed to move session: %w", err)
		}
		cleanup()
		result.Destination = destID
	} else if err := c.MoveSession(ctx, sourceID, result.Destination, vertical, before); err != nil {
		return fmt.Errorf("failed to move session: %w", err)
	}

	if err := registry.SaveOrigin(origin); err != nil {
		fmt.Fprintf(os.Stderr, "warning: failed to record where %s came from: %v\n", shortID(sourceID), err)
	}

	result.Success = true
	return reportMove(result, jsonOutput, quiet)
}

// originOf records where a session is now, before it is moved away. The
// neighbour is another pane in the same tab: tab ids are recycled, a live pane
// is not.
func originOf(source *client.SessionInfo, sessions []*client.SessionInfo, vertical, before bool) *registry.Origin {
	origin := &registry.Origin{
		SessionID:    source.SessionID,
		WindowID:     source.WindowID,
		WindowNumber: source.WindowNumber,
		TabID:        source.TabID,
		Vertical:     vertical,
		Before:       before,
	}
	// Prefer the pane it was split from; fall back to any tab-mate.
	for _, s := range sessions {
		if s.SessionID == source.SessionID {
			continue
		}
		if s.SessionID == source.ParentSessionID {
			origin.NeighborID = s.SessionID
			return origin
		}
		if origin.NeighborID == "" && s.TabID == source.TabID && s.WindowID == source.WindowID {
			origin.NeighborID = s.SessionID
		}
	}
	return origin
}

// anchorIn picks a session to split when the destination names a tab or a
// window rather than a pane.
func anchorIn(ctx context.Context, c *client.Client, sessions []*client.SessionInfo, sourceID, toTab, toWindow string) (anchor, where string, err error) {
	var wantTab, wantWindow string
	if toTab != "" {
		wantTab, err = c.ResolveTabID(ctx, toTab)
		if err != nil {
			return "", "", fmt.Errorf("failed to resolve --to-tab: %w", err)
		}
		where = "tab " + toTab
	} else {
		wantWindow, err = c.ResolveWindowID(ctx, toWindow)
		if err != nil {
			return "", "", fmt.Errorf("failed to resolve --to-window: %w", err)
		}
		where = "window " + toWindow
	}

	for _, s := range sessions {
		if s.SessionID == sourceID {
			continue
		}
		if wantTab != "" && s.TabID == wantTab {
			return s.SessionID, where, nil
		}
		if wantWindow != "" && s.WindowID == wantWindow {
			return s.SessionID, where, nil
		}
	}
	return "", "", fmt.Errorf("%s holds no other session to split; use --new-tab or --new-window instead", where)
}

// profileOf returns the profile a session runs, so a placeholder pane opens
// looking like the pane about to replace it. Falls back to the default
// profile, which is the only name iTerm2 guarantees exists.
func profileOf(ctx context.Context, c *client.Client, sessionID string) string {
	if name, err := c.GetVariableWithScope(ctx, "session", sessionID, "profileName"); err == nil {
		if name, ok := sessionvars.Decode(name); ok {
			return name
		}
	}
	return "Default"
}

// openPlaceholder creates a tab or window and returns the session it opens
// with, along with a function that closes it once the real pane has arrived.
func openPlaceholder(ctx context.Context, c *client.Client, newWindow bool, windowID, profile string) (string, func(), error) {
	var (
		resp *pb.CreateTabResponse
		err  error
	)
	if newWindow {
		resp, err = c.CreateWindow(ctx, profile)
	} else {
		resp, err = c.CreateTabWithOptions(ctx, profile, windowID, 0, "")
	}
	if err != nil {
		return "", nil, fmt.Errorf("failed to create the destination: %w", err)
	}
	placeholder := resp.GetSessionId()
	if placeholder == "" {
		return "", nil, fmt.Errorf("the new tab or window reported no session")
	}

	cleanup := func() {
		if _, err := c.CloseSessions(ctx, []string{placeholder}, true); err != nil {
			fmt.Fprintf(os.Stderr, "warning: failed to close the placeholder pane %s: %v\n", shortID(placeholder), err)
		}
	}
	return placeholder, cleanup, nil
}

func reportMove(result moveResult, jsonOutput, quiet bool) error {
	if quiet {
		return nil
	}
	if jsonOutput {
		return formatting.PrintJSON(result)
	}

	verb := "Moved"
	if result.DryRun {
		verb = "Would move"
	}
	fmt.Printf("%s session %s to %s\n", verb, shortID(result.Source), result.Placement)
	if result.Origin != "" {
		suffix := " (recorded, undo with 'it2 session unmove')"
		if result.DryRun {
			suffix = ""
		}
		fmt.Printf("  from %s%s\n", result.Origin, suffix)
	}
	return nil
}

func placementWord(vertical, before bool) string {
	switch {
	case vertical && before:
		return "left of"
	case vertical:
		return "right of"
	case before:
		return "above"
	default:
		return "below"
	}
}

func findSession(sessions []*client.SessionInfo, sessionID string) *client.SessionInfo {
	for _, s := range sessions {
		if s.SessionID == sessionID {
			return s
		}
	}
	return nil
}

func joinWords(words []string) string {
	switch len(words) {
	case 0:
		return ""
	case 1:
		return words[0]
	case 2:
		return words[0] + " and " + words[1]
	default:
		return words[0] + ", " + joinWords(words[1:])
	}
}
