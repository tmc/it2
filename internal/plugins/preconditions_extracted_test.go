package plugins

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/tmc/it2/internal/embedded"
)

func TestFindExtractedPrecondition(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	dir, err := embedded.GetPluginsDir()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		name  string
		mode  os.FileMode
		found bool
	}{
		{"extracted-ready", 0755, true},
		{"extracted-disabled", 0644, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(dir, "it2-session-"+tt.name)
			if err := os.WriteFile(path, []byte("#!/bin/sh\nexit 0\n"), tt.mode); err != nil {
				t.Fatal(err)
			}
			got := NewPreConditionManager().findExecutable(tt.name)
			if tt.found && got != path {
				t.Errorf("executable = %q, want %q", got, path)
			}
			if !tt.found && got != "" {
				t.Errorf("executable = %q, want none", got)
			}
		})
	}
}
