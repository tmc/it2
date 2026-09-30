package plugins

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestSafetyScript(t *testing.T) {
	script, err := filepath.Abs("scripts/it2-session-claude-is-safe-operation")
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		name, verdict string
		want          bool
	}{
		{"pending read", `{"has_modal":true,"safe_to_approve":true}`, true},
		{"idle footer", `{"has_modal":false,"safe_to_approve":false}`, false},
		{"unknown operation", `{"has_modal":true,"safe_to_approve":false}`, false},
		{"unreadable", "", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			fake := "#!/bin/sh\n[ \"$1 $2\" = 'session has-modal' ] || exit 2\nprintf '%s\\n' \"$IT2_TEST_VERDICT\"\n"
			if err := os.WriteFile(filepath.Join(dir, "it2"), []byte(fake), 0755); err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command("bash", script, "id")
			cmd.Dir = dir
			cmd.Env = append(os.Environ(), "IT2_TEST_VERDICT="+tt.verdict)
			output, err := cmd.Output()
			if (err == nil) != tt.want {
				t.Errorf("error = %v, want success %v", err, tt.want)
			}
			want := "unknown"
			if tt.want {
				want = "safe"
			}
			if got := strings.TrimSpace(string(output)); got != want {
				t.Errorf("output = %q, want %q", got, want)
			}
		})
	}
}
