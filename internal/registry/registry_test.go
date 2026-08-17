package registry

import (
	"strings"
	"testing"
	"time"
)

func TestAliasRoundTrip(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	if _, ok, err := LookupAlias("reviewer"); err != nil || ok {
		t.Fatalf("LookupAlias on an empty registry = %v, %v", ok, err)
	}

	if _, err := SetAlias("reviewer", "AAAA1111-2222-3333-4444-555555555555", "review pane"); err != nil {
		t.Fatalf("SetAlias: %v", err)
	}

	alias, ok, err := LookupAlias("@reviewer")
	if err != nil || !ok {
		t.Fatalf("LookupAlias = %v, %v", ok, err)
	}
	if alias.SessionID != "AAAA1111-2222-3333-4444-555555555555" {
		t.Errorf("SessionID = %s", alias.SessionID)
	}
	if alias.Name != "reviewer" || alias.Note != "review pane" {
		t.Errorf("alias = %+v", alias)
	}
	if alias.UpdatedAt.IsZero() {
		t.Error("UpdatedAt not set")
	}
}

func TestSetAliasRebinds(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	if _, err := SetAlias("reviewer", "OLD", ""); err != nil {
		t.Fatalf("SetAlias: %v", err)
	}
	if _, err := SetAlias("reviewer", "NEW", ""); err != nil {
		t.Fatalf("SetAlias: %v", err)
	}

	alias, _, err := LookupAlias("reviewer")
	if err != nil {
		t.Fatalf("LookupAlias: %v", err)
	}
	if alias.SessionID != "NEW" {
		t.Errorf("SessionID = %s, want NEW", alias.SessionID)
	}
	aliases, err := Aliases()
	if err != nil {
		t.Fatalf("Aliases: %v", err)
	}
	if len(aliases) != 1 {
		t.Errorf("got %d aliases, want 1", len(aliases))
	}
}

func TestAliasesSorted(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	for _, name := range []string{"zeta", "alpha", "mid"} {
		if _, err := SetAlias(name, "SID-"+name, ""); err != nil {
			t.Fatalf("SetAlias %s: %v", name, err)
		}
	}

	aliases, err := Aliases()
	if err != nil {
		t.Fatalf("Aliases: %v", err)
	}
	var names []string
	for _, a := range aliases {
		names = append(names, a.Name)
	}
	if got := strings.Join(names, ","); got != "alpha,mid,zeta" {
		t.Errorf("Aliases order = %s", got)
	}
}

func TestRemoveAlias(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	if _, err := SetAlias("reviewer", "SID", ""); err != nil {
		t.Fatalf("SetAlias: %v", err)
	}
	if err := RemoveAlias("@reviewer"); err != nil {
		t.Fatalf("RemoveAlias: %v", err)
	}
	if _, ok, _ := LookupAlias("reviewer"); ok {
		t.Error("alias still present after removal")
	}
	if err := RemoveAlias("reviewer"); err == nil {
		t.Error("removing a missing alias should be an error")
	}
}

func TestSetAliasRejectsBadNames(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	for _, name := range []string{"", "has space", "has/slash"} {
		if _, err := SetAlias(name, "SID", ""); err == nil {
			t.Errorf("SetAlias(%q) succeeded, want an error", name)
		}
	}
	if _, err := SetAlias("ok", "", ""); err == nil {
		t.Error("SetAlias with no session id succeeded, want an error")
	}
}

func TestIsAlias(t *testing.T) {
	tests := []struct {
		in   string
		want bool
	}{
		{"@reviewer", true},
		{"reviewer", false},
		{"@", false},
		{"", false},
	}
	for _, tt := range tests {
		if got := IsAlias(tt.in); got != tt.want {
			t.Errorf("IsAlias(%q) = %v, want %v", tt.in, got, tt.want)
		}
	}
}

func TestTombstoneRoundTrip(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	got, err := LoadTombstone("SID")
	if err != nil || got != nil {
		t.Fatalf("LoadTombstone on a clean session = %v, %v", got, err)
	}

	if err := SaveTombstone(&Tombstone{SessionID: "SID", MovedTo: "OTHER", Reason: "relaunched"}); err != nil {
		t.Fatalf("SaveTombstone: %v", err)
	}

	got, err = LoadTombstone("SID")
	if err != nil {
		t.Fatalf("LoadTombstone: %v", err)
	}
	if got == nil || got.MovedTo != "OTHER" || got.Reason != "relaunched" {
		t.Fatalf("tombstone = %+v", got)
	}
	if got.MarkedAt.IsZero() || time.Since(got.MarkedAt) > time.Minute {
		t.Errorf("MarkedAt = %v", got.MarkedAt)
	}
	if !strings.Contains(got.Forwarding(), "moved to") {
		t.Errorf("Forwarding = %q, want a forwarding address", got.Forwarding())
	}

	removed, err := ClearTombstone("SID")
	if err != nil || !removed {
		t.Fatalf("ClearTombstone = %v, %v", removed, err)
	}
	if removed, err := ClearTombstone("SID"); err != nil || removed {
		t.Errorf("second ClearTombstone = %v, %v, want false with no error", removed, err)
	}
}

func TestTombstonesLists(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	if tombstones, err := Tombstones(); err != nil || len(tombstones) != 0 {
		t.Fatalf("Tombstones on an empty tree = %v, %v", tombstones, err)
	}

	for _, sid := range []string{"BBB", "AAA"} {
		if err := SaveTombstone(&Tombstone{SessionID: sid}); err != nil {
			t.Fatalf("SaveTombstone %s: %v", sid, err)
		}
	}

	tombstones, err := Tombstones()
	if err != nil {
		t.Fatalf("Tombstones: %v", err)
	}
	if len(tombstones) != 2 || tombstones[0].SessionID != "AAA" {
		t.Errorf("Tombstones = %+v, want AAA then BBB", tombstones)
	}
}

func TestSaveTombstoneRequiresSessionID(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	if err := SaveTombstone(&Tombstone{}); err == nil {
		t.Fatal("expected an error for a tombstone with no session id")
	}
}
