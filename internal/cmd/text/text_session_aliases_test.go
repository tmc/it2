package text

import (
	"testing"

	"github.com/spf13/cobra"
)

func TestSessionAliases(t *testing.T) {
	tests := []struct {
		name       string
		newCommand func() *cobra.Command
		flags      []string
	}{
		{
			name:       "get-buffer",
			newCommand: newGetBufferAliasCommand,
			flags:      []string{"lines", "last", "color"},
		},
		{
			name:       "get-screen",
			newCommand: newGetScreenAliasCommand,
			flags:      []string{"color", "escaped"},
		},
		{
			name:       "send",
			newCommand: newSendAliasCommand,
			flags:      []string{"skip-confirm"},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			cmd := test.newCommand()
			if cmd.Name() != test.name {
				t.Fatalf("Name() = %q, want %q", cmd.Name(), test.name)
			}
			if cmd.Deprecated == "" {
				t.Fatal("command is not deprecated")
			}
			if cmd.RunE == nil {
				t.Fatal("command does not forward to an implementation")
			}
			for _, name := range test.flags {
				if cmd.Flags().Lookup(name) == nil {
					t.Errorf("flag --%s is missing", name)
				}
			}
		})
	}
}
