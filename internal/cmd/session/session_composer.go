package session

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"
	"github.com/tmc/it2/internal/cmdutil"
	"github.com/tmc/it2/internal/completion"
	"github.com/tmc/it2/internal/formatting"
	"github.com/tmc/it2/internal/sessionstate"
)

func newComposerCommand() *cobra.Command {
	return cmdutil.NewCommandFromTemplate(cmdutil.CommandTemplate{
		Use:            "composer [<session-id>]",
		Short:          "Read the visible agent input draft",
		Long:           "Read a Claude, Codex, or generic > composer. Returns an error when the screen has no recognized composer. Use --format json for harness, text, and empty fields.",
		Args:           cobra.RangeArgs(0, 1),
		RequiresClient: true,
		SupportsFormat: true,
		ValidArgsFunc:  completion.SessionIDCompletion,
		RunE: func(sc *cmdutil.StandardCommand, args []string) error {
			id := ""
			if len(args) != 0 {
				id = args[0]
			}
			ctx := sc.GetContext()
			c := sc.GetClient()
			id, err := c.ResolveSessionID(ctx, id)
			if err != nil {
				return fmt.Errorf("resolve session id: %w", err)
			}
			screen, err := c.GetScreenContentsWithStyles(ctx, id, false)
			if err != nil {
				return fmt.Errorf("read composer screen: %w", err)
			}
			var content strings.Builder
			for _, line := range screen.GetContents() {
				content.WriteString(formatting.ExpandLineText(line))
				content.WriteByte('\n')
			}
			composer, err := sessionstate.ParseComposer(content.String())
			if err != nil {
				return err
			}
			if format := sc.GetFlags().Format; format == "json" || format == "yaml" {
				return formatting.New(format).FormatGeneric(composer)
			}
			fmt.Fprintln(sc.GetCommand().OutOrStdout(), composer.Text)
			return nil
		},
	})
}
