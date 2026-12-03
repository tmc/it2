package session

import (
	"github.com/spf13/cobra"
	"github.com/tmc/it2/internal/cmdutil"
	"github.com/tmc/it2/internal/completion"
)

func newSetBadgeCommand() *cobra.Command {
	template := cmdutil.CommandTemplate{
		Use:   "set-badge [<session-id>] <badge>",
		Short: "Set the badge of a session",
		Long: `Set the badge of a session. If no session ID is provided, uses the current session from $ITERM_SESSION_ID. The badge is displayed as an overlay on the session.

An empty badge clears it, as does clear-badge:

  it2 session set-badge ""
  it2 session clear-badge`,
		Args:           cobra.RangeArgs(1, 2),
		RequiresClient: true,
		SupportsFormat: true,
		ValidArgsFunc:  completion.SessionIDCompletion,
		RunE: func(sc *cmdutil.StandardCommand, args []string) error {
			var sessionID, badge string
			if len(args) == 2 {
				sessionID = args[0]
				badge = args[1]
			} else {
				sessionID = ""
				badge = args[0]
			}

			// Resolve session ID (handles empty string by using $ITERM_SESSION_ID)
			sessionID, err := sc.GetClient().ResolveSessionID(sc.GetContext(), sessionID)
			if err != nil {
				return sc.ReportError("resolve session ID", err)
			}

			// An empty badge clears it.
			err = sc.GetClient().SetSessionBadge(sc.GetContext(), sessionID, badge)
			if err != nil {
				return sc.ReportError("set session badge", err)
			}

			// Report success with JSON output support
			if sc.GetFlags().Format == "json" {
				result := map[string]interface{}{
					"session_id": sessionID,
					"badge":      badge,
					"set":        true,
				}
				return sc.FormatOutput(result)
			}

			if badge == "" {
				sc.ReportSuccess("Successfully cleared badge of session %s", sessionID)
				return nil
			}
			sc.ReportSuccess("Successfully set badge of session %s to: %s", sessionID, badge)
			return nil
		},
	}

	return cmdutil.NewCommandFromTemplate(template)
}
