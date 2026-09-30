package plugins

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestPartialInputScript(t *testing.T) {
	script, err := filepath.Abs("scripts/it2-session-has-no-partial-input")
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		name, output string
		status       int
		want         bool
	}{
		{"empty", `{"empty": true}`, 0, true},
		{"draft", `{"empty": false}`, 0, false},
		{"unreadable", "", 1, false},
		{"empty response", "", 0, false},
		{"malformed response", "not json", 0, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			fake := "#!/bin/sh\n[ \"$1 $2\" = 'session composer' ] || exit 2\nprintf '%s\\n' \"$IT2_TEST_COMPOSER\"\nexit \"$IT2_TEST_STATUS\"\n"
			if err := os.WriteFile(filepath.Join(dir, "it2"), []byte(fake), 0755); err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command("bash", script, "test-session")
			cmd.Dir = dir
			cmd.Env = append(os.Environ(), "IT2_TEST_COMPOSER="+tt.output, "IT2_TEST_STATUS="+string(rune('0'+tt.status)))
			output, err := cmd.Output()
			if (err == nil) != tt.want {
				t.Errorf("error = %v, want success %v", err, tt.want)
			}
			want := "false"
			if tt.want {
				want = "true"
			}
			if got := strings.TrimSpace(string(output)); got != want {
				t.Errorf("output = %q, want %q", got, want)
			}
		})
	}
}
