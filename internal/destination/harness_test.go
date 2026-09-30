package destination

import (
	"fmt"
	"testing"
)

func TestHarness(t *testing.T) {
	t.Setenv("IT2_AGENT_PROCESSES", "")
	for _, tt := range []struct{ process, want string }{
		{"/opt/homebrew/bin/claude --resume", "claude"},
		{"✳ Claude Code", "claude"}, {"codex", "codex"}, {"node codex.js", "codex"},
		{"claude-utils", ""}, {"bash", ""}, {"", ""},
	} {
		if got := Harness(tt.process); got != tt.want {
			t.Errorf("Harness(%q) = %q, want %q", tt.process, got, tt.want)
		}
	}
}

func ExampleHarness() {
	fmt.Println(Harness("/opt/homebrew/bin/claude --resume"))
	// Output: claude
}
