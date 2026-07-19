package variable

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/spf13/cobra"
	"github.com/tmc/it2/internal/client"
	"github.com/tmc/it2/internal/formatting"
)

func newGetCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "get <scope> <name> [<session-id>]",
		Short: "Get value of a variable",
		Long: `Get the value of a variable from a specific scope.

Scopes:
  app      - Application-wide variables
  session  - Session-specific variables (requires session-id)
  tab      - Tab-specific variables (requires tab-id)
  window   - Window-specific variables (requires window-id)`,
		Example: `  # Get app-level variable
  $ it2 variable get app user.my_var

  # Get session variable
  $ it2 variable get session user.session_var abc123

  # Get current session variable
  $ it2 variable get session user.status $ITERM_SESSION_ID

  # Get with JSON output
  $ it2 variable get --format json app user.config

  # Get tab variable
  $ it2 variable get tab user.tab_var tab-123

  # Get window variable
  $ it2 variable get window user.window_var window-123`,
		Args: cobra.RangeArgs(2, 3),
		RunE: runGetCommand,
	}

	cmd.Flags().StringP("format", "f", "text", "Output format (text, json, yaml)")

	return cmd
}

func runGetCommand(cmd *cobra.Command, args []string) error {
	ctx := context.Background()

	scope := args[0]
	varName := args[1]
	var identifier string

	if len(args) > 2 {
		identifier = args[2]
	}

	// Validate scope and identifier requirements
	if err := validateScopeAndIdentifier(scope, identifier); err != nil {
		return err
	}

	// Resolve identifier with environment variable fallback
	identifier = resolveIdentifier(scope, identifier)

	// Get formatter
	format, _ := cmd.Flags().GetString("format")
	formatter := formatting.New(format)

	// Get websocket URL
	wsURL, _ := cmd.Flags().GetString("url")

	// Create client and connect
	c := client.New(wsURL)
	defer c.Close()

	if err := c.Connect(ctx); err != nil {
		return fmt.Errorf("failed to connect: %w", err)
	}

	// Get the variable value
	value, err := c.GetVariableWithScope(ctx, scope, identifier, varName)
	if err != nil {
		return fmt.Errorf("failed to get variable: %w", err)
	}

	switch format {
	case "json", "yaml":
		// Decode the JSON envelope so structured values are emitted as their
		// real type rather than a doubly-encoded string.
		var decoded any
		if json.Unmarshal([]byte(value), &decoded) != nil {
			decoded = value
		}
		result := map[string]any{
			"name":  varName,
			"value": decoded,
			"scope": scope,
		}
		if identifier != "" {
			result["identifier"] = identifier
		}
		return formatter.FormatGeneric(result)
	default:
		// Unquote JSON strings so a value set as "hello" reads back as hello.
		fmt.Printf("%s = %s\n", varName, client.DecodeVariableValue(value))
		return nil
	}
}
