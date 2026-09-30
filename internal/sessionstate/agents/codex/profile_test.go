package codex

import (
	"fmt"
	"testing"
)

func TestDetect(t *testing.T) {
	for _, tt := range []struct {
		content string
		want    bool
	}{
		{"OpenAI Codex", true}, {"› fix tests", true}, {"response\n› next", true}, {"Claude Code", false}, {"", false},
	} {
		if got := (Profile{}).Detect(tt.content); got != tt.want {
			t.Errorf("Detect(%q) = %v, want %v", tt.content, got, tt.want)
		}
	}
}

func ExampleProfile() {
	var profile Profile
	fmt.Println(profile.Name(), profile.DisplayName(), profile.Detect("OpenAI Codex"))
	// Output: codex Codex CLI true
}

func ExampleProfile_Name() {
	fmt.Println((Profile{}).Name())
	// Output: codex
}

func ExampleProfile_DisplayName() {
	fmt.Println((Profile{}).DisplayName())
	// Output: Codex CLI
}

func ExampleProfile_Detect() {
	fmt.Println((Profile{}).Detect("OpenAI Codex"))
	// Output: true
}

func ExampleProfile_Patterns() {
	fmt.Println((Profile{}).Patterns().Compile().ChoiceRegex.MatchString("› 1. Yes"))
	// Output: true
}
