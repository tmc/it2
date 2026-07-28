// Command docs-check verifies the generated documentation site.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var (
	markdownLink       = regexp.MustCompile(`!?\[[^]]*\]\(([^)]+)\)`)
	htmlLink           = regexp.MustCompile(`href="([^"]+)"`)
	marketplaceInstall = regexp.MustCompile(`/plugin install ([a-z0-9-]+)@it2`)
	documentedLocation = regexp.MustCompile(`(?m)^\*\*Location\*\*: ` + "`" + `([^` + "`" + `]+)` + "`" + `$`)
)

type commandHierarchy struct {
	CLI commandInfo `json:"cli"`
}

type commandInfo struct {
	Path        string        `json:"path"`
	Subcommands []commandInfo `json:"subcommands"`
}

type marketplace struct {
	Plugins []struct {
		Name string `json:"name"`
	} `json:"plugins"`
}

func main() {
	if err := run("."); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(root string) error {
	var errs []error
	errs = append(errs, checkMarkdownLinks(root)...)
	errs = append(errs, checkMarketplaceReferences(root)...)
	errs = append(errs, checkDocumentedLocations(root)...)
	errs = append(errs, checkHTMLLinks(filepath.Join(root, "docs"))...)
	errs = append(errs, checkGeneratedPages(filepath.Join(root, "docs"))...)
	return errors.Join(errs...)
}

func checkMarketplaceReferences(root string) []error {
	data, err := os.ReadFile(filepath.Join(root, ".claude-plugin", "marketplace.json"))
	if err != nil {
		return []error{err}
	}
	var manifest marketplace
	if err := json.Unmarshal(data, &manifest); err != nil {
		return []error{err}
	}

	document, err := os.ReadFile(filepath.Join(root, "docs", "CLAUDE_CODE_INTEGRATION.md"))
	if err != nil {
		return []error{err}
	}
	documented := make(map[string]bool)
	for _, match := range marketplaceInstall.FindAllSubmatch(document, -1) {
		documented[string(match[1])] = true
	}

	var errs []error
	for _, plugin := range manifest.Plugins {
		if !documented[plugin.Name] {
			errs = append(errs, fmt.Errorf("docs/CLAUDE_CODE_INTEGRATION.md: marketplace plugin %q has no install example", plugin.Name))
		}
		delete(documented, plugin.Name)
	}
	for name := range documented {
		errs = append(errs, fmt.Errorf("docs/CLAUDE_CODE_INTEGRATION.md: unknown marketplace plugin %q", name))
	}
	return errs
}

func checkDocumentedLocations(root string) []error {
	name := filepath.Join(root, "docs", "CLAUDE_PLUGINS_REFERENCE.md")
	data, err := os.ReadFile(name)
	if err != nil {
		return []error{err}
	}

	var errs []error
	for _, match := range documentedLocation.FindAllSubmatch(data, -1) {
		target := filepath.Join(root, filepath.FromSlash(string(match[1])))
		if _, err := os.Stat(target); err != nil {
			errs = append(errs, fmt.Errorf("%s: documented location %q does not exist", name, string(match[1])))
		}
	}
	return errs
}

func checkMarkdownLinks(root string) []error {
	files, err := filepath.Glob(filepath.Join(root, "docs", "*.md"))
	if err != nil {
		return []error{err}
	}
	files = append(files, filepath.Join(root, "README.md"))

	var errs []error
	for _, name := range files {
		data, err := os.ReadFile(name)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		for _, match := range markdownLink.FindAllSubmatch(data, -1) {
			target := string(match[1])
			if skipLink(target) {
				continue
			}
			target = strings.SplitN(target, "#", 2)[0]
			target = filepath.Join(filepath.Dir(name), filepath.FromSlash(target))
			if _, err := os.Stat(target); err != nil {
				errs = append(errs, fmt.Errorf("%s: broken link %q", name, string(match[1])))
			}
		}
	}
	return errs
}

func checkHTMLLinks(dir string) []error {
	files, err := filepath.Glob(filepath.Join(dir, "*.html"))
	if err != nil {
		return []error{err}
	}

	var errs []error
	for _, name := range files {
		data, err := os.ReadFile(name)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		for _, match := range htmlLink.FindAllSubmatch(data, -1) {
			target := string(match[1])
			if skipLink(target) || strings.HasPrefix(target, "/") {
				continue
			}
			parts := strings.FieldsFunc(target, func(r rune) bool {
				return r == '#' || r == '?'
			})
			if len(parts) == 0 {
				continue
			}
			target = parts[0]
			target = filepath.Join(filepath.Dir(name), filepath.FromSlash(target))
			if _, err := os.Stat(target); err != nil {
				errs = append(errs, fmt.Errorf("%s: broken link %q", name, string(match[1])))
			}
		}
	}
	return errs
}

func checkGeneratedPages(dir string) []error {
	data, err := os.ReadFile(filepath.Join(dir, "command-hierarchy.json"))
	if err != nil {
		return []error{err}
	}
	var hierarchy commandHierarchy
	if err := json.Unmarshal(data, &hierarchy); err != nil {
		return []error{err}
	}

	var errs []error
	var walk func(commandInfo)
	walk = func(cmd commandInfo) {
		name := strings.ReplaceAll(cmd.Path, " ", "_") + ".html"
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			errs = append(errs, fmt.Errorf("missing generated page %s", name))
		}
		for _, child := range cmd.Subcommands {
			walk(child)
		}
	}
	walk(hierarchy.CLI)
	return errs
}

func skipLink(target string) bool {
	if target == "" || strings.HasPrefix(target, "#") {
		return true
	}
	for _, prefix := range []string{"http://", "https://", "mailto:", "javascript:"} {
		if strings.HasPrefix(target, prefix) {
			return true
		}
	}
	return false
}
