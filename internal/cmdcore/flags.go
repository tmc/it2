package cmdcore

import (
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"
)

// GetFlags extracts common flags from a command, falling back to parent/root flags.
// Returns: wsURL, timeout, format
func GetFlags(cmd *cobra.Command) (wsURL string, timeout time.Duration, format string) {
	wsURL, _ = cmd.Flags().GetString("url")
	timeout, _ = cmd.Flags().GetDuration("timeout")
	format, _ = cmd.Flags().GetString("format")

	// Use parent command flags if not set
	if wsURL == "" {
		if parent := cmd.Parent(); parent != nil {
			if root := parent.Root(); root != nil {
				wsURL = root.PersistentFlags().Lookup("url").Value.String()
			}
		}
	}
	if timeout == 0 {
		if parent := cmd.Parent(); parent != nil {
			if root := parent.Root(); root != nil {
				timeout, _ = root.PersistentFlags().GetDuration("timeout")
			}
		}
	}
	if format == "" {
		if parent := cmd.Parent(); parent != nil {
			if root := parent.Root(); root != nil {
				if flag := root.PersistentFlags().Lookup("format"); flag != nil {
					format = flag.Value.String()
				}
			}
		}
	}

	// Set defaults if still empty
	if wsURL == "" {
		wsURL = os.Getenv("ITERM2_URL")
	}
	if wsURL == "" {
		wsURL = "ws://localhost:1912"
	}
	if timeout == 0 {
		timeout = 60 * time.Second
	}
	if format == "" {
		format = "table"
	}

	return wsURL, timeout, format
}

// GetURL extracts the WebSocket URL from a command's flags.
// Falls back to ITERM2_URL env var, then ws://localhost:1912.
func GetURL(cmd *cobra.Command) string {
	wsURL, _, _ := GetFlags(cmd)
	return wsURL
}

// GetTimeout extracts the request timeout from a command's flags.
// Falls back to the root command's persistent flag, then 60s.
func GetTimeout(cmd *cobra.Command) time.Duration {
	_, timeout, _ := GetFlags(cmd)
	return timeout
}

// GetExtendedFlags extracts common flags plus column/sort options from a command.
// Returns: wsURL, timeout, format, columns, sortBy, sortReverse
func GetExtendedFlags(cmd *cobra.Command) (wsURL string, timeout time.Duration, format string, columns []string, sortBy string, sortReverse bool) {
	wsURL, timeout, format = GetFlags(cmd)

	// Get column selection flags
	if columnsFlag := cmd.Flags().Lookup("columns"); columnsFlag != nil {
		if columnsStr, err := cmd.Flags().GetString("columns"); err == nil && columnsStr != "" {
			columns = strings.Split(columnsStr, ",")
			// Trim whitespace from each column name
			for i := range columns {
				columns[i] = strings.TrimSpace(columns[i])
			}
		}
	}

	// Get sort flags
	if sortFlag := cmd.Flags().Lookup("sort"); sortFlag != nil {
		sortBy, _ = cmd.Flags().GetString("sort")
	}
	if reverseFlag := cmd.Flags().Lookup("reverse"); reverseFlag != nil {
		sortReverse, _ = cmd.Flags().GetBool("reverse")
	}

	return wsURL, timeout, format, columns, sortBy, sortReverse
}
