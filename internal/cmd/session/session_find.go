package session

import (
	"fmt"
	"os"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"
	"github.com/tmc/it2/internal/agentbind"
	"github.com/tmc/it2/internal/client"
	"github.com/tmc/it2/internal/cmdcore"
	"github.com/tmc/it2/internal/cmdutil"
	"github.com/tmc/it2/internal/formatting"
	"github.com/tmc/it2/internal/sessionvars"
)

// newFindCommand creates the find subcommand, which answers "which pane holds
// this?" for the things stamped onto panes.
func newFindCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "find",
		Short: "Find sessions by variable or agent conversation",
		Long: `Find sessions by variable or agent conversation.

Stamping a variable on a pane is easy; reading it back the other way was not
possible, because the API answers variable queries one session at a time and
there is no cross-session query. This command does that sweep concurrently, so
the variable you stamped is worth having stamped.

Matching is exact by default. A value ending in '*' matches by prefix, and an
empty value matches any session that has the variable set at all.

With --conversation, the search runs over the agent event stream instead of
variables, answering "which pane is this conversation in right now" without
anything having to have been stamped.`,
		Example: cmdutil.Doc(`
			# Which pane carries this conversation id?
			$ it2 session find --var user.agent_session=8ff1c2de-1111-2222-3333-444444444444

			# Which panes have the variable set at all?
			$ it2 session find --var user.agent_session=

			# Prefix match
			$ it2 session find --var user.project=it2*

			# Both must match
			$ it2 session find --var user.project=it2 --var user.role=reviewer

			# Which pane is this agent conversation in, per the hook event stream?
			$ it2 session find --conversation 8ff1c2de

			# Just the session ids, for scripting
			$ it2 session find --var user.role=reviewer -q

			# Bind a name to whatever pane the conversation is in now
			$ it2 session alias set reviewer $(it2 session find --conversation 8ff1c2de -q | head -1)
		`),
		Args: cobra.NoArgs,
		RunE: runFind,
	}

	cmd.Flags().StringArray("var", nil, "Match a session variable, as name=value (repeatable; all must match)")
	cmd.Flags().String("conversation", "", "Match the agent conversation recorded in the pane's event stream")
	cmd.Flags().BoolP("quiet", "q", false, "Output only session IDs")
	cmd.Flags().Int("concurrency", sessionvars.DefaultConcurrency, "Variable requests in flight at once")

	return cmd
}

// A varMatcher is one parsed --var predicate.
type varMatcher struct {
	name   string
	value  string
	prefix bool // value ended in '*'
	any    bool // no value given: the variable need only be set
}

func parseVarMatchers(specs []string) ([]varMatcher, error) {
	matchers := make([]varMatcher, 0, len(specs))
	for _, spec := range specs {
		name, value, found := strings.Cut(spec, "=")
		if !found {
			return nil, fmt.Errorf("invalid --var %q, expected name=value", spec)
		}
		name = strings.TrimSpace(name)
		if name == "" {
			return nil, fmt.Errorf("invalid --var %q, the variable name is empty", spec)
		}
		m := varMatcher{name: name, value: value}
		switch {
		case value == "":
			m.any = true
		case strings.HasSuffix(value, "*"):
			m.prefix = true
			m.value = strings.TrimSuffix(value, "*")
		}
		matchers = append(matchers, m)
	}
	return matchers, nil
}

func (m varMatcher) match(values map[string]string) bool {
	value, ok := values[m.name]
	if !ok {
		return false
	}
	switch {
	case m.any:
		return true
	case m.prefix:
		return strings.HasPrefix(value, m.value)
	default:
		return value == m.value
	}
}

func runFind(cmd *cobra.Command, args []string) error {
	specs, _ := cmd.Flags().GetStringArray("var")
	conversation, _ := cmd.Flags().GetString("conversation")
	quiet, _ := cmd.Flags().GetBool("quiet")
	concurrency, _ := cmd.Flags().GetInt("concurrency")
	format, _ := cmd.Flags().GetString("format")

	if len(specs) == 0 && conversation == "" {
		return fmt.Errorf("nothing to search for: pass --var name=value or --conversation <id>")
	}
	matchers, err := parseVarMatchers(specs)
	if err != nil {
		return err
	}

	ctx, cancel := cmdcore.CreateContext(cmdcore.GetTimeout(cmd))
	defer cancel()

	c, err := cmdcore.ConnectClient(ctx, cmdcore.GetURL(cmd))
	if err != nil {
		return fmt.Errorf("failed to connect: %w", err)
	}
	defer c.Close()

	sessions, err := c.ListSessions(ctx)
	if err != nil {
		return fmt.Errorf("failed to list sessions: %w", err)
	}

	// A match carries what made it match, so the output explains itself.
	type match struct {
		SessionID      string            `json:"session_id"`
		WindowNumber   int32             `json:"window_number"`
		SessionName    string            `json:"session_name,omitempty"`
		Variables      map[string]string `json:"variables,omitempty"`
		ConversationID string            `json:"conversation_id,omitempty"`
	}

	byID := make(map[string]*client.SessionInfo, len(sessions))
	ids := make([]string, 0, len(sessions))
	for _, s := range sessions {
		byID[s.SessionID] = s
		ids = append(ids, s.SessionID)
	}

	// Narrow by conversation first: it reads local files and costs no API
	// calls, so it shrinks the set the variable sweep has to cover.
	conversationOf := map[string]string{}
	if conversation != "" {
		panes, err := agentbind.Panes(conversation)
		if err != nil {
			return err
		}
		var narrowed []string
		for _, pane := range panes {
			if _, live := byID[pane.SessionID]; !live {
				continue // the stream outlives the pane; only report live ones
			}
			conversationOf[pane.SessionID] = pane.ConversationID
			narrowed = append(narrowed, pane.SessionID)
		}
		ids = narrowed
	}

	var names []string
	for _, m := range matchers {
		names = append(names, m.name)
	}

	var matches []match
	if len(matchers) == 0 {
		for _, id := range ids {
			s := byID[id]
			matches = append(matches, match{
				SessionID:      id,
				WindowNumber:   s.WindowNumber,
				SessionName:    s.SessionName,
				ConversationID: conversationOf[id],
			})
		}
	} else {
		values := sessionvars.Fetch(ctx, c, ids, names, concurrency)
		for _, id := range ids {
			found := values[id]
			ok := true
			for _, m := range matchers {
				if !m.match(found) {
					ok = false
					break
				}
			}
			if !ok {
				continue
			}
			s := byID[id]
			matches = append(matches, match{
				SessionID:      id,
				WindowNumber:   s.WindowNumber,
				SessionName:    s.SessionName,
				Variables:      found,
				ConversationID: conversationOf[id],
			})
		}
	}

	if format == "json" {
		return formatting.PrintJSON(matches)
	}
	if quiet {
		for _, m := range matches {
			fmt.Println(m.SessionID)
		}
		return nil
	}
	if len(matches) == 0 {
		fmt.Fprintln(os.Stderr, "No sessions matched.")
		return nil
	}

	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "SESSION\tWINDOW\tNAME\tMATCHED")
	for _, m := range matches {
		var matched []string
		for _, name := range names {
			if value, ok := m.Variables[name]; ok {
				matched = append(matched, name+"="+value)
			}
		}
		if m.ConversationID != "" {
			matched = append(matched, "conversation="+shortID(m.ConversationID))
		}
		fmt.Fprintf(w, "%s\t%d\t%s\t%s\n", shortID(m.SessionID), m.WindowNumber, m.SessionName, strings.Join(matched, " "))
	}
	return w.Flush()
}
