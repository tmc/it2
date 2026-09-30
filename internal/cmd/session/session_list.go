package session

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/spf13/cobra"
	"github.com/tmc/it2/internal/cmdcore"
	"github.com/tmc/it2/internal/cmdutil"
	"github.com/tmc/it2/internal/completion"
	"github.com/tmc/it2/internal/panesize"
)

func newListCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List all iTerm2 sessions",
		Long: `List iTerm2 sessions with optional filtering and output customization.

Structured output includes harness (from process title), is_agent, agent_state
(idle for ✳, working for ◐/◑, otherwise unknown), and usable (using --min-rows
and --min-cols). conversation_id and conversation_at report the latest hook
binding for recognized agents when available; this is recorded hook evidence,
not a check that the conversation is still active.`,
		Example: cmdutil.Doc(`
			# List all sessions in table format (default: all sessions)
			$ it2 session list

			# List sessions in JSON format for scripting
			$ it2 session list --format json

			# Output only session IDs (quiet mode)
			$ it2 session list -q

			# Select specific JSON fields
			$ it2 session list --json id,name,cwd

			# Scope filtering - only sessions in current window
			$ it2 session list --scope window

			# Scope filtering - only sessions in current tab
			$ it2 session list --scope tab

			# Filter sessions with jq (requires --json)
			$ it2 session list --json id,name --jq '.[] | select(.name | test("vim"))'

			# Complex jq filter: wide vim sessions in /src
			$ it2 session list --json name,cwd,grid_size --jq '.[] | select(.name | test("vim") and .grid_size.width > 120 and .cwd | test("/src"))'

			# Format output with jq
			$ it2 session list --json id,name --jq '.[] | "\(.id): \(.name)"'

			# List sessions in a specific window (by window ID)
			$ it2 session list --window 1

			# Filter sessions by name or title
			$ it2 session list --filter vim

			# List sessions with custom columns
			$ it2 session list --columns id,name,title

			# Sort sessions by name
			$ it2 session list --sort name

			# Use with xargs to send text to all sessions
			$ it2 session list -q | xargs -n1 -I {} it2 session send-text {} "echo hello"

			# Include buried sessions when needed
			$ it2 session list --include-buried

			# Show a session variable alongside each session
			$ it2 session list --vars user.agent_session

			# Show every session variable
			$ it2 session list --vars=

			# Flag panes that are too small to drive
			$ it2 session list --usable

			# List only the panes that are alive but unreachable
			$ it2 session list --unusable

			# Count total sessions
			$ it2 session list -q | wc -l
		`),
		RunE: func(cmd *cobra.Command, args []string) error {
			wsURL, timeout, format, columns, sortBy, sortReverse := cmdcore.GetExtendedFlags(cmd)
			ctx, cancel := cmdcore.CreateContext(timeout)
			defer cancel()

			c, err := cmdcore.ConnectClient(ctx, wsURL)
			if err != nil {
				return fmt.Errorf("failed to connect: %w", err)
			}
			defer c.Close()

			// Get quiet and wide flags
			quiet, _ := cmd.Flags().GetBool("quiet")
			wide, _ := cmd.Flags().GetBool("wide")

			// Include buried flag
			includeBuried, _ := cmd.Flags().GetBool("include-buried")

			// Session variables to show alongside each session.
			// Judge whether each pane is big enough to drive. Rows are already
			// reported; the judgement is what consumers keep reinventing.
			showUsable, _ := cmd.Flags().GetBool("usable")
			onlyUnusable, _ := cmd.Flags().GetBool("unusable")
			minRows, _ := cmd.Flags().GetInt("min-rows")
			minCols, _ := cmd.Flags().GetInt("min-cols")

			// --vars= with no names means every variable.
			rawVars, _ := cmd.Flags().GetStringSlice("vars")
			withVars := cmd.Flags().Changed("vars")
			var vars []string
			for _, name := range rawVars {
				if name = strings.TrimSpace(name); name != "" {
					vars = append(vars, name)
				}
			}

			// Print scope notice if IT2_SCOPE is set or --scope flag is used
			scopeFlag, _ := cmd.Flags().GetString("scope")
			cmdutil.PrintScopeNoticeWithFlag(format, scopeFlag)

			// Get filter flags (check both short and long forms)
			windowID, _ := cmd.Flags().GetString("window")
			if windowID == "" {
				windowID, _ = cmd.Flags().GetString("window-id")
			}
			tabID, _ := cmd.Flags().GetString("tab")
			if tabID == "" {
				tabID, _ = cmd.Flags().GetString("tab-id")
			}
			filter, _ := cmd.Flags().GetString("filter")

			// Get --json and --jq flags
			_, _ = cmd.Flags().GetString("json") // Keep flag registered but value unused
			jqExpr, _ := cmd.Flags().GetString("jq")

			// Validate: --jq requires --json
			if jqExpr != "" && !cmd.Flags().Changed("json") {
				return fmt.Errorf("cannot use --jq without specifying --json")
			}

			// If --json is specified, override format to json
			if cmd.Flags().Changed("json") {
				format = "json"
			}

			// If --ndjson is specified, override format to ndjson
			ndjson, _ := cmd.Flags().GetBool("ndjson")
			if ndjson {
				format = "ndjson"
			}

			// Get no-hyperlinks flag
			noHyperlinks, _ := cmd.Flags().GetBool("no-hyperlinks")

			// Plugin control flags
			pluginPatternStr, _ := cmd.Flags().GetString("plugins")
			noPlugins, _ := cmd.Flags().GetBool("no-plugins")
			pluginsFlagSet := cmd.Flags().Changed("plugins")
			noPluginsFlagSet := cmd.Flags().Changed("no-plugins")
			var pluginPattern *regexp.Regexp
			if pluginPatternStr != "" {
				var err error
				pluginPattern, err = regexp.Compile(pluginPatternStr)
				if err != nil {
					return fmt.Errorf("invalid --plugins pattern: %w", err)
				}
			}
			skipPlugins := false
			if format == "tree" && !pluginsFlagSet && !noPluginsFlagSet {
				skipPlugins = true
			}
			if pluginsFlagSet {
				skipPlugins = false
			}
			if noPlugins {
				skipPlugins = true
			}

			// Use shared operations
			sharedOps := cmdutil.NewSharedListOperations(c, ctx)
			return sharedOps.ListSessions(cmdutil.SharedListOptions{
				WindowID:      windowID,
				TabID:         tabID,
				Filter:        filter,
				ScopeFlag:     scopeFlag,
				Format:        format,
				Columns:       columns,
				SortBy:        sortBy,
				SortReverse:   sortReverse,
				Quiet:         quiet,
				Wide:          wide,
				NoHyperlinks:  noHyperlinks,
				PluginPattern: pluginPattern,
				SkipPlugins:   skipPlugins,
				IncludeBuried: includeBuried,
				Vars:          vars,
				WithVars:      withVars,
				ShowUsable:    showUsable || onlyUnusable,
				OnlyUnusable:  onlyUnusable,
				MinRows:       minRows,
				MinCols:       minCols,
			})
		},
	}

	// Add flags for column selection and sorting
	cmd.Flags().String("columns", "", "Comma-separated list of columns to display (e.g., 'session id,window id,name')")
	cmd.Flags().String("sort", "", "Column to sort by (e.g., 'Session ID', 'Window ID', 'Name')")
	cmd.Flags().Bool("reverse", false, "Reverse sort order (descending)")

	// Add filtering flags
	cmd.Flags().String("window", "", "Filter sessions by window ID")
	cmd.Flags().String("tab", "", "Filter sessions by tab ID")
	cmd.Flags().String("filter", "", "Filter sessions by name or title (case-insensitive substring match)")
	// Keep old flag names for backward compatibility (hidden)
	cmd.Flags().String("window-id", "", "Filter sessions by window ID (deprecated, use --window)")
	cmd.Flags().String("tab-id", "", "Filter sessions by tab ID (deprecated, use --tab)")
	cmd.Flags().MarkHidden("window-id")
	cmd.Flags().MarkHidden("tab-id")

	// Add JSON and jq flags (GitHub CLI pattern)
	cmd.Flags().String("json", "", "Output JSON with specified fields (comma-separated, or empty for all fields)")
	cmd.Flags().String("jq", "", "Filter JSON output using a jq expression (requires --json)")
	cmd.Flags().Bool("ndjson", false, "Output as newline-delimited JSON (one object per line)")

	// Plugin control flags
	cmd.Flags().String("plugins", "", "Regular expression of plugin names to run (case-sensitive)")
	cmd.Flags().Bool("no-plugins", false, "Disable plugin enrichment")

	// Add scope support for session filtering
	cmd.Flags().String("scope", "", "Filter sessions by scope (default: all sessions). Options: none, window, tab, parents, siblings, peers, lineage. Overrides IT2_SCOPE env var.")

	// Add quiet and wide flags
	cmd.Flags().BoolP("quiet", "q", false, "Output only session IDs")
	cmd.Flags().BoolP("wide", "w", false, "Show full session IDs instead of short IDs")

	// Add include-buried flag
	cmd.Flags().Bool("include-buried", false, "Include buried sessions")

	// Show session variables inline. This costs one API call per session, so
	// name the variables you want; --vars= with no names fetches them all.
	cmd.Flags().StringSlice("vars", nil, "Show these session variables (comma-separated; use --vars= for all)")

	// Pane usability. A pane can be alive and unreachable at once, and
	// nothing reported that.
	cmd.Flags().Bool("usable", false, "Show whether each pane is big enough to drive")
	cmd.Flags().Bool("unusable", false, "Show only panes too small to drive")
	cmd.Flags().Int("min-rows", panesize.DefaultMinRows, "Rows a pane needs to count as usable")
	cmd.Flags().Int("min-cols", panesize.DefaultMinCols, "Columns a pane needs to count as usable")

	// Add no-hyperlinks flag (hidden)
	cmd.Flags().Bool("no-hyperlinks", false, "Disable OSC 8 terminal hyperlinks in output")
	cmd.Flags().MarkHidden("no-hyperlinks")

	// Add completion functions
	cmd.RegisterFlagCompletionFunc("window", completion.WindowIDCompletion)
	cmd.RegisterFlagCompletionFunc("tab", completion.TabIDCompletion)
	cmd.RegisterFlagCompletionFunc("window-id", completion.WindowIDCompletion)
	cmd.RegisterFlagCompletionFunc("tab-id", completion.TabIDCompletion)

	return cmd
}
