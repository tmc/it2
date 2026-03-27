package cmdcore

import (
	"context"

	"github.com/tmc/it2/internal/client"
	"github.com/tmc/it2/internal/connect"
)

// ConnectClient creates and connects a client with standard timeout handling.
// If wsURL is non-empty, it is used directly.
// Otherwise, falls back to ITERM2_URL env var, then ws://localhost:1912.
// If iTerm2 is not running and we're not in iTerm2, attempts to launch it.
func ConnectClient(ctx context.Context, wsURL string) (*client.Client, error) {
	return connect.New(ctx, wsURL)
}
