package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCheckHierarchy(t *testing.T) {
	for _, state := range []string{"current", "stale", "missing"} {
		t.Run(state, func(t *testing.T) {
			dir := t.TempDir()
			name := filepath.Join(dir, "command-hierarchy.json")
			if state != "missing" {
				if err := generateHierarchyFile(createRootCommand(), dir, "json"); err != nil {
					t.Fatal(err)
				}
				if state == "stale" {
					// A valid JSON document that omits the command tree is stale.
					if err := os.WriteFile(name, []byte(`{"total_commands":0}`), 0644); err != nil {
						t.Fatal(err)
					}
				}
			}
			before, _ := os.ReadFile(name)
			err := run([]string{"--check-hierarchy", "--doc-path", dir})
			if (err == nil) != (state == "current") {
				t.Fatalf("check error = %v", err)
			}
			if state == "stale" && !strings.Contains(err.Error(), "make gen-docs") {
				t.Fatalf("no repair instruction: %v", err)
			}
			after, readErr := os.ReadFile(name)
			if !bytes.Equal(before, after) || (state == "missing" && !os.IsNotExist(readErr)) {
				t.Fatal("check modified or created the hierarchy")
			}
		})
	}
}

func TestCheckHierarchyRejectsGeneration(t *testing.T) {
	for _, flag := range []string{"--hierarchy", "--website", "--man-page"} {
		t.Run(flag, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "must-not-create")
			err := run([]string{"--check-hierarchy", flag, "--doc-path", dir})
			if err == nil || !strings.Contains(err.Error(), "cannot be combined") {
				t.Fatalf("check error = %v", err)
			}
			if _, err := os.Stat(dir); !os.IsNotExist(err) {
				t.Fatal("check created the output directory")
			}
		})
	}
}
