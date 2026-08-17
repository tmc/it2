// Package sessionvars reads session variables across many sessions at once.
//
// The iTerm2 API answers variable queries one session at a time, so asking
// "which pane carries user.agent_session=<id>" costs one call per pane. That
// is why a variable stamped on a pane has been, in practice, write-only: the
// direction restoration needs to read it in is the expensive one. Fetching
// concurrently makes the reverse lookup affordable without pretending the API
// offers a bulk query.
package sessionvars

import (
	"context"
	"encoding/json"
	"strings"
	"sync"

	"github.com/tmc/it2/internal/client"
)

// DefaultConcurrency bounds in-flight variable requests. The API multiplexes
// over one connection, so this trades a little memory for a large drop in wall
// clock without flooding iTerm2.
const DefaultConcurrency = 16

// Fetch returns the named variables for each session, keyed by session id then
// variable name. Sessions that answer with nothing are present with an empty
// map, so a caller can tell "asked and empty" from "not asked".
//
// A per-session error is not fatal: a pane can die between the listing and the
// query, and one dead pane should not fail a survey of four hundred.
func Fetch(ctx context.Context, c *client.Client, sessionIDs, names []string, concurrency int) map[string]map[string]string {
	if concurrency <= 0 {
		concurrency = DefaultConcurrency
	}

	var (
		mu     sync.Mutex
		result = make(map[string]map[string]string, len(sessionIDs))
		wg     sync.WaitGroup
		sem    = make(chan struct{}, concurrency)
	)

	for _, sessionID := range sessionIDs {
		wg.Add(1)
		go func(sessionID string) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				return
			}

			values := fetchOne(ctx, c, sessionID, names)

			mu.Lock()
			result[sessionID] = values
			mu.Unlock()
		}(sessionID)
	}

	wg.Wait()
	return result
}

// fetchOne reads one session's variables, listing them all when no names are
// given.
func fetchOne(ctx context.Context, c *client.Client, sessionID string, names []string) map[string]string {
	var (
		values map[string]string
		err    error
	)
	if len(names) == 0 {
		values, err = c.ListVariableMapWithScope(ctx, "session", sessionID)
	} else {
		values, err = c.GetMultipleVariablesWithScope(ctx, "session", sessionID, names)
	}
	if err != nil {
		return map[string]string{}
	}

	decoded := make(map[string]string, len(values))
	for name, raw := range values {
		if value, ok := Decode(raw); ok {
			decoded[name] = value
		}
	}
	return decoded
}

// Decode turns the JSON the variable API returns into the value a user would
// recognize, reporting whether the variable is set at all.
//
// The API speaks JSON in both directions: a string variable comes back quoted,
// and an unset one comes back as the four characters "null" rather than as an
// empty value. Comparing against the raw form makes every unset variable look
// set, which is the difference between finding one pane and finding all of
// them.
func Decode(raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "null" {
		return "", false
	}

	var value any
	if err := json.Unmarshal([]byte(raw), &value); err != nil {
		return raw, true // not JSON: take it at face value
	}
	switch v := value.(type) {
	case nil:
		return "", false
	case string:
		return v, true
	default:
		return raw, true // numbers, objects and arrays keep their JSON form
	}
}
