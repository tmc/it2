// Package agentbind reads the binding between an iTerm2 pane and the agent
// conversation running in it.
//
// The binding comes from the hook event stream that "it2 plugin agent-hook"
// installs. Each event is one NDJSON line under
// ~/.it2/sessions/<session-id>/artifacts/, carrying the harness's own session
// id. The pane id names where a conversation is right now; the harness session
// id names the conversation itself and survives resumes and reboots. Reading
// the two together answers "is this pane still the conversation I mean".
package agentbind

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// eventFiles are the NDJSON streams a pane may have, newest convention first.
var eventFiles = []string{
	"artifacts/claude-code-events.ndjson",
	"claude-code-hook-events.jsonl",
}

// tailBytes bounds how much of an event stream is read. Only the last line
// matters, and these files grow without limit.
const tailBytes = 64 << 10

// A Binding is what the event stream says about a pane.
type Binding struct {
	SessionID      string    `json:"session_id"`      // the iTerm2 pane
	ConversationID string    `json:"conversation_id"` // the harness's own session id
	TranscriptPath string    `json:"transcript_path,omitempty"`
	CWD            string    `json:"cwd,omitempty"`
	Event          string    `json:"event,omitempty"`
	At             time.Time `json:"at"`
	Source         string    `json:"source"` // the file the binding was read from
}

// event is the subset of a hook payload that identifies a conversation.
// Claude Code and codex agree on these field names.
type event struct {
	SessionID      string `json:"session_id"`
	TranscriptPath string `json:"transcript_path"`
	CWD            string `json:"cwd"`
	HookEventName  string `json:"hook_event_name"`
	IT2            struct {
		SessionID string `json:"session_id"`
		Timestamp string `json:"timestamp"`
	} `json:"_it2"`
}

// sessionsDir returns ~/.it2/sessions.
func sessionsDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("get home directory: %w", err)
	}
	return filepath.Join(home, ".it2", "sessions"), nil
}

// Latest returns the most recent binding recorded for a pane, or nil if the
// pane has no event stream. A pane with no stream is not an error: hooks may
// simply not be installed.
func Latest(sessionID string) (*Binding, error) {
	dir, err := sessionsDir()
	if err != nil {
		return nil, err
	}

	for _, name := range eventFiles {
		path := filepath.Join(dir, sessionID, name)
		binding, err := latestInFile(path, sessionID)
		if err != nil {
			return nil, err
		}
		if binding != nil {
			return binding, nil
		}
	}
	return nil, nil
}

// latestInFile reads the last usable event from one stream.
func latestInFile(path, sessionID string) (*Binding, error) {
	f, err := os.Open(path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		return nil, fmt.Errorf("stat %s: %w", path, err)
	}

	offset := int64(0)
	if info.Size() > tailBytes {
		offset = info.Size() - tailBytes
	}
	if _, err := f.Seek(offset, io.SeekStart); err != nil {
		return nil, fmt.Errorf("seek %s: %w", path, err)
	}
	data, err := io.ReadAll(f)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}

	// Walk backwards: the last line wins, and a partial first line from the
	// seek is simply skipped when it fails to parse.
	lines := bytes.Split(data, []byte("\n"))
	slices.Reverse(lines)
	for _, line := range lines {
		line = bytes.TrimSpace(line)
		if len(line) == 0 {
			continue
		}
		var e event
		if err := json.Unmarshal(line, &e); err != nil {
			continue
		}
		if e.SessionID == "" {
			continue
		}
		binding := &Binding{
			SessionID:      sessionID,
			ConversationID: e.SessionID,
			TranscriptPath: e.TranscriptPath,
			CWD:            e.CWD,
			Event:          e.HookEventName,
			At:             info.ModTime(),
			Source:         path,
		}
		if e.IT2.Timestamp != "" {
			if at, err := time.Parse("2006-01-02T15:04:05.000Z", e.IT2.Timestamp); err == nil {
				binding.At = at
			}
		}
		return binding, nil
	}
	return nil, nil
}

// Panes returns every pane whose stream names the given conversation, most
// recently active first. The conversation id may be a prefix of at least 8
// characters.
func Panes(conversationID string) ([]Binding, error) {
	dir, err := sessionsDir()
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", dir, err)
	}

	var found []Binding
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		binding, err := Latest(entry.Name())
		if err != nil || binding == nil {
			continue // an unreadable stream should not fail the search
		}
		if Matches(binding.ConversationID, conversationID) {
			found = append(found, *binding)
		}
	}
	slices.SortFunc(found, func(a, b Binding) int { return b.At.Compare(a.At) })
	return found, nil
}

// Matches reports whether a conversation id matches a wanted id or prefix.
// Prefixes shorter than 8 characters are rejected, matching the rule the
// session-id resolver uses, so a short string cannot silently match many
// conversations.
func Matches(conversationID, want string) bool {
	if conversationID == "" || want == "" {
		return false
	}
	if strings.EqualFold(conversationID, want) {
		return true
	}
	if len(want) < 8 {
		return false
	}
	return strings.HasPrefix(strings.ToLower(conversationID), strings.ToLower(want))
}
