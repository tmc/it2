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
	markdownLink = regexp.MustCompile(`!?\[[^]]*\]\(([^)]+)\)`)
	htmlLink     = regexp.MustCompile(`href="([^"]+)"`)
)

type commandHierarchy struct {
	CLI commandInfo `json:"cli"`
}

type commandInfo struct {
	Path        string        `json:"path"`
	Subcommands []commandInfo `json:"subcommands"`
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
	errs = append(errs, checkHTMLLinks(filepath.Join(root, "docs"))...)
	errs = append(errs, checkGeneratedPages(filepath.Join(root, "docs"))...)
	return errors.Join(errs...)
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
