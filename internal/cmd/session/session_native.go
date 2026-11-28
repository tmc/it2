package session

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"

	"github.com/spf13/cobra"
	"github.com/tmc/it2/internal/client"
	"github.com/tmc/it2/internal/cmdutil"
)

// nativeSessionAPI uses the existing authenticated transport. The server owns
// status preconditions, task counts, expiration, and Workgroup clipping routing.
type nativeSessionAPI interface {
	ResolveSessionID(context.Context, string) (string, error)
	InvokeFunction(context.Context, string, *string, *string, *string, float64) (interface{}, error)
}

var statusStringFlags = []string{
	"status", "text-color", "dot-color", "detail", "expires-on",
	"then-status", "then-text-color", "then-dot-color", "then-detail",
}
var statusIntFlags = []string{"background-tasks", "background-tasks-delta", "if-background-tasks"}
var statusBoolFlags = []string{"turn-open", "if-turn-open"}

// NewSetStatusCommand creates the native-compatible top-level status shortcut.
func NewSetStatusCommand() *cobra.Command {
	return newNativeSessionCommand("set-status")
}

func newNativeSessionCommand(operation string) *cobra.Command {
	use := operation + " [<session-id>]"
	short := map[string]string{
		"set-status":           "Set the native session status",
		"get-status":           "Print the raw native session status as JSON",
		"get-background-tasks": "Print the native background task count",
		"add-clipping":         "Add a native session clipping",
		"archive-clippings":    "Archive native session clippings",
	}[operation]
	args := cobra.MaximumNArgs(1)
	if operation == "add-clipping" {
		use = operation + " <type> <title> <detail>"
		args = cobra.ExactArgs(3)
	}
	cmd := cmdutil.NewCommandFromTemplate(cmdutil.CommandTemplate{
		Use: use, Short: short, Args: args, RequiresClient: true,
		Long: short + ". Uses --session or the current terminal's session ID.\nRequires the corresponding built-in in the running iTerm2 app.\nUse --detail=-value or -- before positional text beginning with '-'.",
		PreRunE: func(cmd *cobra.Command, args []string) error {
			return validateNativeOptions(cmd, args, operation)
		},
		RunE: func(sc *cmdutil.StandardCommand, args []string) error {
			return runNativeSession(sc.GetContext(), sc.GetCommand(), args, operation, sc.GetClient())
		},
	})
	f := cmd.Flags()
	f.StringP("session", "s", "", "Target session ID (UUID, prefix, or wNtNpN:UUID)")
	if operation != "add-clipping" && operation != "archive-clippings" {
		f.String("tmux", "", "Value of $TMUX for a local control-mode pane")
		f.String("tmux-pane", "", "Value of $TMUX_PANE, e.g. %0 (requires --tmux)")
		f.Bool("quiet-if-unresolved", false, "Exit silently when the tmux lookup returns no session")
	}
	if operation == "set-status" {
		for _, name := range statusStringFlags {
			f.String(name, "", "Native "+name+" value (empty clears; omitted leaves unchanged)")
		}
		for _, name := range statusIntFlags {
			f.Int(name, 0, "Native "+name+" value")
		}
		// These are value options, not switches: --turn-open false is native syntax.
		for _, name := range statusBoolFlags {
			f.String(name, "", "Native "+name+" value (true or false)")
		}
		f.Bool("json", false, "Print the status returned atomically by the update")
	}
	return cmd
}

func validateNativeOptions(cmd *cobra.Command, args []string, operation string) error {
	f := cmd.Flags()
	if os.Getenv("IT2_SOCK") != "" {
		return fmt.Errorf("IT2_SOCK requires the bundled native it2 SSH transport; use the native CLI")
	}
	if operation != "add-clipping" && len(args) == 1 && f.Changed("session") {
		return fmt.Errorf("pass a positional session ID or --session, not both")
	}
	if f.Changed("session") {
		s, _ := f.GetString("session")
		if s == "" {
			return fmt.Errorf("--session must not be empty")
		}
	}
	if f.Lookup("tmux") != nil && (f.Changed("tmux") || f.Changed("tmux-pane")) {
		if _, err := tmuxArguments(cmd); err != nil {
			return err
		}
		if os.Getenv("IT2_SOCK") != "" || os.Getenv("SSH_CONNECTION") != "" || os.Getenv("SSH_CLIENT") != "" {
			return fmt.Errorf("remote tmux addressing requires the bundled native it2 SSH transport and connection origin; use the native CLI")
		}
	}
	if operation != "set-status" {
		return nil
	}
	if f.Changed("background-tasks") && f.Changed("background-tasks-delta") {
		return fmt.Errorf("pass --background-tasks or --background-tasks-delta, not both")
	}
	for _, name := range statusBoolFlags {
		if f.Changed(name) {
			s, _ := f.GetString(name)
			if s != "true" && s != "false" {
				return fmt.Errorf("--%s must be true or false", name)
			}
		}
	}
	expires, _ := f.GetString("expires-on")
	if expires != "" && expires != "progress-end" {
		return fmt.Errorf("--expires-on must be progress-end or empty")
	}
	for _, name := range statusStringFlags {
		if strings.HasPrefix(name, "then-") && f.Changed(name) && expires == "" {
			return fmt.Errorf("--%s requires --expires-on=progress-end", name)
		}
	}
	return nil
}

func tmuxArguments(cmd *cobra.Command) (map[string]interface{}, error) {
	tmux, _ := cmd.Flags().GetString("tmux")
	pane, _ := cmd.Flags().GetString("tmux-pane")
	fields := strings.Split(tmux, ",")
	if len(fields) < 3 || !strings.HasPrefix(pane, "%") {
		return nil, fmt.Errorf("--tmux and --tmux-pane require <socket>,<pid>,<session> and %%<pane>")
	}
	path := strings.Join(fields[:len(fields)-2], ",")
	pid, e1 := strconv.ParseInt(fields[len(fields)-2], 10, 32)
	session, e2 := strconv.ParseInt(fields[len(fields)-1], 10, 32)
	n, e3 := strconv.ParseInt(strings.TrimPrefix(pane, "%"), 10, 32)
	if path == "" || e1 != nil || e2 != nil || e3 != nil || pid <= 0 || session < 0 || n < 0 {
		return nil, fmt.Errorf("invalid tmux pane address; provide $TMUX and $TMUX_PANE together")
	}
	return map[string]interface{}{"socket_path": path, "server_pid": pid, "pane": n, "origin": ""}, nil
}

// nativeInvocation JSON-encodes each value, preserving empty strings and booleans.
// Names are fixed by the command; user text never supplies syntax.
func nativeInvocation(name string, values map[string]interface{}) (string, error) {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	var args []string
	for _, key := range keys {
		value, err := json.Marshal(values[key])
		if err != nil {
			return "", fmt.Errorf("encode %s argument: %w", key, err)
		}
		args = append(args, key+": "+string(value))
	}
	return "iterm2." + name + "(" + strings.Join(args, ", ") + ")", nil
}

func invokeNative(ctx context.Context, api nativeSessionAPI, name string, values map[string]interface{}, session *string) (interface{}, error) {
	invocation, err := nativeInvocation(name, values)
	if err != nil {
		return nil, err
	}
	result, err := api.InvokeFunction(ctx, invocation, session, nil, nil, 5)
	var functionErr *client.FunctionError
	if errors.As(err, &functionErr) {
		// The server's reason can echo the complete invocation, including hook data.
		return nil, fmt.Errorf("iterm2.%s failed (%s); check the target and running app's support for this function and its options", name, functionErr.Status)
	}
	if err != nil {
		return nil, fmt.Errorf("invoke iterm2.%s: %w", name, err)
	}
	return result, nil
}

func runNativeSession(ctx context.Context, cmd *cobra.Command, args []string, operation string, api nativeSessionAPI) error {
	f := cmd.Flags()
	target, _ := f.GetString("session")
	if operation != "add-clipping" && len(args) == 1 {
		target = args[0]
	}
	var id string
	var err error
	if target != "" {
		normalized := client.NormalizeSessionID(target)
		if normalized == "all" {
			return fmt.Errorf("this command requires one session; 'all' is not supported")
		}
		if normalized == "active" {
			id = normalized
		} else {
			id, err = api.ResolveSessionID(ctx, normalized)
		}
	} else if f.Lookup("tmux") != nil && f.Changed("tmux") {
		values, e := tmuxArguments(cmd)
		if e != nil {
			return e
		}
		result, e := invokeNative(ctx, api, "session_id_for_tmux_pane", values, nil)
		if e != nil {
			return e
		}
		var ok bool
		id, ok = result.(string)
		if !ok {
			return fmt.Errorf("tmux lookup returned an invalid session ID")
		}
		if id == "" {
			quiet, _ := f.GetBool("quiet-if-unresolved")
			if quiet {
				return nil
			}
			return fmt.Errorf("no iTerm2 session is showing that tmux pane; use tmux control mode")
		}
	} else {
		// TERM_SESSION_ID is used by the native hooks. Never fall back to focus.
		target = os.Getenv("ITERM_SESSION_ID")
		if target == "" {
			target = os.Getenv("TERM_SESSION_ID")
		}
		if target == "" {
			return fmt.Errorf("provide --session or a terminal session ID environment variable")
		}
		if os.Getenv("TMUX") != "" {
			return fmt.Errorf("inside tmux, provide --tmux and --tmux-pane or an explicit --session; inherited session IDs may name the gateway")
		}
		id, err = api.ResolveSessionID(ctx, target)
	}
	if err != nil {
		return fmt.Errorf("resolve session: %w", err)
	}
	values := make(map[string]interface{})
	name := ""
	var session *string
	switch operation {
	case "set-status":
		name = "set_status"
		session = &id
		for _, key := range statusStringFlags {
			if f.Changed(key) {
				values[strings.ReplaceAll(key, "-", "_")], _ = f.GetString(key)
			}
		}
		for _, key := range statusIntFlags {
			if f.Changed(key) {
				values[strings.ReplaceAll(key, "-", "_")], _ = f.GetInt(key)
			}
		}
		for _, key := range statusBoolFlags {
			if f.Changed(key) {
				value, _ := f.GetString(key)
				values[strings.ReplaceAll(key, "-", "_")] = value == "true"
			}
		}
	case "get-status":
		name = "get_session_status"
		values["session_id"] = id
	case "get-background-tasks":
		name = "get_background_task_count"
		session = &id
	case "add-clipping":
		name = "add_clipping"
		session = &id
		values["type"], values["title"], values["detail"] = args[0], args[1], args[2]
	case "archive-clippings":
		name = "archive_clippings"
		session = &id
	}
	result, err := invokeNative(ctx, api, name, values, session)
	if err != nil {
		return err
	}
	printJSON := operation == "get-status" || operation == "get-background-tasks"
	if operation == "set-status" {
		jsonFlag, _ := f.GetBool("json")
		format, _ := f.GetString("format")
		printJSON = jsonFlag || format == "json"
	}
	if printJSON {
		if operation != "get-background-tasks" {
			if _, ok := result.(map[string]interface{}); !ok {
				if operation == "set-status" {
					return fmt.Errorf("iterm2.%s returned no status object; update may have applied but its result is unknown", name)
				}
				return fmt.Errorf("iterm2.%s returned no status object", name)
			}
		} else if count, ok := result.(float64); !ok || count < 0 || count != float64(int64(count)) {
			return fmt.Errorf("iTerm2 returned an invalid background task count")
		}
		return json.NewEncoder(cmd.OutOrStdout()).Encode(result)
	}
	if operation == "set-status" {
		fmt.Fprintln(cmd.OutOrStdout(), "Session status updated.")
	}
	return nil
}
