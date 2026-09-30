// Package codex registers the Codex CLI session profile.
package codex

import (
	"strings"

	"github.com/tmc/it2/internal/sessionstate"
)

// Profile describes Codex CLI screens. Its zero value is usable.
type Profile struct{}

// Name returns the profile identifier.
func (Profile) Name() string { return "codex" }

// DisplayName returns the agent name for display.
func (Profile) DisplayName() string { return "Codex CLI" }

// Detect reports whether a screen contains a Codex banner or prompt.
func (Profile) Detect(content string) bool {
	return strings.Contains(content, "OpenAI Codex") || strings.Contains(content, "codex>") || strings.Contains(content, "\n› ") || strings.HasPrefix(strings.TrimSpace(content), "› ")
}

// Patterns returns the patterns used to detect Codex state and dialogs.
func (Profile) Patterns() *sessionstate.PatternSet {
	return &sessionstate.PatternSet{
		ActiveHints:    []string{"esc to interrupt"},
		ModalPhrases:   []string{"Would you like to run the following command?", "Do you want to proceed?"},
		ChoicePatterns: []string{`(?m)^\s*›\s*[0-9]+\.\s+`, `(?m)^\s*[0-9]+\.\s+(Yes|No|Continue|Proceed|Cancel)`},
		YesNoPatterns:  []string{`\[Y/n\]`, `\[y/N\]`},
	}
}
func init() { sessionstate.RegisterAgent(Profile{}) }
