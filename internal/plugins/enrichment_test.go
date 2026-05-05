package plugins

import (
	"context"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tmc/it2/internal/client"
)

type blockingEnricher struct {
	active *int32
	max    *int32
	delay  time.Duration
}

func (e blockingEnricher) Name() string { return "blocking" }

func (e blockingEnricher) EnrichSession(ctx context.Context, session *client.SessionInfo) (map[string]interface{}, error) {
	n := atomic.AddInt32(e.active, 1)
	for {
		max := atomic.LoadInt32(e.max)
		if n <= max || atomic.CompareAndSwapInt32(e.max, max, n) {
			break
		}
	}
	defer atomic.AddInt32(e.active, -1)

	select {
	case <-time.After(e.delay):
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	return map[string]interface{}{"blocking": session.SessionID}, nil
}

func TestEnrichSessionsParallelHonorsConcurrencyLimit(t *testing.T) {
	t.Setenv("IT2_PLUGIN_CONCURRENCY", "2")

	var active, max int32
	enricher := blockingEnricher{active: &active, max: &max, delay: 20 * time.Millisecond}
	sessions := make([]*client.SessionInfo, 8)
	for i := range sessions {
		sessions[i] = &client.SessionInfo{SessionID: strconv.Itoa(i)}
	}

	EnrichSessionsParallel(context.Background(), sessions, []SessionEnricher{enricher})

	if max > 2 {
		t.Fatalf("max active enrichers = %d, want <= 2", max)
	}
	for _, session := range sessions {
		if got := session.PluginData["blocking"]; got != session.SessionID {
			t.Fatalf("session %s plugin data = %v, want session id", session.SessionID, got)
		}
	}
}

func TestEnrichSessionsParallelReturnsOnCanceledContext(t *testing.T) {
	t.Setenv("IT2_PLUGIN_CONCURRENCY", "1")

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	var calls int32
	enricher := SessionEnricherFunc(func(context.Context, *client.SessionInfo) (map[string]interface{}, error) {
		atomic.AddInt32(&calls, 1)
		return nil, nil
	})

	sessions := []*client.SessionInfo{{SessionID: "a"}, {SessionID: "b"}}
	EnrichSessionsParallel(ctx, sessions, []SessionEnricher{enricher})
	if calls != 0 {
		t.Fatalf("enricher calls = %d, want 0", calls)
	}
}

type SessionEnricherFunc func(context.Context, *client.SessionInfo) (map[string]interface{}, error)

func (f SessionEnricherFunc) Name() string { return "func" }

func (f SessionEnricherFunc) EnrichSession(ctx context.Context, session *client.SessionInfo) (map[string]interface{}, error) {
	return f(ctx, session)
}
