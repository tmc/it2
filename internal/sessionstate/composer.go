package sessionstate

import (
	"fmt"
	"regexp"
	"strings"
)

// Composer describes the input currently visible at an agent prompt.
type Composer struct {
	Harness string `json:"harness"`
	Text    string `json:"text"`
	Empty   bool   `json:"empty"`
}

var composerOption = regexp.MustCompile(`^[0-9]+\.\s`)

// ParseComposer reads the last visible prompt. It returns an error when no
// composer is recognized; an unreadable screen is not an empty composer.
func ParseComposer(content string) (Composer, error) {
	lines := strings.Split(content, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.TrimSpace(lines[i])
		for _, prompt := range []struct{ glyph, harness string }{
			{"❯", "claude"}, {"›", "codex"}, {">", "unknown"},
		} {
			if line != prompt.glyph && !strings.HasPrefix(line, prompt.glyph+" ") {
				continue
			}
			text := strings.TrimSpace(strings.TrimPrefix(line, prompt.glyph))
			if composerOption.MatchString(text) {
				return Composer{}, fmt.Errorf("prompt is a numbered option")
			}
			// Wrapped input retains indentation. Stop at the blank line or border
			// separating the composer from the agent's status footer.
			for _, continuation := range lines[i+1:] {
				trimmed := strings.TrimSpace(continuation)
				if trimmed == "" || strings.HasPrefix(trimmed, "─") || strings.HasPrefix(trimmed, "⏵") || strings.HasPrefix(trimmed, "?") {
					break
				}
				if !strings.HasPrefix(continuation, "  ") {
					break
				}
				text += "\n" + trimmed
			}
			return Composer{Harness: prompt.harness, Text: text, Empty: text == ""}, nil
		}
	}
	return Composer{}, fmt.Errorf("no composer prompt found")
}
