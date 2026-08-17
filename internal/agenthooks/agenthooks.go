// Package agenthooks installs it2 event-logging hooks into a coding agent's
// settings file.
//
// Installation merges: an agent's settings file usually holds hooks the user
// wrote, and other top-level keys that have nothing to do with hooks. Install
// adds one command to the requested events, leaves every other hook and key
// alone, preserves key order, and writes a timestamped backup first.
//
// Two agents are known: claude-code and codex. Both take a JSON settings file
// whose "hooks" key maps an event name to a list of matcher groups.
package agenthooks

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/tmc/it2/internal/orderedjson"
)

// An Agent describes where one agent keeps its hooks and what events it emits.
type Agent struct {
	Name string // "claude-code"

	// DefaultEvents are installed when the caller names none. They exclude
	// per-tool events, which fire once per tool call and dominate the log.
	DefaultEvents []string

	// OptInEvents are the high-volume events, installed only on request.
	OptInEvents []string

	// Scopes maps a scope name to the settings file it writes. A path
	// starting with "~/" is relative to the home directory; anything else is
	// relative to the working directory.
	Scopes map[string]string

	// DefaultScope is used when the caller names none.
	DefaultScope string
}

// Events returns every event the agent emits, default and opt-in.
func (a Agent) Events() []string {
	return append(append([]string(nil), a.DefaultEvents...), a.OptInEvents...)
}

// ScopeNames returns the agent's scopes in a stable order.
func (a Agent) ScopeNames() []string {
	names := make([]string, 0, len(a.Scopes))
	for name := range a.Scopes {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

// SettingsPath returns the settings file for a scope.
func (a Agent) SettingsPath(scope string) (string, error) {
	if scope == "" {
		scope = a.DefaultScope
	}
	path, ok := a.Scopes[scope]
	if !ok {
		return "", fmt.Errorf("invalid scope %q for %s (must be one of %v)", scope, a.Name, a.ScopeNames())
	}
	if len(path) > 2 && path[:2] == "~/" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("get home directory: %w", err)
		}
		return filepath.Join(home, path[2:]), nil
	}
	return path, nil
}

// claudeCode and codex share an event vocabulary because codex hook payloads
// are Claude-Code-shaped; only the settings paths differ.
var agents = []Agent{
	{
		Name:          "claude-code",
		DefaultEvents: []string{"UserPromptSubmit", "Notification", "Stop", "SubagentStop", "PreCompact", "SessionStart", "SessionEnd"},
		OptInEvents:   []string{"PreToolUse", "PostToolUse"},
		Scopes: map[string]string{
			"project": ".claude/settings.json",
			"local":   ".claude/settings.local.json",
			"global":  "~/.claude/settings.json",
		},
		DefaultScope: "project",
	},
	{
		Name:          "codex",
		DefaultEvents: []string{"UserPromptSubmit", "Notification", "Stop", "SessionStart", "SessionEnd"},
		OptInEvents:   []string{"PreToolUse", "PostToolUse"},
		Scopes: map[string]string{
			"project": ".codex/hooks.json",
			"global":  "~/.codex/hooks.json",
		},
		DefaultScope: "project",
	},
}

// Lookup returns the agent with the given name.
func Lookup(name string) (Agent, bool) {
	for _, a := range agents {
		if a.Name == name {
			return a, true
		}
	}
	return Agent{}, false
}

// Names returns the known agent names.
func Names() []string {
	names := make([]string, len(agents))
	for i, a := range agents {
		names[i] = a.Name
	}
	return names
}

// InstallOptions configures Install.
type InstallOptions struct {
	Agent   Agent
	Scope   string   // empty means the agent's default scope
	Events  []string // empty means the agent's default events
	Matcher string   // empty means all tools, which is what non-tool events want
	Command string   // the hook command to run
	DryRun  bool     // report what would change without writing
}

// An InstallResult reports what Install did, or would have done.
type InstallResult struct {
	Path       string   // settings file
	Backup     string   // backup written, empty on a dry run or when nothing changed
	Added      []string // events the command was added to
	Present    []string // events that already had the command
	Preserved  []string // top-level settings keys left untouched
	OtherHooks int      // hook commands belonging to someone else, left in place
}

// Install merges Command into the agent's settings for the requested events.
// It is idempotent: an event that already runs the command is reported in
// Present and left alone.
func Install(opts InstallOptions) (*InstallResult, error) {
	if opts.Command == "" {
		return nil, fmt.Errorf("no hook command given")
	}

	path, err := opts.Agent.SettingsPath(opts.Scope)
	if err != nil {
		return nil, err
	}

	events := opts.Events
	if len(events) == 0 {
		events = opts.Agent.DefaultEvents
	}
	known := opts.Agent.Events()
	for _, e := range events {
		if !slices.Contains(known, e) {
			return nil, fmt.Errorf("unknown %s event %q (known events: %v)", opts.Agent.Name, e, known)
		}
	}

	input, err := os.ReadFile(path)
	switch {
	case os.IsNotExist(err):
		input = []byte("{}")
	case err != nil:
		return nil, fmt.Errorf("read %s: %w", path, err)
	}

	settings := orderedjson.New()
	if err := json.Unmarshal(input, settings); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}

	hooks, ok := settings.Object("hooks")
	if !ok {
		if _, exists := settings.Get("hooks"); exists {
			return nil, fmt.Errorf("parse %s: \"hooks\" is not an object", path)
		}
		hooks = orderedjson.New()
	}

	result := &InstallResult{Path: path}
	for _, key := range settings.Keys() {
		if key != "hooks" {
			result.Preserved = append(result.Preserved, key)
		}
	}

	for _, event := range events {
		added, err := mergeEvent(hooks, event, opts.Matcher, opts.Command)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", event, err)
		}
		if added {
			result.Added = append(result.Added, event)
		} else {
			result.Present = append(result.Present, event)
		}
	}
	result.OtherHooks = countCommandsExcept(hooks, opts.Command)

	settings.Set("hooks", hooks)

	if opts.DryRun || len(result.Added) == 0 {
		return result, nil
	}

	// Back up before the first write, and only when the file already exists;
	// a fresh install has nothing to lose.
	if _, err := os.Stat(path); err == nil {
		backup := fmt.Sprintf("%s.backup-%s", path, time.Now().Format("20060102-150405"))
		if err := os.WriteFile(backup, input, 0o600); err != nil {
			return nil, fmt.Errorf("write backup %s: %w", backup, err)
		}
		result.Backup = backup
	} else if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("create directory for %s: %w", path, err)
	}

	output, err := settings.Indent("", "  ")
	if err != nil {
		return nil, fmt.Errorf("encode %s: %w", path, err)
	}
	output = append(output, '\n')
	if err := os.WriteFile(path, output, 0o600); err != nil {
		return nil, fmt.Errorf("write %s: %w", path, err)
	}

	return result, nil
}

// mergeEvent adds command to one event's matcher group, creating the group if
// it is absent. It reports whether anything changed.
func mergeEvent(hooks *orderedjson.Object, event, matcher, command string) (bool, error) {
	groups, ok := hooks.Array(event)
	if !ok {
		if _, exists := hooks.Get(event); exists {
			return false, fmt.Errorf("existing value is not a list of matcher groups")
		}
		groups = []any{}
	}

	for _, g := range groups {
		group, ok := g.(*orderedjson.Object)
		if !ok || groupMatcher(group) != matcher {
			continue
		}
		commands, ok := group.Array("hooks")
		if !ok {
			commands = []any{}
		}
		for _, h := range commands {
			hook, ok := h.(*orderedjson.Object)
			if !ok {
				continue
			}
			if cmd, _ := hook.Get("command"); cmd == command {
				return false, nil
			}
		}
		group.Set("hooks", append(commands, commandHook(command)))
		hooks.Set(event, groups)
		return true, nil
	}

	group := orderedjson.New()
	if matcher != "" {
		group.Set("matcher", matcher)
	}
	group.Set("hooks", []any{commandHook(command)})
	hooks.Set(event, append(groups, group))
	return true, nil
}

// groupMatcher returns a matcher group's matcher, treating an absent one as
// the empty matcher.
func groupMatcher(group *orderedjson.Object) string {
	v, ok := group.Get("matcher")
	if !ok {
		return ""
	}
	s, _ := v.(string)
	return s
}

func commandHook(command string) *orderedjson.Object {
	hook := orderedjson.New()
	hook.Set("type", "command")
	hook.Set("command", command)
	return hook
}

// countCommandsExcept counts hook commands other than the one being installed,
// so a caller can say how many of the user's own hooks it preserved.
func countCommandsExcept(hooks *orderedjson.Object, command string) int {
	n := 0
	for _, event := range hooks.Keys() {
		groups, ok := hooks.Array(event)
		if !ok {
			continue
		}
		for _, g := range groups {
			group, ok := g.(*orderedjson.Object)
			if !ok {
				continue
			}
			commands, ok := group.Array("hooks")
			if !ok {
				continue
			}
			for _, h := range commands {
				hook, ok := h.(*orderedjson.Object)
				if !ok {
					continue
				}
				if cmd, _ := hook.Get("command"); cmd != command {
					n++
				}
			}
		}
	}
	return n
}
