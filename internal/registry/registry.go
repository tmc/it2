// Package registry stores durable, local facts about sessions that iTerm2
// itself does not keep: names that outlive a pane, and markers for panes whose
// occupant has gone.
//
// A pane id is a location, not an identity. A conversation holds one for a
// while and then moves; when a session dies iTerm2 restores its id as a shell,
// so a stale pane and a healthy idle pane look alike. An alias resolved at use
// time survives the move, and a tombstone makes the failure say where the
// occupant went instead of typing into a bash prompt.
//
// State lives under ~/.it2: aliases in aliases.json, one tombstone per session
// in sessions/<session-id>/tombstone.json.
package registry

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// AliasPrefix marks an alias where a session id is expected.
const AliasPrefix = "@"

// An Alias is a name bound to a session.
type Alias struct {
	Name      string    `json:"name"`
	SessionID string    `json:"session_id"`
	Note      string    `json:"note,omitempty"`
	UpdatedAt time.Time `json:"updated_at"`
}

// A Tombstone marks a session whose occupant has gone, optionally forwarding
// to wherever it went.
type Tombstone struct {
	SessionID string    `json:"session_id"`
	MovedTo   string    `json:"moved_to,omitempty"`
	Reason    string    `json:"reason,omitempty"`
	MarkedAt  time.Time `json:"marked_at"`
}

// Forwarding renders a tombstone as a one-line explanation for an error.
func (t *Tombstone) Forwarding() string {
	var b strings.Builder
	fmt.Fprintf(&b, "session %s was marked stale at %s", short(t.SessionID), t.MarkedAt.Format(time.RFC3339))
	if t.Reason != "" {
		fmt.Fprintf(&b, " (%s)", t.Reason)
	}
	if t.MovedTo != "" {
		fmt.Fprintf(&b, "; it moved to %s", short(t.MovedTo))
	}
	return b.String()
}

func short(sessionID string) string {
	if len(sessionID) > 8 {
		return sessionID[:8]
	}
	return sessionID
}

// An Origin records where a session was before it was moved, so the move can
// be undone. Tab and window ids are recorded for context, but the neighbour is
// what an undo actually aims at: ids are recycled and renumbered, while a pane
// that shared the tab is a live anchor.
type Origin struct {
	SessionID    string    `json:"session_id"`
	WindowID     string    `json:"window_id,omitempty"`
	WindowNumber int32     `json:"window_number,omitempty"`
	TabID        string    `json:"tab_id,omitempty"`
	NeighborID   string    `json:"neighbor_id,omitempty"`
	Vertical     bool      `json:"vertical,omitempty"`
	Before       bool      `json:"before,omitempty"`
	MovedAt      time.Time `json:"moved_at"`
}

// Describe renders an origin for a human.
func (o *Origin) Describe() string {
	var b strings.Builder
	fmt.Fprintf(&b, "window %d", o.WindowNumber)
	if o.TabID != "" {
		fmt.Fprintf(&b, ", tab %s", o.TabID)
	}
	if o.NeighborID != "" {
		fmt.Fprintf(&b, ", next to %s", short(o.NeighborID))
	}
	return b.String()
}

func originPath(sessionID string) (string, error) {
	dir, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "sessions", sessionID, "move-origin.json"), nil
}

// LoadOrigin returns where a session was before its last recorded move, or nil
// if no move was recorded.
func LoadOrigin(sessionID string) (*Origin, error) {
	path, err := originPath(sessionID)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}

	var o Origin
	if err := json.Unmarshal(data, &o); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	if o.SessionID == "" {
		o.SessionID = sessionID
	}
	return &o, nil
}

// SaveOrigin records where a session was before a move.
func SaveOrigin(o *Origin) error {
	if o.SessionID == "" {
		return fmt.Errorf("origin has no session id")
	}
	if o.MovedAt.IsZero() {
		o.MovedAt = time.Now()
	}
	path, err := originPath(o.SessionID)
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(o, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal origin: %w", err)
	}
	return writeFile(path, append(data, '\n'))
}

// ClearOrigin forgets a recorded move.
func ClearOrigin(sessionID string) (bool, error) {
	path, err := originPath(sessionID)
	if err != nil {
		return false, err
	}
	err = os.Remove(path)
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("remove %s: %w", path, err)
	}
	return true, nil
}

// Dir returns the it2 state directory, creating nothing.
func Dir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("get home directory: %w", err)
	}
	return filepath.Join(home, ".it2"), nil
}

func aliasPath() (string, error) {
	dir, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "aliases.json"), nil
}

func tombstonePath(sessionID string) (string, error) {
	dir, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "sessions", sessionID, "tombstone.json"), nil
}

// IsAlias reports whether a session argument names an alias rather than an id.
func IsAlias(s string) bool {
	return strings.HasPrefix(s, AliasPrefix) && len(s) > len(AliasPrefix)
}

// TrimAlias removes the alias prefix.
func TrimAlias(s string) string {
	return strings.TrimPrefix(s, AliasPrefix)
}

// Aliases returns every alias, sorted by name.
func Aliases() ([]Alias, error) {
	byName, err := loadAliases()
	if err != nil {
		return nil, err
	}
	aliases := make([]Alias, 0, len(byName))
	for _, a := range byName {
		aliases = append(aliases, a)
	}
	slices.SortFunc(aliases, func(a, b Alias) int { return strings.Compare(a.Name, b.Name) })
	return aliases, nil
}

// LookupAlias returns the alias with the given name. The name may carry the
// alias prefix.
func LookupAlias(name string) (Alias, bool, error) {
	byName, err := loadAliases()
	if err != nil {
		return Alias{}, false, err
	}
	a, ok := byName[TrimAlias(name)]
	return a, ok, nil
}

// SetAlias binds a name to a session, replacing any previous binding.
func SetAlias(name, sessionID, note string) (Alias, error) {
	name = TrimAlias(name)
	if err := validAliasName(name); err != nil {
		return Alias{}, err
	}
	if sessionID == "" {
		return Alias{}, fmt.Errorf("no session id given for alias %q", name)
	}

	byName, err := loadAliases()
	if err != nil {
		return Alias{}, err
	}
	alias := Alias{Name: name, SessionID: sessionID, Note: note, UpdatedAt: time.Now()}
	byName[name] = alias
	if err := saveAliases(byName); err != nil {
		return Alias{}, err
	}
	return alias, nil
}

// RemoveAlias deletes a binding.
func RemoveAlias(name string) error {
	name = TrimAlias(name)
	byName, err := loadAliases()
	if err != nil {
		return err
	}
	if _, ok := byName[name]; !ok {
		return fmt.Errorf("no alias named %q", name)
	}
	delete(byName, name)
	return saveAliases(byName)
}

// validAliasName rejects names that would be ambiguous with a session id or
// awkward on a command line.
func validAliasName(name string) error {
	if name == "" {
		return fmt.Errorf("alias name is empty")
	}
	if strings.ContainsAny(name, " \t\n/\\") {
		return fmt.Errorf("alias name %q contains whitespace or a path separator", name)
	}
	return nil
}

func loadAliases() (map[string]Alias, error) {
	path, err := aliasPath()
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return map[string]Alias{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}

	byName := map[string]Alias{}
	if err := json.Unmarshal(data, &byName); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	// Tolerate a file written with the name only in the key.
	for name, a := range byName {
		if a.Name == "" {
			a.Name = name
			byName[name] = a
		}
	}
	return byName, nil
}

func saveAliases(byName map[string]Alias) error {
	path, err := aliasPath()
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(byName, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal aliases: %w", err)
	}
	return writeFile(path, append(data, '\n'))
}

// LoadTombstone returns the tombstone for a session, or nil if it has none.
func LoadTombstone(sessionID string) (*Tombstone, error) {
	path, err := tombstonePath(sessionID)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}

	var t Tombstone
	if err := json.Unmarshal(data, &t); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	if t.SessionID == "" {
		t.SessionID = sessionID
	}
	return &t, nil
}

// SaveTombstone marks a session stale.
func SaveTombstone(t *Tombstone) error {
	if t.SessionID == "" {
		return fmt.Errorf("tombstone has no session id")
	}
	if t.MarkedAt.IsZero() {
		t.MarkedAt = time.Now()
	}
	path, err := tombstonePath(t.SessionID)
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(t, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal tombstone: %w", err)
	}
	return writeFile(path, append(data, '\n'))
}

// ClearTombstone removes a session's stale marker. Removing a marker that is
// not there is not an error, so callers can clear unconditionally.
func ClearTombstone(sessionID string) (bool, error) {
	path, err := tombstonePath(sessionID)
	if err != nil {
		return false, err
	}
	err = os.Remove(path)
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("remove %s: %w", path, err)
	}
	return true, nil
}

// Tombstones returns every stale marker on disk, sorted by session id.
func Tombstones() ([]Tombstone, error) {
	dir, err := Dir()
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(filepath.Join(dir, "sessions"))
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read sessions directory: %w", err)
	}

	var tombstones []Tombstone
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		t, err := LoadTombstone(entry.Name())
		if err != nil || t == nil {
			continue // an unreadable marker is not worth failing the listing
		}
		tombstones = append(tombstones, *t)
	}
	slices.SortFunc(tombstones, func(a, b Tombstone) int { return strings.Compare(a.SessionID, b.SessionID) })
	return tombstones, nil
}

// writeFile writes data, creating the parent directory.
func writeFile(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("create directory for %s: %w", path, err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	return nil
}
