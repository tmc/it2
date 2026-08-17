package plugins

import (
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"
	"github.com/tmc/it2/internal/agenthooks"
	"github.com/tmc/it2/internal/cmdutil"
)

// hookCommand is the handler installed into an agent's settings. It writes
// each event to the artifact directory of the iTerm2 pane the agent runs in.
const hookCommand = "it2-claude-code-hook"

func newAgentHookCommand() *cobra.Command {
	var (
		install bool
		agent   string
		scope   string
		events  []string
		matcher string
		dryRun  bool
	)

	cmd := &cobra.Command{
		Use:   "agent-hook",
		Short: "Install it2 event-logging hooks into a coding agent",
		Long: `Install it2 event-logging hooks into a coding agent's settings.

Events are appended to the artifact directory of the iTerm2 pane the agent
runs in: ~/.it2/sessions/<session-id>/artifacts/claude-code-events.ndjson

Installation merges. Hooks you wrote yourself, and settings keys that have
nothing to do with hooks, are left where they are, in the order they were in.
A timestamped backup is written before any change.

By default only session-level events are installed. PreToolUse and PostToolUse
fire once per tool call and are opt-in through --events.`,
		Example: cmdutil.Doc(`
			# Install to project settings (.claude/settings.json)
			$ it2 plugin agent-hook --install

			# Install to global settings (~/.claude/settings.json)
			$ it2 plugin agent-hook --install --scope global

			# Install for codex instead
			$ it2 plugin agent-hook --install --agent codex

			# See what would change without writing
			$ it2 plugin agent-hook --install --dry-run

			# Opt into per-tool events, for Bash only
			$ it2 plugin agent-hook --install --events PreToolUse --matcher Bash

			# List the known agents and their events
			$ it2 plugin agent-hook
		`),
		RunE: func(cmd *cobra.Command, args []string) error {
			if !install {
				return describeAgents(agent)
			}

			a, ok := agenthooks.Lookup(agent)
			if !ok {
				return fmt.Errorf("unknown agent %q (known agents: %s)", agent, strings.Join(agenthooks.Names(), ", "))
			}

			result, err := agenthooks.Install(agenthooks.InstallOptions{
				Agent:   a,
				Scope:   scope,
				Events:  events,
				Matcher: matcher,
				Command: hookCommand,
				DryRun:  dryRun,
			})
			if err != nil {
				return err
			}
			printInstallResult(result, a, dryRun)
			return nil
		},
	}

	cmd.Flags().BoolVar(&install, "install", false, "Install hooks into the agent's settings")
	cmd.Flags().StringVar(&agent, "agent", "claude-code", fmt.Sprintf("Agent to install for (%s)", strings.Join(agenthooks.Names(), ", ")))
	cmd.Flags().StringVar(&scope, "scope", "", "Settings scope to write (project, local, global; default project)")
	cmd.Flags().StringSliceVar(&events, "events", nil, "Events to install (default: session events only)")
	cmd.Flags().StringVar(&matcher, "matcher", "", "Tool matcher for per-tool events (default: all tools)")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "Report what would change without writing")

	return cmd
}

// describeAgents prints what the named agent (or every agent) supports.
func describeAgents(name string) error {
	names := agenthooks.Names()
	if name != "" {
		if _, ok := agenthooks.Lookup(name); !ok {
			return fmt.Errorf("unknown agent %q (known agents: %s)", name, strings.Join(names, ", "))
		}
		names = []string{name}
	}

	for _, n := range names {
		a, _ := agenthooks.Lookup(n)
		fmt.Printf("%s\n", a.Name)
		fmt.Printf("  default events: %s\n", strings.Join(a.DefaultEvents, ", "))
		fmt.Printf("  opt-in events:  %s\n", strings.Join(a.OptInEvents, ", "))
		for _, scope := range a.ScopeNames() {
			path, err := a.SettingsPath(scope)
			if err != nil {
				return err
			}
			marker := ""
			if scope == a.DefaultScope {
				marker = " (default)"
			}
			fmt.Printf("  %-8s %s%s\n", scope+":", path, marker)
		}
	}

	fmt.Println()
	fmt.Println("Install with: it2 plugin agent-hook --install")
	return nil
}

// printInstallResult reports what the install changed, on stderr for the
// narration and stdout for nothing, so callers can pipe safely.
func printInstallResult(result *agenthooks.InstallResult, a agenthooks.Agent, dryRun bool) {
	verb := "Installed"
	if dryRun {
		verb = "Would install"
	}

	if len(result.Added) == 0 {
		fmt.Fprintf(os.Stderr, "%s hooks already present in %s: %s\n", a.Name, result.Path, strings.Join(result.Present, ", "))
		return
	}

	fmt.Fprintf(os.Stderr, "%s %s hooks in %s\n", verb, a.Name, result.Path)
	fmt.Fprintf(os.Stderr, "  events: %s\n", strings.Join(result.Added, ", "))
	if len(result.Present) > 0 {
		fmt.Fprintf(os.Stderr, "  already present: %s\n", strings.Join(result.Present, ", "))
	}
	if result.OtherHooks > 0 {
		fmt.Fprintf(os.Stderr, "  preserved %d hook command(s) you already had\n", result.OtherHooks)
	}
	if len(result.Preserved) > 0 {
		fmt.Fprintf(os.Stderr, "  preserved settings keys: %s\n", strings.Join(result.Preserved, ", "))
	}
	if result.Backup != "" {
		fmt.Fprintf(os.Stderr, "  backup: %s\n", result.Backup)
	}
	if dryRun {
		return
	}

	fmt.Fprintln(os.Stderr)
	fmt.Fprintln(os.Stderr, "View events for the current session:")
	fmt.Fprintln(os.Stderr, "  tail -f $(it2 session artifacts directory)/claude-code-events.ndjson")
}
