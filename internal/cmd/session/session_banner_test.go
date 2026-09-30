package session

import (
	"bytes"
	"testing"
)

func TestSessionBanner(t *testing.T) {
	for _, tt := range []struct{ name, value, want string }{
		{"default", "", "[it2:send-text src=source dst=destination]\n"},
		{"suppressed", "1", ""},
		{"nonempty switch", "true", ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("IT2_NO_BANNER", tt.value)
			var output bytes.Buffer
			writeSessionBanner(&output, "send-text", "source", "destination")
			if got := output.String(); got != tt.want {
				t.Errorf("banner = %q, want %q", got, tt.want)
			}
		})
	}
}
