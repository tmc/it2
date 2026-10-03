package sessionstate

import (
	"fmt"
	"testing"
)

func TestParseComposer(t *testing.T) {
	for _, tt := range []struct {
		name, screen, harness, text string
		fail                        bool
	}{
		{"claude draft", "❯ assign lane 51 to codex\n\n⏵⏵ accept edits", "claude", "assign lane 51 to codex", false},
		{"claude empty", "❯ \n────\n⏵⏵ accept edits", "claude", "", false},
		{"codex draft", "› fix tests\n\n? for shortcuts", "codex", "fix tests", false},
		{"codex empty", "›\n\n  ? for shortcuts", "codex", "", false},
		{"generic quote", "> hello", "", "", true},
		{"latest prompt", "❯ old\nresponse\n❯ new", "claude", "new", false},
		{"wrapped", "❯ first\n  second\n────", "claude", "first\nsecond", false},
		{"stale prompt", "›\n\nordinary shell output", "", "", true},
		{"quoted prompt", ">\n\nordinary shell output", "", "", true},
		{"busy after prompt", "›\n\nWorking (esc to interrupt)", "", "", true},
		{"busy before prompt", "Working (esc to interrupt)\n›", "", "", true},
		{"modal after prompt", "›\n\nDo you want to proceed?\n1. Yes", "", "", true},
		{"empty screen", "", "", "", true},
		{"no prompt", "Working…", "", "", true},
		{"option", "Do you want to proceed?\n❯ 1. Yes\n  2. No", "", "", true},
		{"codex option", "› 1. Yes", "", "", true},
		{"nested quote", ">> quoted", "", "", true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ParseComposer(tt.screen)
			if (err != nil) != tt.fail {
				t.Fatalf("error = %v, want failure %v", err, tt.fail)
			}
			if tt.fail {
				return
			}
			want := Composer{Harness: tt.harness, Text: tt.text, Empty: tt.text == ""}
			if got != want {
				t.Errorf("composer = %#v, want %#v", got, want)
			}
			partial := GetPartialText(tt.screen)
			if tt.text == "" {
				if partial != nil {
					t.Errorf("partial = %q, want nil", *partial)
				}
			} else if partial == nil || *partial != tt.text {
				t.Errorf("partial = %v, want %q", partial, tt.text)
			}
			if got := isAtPrompt(tt.screen); got != want.Empty {
				t.Errorf("at prompt = %v, want %v", got, want.Empty)
			}
		})
	}
}

func ExampleParseComposer() {
	composer, err := ParseComposer("❯ fix tests\n\n⏵⏵ accept edits")
	if err != nil {
		fmt.Println(err)
		return
	}
	fmt.Println(composer.Harness, composer.Text, composer.Empty)
	// Output: claude fix tests false
}

func ExampleComposer() {
	composer := Composer{Harness: "codex", Empty: true}
	fmt.Println(composer.Harness, composer.Empty)
	// Output: codex true
}
