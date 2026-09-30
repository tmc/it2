package cmdutil

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/tmc/it2/internal/agentbind"
	"github.com/tmc/it2/internal/client"
	pb "github.com/tmc/it2/proto"
)

func TestEnrichAgentFields(t *testing.T) {
	t.Setenv("IT2_AGENT_PROCESSES", "")
	at := time.Date(2026, 9, 30, 0, 0, 0, 0, time.UTC)
	for _, tt := range []struct {
		name, process, title, harness, state string
		rows, cols                           int32
		hook, agent, usable                  bool
	}{
		{"idle Claude", "claude", "✳ review", "claude", "idle", 24, 80, true, true, true},
		{"working Codex", "codex", "◑ implement", "codex", "working", 24, 120, true, true, true},
		{"working glyph", "claude", "◐ busy", "claude", "working", 24, 80, false, true, true},
		{"unknown agent state", "claude", "review", "claude", "unknown", 24, 80, false, true, true},
		{"short pane", "codex", "✳ idle", "codex", "idle", 1, 80, false, true, false},
		{"shell with stale title", "bash", "✳ Claude Code", "", "unknown", 24, 80, true, false, true},
		{"unknown geometry", "claude", "✳ idle", "claude", "idle", 0, 0, false, true, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			session := &client.SessionInfo{SessionID: "id", ProcessName: tt.process, SessionName: tt.title}
			if tt.rows != 0 {
				session.GridSize = &pb.Size{Width: &tt.cols, Height: &tt.rows}
			}
			reads := 0
			err := enrichAgentFields([]*client.SessionInfo{session}, 20, 80, func(string) (*agentbind.Binding, error) {
				reads++
				if tt.hook {
					return &agentbind.Binding{ConversationID: "conversation", At: at}, nil
				}
				return nil, nil
			})
			if err != nil {
				t.Fatal(err)
			}
			if session.Harness != tt.harness || session.AgentState != tt.state || session.IsAgent != tt.agent || session.Usable != tt.usable {
				t.Errorf("session = %#v", session)
			}
			if tt.hook && tt.agent {
				if session.ConversationID != "conversation" || session.ConversationAt == nil || *session.ConversationAt != at {
					t.Errorf("missing binding evidence: %#v", session)
				}
			} else if session.ConversationID != "" || session.ConversationAt != nil {
				t.Error("invented conversation binding")
			}
			if !tt.agent && reads != 0 {
				t.Error("read old hook for shell")
			}
			data, err := json.Marshal(session)
			if err != nil {
				t.Fatal(err)
			}
			var row map[string]any
			if err := json.Unmarshal(data, &row); err != nil {
				t.Fatal(err)
			}
			for _, field := range []string{"harness", "agent_state", "is_agent", "usable"} {
				if _, ok := row[field]; !ok {
					t.Errorf("missing JSON field %q", field)
				}
			}
		})
	}
}

func TestAgentBindingError(t *testing.T) {
	t.Setenv("IT2_AGENT_PROCESSES", "")
	failure := errors.New("unreadable event stream")
	err := enrichAgentFields([]*client.SessionInfo{{SessionID: "id", ProcessName: "claude"}}, 20, 80, func(string) (*agentbind.Binding, error) { return nil, failure })
	if !errors.Is(err, failure) {
		t.Errorf("error = %v, want binding error", err)
	}
}
