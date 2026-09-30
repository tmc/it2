package sessionstate_test

import (
	"fmt"
	"testing"

	"github.com/tmc/it2/internal/sessionstate"
	_ "github.com/tmc/it2/internal/sessionstate/agents/claude"
	_ "github.com/tmc/it2/internal/sessionstate/agents/codex"
)

func TestModalDetails(t *testing.T) {
	for _, tt := range []struct {
		name, agent, content, harness, question, command string
		options                                          int
		selected                                         int
		safe, modal                                      bool
	}{
		{"claude auto", "auto", "Claude Code\n│ cat file │\nDo you want to proceed?\n❯ 1. Yes\n  2. No", "claude", "Do you want to proceed?", "cat file", 2, 1, true, true},
		{"codex auto", "auto", "OpenAI Codex\nesc to interrupt\n$ git status\nWould you like to run the following command?\n  1. Yes, proceed\n› 2. No, tell Codex what to do differently", "codex", "Would you like to run the following command?", "git status", 2, 2, true, true},
		{"unknown command", "codex", "OpenAI Codex\n$ generate catalogue\nWould you like to run the following command?\n› 1. Yes\n  2. No", "codex", "Would you like to run the following command?", "generate catalogue", 2, 1, false, true},
		{"historic dialog", "auto", "Claude Code\nDo you want to proceed?\n1. Yes\n❯ new draft\n⏵⏵ accept edits", "claude", "", "", 0, 0, false, false},
		{"footer", "auto", "Claude Code\n❯\n⏵⏵ accept edits · shift+tab to cycle", "claude", "", "", 0, 0, false, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			state := sessionstate.DetectStateFromContent(tt.content, "id", sessionstate.DetectOptions{AgentName: tt.agent})
			if state.Agent == nil {
				t.Fatal("no agent detected")
			}
			if state.Agent.Name != tt.harness {
				t.Errorf("agent = %q, want %q", state.Agent.Name, tt.harness)
			}
			got := state.Agent.Modal
			if !tt.modal {
				if got != nil {
					t.Errorf("unexpected modal: %#v", got)
				}
				return
			}
			if got == nil {
				t.Fatal("no modal detected")
			}
			if got.Question != tt.question || got.PendingCommand != tt.command || len(got.Options) != tt.options || got.SafeToApprove != tt.safe {
				t.Errorf("modal = %#v", got)
			}
			if got.SelectedOption == nil || *got.SelectedOption != tt.selected {
				t.Errorf("selected = %v, want %d", got.SelectedOption, tt.selected)
			}
			if action := sessionstate.SuggestAction(state); action != sessionstate.ActionReview {
				t.Errorf("suggested action = %q, want review", action)
			}
		})
	}
}

func TestSafetyAnchored(t *testing.T) {
	for _, tt := range []struct {
		command string
		safe    bool
	}{
		{"cat file", true}, {"git status", true}, {"catalogue", false},
		{"echo cat file", false}, {"rm example.txt", false}, {"git diff --output=file", false},
		{"cat file; run-other-command", false}, {"cat $(command)", false}, {"cat file > out", false},
		{"cat file\nother command", false}, {"nothing\n│ cat file │", true},
	} {
		t.Run(tt.command, func(t *testing.T) {
			if got := sessionstate.IsSafeOperation(tt.command); got != tt.safe {
				t.Errorf("safe = %v, want %v", got, tt.safe)
			}
			profile, _ := sessionstate.GetAgent("claude")
			if got := sessionstate.IsSafeOperationWithPatterns(tt.command, profile.Patterns().Compile()); got != tt.safe {
				t.Errorf("profile safe = %v, want %v", got, tt.safe)
			}
		})
	}
}

func ExampleModalInfo() {
	modal := sessionstate.ModalInfo{Type: sessionstate.ModalApproval, Question: "Proceed?"}
	fmt.Println(modal.Type, modal.Question)
	// Output: approval Proceed?
}
