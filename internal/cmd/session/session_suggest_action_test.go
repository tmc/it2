package session

import (
	"context"
	"testing"

	"github.com/tmc/it2/internal/sessionstate"
)

func TestActionableSession(t *testing.T) {
	for _, tt := range []struct {
		action sessionstate.SuggestedAction
		want   bool
	}{
		{sessionstate.ActionContinue, true},
		{sessionstate.ActionTab, true},
		{sessionstate.ActionApprove, false},
		{sessionstate.ActionReview, false},
		{sessionstate.ActionWait, false},
		{sessionstate.ActionNone, false},
	} {
		t.Run(string(tt.action), func(t *testing.T) {
			if got := isActionableSession(tt.action); got != tt.want {
				t.Errorf("actionable = %v, want %v", got, tt.want)
			}
		})
	}
	if err := executeActionSession(nil, context.Background(), "test", sessionstate.ActionApprove); err == nil {
		t.Fatal("approval succeeded without human review")
	}
}
