package agenthooks

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// testAgent keeps the fixtures independent of the real agents' scope paths.
func testAgent(dir string) Agent {
	return Agent{
		Name:          "test-agent",
		DefaultEvents: []string{"Stop", "SessionStart"},
		OptInEvents:   []string{"PreToolUse"},
		Scopes:        map[string]string{"project": filepath.Join(dir, "settings.json")},
		DefaultScope:  "project",
	}
}

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(data)
}

func TestInstallPreservesExistingHooks(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	write(t, path, `{
  "permissions": {"allow": ["Bash"]},
  "hooks": {"PreToolUse": [{"matcher": "Bash", "hooks": [{"type": "command", "command": "block-fs-wide-scan.sh", "timeout": 10}]}]},
  "env": {"FOO": "bar"}
}`)

	result, err := Install(InstallOptions{Agent: testAgent(dir), Command: "it2-hook"})
	if err != nil {
		t.Fatalf("Install: %v", err)
	}

	out := read(t, path)
	if !strings.Contains(out, "block-fs-wide-scan.sh") {
		t.Errorf("install dropped the user's PreToolUse hook:\n%s", out)
	}
	if !strings.Contains(out, `"permissions"`) || !strings.Contains(out, `"env"`) {
		t.Errorf("install dropped unrelated top-level keys:\n%s", out)
	}
	if result.OtherHooks != 1 {
		t.Errorf("OtherHooks = %d, want 1", result.OtherHooks)
	}
	if result.Backup == "" {
		t.Error("no backup written")
	} else if got := read(t, result.Backup); !strings.Contains(got, "block-fs-wide-scan.sh") {
		t.Error("backup does not hold the original content")
	}

	// The installed events are present and PreToolUse was not opted into.
	var parsed struct {
		Hooks map[string][]struct {
			Matcher string `json:"matcher"`
			Hooks   []struct {
				Command string `json:"command"`
			} `json:"hooks"`
		} `json:"hooks"`
	}
	if err := json.Unmarshal([]byte(out), &parsed); err != nil {
		t.Fatalf("parse result: %v", err)
	}
	for _, event := range []string{"Stop", "SessionStart"} {
		if len(parsed.Hooks[event]) == 0 {
			t.Errorf("event %s not installed", event)
		}
	}
	for _, group := range parsed.Hooks["PreToolUse"] {
		for _, h := range group.Hooks {
			if h.Command == "it2-hook" {
				t.Error("PreToolUse should be opt-in, but the command was installed there")
			}
		}
	}
}

func TestInstallPreservesKeyOrder(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	write(t, path, `{"zebra": 1, "alpha": 2, "hooks": {}, "middle": 3}`)

	if _, err := Install(InstallOptions{Agent: testAgent(dir), Command: "it2-hook"}); err != nil {
		t.Fatalf("Install: %v", err)
	}

	out := read(t, path)
	zebra, alpha, middle := strings.Index(out, "zebra"), strings.Index(out, "alpha"), strings.Index(out, "middle")
	if !(zebra < alpha && alpha < middle) {
		t.Errorf("key order not preserved:\n%s", out)
	}
}

func TestInstallIsIdempotent(t *testing.T) {
	dir := t.TempDir()
	agent := testAgent(dir)

	first, err := Install(InstallOptions{Agent: agent, Command: "it2-hook"})
	if err != nil {
		t.Fatalf("first Install: %v", err)
	}
	if len(first.Added) != 2 {
		t.Fatalf("first install added %v, want both events", first.Added)
	}

	second, err := Install(InstallOptions{Agent: agent, Command: "it2-hook"})
	if err != nil {
		t.Fatalf("second Install: %v", err)
	}
	if len(second.Added) != 0 {
		t.Errorf("second install added %v, want nothing", second.Added)
	}
	if len(second.Present) != 2 {
		t.Errorf("second install Present = %v, want both events", second.Present)
	}
	if second.Backup != "" {
		t.Error("second install wrote a backup despite changing nothing")
	}
}

func TestInstallSharesAMatcherGroup(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	write(t, path, `{"hooks": {"Stop": [{"hooks": [{"type": "command", "command": "mine.sh"}]}]}}`)

	if _, err := Install(InstallOptions{Agent: testAgent(dir), Events: []string{"Stop"}, Command: "it2-hook"}); err != nil {
		t.Fatalf("Install: %v", err)
	}

	var parsed struct {
		Hooks map[string][]struct {
			Hooks []struct{ Command string } `json:"hooks"`
		} `json:"hooks"`
	}
	if err := json.Unmarshal([]byte(read(t, path)), &parsed); err != nil {
		t.Fatalf("parse: %v", err)
	}
	groups := parsed.Hooks["Stop"]
	if len(groups) != 1 {
		t.Fatalf("got %d matcher groups, want the command appended to the existing one", len(groups))
	}
	if len(groups[0].Hooks) != 2 {
		t.Fatalf("got %d commands, want 2", len(groups[0].Hooks))
	}
}

func TestInstallSeparatesDistinctMatchers(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	write(t, path, `{"hooks": {"PreToolUse": [{"matcher": "Bash", "hooks": [{"type": "command", "command": "mine.sh"}]}]}}`)

	if _, err := Install(InstallOptions{Agent: testAgent(dir), Events: []string{"PreToolUse"}, Matcher: "Edit", Command: "it2-hook"}); err != nil {
		t.Fatalf("Install: %v", err)
	}

	var parsed struct {
		Hooks map[string][]struct {
			Matcher string                     `json:"matcher"`
			Hooks   []struct{ Command string } `json:"hooks"`
		} `json:"hooks"`
	}
	if err := json.Unmarshal([]byte(read(t, path)), &parsed); err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(parsed.Hooks["PreToolUse"]) != 2 {
		t.Fatalf("got %d matcher groups, want a separate group per matcher", len(parsed.Hooks["PreToolUse"]))
	}
}

func TestInstallDryRunWritesNothing(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	write(t, path, `{"hooks": {}}`)

	result, err := Install(InstallOptions{Agent: testAgent(dir), Command: "it2-hook", DryRun: true})
	if err != nil {
		t.Fatalf("Install: %v", err)
	}
	if len(result.Added) != 2 {
		t.Errorf("Added = %v, want both events reported", result.Added)
	}
	if got := read(t, path); got != `{"hooks": {}}` {
		t.Errorf("dry run modified the file: %s", got)
	}
}

func TestInstallCreatesMissingFile(t *testing.T) {
	dir := t.TempDir()
	agent := testAgent(dir)
	agent.Scopes["project"] = filepath.Join(dir, "nested", "settings.json")

	result, err := Install(InstallOptions{Agent: agent, Command: "it2-hook"})
	if err != nil {
		t.Fatalf("Install: %v", err)
	}
	if result.Backup != "" {
		t.Error("backed up a file that did not exist")
	}
	if !strings.Contains(read(t, result.Path), "it2-hook") {
		t.Error("command not written")
	}
}

func TestInstallRejectsUnknownEvent(t *testing.T) {
	dir := t.TempDir()
	_, err := Install(InstallOptions{Agent: testAgent(dir), Events: []string{"Nope"}, Command: "it2-hook"})
	if err == nil {
		t.Fatal("expected an error for an unknown event")
	}
}

func TestInstallRejectsMalformedHooks(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	write(t, path, `{"hooks": "not-an-object"}`)

	if _, err := Install(InstallOptions{Agent: testAgent(dir), Command: "it2-hook"}); err == nil {
		t.Fatal("expected an error when hooks is not an object")
	}
	if got := read(t, path); got != `{"hooks": "not-an-object"}` {
		t.Errorf("file modified despite the error: %s", got)
	}
}

func TestLookupAndScopes(t *testing.T) {
	agent, ok := Lookup("claude-code")
	if !ok {
		t.Fatal("claude-code not found")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip("no home directory")
	}
	got, err := agent.SettingsPath("global")
	if err != nil {
		t.Fatalf("SettingsPath: %v", err)
	}
	if want := filepath.Join(home, ".claude", "settings.json"); got != want {
		t.Errorf("SettingsPath(global) = %s, want %s", got, want)
	}
	if _, err := agent.SettingsPath("nope"); err == nil {
		t.Error("expected an error for an unknown scope")
	}
	if _, ok := Lookup("nope"); ok {
		t.Error("Lookup found an agent that does not exist")
	}
}
