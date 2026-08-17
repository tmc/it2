package plugins

import (
	"fmt"

	"github.com/spf13/cobra"
	"github.com/tmc/it2/internal/agenthooks"
	"github.com/tmc/it2/internal/plugins"
)

// NewClaudeCodeHookCommand creates a special command for claude-code-hook with --install flag.
// Exported so that the deprecated tool command can delegate to this implementation.
func NewClaudeCodeHookCommand(meta plugins.PluginMetadata) *cobra.Command {
	return newClaudeCodeHookCommand(meta)
}

func newClaudeCodeHookCommand(meta plugins.PluginMetadata) *cobra.Command {
	var (
		install bool
		scope   string
		events  []string
		matcher string
		dryRun  bool
	)

	cmd := &cobra.Command{
		Use:   "claude-code-hook",
		Short: "Run claude-code-hook plugin or install it to Claude Code",
		Long: fmt.Sprintf(`Run the claude-code-hook plugin or install it to Claude Code settings.

The claude-code-hook plugin logs Claude Code events to your iTerm2 session's
artifact directory: ~/.it2/sessions/<session-id>/artifacts/claude-code-events.ndjson

Installation merges into your existing settings: hooks you wrote yourself, and
settings keys unrelated to hooks, are left alone. A timestamped backup is
written first. By default only session-level events are installed; PreToolUse
and PostToolUse are opt-in through --events.

This is the Claude-Code-specific spelling of 'it2 plugin agent-hook', which
installs the same handler for other agents too.

Plugin Information:
  Source: %s
  Path: %s
  SHA256: %s

Examples:
  # Install to project settings (.claude/settings.json)
  it2 plugin claude-code-hook --install

  # Install to global settings (~/.claude/settings.json)
  it2 plugin claude-code-hook --install --scope global

  # See what would change without writing
  it2 plugin claude-code-hook --install --dry-run

  # Opt into per-tool events for Bash only
  it2 plugin claude-code-hook --install --events PreToolUse --matcher Bash

  # Run the plugin directly (advanced)
  it2 plugin claude-code-hook -- <session-id>`,
			meta.Source,
			meta.Path,
			meta.SHA256,
		),
		RunE: func(cmd *cobra.Command, args []string) error {
			if !install {
				return runPlugin(cmd.Context(), meta, args)
			}

			agent, ok := agenthooks.Lookup("claude-code")
			if !ok {
				return fmt.Errorf("claude-code hook definitions missing")
			}
			result, err := agenthooks.Install(agenthooks.InstallOptions{
				Agent:   agent,
				Scope:   scope,
				Events:  events,
				Matcher: matcher,
				Command: hookCommand,
				DryRun:  dryRun,
			})
			if err != nil {
				return err
			}
			printInstallResult(result, agent, dryRun)
			return nil
		},
	}

	cmd.Flags().BoolVar(&install, "install", false, "Install Claude Code hooks")
	cmd.Flags().StringVar(&scope, "scope", "", "Installation scope (project, local, global; default project)")
	cmd.Flags().StringSliceVar(&events, "events", nil, "Events to install (default: session events only)")
	cmd.Flags().StringVar(&matcher, "matcher", "", "Tool matcher for per-tool events (default: all tools)")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "Report what would change without writing")

	return cmd
}
