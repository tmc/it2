// Package destination answers whether a session is who the sender meant.
//
// The pre-conditions that shipped before this package all ask whether a
// destination is *ready* — at a prompt, with no partial input. None of them
// ask whether it is the right destination. That gap has a cost: text sent to a
// pane whose agent was relaunched elsewhere is typed into the shell that
// iTerm2 restored under the same id, reported as delivered, and answered with
// a syntax error.
//
// These checks are cheap and local: a process lookup, a file read, no round
// trip beyond the two session variables that name the pane's pids.
package destination

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"

	"github.com/tmc/it2/internal/agentbind"
	"github.com/tmc/it2/internal/client"
	"github.com/tmc/it2/internal/registry"
)

// Condition names understood by this package. Anything else is left to the
// external pre-condition plugins.
const (
	IsAgent      = "is-agent"
	NotStale     = "not-stale"
	Process      = "process"
	Conversation = "conversation"
)

// agentProcesses are the harness process names that count as an agent.
// Override with IT2_AGENT_PROCESSES, a comma-separated list.
var agentProcesses = []string{
	"claude",
	"codex",
	"aider",
	"amp",
	"crush",
	"cursor-agent",
	"gemini",
	"goose",
	"opencode",
}

// maxAncestors bounds the walk up the process tree. An agent usually is the
// job process, but may have spawned a shell that is.
const maxAncestors = 10

// A Check is one parsed condition, with its argument for the k=v forms.
type Check struct {
	Name string
	Arg  string
}

// A Result reports whether a check passed, with a message fit for an error.
type Result struct {
	OK      bool
	Message string
}

// Parse splits a condition into a check, reporting whether this package
// handles it. Conditions take the form "name" or "name=argument".
func Parse(condition string) (Check, bool) {
	name, arg, _ := strings.Cut(condition, "=")
	check := Check{Name: strings.TrimSpace(name), Arg: strings.TrimSpace(arg)}
	switch check.Name {
	case IsAgent, NotStale, Process, Conversation:
		return check, true
	}
	return Check{}, false
}

// Names returns the conditions this package handles, for help text.
func Names() []string {
	return []string{IsAgent, NotStale, Process + "=<name>", Conversation + "=<id>"}
}

// Run evaluates a check against a session.
func (c Check) Run(ctx context.Context, cl *client.Client, sessionID string) (Result, error) {
	switch c.Name {
	case NotStale:
		return checkNotStale(sessionID)
	case Conversation:
		if c.Arg == "" {
			return Result{}, fmt.Errorf("condition %q needs a conversation id, as conversation=<id>", c.Name)
		}
		return checkConversation(sessionID, c.Arg)
	case IsAgent:
		return checkProcess(ctx, cl, sessionID, "", true)
	case Process:
		if c.Arg == "" {
			return Result{}, fmt.Errorf("condition %q needs a process name, as process=<name>", c.Name)
		}
		return checkProcess(ctx, cl, sessionID, c.Arg, false)
	}
	return Result{}, fmt.Errorf("unknown destination condition %q", c.Name)
}

// checkNotStale fails when the destination has been tombstoned, and says where
// its occupant went.
func checkNotStale(sessionID string) (Result, error) {
	tombstone, err := registry.LoadTombstone(sessionID)
	if err != nil {
		return Result{}, err
	}
	if tombstone == nil {
		return Result{OK: true, Message: fmt.Sprintf("session %s is not marked stale", short(sessionID))}, nil
	}
	return Result{Message: tombstone.Forwarding()}, nil
}

// checkConversation fails when the destination is not running the conversation
// the sender named.
func checkConversation(sessionID, want string) (Result, error) {
	binding, err := agentbind.Latest(sessionID)
	if err != nil {
		return Result{}, err
	}
	if binding == nil {
		msg := fmt.Sprintf("session %s has no agent event stream, so it cannot be confirmed as conversation %s; install hooks with 'it2 plugin agent-hook --install'",
			short(sessionID), short(want))
		return Result{Message: msg}, nil
	}
	if agentbind.Matches(binding.ConversationID, want) {
		return Result{OK: true, Message: fmt.Sprintf("session %s is running conversation %s", short(sessionID), short(binding.ConversationID))}, nil
	}

	msg := fmt.Sprintf("session %s is running conversation %s, not %s",
		short(sessionID), short(binding.ConversationID), short(want))
	if panes, err := agentbind.Panes(want); err == nil && len(panes) > 0 {
		msg += fmt.Sprintf("; that conversation was last seen in %s", short(panes[0].SessionID))
	}
	return Result{Message: msg}, nil
}

// checkProcess fails when the destination is not running the named process, or
// for anyAgent, any known agent harness.
func checkProcess(ctx context.Context, cl *client.Client, sessionID, want string, anyAgent bool) (Result, error) {
	pids, err := sessionPIDs(ctx, cl, sessionID)
	if err != nil {
		return Result{}, err
	}
	if len(pids) == 0 {
		return Result{Message: fmt.Sprintf("session %s reports no process ids", short(sessionID))}, nil
	}

	wanted := []string{want}
	if anyAgent {
		wanted = knownAgents()
	}

	var seen []string
	for _, pid := range pids {
		for _, name := range processChain(pid) {
			seen = append(seen, name)
			for _, w := range wanted {
				if matchProcess(name, w) {
					return Result{OK: true, Message: fmt.Sprintf("session %s is running %s", short(sessionID), name)}, nil
				}
			}
		}
	}

	running := "nothing recognizable"
	if len(seen) > 0 {
		running = seen[0]
	}
	if anyAgent {
		return Result{Message: fmt.Sprintf("session %s is running %s, not a known agent (%s)",
			short(sessionID), running, strings.Join(knownAgents(), ", "))}, nil
	}
	return Result{Message: fmt.Sprintf("session %s is running %s, not %s", short(sessionID), running, want)}, nil
}

// sessionPIDs returns the destination's job pid and shell pid, in that order:
// the job is what the pane is actually running.
func sessionPIDs(ctx context.Context, cl *client.Client, sessionID string) ([]int, error) {
	var pids []int
	for _, name := range []string{"jobPid", "pid"} {
		value, err := cl.GetVariableWithScope(ctx, "session", sessionID, name)
		if err != nil {
			continue // a missing variable is not fatal; try the other
		}
		pid, err := strconv.Atoi(strings.TrimSpace(value))
		if err != nil || pid <= 1 {
			continue
		}
		if !contains(pids, pid) {
			pids = append(pids, pid)
		}
	}
	return pids, nil
}

// processChain returns the process names at and above a pid, nearest first.
// A TUI agent is often a script run by an interpreter, so the executable name
// alone is not enough; the full command line is included as its own entry.
func processChain(pid int) []string {
	var names []string
	for depth := 0; depth < maxAncestors && pid > 1; depth++ {
		out, err := exec.Command("ps", "-p", strconv.Itoa(pid), "-o", "comm=,ppid=,command=").Output()
		if err != nil {
			break
		}
		fields := strings.Fields(strings.TrimSpace(string(out)))
		if len(fields) < 2 {
			break
		}
		names = append(names, fields[0])
		if len(fields) > 2 {
			names = append(names, strings.Join(fields[2:], " "))
		}
		parent, err := strconv.Atoi(fields[1])
		if err != nil {
			break
		}
		pid = parent
	}
	return names
}

// matchProcess reports whether a process name or command line names the wanted
// program. It matches on path components and command words so that
// "/opt/homebrew/bin/claude --resume" matches "claude" while "claude-utils"
// does not.
func matchProcess(candidate, want string) bool {
	if want == "" {
		return false
	}
	want = strings.ToLower(want)
	for _, field := range strings.Fields(strings.ToLower(candidate)) {
		for _, part := range strings.Split(field, "/") {
			if part == want {
				return true
			}
			// Tolerate a version or extension suffix: claude.js, codex-cli.
			if base, _, found := strings.Cut(part, "."); found && base == want {
				return true
			}
		}
	}
	return false
}

// knownAgents returns the agent process names, honouring IT2_AGENT_PROCESSES.
func knownAgents() []string {
	if env := envAgentProcesses(); len(env) > 0 {
		return env
	}
	return agentProcesses
}

func envAgentProcesses() []string {
	value := os.Getenv("IT2_AGENT_PROCESSES")
	if value == "" {
		return nil
	}
	var names []string
	for _, name := range strings.Split(value, ",") {
		if name = strings.TrimSpace(name); name != "" {
			names = append(names, name)
		}
	}
	return names
}

func contains(pids []int, pid int) bool {
	for _, p := range pids {
		if p == pid {
			return true
		}
	}
	return false
}

func short(id string) string {
	if len(id) > 8 {
		return id[:8]
	}
	return id
}

// Harness returns the known agent process named by a process title or command
// line, or an empty string when no agent is recognized.
func Harness(process string) string {
	for _, name := range knownAgents() {
		if matchProcess(process, name) {
			return name
		}
	}
	return ""
}
