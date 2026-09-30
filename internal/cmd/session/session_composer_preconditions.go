package session

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/tmc/it2/internal/client"
	"github.com/tmc/it2/internal/formatting"
	"github.com/tmc/it2/internal/sessionstate"
)

func readComposer(ctx context.Context, c *client.Client, id string) (sessionstate.Composer, error) {
	screen, err := c.GetScreenContentsWithStyles(ctx, id, false)
	if err != nil {
		return sessionstate.Composer{}, fmt.Errorf("read composer screen: %w", err)
	}
	var content strings.Builder
	for _, line := range screen.GetContents() {
		content.WriteString(formatting.ExpandLineText(line))
		content.WriteByte('\n')
	}
	return sessionstate.ParseComposer(content.String())
}

func composerCondition(name string) (empty, recognized bool) {
	switch name {
	case "is-at-prompt":
		return false, true
	case "has-no-partial-input", "is-at-empty-prompt", "is-at-empty-claude-prompt":
		return true, true
	}
	return false, false
}

func waitForComposer(ctx context.Context, read func(context.Context) (sessionstate.Composer, error), empty bool, interval time.Duration) error {
	for {
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("wait for composer: %w", err)
		}
		composer, err := read(ctx)
		if err != nil {
			return err
		}
		if !empty || composer.Empty {
			return nil
		}
		timer := time.NewTimer(interval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return fmt.Errorf("wait for empty composer: %w", ctx.Err())
		case <-timer.C:
		}
	}
}
