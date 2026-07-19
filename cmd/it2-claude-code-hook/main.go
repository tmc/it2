// Command it2-claude-code-hook logs Claude Code hook events into the calling
// pane's it2 artifact directory, so a durable it2-session <-> harness-session
// join can be reconstructed later.
//
// Each event is appended to
//
//	~/.it2/sessions/<it2_sid>/artifacts/claude-code-events.ndjson
//
// where <it2_sid> is the bare it2 SessionID (the wNtNpN: prefix in
// $ITERM_SESSION_ID is stripped so a pane never fragments across two dirs).
// Every line is enriched with an "_it2" object carrying the it2 SID, the
// per-boot session UUID (kern.bootsessionuuid), and a timestamp. The it2 SID
// names the current binding interval; the harness session_id in the payload is
// stable across resumes and reboots, so an indexer can group lines by
// session_id and partition them by boot_id to recover every pane a harness
// session ever lived in.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/tmc/it2/internal/sessionid"
	"golang.org/x/term"
)

var sessionID = flag.String("session", "", "iTerm2 session ID (uses $ITERM_SESSION_ID if not provided)")

func main() {
	flag.Parse()

	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
}

func run() error {
	// Resolve the it2 session ID from flag, positional arg, or environment.
	rawSID := *sessionID
	if rawSID == "" && flag.NArg() > 0 {
		rawSID = flag.Arg(0)
	}
	if rawSID == "" {
		rawSID = os.Getenv("ITERM_SESSION_ID")
	}
	if rawSID == "" {
		return fmt.Errorf("session ID required (provide as argument, -session flag, or set ITERM_SESSION_ID)")
	}

	// Canonicalize to the bare it2 SessionID. $ITERM_SESSION_ID is "wNtNpN:<uuid>";
	// the wNtNpN: prefix must be stripped so every writer keys the same directory.
	sid := sessionid.Normalize(rawSID)

	homeDir := os.Getenv("HOME")
	if homeDir == "" {
		return fmt.Errorf("could not determine home directory")
	}

	artifactsDir := filepath.Join(homeDir, ".it2", "sessions", sid, "artifacts")
	eventFile := filepath.Join(artifactsDir, "claude-code-events.ndjson")
	logFile := filepath.Join(artifactsDir, "claude-code-events.log")

	if err := os.MkdirAll(artifactsDir, 0755); err != nil {
		return fmt.Errorf("could not create artifacts directory: %w", err)
	}

	timestamp := time.Now().UTC().Format("2006-01-02T15:04:05.000Z")

	claudeCodePID := os.Getenv("CLAUDE_CODE_PID")
	claudeCodeVersion := os.Getenv("CLAUDE_CODE_VERSION")
	claudeCodeModel := os.Getenv("CLAUDE_CODE_MODEL")
	pwd, _ := os.Getwd()

	// Read the hook payload from stdin, or synthesize one when run interactively.
	var input []byte
	var err error
	if term.IsTerminal(int(os.Stdin.Fd())) {
		input = []byte(`{"event":"execed","message":"it2-claude-code-hook executed with tty stdin"}`)
	} else {
		input, err = io.ReadAll(os.Stdin)
		if err != nil {
			return fmt.Errorf("failed to read stdin: %w", err)
		}
	}

	// Enrich the payload with the join keys, then append as one NDJSON line.
	line := enrich(input, sid, bootSessionID(), timestamp)
	if err := appendLine(eventFile, line); err != nil {
		return fmt.Errorf("failed to write event file: %w", err)
	}

	// Human-readable mirror with the same metadata.
	lf, err := os.OpenFile(logFile, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		return fmt.Errorf("failed to open log file: %w", err)
	}
	defer lf.Close()

	fmt.Fprintf(lf, "=== Event at %s ===\n", timestamp)
	fmt.Fprintf(lf, "it2 Session ID: %s\n", sid)
	fmt.Fprintf(lf, "Boot Session ID: %s\n", bootSessionID())
	if claudeCodePID != "" {
		fmt.Fprintf(lf, "Claude Code PID: %s\n", claudeCodePID)
	}
	if claudeCodeVersion != "" {
		fmt.Fprintf(lf, "Claude Code Version: %s\n", claudeCodeVersion)
	}
	if claudeCodeModel != "" {
		fmt.Fprintf(lf, "Claude Code Model: %s\n", claudeCodeModel)
	}
	if pwd != "" {
		fmt.Fprintf(lf, "PWD: %s\n", pwd)
	}
	fmt.Fprintf(lf, "Data:\n%s\n\n", strings.TrimSpace(string(input)))

	return nil
}

// enrich merges an "_it2" join object into the payload. If the payload is a JSON
// object, the object is augmented in place; otherwise the raw payload is wrapped
// under "raw" so a line is always valid JSON.
func enrich(payload []byte, sid, bootID, ts string) []byte {
	meta := map[string]string{"it2_sid": sid, "ts": ts}
	if bootID != "" {
		meta["boot_id"] = bootID
	}

	var obj map[string]json.RawMessage
	if json.Unmarshal(payload, &obj) == nil && obj != nil {
		metaBytes, _ := json.Marshal(meta)
		obj["_it2"] = metaBytes
		if out, err := json.Marshal(obj); err == nil {
			return out
		}
	}

	// Non-object payload (array, scalar, or invalid JSON): wrap it.
	out, _ := json.Marshal(struct {
		Raw string            `json:"raw"`
		It2 map[string]string `json:"_it2"`
	}{Raw: strings.TrimSpace(string(payload)), It2: meta})
	return out
}

// appendLine appends one NDJSON line (with trailing newline) to path.
func appendLine(path string, line []byte) error {
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		return err
	}
	defer f.Close()
	if _, err := f.Write(line); err != nil {
		return err
	}
	_, err = f.WriteString("\n")
	return err
}
