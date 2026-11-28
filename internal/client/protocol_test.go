package client

import (
	"context"
	"net/http"
	"strings"
	"testing"
)

func TestParseProtocolVersion(t *testing.T) {
	tests := []struct {
		name  string
		value string
		want  ProtocolVersion
	}{
		{"current", "1.18", ProtocolVersion{1, 18}},
		{"older", "1.9", ProtocolVersion{1, 9}},
		{"absent", "", ProtocolVersion{}},
		{"no minor", "1", ProtocolVersion{}},
		{"not a number", "one.eighteen", ProtocolVersion{}},
		{"trailing junk", "1.18.2", ProtocolVersion{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := make(http.Header)
			if tt.value != "" {
				h.Set("X-iTerm2-Protocol-Version", tt.value)
			}
			if got := parseProtocolVersion(h); got != tt.want {
				t.Errorf("parseProtocolVersion(%q) = %v, want %v", tt.value, got, tt.want)
			}
		})
	}
}

func TestProtocolVersionAtLeast(t *testing.T) {
	tests := []struct {
		name string
		have ProtocolVersion
		want ProtocolVersion
		ok   bool
	}{
		{"equal", ProtocolVersion{1, 18}, ProtocolVersion{1, 18}, true},
		{"newer minor", ProtocolVersion{1, 18}, ProtocolVersion{1, 15}, true},
		{"older minor", ProtocolVersion{1, 15}, ProtocolVersion{1, 18}, false},
		// Minor versions are compared numerically, not lexically or as decimals:
		// 1.9 is older than 1.18.
		{"minor is not a decimal", ProtocolVersion{1, 9}, ProtocolVersion{1, 18}, false},
		{"newer major", ProtocolVersion{2, 0}, ProtocolVersion{1, 18}, true},
		{"older major", ProtocolVersion{0, 9}, ProtocolVersion{1, 0}, false},
		{"unknown is never enough", ProtocolVersion{}, ProtocolVersion{1, 15}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.have.AtLeast(tt.want); got != tt.ok {
				t.Errorf("%v.AtLeast(%v) = %v, want %v", tt.have, tt.want, got, tt.ok)
			}
		})
	}
}

func TestRequireFeature(t *testing.T) {
	tests := []struct {
		name    string
		have    ProtocolVersion
		wantErr bool
	}{
		{"new enough", ProtocolVersion{1, 18}, false},
		{"too old", ProtocolVersion{1, 16}, true},
		{"unknown", ProtocolVersion{}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := &Client{protocolVersion: tt.have}
			err := c.RequireFeature(FeatureScreenshot)
			if (err != nil) != tt.wantErr {
				t.Fatalf("RequireFeature() error = %v, wantErr %v", err, tt.wantErr)
			}
			if err == nil {
				return
			}
			// The message must name the feature and both versions, so the
			// user knows what to upgrade and how far.
			for _, want := range []string{"session screenshot", "1.17"} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("RequireFeature() error = %q, want it to mention %q", err, want)
				}
			}
		})
	}
}

func TestSessionNotePropertyGate(t *testing.T) {
	for _, version := range []ProtocolVersion{{}, {1, 19}, {1, 20}} {
		c := New("")
		c.protocolVersion = version
		_, getErr := c.GetSessionProperty(context.Background(), "session", "session_note")
		setErr := c.SetSessionProperty(context.Background(), "session", "session_note", `{"text":""}`)
		for _, err := range []error{getErr, setErr} {
			if err == nil {
				t.Fatal("unconnected property request succeeded")
			}
			if version.AtLeast(ProtocolVersion{1, 20}) {
				if !strings.Contains(err.Error(), "not connected") {
					t.Fatalf("supported gate: %v", err)
				}
			} else if !strings.Contains(err.Error(), "1.20") {
				t.Fatalf("unsupported gate: %v", err)
			}
		}
	}
}
