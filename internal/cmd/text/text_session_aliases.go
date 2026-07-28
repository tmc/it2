package text

import (
	"github.com/spf13/cobra"
	"github.com/tmc/it2/internal/cmd/session"
)

func newGetBufferAliasCommand() *cobra.Command {
	cmd := session.NewGetBufferCommand()
	cmd.Short = "Get buffer contents (moved to 'session get-buffer')"
	cmd.Long = "This command has moved to 'session get-buffer'. Please use 'it2 session get-buffer' instead."
	cmd.Deprecated = "use 'it2 session get-buffer' instead"
	return cmd
}

func newGetScreenAliasCommand() *cobra.Command {
	cmd := session.NewGetScreenCommand()
	cmd.Short = "Get screen contents (moved to 'session get-screen')"
	cmd.Long = "This command has moved to 'session get-screen'. Please use 'it2 session get-screen' instead."
	cmd.Deprecated = "use 'it2 session get-screen' instead"
	return cmd
}

func newSendAliasCommand() *cobra.Command {
	cmd := session.NewSendTextCommand()
	cmd.Use = "send <session-id> <text>"
	cmd.Short = "Send text (moved to 'session send-text')"
	cmd.Long = "This command has moved to 'session send-text'. Please use 'it2 session send-text --skip-confirm' instead."
	cmd.Deprecated = "use 'it2 session send-text --skip-confirm' instead"

	runE := cmd.RunE
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		if err := cmd.Flags().Set("skip-confirm", "true"); err != nil {
			return err
		}
		return runE(cmd, args)
	}
	return cmd
}
