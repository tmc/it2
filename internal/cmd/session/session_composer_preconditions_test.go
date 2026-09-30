package session

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/tmc/it2/internal/sessionstate"
)

func TestComposerCondition(t *testing.T) {
	for _, tt := range []struct {
		name              string
		empty, recognized bool
	}{
		{"is-at-prompt", false, true},
		{"has-no-partial-input", true, true},
		{"is-at-empty-prompt", true, true},
		{"is-at-empty-claude-prompt", true, true},
		{"unknown", false, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			empty, ok := composerCondition(tt.name)
			if empty != tt.empty || ok != tt.recognized {
				t.Errorf("condition = (%v, %v), want (%v, %v)", empty, ok, tt.empty, tt.recognized)
			}
		})
	}
}

func TestWaitForComposer(t *testing.T) {
	readError := errors.New("unreadable screen")
	for _, tt := range []struct {
		name                                 string
		requireEmpty, draft, clear, canceled bool
		readErr                              error
		wantErr                              bool
	}{
		{name: "empty", requireEmpty: true},
		{name: "prompt with draft", draft: true},
		{name: "draft clears", requireEmpty: true, draft: true, clear: true},
		{name: "draft times out", requireEmpty: true, draft: true, wantErr: true},
		{name: "read fails closed", readErr: readError, wantErr: true},
		{name: "canceled", canceled: true, wantErr: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
			defer cancel()
			if tt.canceled {
				cancel()
			}
			calls := 0
			err := waitForComposer(ctx, func(context.Context) (sessionstate.Composer, error) {
				calls++
				empty := !tt.draft || tt.clear && calls > 1
				return sessionstate.Composer{Empty: empty}, tt.readErr
			}, tt.requireEmpty, time.Millisecond)
			if (err != nil) != tt.wantErr {
				t.Errorf("error = %v, want failure %v", err, tt.wantErr)
			}
			if tt.readErr != nil && !errors.Is(err, readError) {
				t.Errorf("error = %v, want read error", err)
			}
			if tt.clear && calls < 2 {
				t.Errorf("read calls = %d, want retry", calls)
			}
			if tt.canceled && calls != 0 {
				t.Errorf("read after cancellation")
			}
		})
	}
}
