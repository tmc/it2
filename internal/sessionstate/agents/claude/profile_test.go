package claude

import (
	"testing"

	"github.com/tmc/it2/internal/sessionstate"
)

func TestApprovalRequiresReview(t *testing.T) {
	for _, tt := range []struct {
		name    string
		content string
		modal   sessionstate.ModalType
		action  sessionstate.SuggestedAction
	}{
		{"footer", "❯\n⏵⏵ accept edits · shift+tab to cycle", sessionstate.ModalNone, sessionstate.ActionNone},
		{"footer with read command", "cat file\n❯\n⏵⏵ accept edits · shift+tab to cycle", sessionstate.ModalNone, sessionstate.ActionNone},
		{"approval", "cat file\nDo you want to proceed?\n❯ 1. Yes\n  2. No", sessionstate.ModalApproval, sessionstate.ActionReview},
		{"choice", "cat file\n❯ 1. Yes\n  2. No", sessionstate.ModalChoice, sessionstate.ActionReview},
	} {
		t.Run(tt.name, func(t *testing.T) {
			state := sessionstate.DetectStateFromContent(tt.content, "test", sessionstate.DetectOptions{AgentName: "claude"})
			modal := sessionstate.ModalNone
			if state.Agent.Modal != nil {
				modal = state.Agent.Modal.Type
			}
			if modal != tt.modal {
				t.Errorf("modal = %q, want %q", modal, tt.modal)
			}
			if action := sessionstate.SuggestAction(state); action != tt.action {
				t.Errorf("action = %q, want %q", action, tt.action)
			}
		})
	}
}
