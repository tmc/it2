package session

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"time"

	"github.com/spf13/cobra"
	"github.com/tmc/it2/internal/client"
	"github.com/tmc/it2/internal/cmdcore"
	"github.com/tmc/it2/internal/cmdutil"
	"github.com/tmc/it2/internal/formatting"
	"github.com/tmc/it2/internal/panesize"
	pb "github.com/tmc/it2/proto"
)

func newSplitCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "split [<session-id>]",
		Short: "Split a session pane",
		Long: `Split a session pane horizontally or vertically, creating a new session.

If no session-id is provided, uses -s/--session flag, then $ITERM_SESSION_ID environment variable.
If neither --horizontal nor --vertical is specified, automatically chooses based on
session dimensions: vertical split when width > height, horizontal otherwise.

A split can produce a pane nothing can drive: at 80x1 a pane hosts a live
agent that cannot render a TUI and cannot be sent text, and no listing reports
that state. --min-rows and --min-cols refuse such a split before it happens,
and --else new-tab or --else new-window place the session somewhere it fits
instead of failing.

NOTE: The new pane is positioned adjacent to the session being split. When splitting
the same session twice, the second new pane appears next to the original session,
not next to the first split. Use --before flag or split from newly created sessions
to control positioning.`,
		Example: cmdutil.Doc(`
			# Split current session (auto-detects best direction)
			$ it2 session split

			# Split current session vertically
			$ it2 session split -v

			# Split specific session horizontally using -s flag
			$ it2 session split -s SESSION-ID --horizontal

			# Split specific session horizontally (positional arg)
			$ it2 session split SESSION-ID --horizontal

			# Split with badge text
			$ it2 session split --badge "Build"

			# Split and just output the new session ID (for scripting)
			$ it2 session split --quiet

			# Split and run a command in the new session
			$ it2 session split -v --command "ssh vm1"

			# Split with a specific working directory
			$ it2 session split --cwd /path/to/project

			# Refuse to create a pane too small to drive
			$ it2 session split --min-rows 20

			# ... and put it in a tab of its own instead of failing
			$ it2 session split --min-rows 20 --else new-tab

			# Create left-right layout: use --before for left, default for right
			$ LEFT=$(it2 session split -v --before)
			$ RIGHT=$(it2 session split -v)
			# Result: [LEFT] [ORIGINAL] [RIGHT]
		`),
		Args: cobra.RangeArgs(0, 1),
		RunE: func(cmd *cobra.Command, args []string) error {
			var sessionID string
			// Prefer -s/--session flag, then positional arg, then $ITERM_SESSION_ID (handled by ResolveSessionID)
			sessionFlag, _ := cmd.Flags().GetString("session")
			if sessionFlag != "" {
				sessionID = sessionFlag
			} else if len(args) > 0 {
				sessionID = args[0]
			}

			vertical, _ := cmd.Flags().GetBool("vertical")
			horizontal, _ := cmd.Flags().GetBool("horizontal")
			before, _ := cmd.Flags().GetBool("before")
			profileName, _ := cmd.Flags().GetString("profile")
			badge, _ := cmd.Flags().GetString("badge")
			command, _ := cmd.Flags().GetString("command")
			cwd, _ := cmd.Flags().GetString("cwd")
			jsonFlag, _ := cmd.Flags().GetBool("json")
			_, _, format := cmdcore.GetFlags(cmd)
			jsonOutput := jsonFlag || format == "json"
			quiet, _ := cmd.Flags().GetBool("quiet")
			minRows, _ := cmd.Flags().GetInt("min-rows")
			minCols, _ := cmd.Flags().GetInt("min-cols")
			fallback, _ := cmd.Flags().GetString("else")

			// Validate flags
			if vertical && horizontal {
				return fmt.Errorf("cannot specify both --vertical and --horizontal")
			}
			switch fallback {
			case "error", "new-tab", "new-window":
			default:
				return fmt.Errorf("invalid --else %q (must be error, new-tab, or new-window)", fallback)
			}
			if cmd.Flags().Changed("else") && minRows <= 0 && minCols <= 0 {
				return fmt.Errorf("--else needs --min-rows or --min-cols to have something to fall back from")
			}

			// If neither flag is specified, we'll auto-detect based on dimensions
			autoDetect := !vertical && !horizontal
			isVertical := vertical

			timeout, _ := cmd.Flags().GetDuration("timeout")
			if timeout == 0 {
				timeout = 5 * time.Second
			}
			ctx, cancel := cmdcore.CreateContext(timeout)
			defer cancel()

			c, err := cmdcore.ConnectClient(ctx, cmdcore.GetURL(cmd))
			if err != nil {
				return fmt.Errorf("failed to connect: %w", err)
			}
			defer c.Close()

			// Resolve session ID with environment fallback and prefix matching
			sessionID, err = c.ResolveSessionID(ctx, sessionID)
			if err != nil {
				return fmt.Errorf("failed to resolve session ID: %w", err)
			}

			// Auto-detect split direction based on dimensions if needed
			if autoDetect {
				gridSizeJSON, err := c.GetSessionProperty(ctx, sessionID, "grid_size")
				if err != nil {
					// If we can't get dimensions, fall back to horizontal (safer default)
					isVertical = false
				} else {
					var gridSize struct {
						Width  int `json:"width"`
						Height int `json:"height"`
					}
					if err := json.Unmarshal([]byte(gridSizeJSON), &gridSize); err != nil {
						// Fall back to horizontal on parse error
						isVertical = false
					} else {
						// Choose split direction based on dimensions
						// Prefer horizontal split if vertical would make width < 80
						// unless horizontal would make height < 25
						const minWidth = 80
						const minHeight = 25

						wouldBeNarrow := gridSize.Width/2 < minWidth
						wouldBeShort := gridSize.Height/2 < minHeight

						if wouldBeNarrow && !wouldBeShort {
							// Would be too narrow, use horizontal instead
							isVertical = false
						} else if wouldBeShort && !wouldBeNarrow {
							// Would be too short, use vertical instead
							isVertical = true
						} else if wouldBeNarrow && wouldBeShort {
							// Both would be problematic - choose the lesser evil
							// Prefer to keep width >= 80 if possible by going horizontal
							isVertical = false
						} else {
							// Both are acceptable, use dimension comparison
							isVertical = gridSize.Width > gridSize.Height
						}
					}
				}
			}

			// Build custom profile properties for working directory
			// Default to caller's CWD if --cwd not specified
			if cwd == "" {
				cwd, _ = os.Getwd()
			}
			var customProps []*pb.ProfileProperty
			if cwd != "" {
				// Set Custom Directory to "Yes" and provide the working directory
				customDirKey := "Custom Directory"
				customDirVal := `"Yes"`
				workingDirKey := "Working Directory"
				workingDirVal := fmt.Sprintf("%q", cwd) // JSON-encode the path
				customProps = []*pb.ProfileProperty{
					{Key: &customDirKey, JsonValue: &customDirVal},
					{Key: &workingDirKey, JsonValue: &workingDirVal},
				}
			}

			// Refuse a split that would produce a pane nothing can drive. A
			// pane at 80x1 hosts a live agent that cannot render a TUI and
			// cannot be sent text: alive and unreachable, which is worse than
			// a split that did not happen. Warning after the fact does not
			// help, because the pane already exists.
			if minRows > 0 || minCols > 0 {
				rows, cols, err := sessionGridSize(ctx, c, sessionID)
				if err != nil {
					return fmt.Errorf("failed to measure session %s: %w", shortID(sessionID), err)
				}
				newRows, newCols := panesize.AfterSplit(rows, cols, isVertical)
				if ok, reason := panesize.Usable(newRows, newCols, minRows, minCols); !ok {
					switch fallback {
					case "error":
						return fmt.Errorf("refusing to split %s: the new pane would be %dx%d (%s); pass --else new-tab or --else new-window to place it elsewhere",
							shortID(sessionID), newCols, newRows, reason)
					case "new-tab", "new-window":
						if !quiet {
							fmt.Fprintf(os.Stderr, "Splitting %s would give %dx%d (%s); using a %s instead\n",
								shortID(sessionID), newCols, newRows, reason, fallback)
						}
						newSessionID, err := splitFallback(ctx, c, sessionID, fallback == "new-window", profileName, cwd)
						if err != nil {
							return err
						}
						return reportNewPane(ctx, c, newSessionID, command, badge, quiet, jsonOutput)
					}
				}
			}

			response, err := c.SplitPane(ctx, sessionID, isVertical, before, profileName, customProps)
			if err != nil {
				return fmt.Errorf("failed to split session: %w", err)
			}

			// Check the response status
			switch response.GetStatus() {
			case pb.SplitPaneResponse_OK:
				newSessionIDs := response.GetSessionId()
				if len(newSessionIDs) > 0 {
					// Check if the new session is too small and warn the user
					gridSizeJSON, err := c.GetSessionProperty(ctx, newSessionIDs[0], "grid_size")
					if err == nil {
						var gridSize struct {
							Width  int `json:"width"`
							Height int `json:"height"`
						}
						if err := json.Unmarshal([]byte(gridSizeJSON), &gridSize); err == nil {
							const minComfortableWidth = 80
							const minComfortableHeight = 25

							if gridSize.Width < minComfortableWidth || gridSize.Height < minComfortableHeight {
								fmt.Fprintf(os.Stderr, "WARNING: New session is small (%dx%d). Consider:\n", gridSize.Width, gridSize.Height)
								fmt.Fprintf(os.Stderr, "  - Using 'it2 tab layout' to inspect your tab layout\n")
								fmt.Fprintf(os.Stderr, "  - Splitting in a different tab or window\n")
								fmt.Fprintf(os.Stderr, "  - Closing unused panes to free up space\n\n")
							}
						}
					}

					// Send command if requested
					if command != "" {
						if err := c.SendText(ctx, newSessionIDs[0], command+"\n"); err != nil {
							if !quiet {
								fmt.Fprintf(os.Stderr, "Warning: Failed to send command to new session: %v\n", err)
							}
						}
					}

					// Set badge if requested
					if badge != "" {
						for _, sessionID := range newSessionIDs {
							if err := c.SetSessionProperty(ctx, sessionID, "badge_text", badge); err != nil {
								if !quiet {
									fmt.Printf("Warning: Failed to set badge on session %s: %v\n", sessionID, err)
								}
							}
						}
					}

					if quiet {
						// Just output the new session ID for easy scripting
						fmt.Println(newSessionIDs[0])
					} else if jsonOutput {
						result := map[string]interface{}{
							"success":         true,
							"new_session_id":  newSessionIDs[0],
							"all_session_ids": newSessionIDs,
						}
						if badge != "" {
							result["badge_set"] = badge
						}
						if command != "" {
							result["command_sent"] = command
						}
						return formatting.PrintJSON(result)
					} else {
						fmt.Printf("Created new pane: %s\n", newSessionIDs[0])
						if len(newSessionIDs) > 1 {
							fmt.Printf("All session IDs in split: %v\n", newSessionIDs)
						}
						if badge != "" {
							fmt.Printf("Badge set to: %s\n", badge)
						}
						if command != "" {
							fmt.Printf("Command sent: %s\n", command)
						}
					}
				} else {
					if !quiet {
						if jsonOutput {
							result := map[string]interface{}{
								"success": true,
								"message": "Created new pane but no session ID returned",
							}
							return formatting.PrintJSON(result)
						} else {
							fmt.Printf("Created new pane\n")
						}
					}
				}
			case pb.SplitPaneResponse_SESSION_NOT_FOUND:
				return fmt.Errorf("session not found: %s", sessionID)
			case pb.SplitPaneResponse_INVALID_PROFILE_NAME:
				return fmt.Errorf("invalid profile name: %s", profileName)
			case pb.SplitPaneResponse_CANNOT_SPLIT:
				return fmt.Errorf("cannot split session %s (may be at maximum split level)", sessionID)
			case pb.SplitPaneResponse_MALFORMED_CUSTOM_PROFILE_PROPERTY:
				return fmt.Errorf("malformed custom profile property")
			default:
				return fmt.Errorf("split failed with status: %v", response.GetStatus())
			}

			return nil
		},
	}

	cmd.Flags().BoolP("vertical", "v", false, "Split vertically")
	cmd.Flags().Bool("horizontal", false, "Split horizontally")
	cmd.Flags().Bool("before", false, "Create new pane before the current one")
	cmd.Flags().StringP("session", "s", "", "Target session ID (alternative to positional arg)")
	cmd.Flags().String("profile", "", "Profile name for the new session (optional, uses default if not specified)")
	cmd.Flags().String("badge", "", "Set badge text on new session(s)")
	cmd.Flags().String("command", "", "Command to run in the new session")
	cmd.Flags().String("cwd", "", "Working directory for the new session (defaults to caller's CWD)")
	cmd.Flags().Bool("json", false, "Output result as JSON (equivalent to --format json)")
	cmd.Flags().MarkHidden("json")
	cmd.Flags().BoolP("quiet", "q", false, "Only output the new session ID (for scripting)")
	cmd.Flags().Int("min-rows", 0, "Refuse the split if the new pane would have fewer rows than this")
	cmd.Flags().Int("min-cols", 0, "Refuse the split if the new pane would have fewer columns than this")
	cmd.Flags().String("else", "error", "What to do when the split is refused: error, new-tab, new-window")
	return cmd
}

// sessionGridSize reports a session's current size in rows and columns.
func sessionGridSize(ctx context.Context, c *client.Client, sessionID string) (rows, cols int, err error) {
	raw, err := c.GetSessionProperty(ctx, sessionID, "grid_size")
	if err != nil {
		return 0, 0, err
	}
	var size struct {
		Width  int `json:"width"`
		Height int `json:"height"`
	}
	if err := json.Unmarshal([]byte(raw), &size); err != nil {
		return 0, 0, fmt.Errorf("parse grid size %q: %w", raw, err)
	}
	return size.Height, size.Width, nil
}

// splitFallback places a new session in a tab or window of its own, for when
// splitting would have produced an undrivable pane.
func splitFallback(ctx context.Context, c *client.Client, sessionID string, newWindow bool, profileName, cwd string) (string, error) {
	if profileName == "" {
		profileName = profileOf(ctx, c, sessionID)
	}

	var (
		resp *pb.CreateTabResponse
		err  error
	)
	if newWindow {
		resp, err = c.CreateWindow(ctx, profileName)
	} else {
		windowID, wErr := c.GetSessionProperty(ctx, sessionID, "window_id")
		if wErr != nil {
			windowID = ""
		}
		resp, err = c.CreateTabWithOptions(ctx, profileName, windowID, 0, "")
	}
	if err != nil {
		return "", fmt.Errorf("failed to create the fallback destination: %w", err)
	}
	newSessionID := resp.GetSessionId()
	if newSessionID == "" {
		return "", fmt.Errorf("the new tab or window reported no session")
	}

	// Splits inherit the working directory through a custom profile; a new
	// tab does not, so send it.
	if cwd != "" {
		if err := c.SendText(ctx, newSessionID, fmt.Sprintf("cd %q\n", cwd)); err != nil {
			fmt.Fprintf(os.Stderr, "warning: failed to set the working directory: %v\n", err)
		}
	}
	return newSessionID, nil
}

// reportNewPane runs the post-creation steps a split would have run, so the
// fallback path behaves like the split it replaced.
func reportNewPane(ctx context.Context, c *client.Client, sessionID, command, badge string, quiet, jsonOutput bool) error {
	if command != "" {
		if err := c.SendText(ctx, sessionID, command+"\n"); err != nil && !quiet {
			fmt.Fprintf(os.Stderr, "Warning: Failed to send command to new session: %v\n", err)
		}
	}
	if badge != "" {
		if err := c.SetSessionProperty(ctx, sessionID, "badge_text", badge); err != nil && !quiet {
			fmt.Fprintf(os.Stderr, "Warning: Failed to set badge on session %s: %v\n", sessionID, err)
		}
	}

	switch {
	case quiet:
		fmt.Println(sessionID)
	case jsonOutput:
		result := map[string]interface{}{
			"success":         true,
			"new_session_id":  sessionID,
			"all_session_ids": []string{sessionID},
		}
		if badge != "" {
			result["badge_set"] = badge
		}
		if command != "" {
			result["command_sent"] = command
		}
		return formatting.PrintJSON(result)
	default:
		fmt.Printf("Created new pane: %s\n", sessionID)
	}
	return nil
}
