package agentbind

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func writeStream(t *testing.T, home, sessionID, file, content string) {
	t.Helper()
	path := filepath.Join(home, ".it2", "sessions", sessionID, file)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func TestLatestReadsTheLastEvent(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	writeStream(t, home, "PANE", "artifacts/claude-code-events.ndjson", strings.Join([]string{
		`{"session_id":"OLD-CONVERSATION","hook_event_name":"SessionStart"}`,
		`{"session_id":"NEW-CONVERSATION","transcript_path":"/tmp/t.jsonl","cwd":"/src","hook_event_name":"Stop","_it2":{"it2_sid":"PANE","ts":"2026-08-17T04:05:06.000Z"}}`,
		"",
	}, "\n"))

	binding, err := Latest("PANE")
	if err != nil {
		t.Fatalf("Latest: %v", err)
	}
	if binding == nil {
		t.Fatal("Latest returned no binding")
	}
	if binding.ConversationID != "NEW-CONVERSATION" {
		t.Errorf("ConversationID = %s, want the last event's", binding.ConversationID)
	}
	if binding.TranscriptPath != "/tmp/t.jsonl" || binding.CWD != "/src" || binding.Event != "Stop" {
		t.Errorf("binding = %+v", binding)
	}
	if binding.At.Format("2006-01-02T15:04:05") != "2026-08-17T04:05:06" {
		t.Errorf("At = %v, want the event's own timestamp", binding.At)
	}
}

func TestLatestWithoutAStream(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	binding, err := Latest("NOSUCHPANE")
	if err != nil {
		t.Fatalf("Latest: %v", err)
	}
	if binding != nil {
		t.Errorf("Latest = %+v, want nil for a pane with no stream", binding)
	}
}

func TestLatestSkipsUnparsableLines(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	writeStream(t, home, "PANE", "artifacts/claude-code-events.ndjson", strings.Join([]string{
		`{"session_id":"GOOD"}`,
		`{"no_session_id":true}`,
		`not json at all`,
		"",
	}, "\n"))

	binding, err := Latest("PANE")
	if err != nil {
		t.Fatalf("Latest: %v", err)
	}
	if binding == nil || binding.ConversationID != "GOOD" {
		t.Fatalf("binding = %+v, want the last line carrying a session id", binding)
	}
}

func TestLatestFallsBackToTheOlderFilename(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	writeStream(t, home, "PANE", "claude-code-hook-events.jsonl", `{"session_id":"LEGACY"}`+"\n")

	binding, err := Latest("PANE")
	if err != nil {
		t.Fatalf("Latest: %v", err)
	}
	if binding == nil || binding.ConversationID != "LEGACY" {
		t.Fatalf("binding = %+v, want the legacy stream to be read", binding)
	}
}

// A stream longer than the tail window must still yield its last event.
func TestLatestReadsPastTheTailWindow(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	var b strings.Builder
	for i := 0; b.Len() < tailBytes*2; i++ {
		fmt.Fprintf(&b, `{"session_id":"FILLER","n":%d,"pad":"%s"}`+"\n", i, strings.Repeat("x", 200))
	}
	b.WriteString(`{"session_id":"FINAL"}` + "\n")
	writeStream(t, home, "PANE", "artifacts/claude-code-events.ndjson", b.String())

	binding, err := Latest("PANE")
	if err != nil {
		t.Fatalf("Latest: %v", err)
	}
	if binding == nil || binding.ConversationID != "FINAL" {
		t.Fatalf("binding = %+v, want the final event", binding)
	}
}

func TestPanes(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	writeStream(t, home, "PANE-A", "artifacts/claude-code-events.ndjson",
		`{"session_id":"8ff1c2de-aaaa","_it2":{"ts":"2026-08-17T01:00:00.000Z"}}`+"\n")
	writeStream(t, home, "PANE-B", "artifacts/claude-code-events.ndjson",
		`{"session_id":"8ff1c2de-aaaa","_it2":{"ts":"2026-08-17T02:00:00.000Z"}}`+"\n")
	writeStream(t, home, "PANE-C", "artifacts/claude-code-events.ndjson",
		`{"session_id":"other-conversation"}`+"\n")

	// Copying an old log must not make its conversation look newer.
	path := filepath.Join(home, ".it2", "sessions", "PANE-A", "artifacts/claude-code-events.ndjson")
	future := time.Now().Add(time.Hour)
	if err := os.Chtimes(path, future, future); err != nil {
		t.Fatal(err)
	}

	panes, err := Panes("8ff1c2de-aaaa")
	if err != nil {
		t.Fatalf("Panes: %v", err)
	}
	if len(panes) != 2 {
		t.Fatalf("got %d panes, want 2", len(panes))
	}
	if panes[0].SessionID != "PANE-B" {
		t.Errorf("panes[0] = %s, want the most recently active pane first", panes[0].SessionID)
	}

	if panes, err := Panes("nothing-matches"); err != nil || len(panes) != 0 {
		t.Errorf("Panes(no match) = %v, %v", panes, err)
	}
}

func TestMatches(t *testing.T) {
	tests := []struct {
		conversation, want string
		match              bool
	}{
		{"8ff1c2de-1111", "8ff1c2de-1111", true},
		{"8FF1C2DE-1111", "8ff1c2de-1111", true},
		{"8ff1c2de-1111", "8ff1c2de", true},
		{"8ff1c2de-1111", "8ff1c2d", false}, // too short to be an unambiguous prefix
		{"8ff1c2de-1111", "9999", false},
		{"", "8ff1c2de", false},
		{"8ff1c2de", "", false},
	}

	for _, tt := range tests {
		if got := Matches(tt.conversation, tt.want); got != tt.match {
			t.Errorf("Matches(%q, %q) = %v, want %v", tt.conversation, tt.want, got, tt.match)
		}
	}
}
