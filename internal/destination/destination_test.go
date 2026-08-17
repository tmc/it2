package destination

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tmc/it2/internal/registry"
)

func TestParse(t *testing.T) {
	tests := []struct {
		condition string
		want      Check
		handled   bool
	}{
		{"is-agent", Check{Name: "is-agent"}, true},
		{"not-stale", Check{Name: "not-stale"}, true},
		{"process=codex", Check{Name: "process", Arg: "codex"}, true},
		{"conversation=8ff1c2de", Check{Name: "conversation", Arg: "8ff1c2de"}, true},
		{" process = codex ", Check{Name: "process", Arg: "codex"}, true},
		{"is-at-prompt", Check{}, false},
		{"has-no-partial-input", Check{}, false},
		{"", Check{}, false},
	}

	for _, tt := range tests {
		got, handled := Parse(tt.condition)
		if handled != tt.handled {
			t.Errorf("Parse(%q) handled = %v, want %v", tt.condition, handled, tt.handled)
			continue
		}
		if got != tt.want {
			t.Errorf("Parse(%q) = %+v, want %+v", tt.condition, got, tt.want)
		}
	}
}

func TestMatchProcess(t *testing.T) {
	tests := []struct {
		candidate string
		want      string
		match     bool
	}{
		{"claude", "claude", true},
		{"/opt/homebrew/bin/claude --resume", "claude", true},
		{"node /usr/local/lib/claude.js", "claude", true},
		{"-bash", "claude", false},
		{"claude-utils", "claude", false},
		{"codex exec", "codex", true},
		{"bash", "", false},
		{"CLAUDE", "claude", true},
	}

	for _, tt := range tests {
		if got := matchProcess(tt.candidate, tt.want); got != tt.match {
			t.Errorf("matchProcess(%q, %q) = %v, want %v", tt.candidate, tt.want, got, tt.match)
		}
	}
}

func TestKnownAgentsOverride(t *testing.T) {
	t.Setenv("IT2_AGENT_PROCESSES", " mybot , other ")
	got := knownAgents()
	if len(got) != 2 || got[0] != "mybot" || got[1] != "other" {
		t.Errorf("knownAgents = %v, want [mybot other]", got)
	}

	t.Setenv("IT2_AGENT_PROCESSES", "")
	if len(knownAgents()) == 0 {
		t.Error("knownAgents with no override returned nothing")
	}
}

func TestCheckNotStale(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	result, err := checkNotStale("CLEAN")
	if err != nil {
		t.Fatalf("checkNotStale: %v", err)
	}
	if !result.OK {
		t.Errorf("clean session reported stale: %s", result.Message)
	}

	if err := registry.SaveTombstone(&registry.Tombstone{SessionID: "DEAD", MovedTo: "ALIVE1234"}); err != nil {
		t.Fatalf("SaveTombstone: %v", err)
	}
	result, err = checkNotStale("DEAD")
	if err != nil {
		t.Fatalf("checkNotStale: %v", err)
	}
	if result.OK {
		t.Error("stale session reported as fine")
	}
	if !strings.Contains(result.Message, "moved to") {
		t.Errorf("message = %q, want the forwarding address", result.Message)
	}
}

func TestCheckConversation(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	writeEvents(t, home, "PANE1", `{"session_id":"8ff1c2de-1111-2222-3333-444444444444","hook_event_name":"Stop"}`)

	result, err := checkConversation("PANE1", "8ff1c2de-1111-2222-3333-444444444444")
	if err != nil {
		t.Fatalf("checkConversation: %v", err)
	}
	if !result.OK {
		t.Errorf("matching conversation rejected: %s", result.Message)
	}

	result, err = checkConversation("PANE1", "99999999-0000-0000-0000-000000000000")
	if err != nil {
		t.Fatalf("checkConversation: %v", err)
	}
	if result.OK {
		t.Error("mismatched conversation accepted")
	}

	// A pane with no stream cannot be confirmed either way, and says so.
	result, err = checkConversation("PANE2", "8ff1c2de-1111-2222-3333-444444444444")
	if err != nil {
		t.Fatalf("checkConversation: %v", err)
	}
	if result.OK {
		t.Error("a pane with no event stream was confirmed as a conversation")
	}
	if !strings.Contains(result.Message, "agent-hook") {
		t.Errorf("message = %q, want a pointer at installing hooks", result.Message)
	}
}

func TestRunRejectsIncompleteConditions(t *testing.T) {
	for _, condition := range []string{"process", "conversation"} {
		check, ok := Parse(condition)
		if !ok {
			t.Fatalf("Parse(%q) not handled", condition)
		}
		if _, err := check.Run(context.Background(), nil, "SID"); err == nil {
			t.Errorf("Run(%q) with no argument succeeded, want an error", condition)
		}
	}
}

func writeEvents(t *testing.T, home, sessionID, line string) {
	t.Helper()
	dir := filepath.Join(home, ".it2", "sessions", sessionID, "artifacts")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatalf("mkdir %s: %v", dir, err)
	}
	path := filepath.Join(dir, "claude-code-events.ndjson")
	if err := os.WriteFile(path, []byte(line+"\n"), 0o600); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}
