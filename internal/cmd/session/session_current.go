package session

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"
	"github.com/tmc/it2/internal/sessionid"
)

// newCurrentCommand creates the session current command.
func newCurrentCommand() *cobra.Command {
	var short bool

	cmd := &cobra.Command{
		Use:   "current",
		Short: "Show the current session ID",
		Long: `Display the ID of the current iTerm2 session, from $ITERM_SESSION_ID.

$ITERM_SESSION_ID is "wNtNpN:<uuid>". The wNtNpN prefix is the pane's position
frozen in at spawn time; it goes stale when the pane moves between tabs, so
only the uuid identifies the pane and this command prints just that.

TERM_SESSION_ID is not a substitute. Despite the name it is inherited by
child processes and shared across unrelated ones, so using it as a pane
identity silently collapses many sessions into one.

If the variable is absent, the process may have no pane at all — a
daemon-hosted or headless process does not. 'it2 session resolve --pid' is the
fallback for a process that does have one.`,
		Example: `  # Basic Usage

  it2 session current

  # Short form (first 8 characters)

  it2 session current --short

  # Scripting Example

  SESSION=$(it2 session current)
  it2 session title set "$SESSION" "My Title"`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			sessionID := os.Getenv("ITERM_SESSION_ID")
			if sessionID == "" {
				return fmt.Errorf("ITERM_SESSION_ID environment variable not set - are you running this inside iTerm2?")
			}

			sessionID = sessionid.Normalize(sessionID)
			if short {
				sessionID = sessionid.Shorten(sessionID)
			}
			// Output just the session ID for easy scripting
			fmt.Println(sessionID)
			return nil
		},
	}

	cmd.Flags().BoolVarP(&short, "short", "s", false, "Output only the first 8 characters of the session ID")

	return cmd
}
