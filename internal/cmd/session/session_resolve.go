package session

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"

	"github.com/spf13/cobra"
	"github.com/tmc/it2/internal/client"
	"github.com/tmc/it2/internal/cmdcore"
	"github.com/tmc/it2/internal/cmdutil"
	"github.com/tmc/it2/internal/completion"
	"github.com/tmc/it2/internal/formatting"
	"github.com/tmc/it2/internal/sessionvars"
)

// resolveMaxAncestors bounds the walk from a process up to the pane running
// it. A hook handler is a few levels below its shell; ten is generous.
const resolveMaxAncestors = 10

func newResolveCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "resolve [session-id]",
		Short: "Resolve a session id, process, or terminal to a full session ID",
		Long: `Resolve a session id, process, or terminal to a full session ID.

With an argument, this canonicalizes it: a prefix, an @alias, or a
$ITERM_SESSION_ID with its wNtNpN: prefix all come back as the bare id.

--pid and --tty are the fallback for a process that does not have the pane in
its environment. --pid walks up the process tree until it reaches a process
some pane owns, so it works from a descendant, not only from the shell itself.

$ITERM_SESSION_ID is the primary answer and is propagated into agent hook
subprocesses, so reach for it first. Note that TERM_SESSION_ID is not a
substitute: it is inherited by children and shared across unrelated processes,
so using it collapses many sessions into one pane.

A daemon-hosted or headless process has no pane at all. For those, "no pane"
is the correct answer rather than a failure, and --quiet reports it by exiting
non-zero without a message.`,
		Example: cmdutil.Doc(`
			# Canonicalize the environment variable
			$ it2 session resolve "$ITERM_SESSION_ID"

			# Resolve a prefix or an alias
			$ it2 session resolve 7AA9
			$ it2 session resolve @reviewer

			# Which pane is this process in?
			$ it2 session resolve --pid $$
			$ it2 session resolve --pid 12345

			# Which pane owns this terminal?
			$ it2 session resolve --tty $(tty)

			# Show what matched
			$ it2 session resolve --pid $$ --format json
		`),
		Args:              cobra.MaximumNArgs(1),
		ValidArgsFunction: completion.SessionIDCompletion,
		RunE:              runResolve,
	}

	cmd.Flags().Int("pid", 0, "Resolve the pane running this process, or an ancestor of it")
	cmd.Flags().String("tty", "", "Resolve the pane owning this terminal device")
	cmd.Flags().BoolP("quiet", "q", false, "Print nothing; report the answer through the exit status")

	return cmd
}

// A resolution says which session was found and what matched it.
type resolution struct {
	SessionID string `json:"session_id"`
	Via       string `json:"via"`
	PID       int    `json:"pid,omitempty"`
	TTY       string `json:"tty,omitempty"`
}

func runResolve(cmd *cobra.Command, args []string) error {
	pid, _ := cmd.Flags().GetInt("pid")
	tty, _ := cmd.Flags().GetString("tty")
	quiet, _ := cmd.Flags().GetBool("quiet")
	format, _ := cmd.Flags().GetString("format")

	given := ""
	if len(args) > 0 {
		given = args[0]
	}
	if count := boolCount(given != "", pid != 0, tty != ""); count > 1 {
		return fmt.Errorf("give only one of a session id, --pid, or --tty")
	}

	ctx, cancel := cmdcore.CreateContext(cmdcore.GetTimeout(cmd))
	defer cancel()

	c, err := cmdcore.ConnectClient(ctx, cmdcore.GetURL(cmd))
	if err != nil {
		return fmt.Errorf("failed to connect: %w", err)
	}
	defer c.Close()

	var result *resolution
	switch {
	case pid != 0:
		result, err = resolveByPID(ctx, c, pid)
	case tty != "":
		result, err = resolveByTTY(ctx, c, tty)
	default:
		var sessionID string
		sessionID, err = c.ResolveSessionID(ctx, given)
		if err == nil {
			result = &resolution{SessionID: sessionID, Via: "session id"}
		}
	}
	if err != nil {
		// --quiet answers through the exit status alone, so a caller testing
		// whether a process has a pane at all does not have to swallow output.
		if quiet {
			os.Exit(1)
		}
		return err
	}

	if quiet {
		return nil
	}
	if format == "json" {
		return formatting.PrintJSON(result)
	}
	fmt.Println(result.SessionID)
	return nil
}

// resolveByPID finds the pane running a process, walking up the tree so a
// descendant resolves to the pane its ancestor shell belongs to.
func resolveByPID(ctx context.Context, c *client.Client, pid int) (*resolution, error) {
	sessions, err := c.ListSessions(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to list sessions: %w", err)
	}

	owner := make(map[int]string, len(sessions)*2)
	for _, s := range sessions {
		if s.ShellPID > 0 {
			owner[int(s.ShellPID)] = s.SessionID
		}
		if s.JobPID > 0 {
			owner[int(s.JobPID)] = s.SessionID
		}
	}

	start := pid
	for depth := 0; depth < resolveMaxAncestors && pid > 1; depth++ {
		if sessionID, ok := owner[pid]; ok {
			via := "pid"
			if pid != start {
				via = fmt.Sprintf("ancestor pid %d", pid)
			}
			return &resolution{SessionID: sessionID, Via: via, PID: start}, nil
		}
		parent, err := parentPID(pid)
		if err != nil {
			break
		}
		pid = parent
	}
	return nil, fmt.Errorf("no pane owns process %d or any of its ancestors; a daemon-hosted or headless process has no pane", start)
}

// resolveByTTY finds the pane that owns a terminal device.
func resolveByTTY(ctx context.Context, c *client.Client, tty string) (*resolution, error) {
	sessions, err := c.ListSessions(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to list sessions: %w", err)
	}

	ids := make([]string, len(sessions))
	for i, s := range sessions {
		ids[i] = s.SessionID
	}
	values := sessionvars.Fetch(ctx, c, ids, []string{"tty"}, sessionvars.DefaultConcurrency)

	want := normalizeTTY(tty)
	for _, id := range ids {
		if normalizeTTY(values[id]["tty"]) == want {
			return &resolution{SessionID: id, Via: "tty", TTY: tty}, nil
		}
	}
	return nil, fmt.Errorf("no pane owns terminal %s", tty)
}

// normalizeTTY reduces a terminal path to its device name, so /dev/ttys004
// and ttys004 compare equal.
func normalizeTTY(tty string) string {
	tty = strings.TrimSpace(tty)
	tty = strings.TrimPrefix(tty, "/dev/")
	return tty
}

// parentPID reports a process's parent.
func parentPID(pid int) (int, error) {
	out, err := exec.Command("ps", "-p", strconv.Itoa(pid), "-o", "ppid=").Output()
	if err != nil {
		return 0, err
	}
	return strconv.Atoi(strings.TrimSpace(string(out)))
}

func boolCount(flags ...bool) int {
	n := 0
	for _, f := range flags {
		if f {
			n++
		}
	}
	return n
}
