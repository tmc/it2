package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCheckMarketplaceReferences(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, root, ".claude-plugin/marketplace.json", `{
		"plugins": [{"name": "core"}, {"name": "automation"}]
	}`)
	writeTestFile(t, root, "docs/CLAUDE_CODE_INTEGRATION.md", `
/plugin install core@it2
/plugin install automation@it2
`)

	if errs := checkMarketplaceReferences(root); len(errs) != 0 {
		t.Fatalf("checkMarketplaceReferences: %v", errs)
	}

	writeTestFile(t, root, "docs/CLAUDE_CODE_INTEGRATION.md", `
/plugin install core@it2
/plugin install missing@it2
`)
	if errs := checkMarketplaceReferences(root); len(errs) != 2 {
		t.Fatalf("checkMarketplaceReferences returned %d errors, want 2: %v", len(errs), errs)
	}
}

func TestCheckDocumentedLocations(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, root, "internal/embedded/plugins/example", "")
	writeTestFile(t, root, "docs/CLAUDE_PLUGINS_REFERENCE.md", `
**Location**: `+"`internal/embedded/plugins/example`"+`
`)

	if errs := checkDocumentedLocations(root); len(errs) != 0 {
		t.Fatalf("checkDocumentedLocations: %v", errs)
	}

	writeTestFile(t, root, "docs/CLAUDE_PLUGINS_REFERENCE.md", `
**Location**: `+"`internal/embedded/plugins/missing`"+`
`)
	if errs := checkDocumentedLocations(root); len(errs) != 1 {
		t.Fatalf("checkDocumentedLocations returned %d errors, want 1: %v", len(errs), errs)
	}
}

func writeTestFile(t *testing.T, root, name, content string) {
	t.Helper()
	name = filepath.Join(root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}
