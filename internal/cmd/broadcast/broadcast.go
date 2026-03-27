package broadcast

import (
	"bufio"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"github.com/tmc/it2/internal/client"
	"github.com/tmc/it2/internal/cmdcore"
	"github.com/tmc/it2/internal/cmdutil"
	"github.com/tmc/it2/internal/formatting"
	"github.com/tmc/it2/internal/plugins"
)

// NewCommand creates the broadcast command with all subcommands.
func NewCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "broadcast",
		GroupID: "advanced",
		Short:   "Manage broadcast domains",
		Long:    "Commands for managing broadcast domains across sessions",
	}

	cmd.AddCommand(newListCommand())
	cmd.AddCommand(newSetCommand())
	cmd.AddCommand(newClearCommand())
	cmd.AddCommand(newSendCommand())

	return cmd
}

func newListCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List broadcast domains",
		Long:  "List broadcast domains showing domain groups and session membership",
		Example: cmdutil.Doc(`
			# List broadcast domains
			$ it2 broadcast list

			# List with JSON output
			$ it2 broadcast list --format json

			# Output only session IDs in broadcast domains
			$ it2 broadcast list -q

			# Check current broadcast configuration
			$ it2 broadcast list --format yaml
		`),
		RunE: func(cmd *cobra.Command, args []string) error {
			wsURL, timeout, format := cmdcore.GetFlags(cmd)
			quiet, _ := cmd.Flags().GetBool("quiet")

			ctx, cancel := cmdcore.CreateContext(timeout)
			defer cancel()

			c, err := cmdcore.ConnectClient(ctx, wsURL)
			if err != nil {
				return fmt.Errorf("failed to connect: %w", err)
			}
			defer c.Close()

			domains, err := c.GetBroadcastDomains(ctx)
			if err != nil {
				return fmt.Errorf("failed to get broadcast domains: %w", err)
			}

			if quiet {
				for _, domain := range domains {
					for _, id := range domain.SessionIds {
						fmt.Println(id)
					}
				}
				return nil
			}

			formatter := formatting.New(format)
			return formatter.FormatBroadcastDomains(domains)
		},
	}

	cmd.Flags().BoolP("quiet", "q", false, "Output only session IDs")

	return cmd
}

func newSetCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "set <session-ids...>",
		Short: "Set broadcast domain",
		Long:  "Create broadcast groups with multiple sessions. Session IDs are normalized.",
		Example: cmdutil.Doc(`
			# Create broadcast domain with two sessions
			$ it2 broadcast set abc123 def456

			# Broadcast to all sessions in current window
			$ it2 broadcast set $(it2 session list --format id --scope window)

			# Set up 3-session broadcast
			$ it2 broadcast set sess1 sess2 sess3

			# Broadcast to all sessions in current tab
			$ it2 broadcast set $(it2 session list --format id --scope tab)
		`),
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			sessionIDs := args

			wsURL, timeout, _ := cmdcore.GetFlags(cmd)

			ctx, cancel := cmdcore.CreateContext(timeout)
			defer cancel()

			c, err := cmdcore.ConnectClient(ctx, wsURL)
			if err != nil {
				return fmt.Errorf("failed to connect: %w", err)
			}
			defer c.Close()

			// Resolve session IDs
			normalizedIDs := make([]string, len(sessionIDs))
			for i, id := range sessionIDs {
				resolved, err := c.ResolveSessionID(ctx, id)
				if err != nil {
					return fmt.Errorf("failed to resolve session ID %q: %w", id, err)
				}
				normalizedIDs[i] = resolved
			}

			// Create a single broadcast domain with all sessions
			domains := []*client.BroadcastDomain{
				{
					SessionIds: normalizedIDs,
				},
			}

			err = c.SetBroadcastDomains(ctx, domains)
			if err != nil {
				return fmt.Errorf("failed to set broadcast domain: %w", err)
			}

			fmt.Fprintf(os.Stderr, "Set broadcast domain with %d sessions\n", len(sessionIDs))
			return nil
		},
	}
}

func newClearCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "clear",
		Short: "Clear broadcast domains",
		Long:  "Remove all broadcast domain assignments, returning sessions to individual mode",
		Example: cmdutil.Doc(`
			# Clear all broadcast domains
			$ it2 broadcast clear

			# Clear without confirmation
			$ it2 broadcast clear --force

			# Clear and verify
			$ it2 broadcast clear --force && it2 broadcast list
		`),
		RunE: func(cmd *cobra.Command, args []string) error {
			wsURL, timeout, _ := cmdcore.GetFlags(cmd)
			force, _ := cmd.Flags().GetBool("force")

			if !force {
				fmt.Fprint(os.Stderr, "This will clear all broadcast domains. Are you sure? (y/N): ")
				var response string
				fmt.Scanln(&response)
				if strings.ToLower(response) != "y" && strings.ToLower(response) != "yes" {
					fmt.Fprintln(os.Stderr, "Cancelled")
					return nil
				}
			}

			ctx, cancel := cmdcore.CreateContext(timeout)
			defer cancel()

			c, err := cmdcore.ConnectClient(ctx, wsURL)
			if err != nil {
				return fmt.Errorf("failed to connect: %w", err)
			}
			defer c.Close()

			// Set empty broadcast domains
			err = c.SetBroadcastDomains(ctx, []*client.BroadcastDomain{})
			if err != nil {
				return fmt.Errorf("failed to clear broadcast domains: %w", err)
			}

			fmt.Fprintln(os.Stderr, "All broadcast domains cleared")
			return nil
		},
	}

	cmd.Flags().Bool("force", false, "Don't prompt for confirmation")

	return cmd
}

func newSendCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "send <text>",
		Short: "Send text to broadcast domain",
		Long: `Send text to all sessions in active broadcast domain.

By default, sends a carriage return (\\r) after the text to execute commands.
Use --skip-newline to send text without any line terminator.
Use --send-lf to send line feed (\\n) to move to new line without executing.

Pre-conditions:
The --require flag allows checking pre-conditions on ALL sessions before sending.
This ensures all sessions are ready before broadcasting.`,
		Example: cmdutil.Doc(`
			# Send to all sessions in broadcast domain
			$ it2 broadcast send 'echo hello'

			# Send without line terminator
			$ it2 broadcast send --skip-newline 'partial text'

			# Wait for all sessions to be ready before sending
			$ it2 broadcast send --require is-at-prompt 'ls -la'

			# Multiple pre-conditions with custom timeout
			$ it2 broadcast send --require is-at-prompt --require has-no-partial-input --require-timeout 30s 'pwd'
		`),
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			text := args[0]

			wsURL, _, _ := cmdcore.GetFlags(cmd)
			timeout, _ := cmd.Flags().GetDuration("timeout")
			if timeout == 0 {
				timeout = 60 * time.Second
			}

			ctx, cancel := cmdcore.CreateContext(timeout)
			defer cancel()

			c, err := cmdcore.ConnectClient(ctx, wsURL)
			if err != nil {
				return fmt.Errorf("failed to connect: %w", err)
			}
			defer c.Close()

			// Get current broadcast domains
			domains, err := c.GetBroadcastDomains(ctx)
			if err != nil {
				return fmt.Errorf("failed to get broadcast domains: %w", err)
			}

			if len(domains) == 0 {
				return fmt.Errorf("no broadcast domains configured")
			}

			// Collect all session IDs from all domains
			var allSessions []string
			for _, domain := range domains {
				allSessions = append(allSessions, domain.SessionIds...)
			}

			// Prompt for confirmation if requested
			confirm, _ := cmd.Flags().GetBool("confirm")
			if confirm {
				fmt.Fprintf(os.Stderr, "Send text '%s' to %d sessions in broadcast domain?\n", text, len(allSessions))
				fmt.Fprintf(os.Stderr, "Proceed? (y/N): ")

				reader := bufio.NewReader(os.Stdin)
				response, err := reader.ReadString('\n')
				if err != nil {
					return fmt.Errorf("failed to read confirmation: %w", err)
				}
				response = strings.TrimSpace(strings.ToLower(response))
				if response != "y" && response != "yes" {
					return fmt.Errorf("cancelled by user")
				}
			}

			// Check pre-conditions for ALL sessions if --require flag is set
			requireFlags, _ := cmd.Flags().GetStringSlice("require")
			requireTimeout, _ := cmd.Flags().GetDuration("require-timeout")
			verbose, _ := cmd.Flags().GetBool("verbose")

			for _, condition := range requireFlags {
				if condition == "" {
					continue
				}

				if verbose {
					fmt.Fprintf(os.Stderr, "Checking pre-condition '%s' on %d sessions...\n", condition, len(allSessions))
				}

				// Check condition on all sessions
				for i, sessionID := range allSessions {
					args := []string{sessionID, text}

					ctx, cancel := cmdcore.CreateContext(requireTimeout)
					defer cancel()

					result, err := plugins.WaitForCondition(ctx, condition, args, requireTimeout)
					if err != nil {
						return fmt.Errorf("pre-condition check failed for session %d/%d (%s): %w", i+1, len(allSessions), sessionID[:8], err)
					}

					if !result.Success {
						return fmt.Errorf("pre-condition not met for session %d/%d (%s): %s", i+1, len(allSessions), sessionID[:8], result.Message)
					}

					if verbose {
						fmt.Fprintf(os.Stderr, "  ✓ Session %d/%d (%s): %s\n", i+1, len(allSessions), sessionID[:8], result.Message)
					}
				}

				if verbose {
					fmt.Fprintf(os.Stderr, "Pre-condition '%s' satisfied for all sessions\n", condition)
				}
			}

			// Handle text termination based on flags
			sendCR, _ := cmd.Flags().GetBool("send-cr")
			sendLF, _ := cmd.Flags().GetBool("send-lf")
			skipNewline, _ := cmd.Flags().GetBool("skip-newline")

			// Validate mutually exclusive flags
			terminatorFlags := 0
			if sendCR {
				terminatorFlags++
			}
			if sendLF {
				terminatorFlags++
			}
			if skipNewline {
				terminatorFlags++
			}

			if terminatorFlags > 1 {
				return fmt.Errorf("terminator flags --send-cr, --send-lf, and --skip-newline are mutually exclusive")
			}

			// Determine terminator
			var terminator string
			if sendCR {
				terminator = "\r" // Carriage return - executes command
			} else if sendLF {
				terminator = "\n" // Line feed - moves to new line
			} else if skipNewline {
				terminator = "" // Explicitly no terminator
			} else {
				// Default: send carriage return to execute command
				terminator = "\r"
			}

			// Send text to all sessions
			stopOnError, _ := cmd.Flags().GetBool("stop-on-error")
			var successCount, errorCount int

			for _, sessionID := range allSessions {
				// Send the text first
				err := c.SendText(ctx, sessionID, text)
				if err != nil {
					errorCount++
					if stopOnError {
						return fmt.Errorf("failed to send text to session %s: %w", sessionID, err)
					}
					fmt.Fprintf(os.Stderr, "Warning: failed to send text to session %s: %v\n", sessionID[:8], err)
					continue
				}

				// Send terminator if one was specified
				if terminator != "" {
					delay, _ := cmd.Flags().GetDuration("delay-before-terminator")
					if delay > 0 {
						time.Sleep(delay)
					}

					err = c.SendText(ctx, sessionID, terminator)
					if err != nil {
						errorCount++
						if stopOnError {
							return fmt.Errorf("failed to send terminator to session %s: %w", sessionID, err)
						}
						fmt.Fprintf(os.Stderr, "Warning: failed to send terminator to session %s: %v\n", sessionID[:8], err)
						continue
					}
				}

				successCount++
			}

			if errorCount > 0 {
				fmt.Fprintf(os.Stderr, "Sent to %d/%d sessions (%d errors)\n", successCount, len(allSessions), errorCount)
			} else {
				fmt.Fprintf(os.Stderr, "Sent to %d sessions in broadcast domain\n", successCount)
			}

			return nil
		},
	}

	cmd.Flags().Bool("confirm", false, "Prompt for confirmation before sending")
	cmd.Flags().Bool("skip-newline", false, "Don't send any line terminator")
	cmd.Flags().BoolP("send-cr", "r", false, "Send carriage return (\\r) to execute command (default)")
	cmd.Flags().Bool("send-lf", false, "Send line feed (\\n) to move to new line")

	// Create alias for send-return -> send-cr
	cmd.Flags().SetNormalizeFunc(func(f *pflag.FlagSet, name string) pflag.NormalizedName {
		switch name {
		case "send-return":
			name = "send-cr"
		}
		return pflag.NormalizedName(name)
	})

	cmd.Flags().Duration("delay-before-terminator", 0, "Delay before sending line terminator")
	cmd.Flags().StringSlice("require", nil, "Pre-condition plugins to check on ALL sessions before sending (e.g., 'has-no-partial-input', 'is-at-prompt')")
	cmd.Flags().Duration("require-timeout", 10*time.Second, "Timeout for pre-condition checks per session")
	cmd.Flags().Bool("verbose", false, "Print pre-condition status messages")
	cmd.Flags().Bool("stop-on-error", false, "Stop on first error instead of continuing")

	// Mark mutually exclusive flags
	cmd.MarkFlagsMutuallyExclusive("skip-newline", "send-return", "send-cr", "send-lf")

	return cmd
}
