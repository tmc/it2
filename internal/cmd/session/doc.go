// Package session provides commands for iTerm2 session management.
//
// Sessions in iTerm2 represent individual terminal instances within tabs.
// This package provides commands to:
//
//   - list: List all active sessions with details
//   - create: Create new sessions in existing or new tabs
//   - close: Terminate sessions gracefully
//   - activate: Switch focus to specific sessions
//   - restart: Restart terminated sessions
//   - split: Split sessions into multiple panes
//
// Session operations work with session IDs that uniquely identify each
// terminal instance. These IDs can be obtained from the list command
// and are used as arguments for most session operations.
//
// A pane's own id comes from $ITERM_SESSION_ID, which is "wNtNpN:<uuid>";
// the position prefix goes stale when a pane moves, so only the uuid is an
// identity. TERM_SESSION_ID is not a substitute: it is inherited by children
// and shared across unrelated processes, so using it collapses many sessions
// into one pane. A process with no pane at all, such as a daemon-hosted or
// headless one, correctly has neither.
//
// Anywhere a session id is accepted, an @alias bound with "session alias"
// resolves at use time, which survives the pane moving.
// The list command omits buried sessions by default; use --include-buried to show them.
//
// Examples:
//
//	it2 session list
//	it2 session create --profile "Development"
//	it2 session split w0t0p0s0 --direction horizontal
//	it2 session close w0t0p0s0
package session
