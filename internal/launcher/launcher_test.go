package launcher

import (
	"os"
	"path/filepath"
	"testing"
)

func TestInstalledIn(t *testing.T) {
	tests := []struct {
		name    string
		bundles []string
		want    bool
	}{
		{"canonical", []string{"iTerm.app"}, true},
		{"renamed with space", []string{"iTerm 2.app"}, true},
		{"versioned", []string{"iTerm2.app"}, true},
		{"alongside others", []string{"Safari.app", "iTerm 2.app"}, true},
		{"unrelated only", []string{"Safari.app", "Terminal.app"}, false},
		{"prefix but not a bundle", []string{"iTerm2-notes.txt"}, false},
		{"empty", nil, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			for _, b := range tt.bundles {
				if err := os.Mkdir(filepath.Join(dir, b), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			if got := installedIn([]string{dir}); got != tt.want {
				t.Errorf("installedIn(%v) = %v, want %v", tt.bundles, got, tt.want)
			}
		})
	}
}

func TestInstalledInSkipsUnreadableDirs(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "does-not-exist")
	found := t.TempDir()
	if err := os.Mkdir(filepath.Join(found, "iTerm.app"), 0o755); err != nil {
		t.Fatal(err)
	}
	if !installedIn([]string{missing, found}) {
		t.Error("installedIn stopped at an unreadable directory instead of continuing")
	}
	if installedIn([]string{missing}) {
		t.Error("installedIn reported an install from an unreadable directory")
	}
}
