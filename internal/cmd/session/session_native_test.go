package session

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/tmc/it2/internal/client"
)

const nativeTestID = "D738E19D-67B9-4978-A0F0-CD306145F740"

type nativeCall struct {
	invocation string
	session    string
}

type nativeStub struct {
	calls      []nativeCall
	results    []interface{}
	err        error
	resolveErr error
	resolved   []string
}

func (s *nativeStub) ResolveSessionID(_ context.Context, id string) (string, error) {
	s.resolved = append(s.resolved, id)
	return nativeTestID, s.resolveErr
}

func (s *nativeStub) InvokeFunction(_ context.Context, invocation string, session, _, _ *string, _ float64) (interface{}, error) {
	call := nativeCall{invocation: invocation}
	if session != nil {
		call.session = *session
	}
	s.calls = append(s.calls, call)
	if s.err != nil {
		return nil, s.err
	}
	if len(s.results) == 0 {
		return nil, nil
	}
	result := s.results[0]
	s.results = s.results[1:]
	return result, nil
}

func executeNative(t *testing.T, operation string, args []string, stub *nativeStub) (string, error) {
	t.Helper()
	cmd := newNativeSessionCommand(operation)
	cmd.SilenceErrors, cmd.SilenceUsage = true, true
	var output bytes.Buffer
	cmd.SetOut(&output)
	cmd.SetErr(&output)
	cmd.SetArgs(args)
	// Keep the real command parser, validation and operation. Replace only
	// connection establishment so the test does not access the user's app.
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		return runNativeSession(context.Background(), cmd, args, operation, stub)
	}
	err := cmd.Execute()
	return output.String(), err
}

func clearNativeEnvironment(t *testing.T) {
	t.Helper()
	for _, key := range []string{"IT2_SOCK", "SSH_CONNECTION", "SSH_CLIENT", "TMUX", "ITERM_SESSION_ID", "TERM_SESSION_ID"} {
		t.Setenv(key, "")
	}
}

func TestNativeStatusCommand(t *testing.T) {
	clearNativeEnvironment(t)
	for _, status := range []string{"done", "error", "idle", "working", "waiting"} {
		t.Run(status, func(t *testing.T) {
			stub := &nativeStub{results: []interface{}{map[string]interface{}{"status": status, "detail": nil, "background_tasks": float64(2), "turn_open": false}}}
			out, err := executeNative(t, "set-status", []string{"--session=" + nativeTestID, "--status=" + status, "--detail=", "--background-tasks-delta", "-1", "--turn-open", "false", "--if-turn-open", "true", "--if-background-tasks", "3", "--json"}, stub)
			if err != nil {
				t.Fatal(err)
			}
			if len(stub.calls) != 1 {
				t.Fatalf("calls = %v", stub.calls)
			}
			call := stub.calls[0]
			for _, want := range []string{`iterm2.set_status(`, `detail: ""`, `background_tasks_delta: -1`, `turn_open: false`, `if_turn_open: true`, `if_background_tasks: 3`, `status: "` + status + `"`} {
				if !strings.Contains(call.invocation, want) {
					t.Errorf("invocation %q missing %q", call.invocation, want)
				}
			}
			if call.session != nativeTestID || strings.Contains(call.invocation, "text_color:") {
				t.Errorf("unexpected context or omitted field: %+v", call)
			}
			if !strings.Contains(out, `"status":"`+status+`"`) || !strings.Contains(out, `"background_tasks":2`) {
				t.Errorf("output = %q", out)
			}
		})
	}
}

func TestNativeClippingCommand(t *testing.T) {
	clearNativeEnvironment(t)
	stub := &nativeStub{}
	_, err := executeNative(t, "add-clipping", []string{"--session=w2t3p4:" + nativeTestID, "review", "title", "--", "-detail\n\"), bad()\\"}, stub)
	if err != nil {
		t.Fatal(err)
	}
	if len(stub.calls) != 1 {
		t.Fatalf("calls = %v", stub.calls)
	}
	want := `iterm2.add_clipping(detail: "-detail\n\"), bad()\\", title: "title", type: "review")`
	if stub.calls[0].invocation != want || stub.calls[0].session != nativeTestID {
		t.Errorf("call = %+v, want %s", stub.calls[0], want)
	}
	if stub.resolved[0] != nativeTestID {
		t.Errorf("resolved = %v", stub.resolved)
	}
}

func TestNativeSessionTargets(t *testing.T) {
	clearNativeEnvironment(t)
	for _, id := range []string{nativeTestID, "w0t1p2:" + nativeTestID, "D738", "active"} {
		t.Run(id, func(t *testing.T) {
			stub := &nativeStub{}
			if _, err := executeNative(t, "archive-clippings", []string{"--session", id}, stub); err != nil {
				t.Fatal(err)
			}
			if len(stub.calls) != 1 || stub.calls[0].invocation != "iterm2.archive_clippings()" {
				t.Fatalf("calls = %v", stub.calls)
			}
			if id == "active" && stub.calls[0].session != "active" {
				t.Errorf("context = %q", stub.calls[0].session)
			}
		})
	}
	for _, key := range []string{"TERM_SESSION_ID", "ITERM_SESSION_ID"} {
		t.Run(key, func(t *testing.T) {
			t.Setenv(key, "w0t0p0:"+nativeTestID)
			stub := &nativeStub{results: []interface{}{float64(3)}}
			out, err := executeNative(t, "get-background-tasks", nil, stub)
			if err != nil || out != "3\n" {
				t.Fatalf("output=%q, err=%v", out, err)
			}
		})
	}
	stub := &nativeStub{resolveErr: errors.New("no matching session")}
	if _, err := executeNative(t, "get-status", []string{"dead"}, stub); err == nil || len(stub.calls) != 0 {
		t.Fatalf("unresolved target invoked: %v, %v", err, stub.calls)
	}
}

func TestNativeOptionErrors(t *testing.T) {
	clearNativeEnvironment(t)
	for _, args := range [][]string{
		{"--session="}, {"--session=all"}, {"--session=w0t0p0:all"},
		{"--session", nativeTestID, nativeTestID}, {"--background-tasks=1", "--background-tasks-delta=-1"},
		{"--turn-open=yes"}, {"--turn-open"}, {"--then-detail="}, {"--expires-on=unknown"},
		{"--tmux=/socket,3,0"}, {"--tmux-pane=%0"}, {"--tmux=/socket,0,0", "--tmux-pane=%0"},
		{"--session", nativeTestID, "--tmux=bad", "--tmux-pane=%0"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			stub := &nativeStub{}
			if _, err := executeNative(t, "set-status", args, stub); err == nil || len(stub.calls) != 0 {
				t.Errorf("error=%v calls=%v", err, stub.calls)
			}
		})
	}
}

func TestNativeTmuxResolution(t *testing.T) {
	clearNativeEnvironment(t)
	args := []string{"--tmux=/socket,with,commas,123,0", "--tmux-pane=%2", "--json"}
	stub := &nativeStub{results: []interface{}{nativeTestID, map[string]interface{}{"status": "done"}}}
	if _, err := executeNative(t, "set-status", args, stub); err != nil {
		t.Fatal(err)
	}
	if len(stub.calls) != 2 || stub.calls[0].invocation != `iterm2.session_id_for_tmux_pane(origin: "", pane: 2, server_pid: 123, socket_path: "/socket,with,commas")` {
		t.Fatalf("calls = %v", stub.calls)
	}
	for _, quiet := range []bool{false, true} {
		t.Run("miss", func(t *testing.T) {
			stub := &nativeStub{results: []interface{}{""}}
			argv := append([]string{}, args...)
			if quiet {
				argv = append(argv, "--quiet-if-unresolved")
			}
			out, err := executeNative(t, "set-status", argv, stub)
			if (err == nil) != quiet || out != "" || len(stub.calls) != 1 {
				t.Fatalf("out=%q err=%v calls=%v", out, err, stub.calls)
			}
		})
	}
	stub = &nativeStub{err: errors.New("connection closed")}
	if _, err := executeNative(t, "set-status", append(args, "--quiet-if-unresolved"), stub); err == nil {
		t.Fatal("transport failure suppressed")
	}
	stub = &nativeStub{results: []interface{}{nil}}
	if _, err := executeNative(t, "set-status", append(args, "--session="+nativeTestID), stub); err == nil || len(stub.calls) != 1 || strings.Contains(stub.calls[0].invocation, "for_tmux_pane") {
		t.Fatalf("explicit precedence: err=%v calls=%v", err, stub.calls)
	}
}

func TestNativeMissingCapability(t *testing.T) {
	clearNativeEnvironment(t)
	stub := &nativeStub{err: &client.FunctionError{Status: "FAILED", Reason: "missing function with secret hook detail"}}
	out, err := executeNative(t, "set-status", []string{"--session=" + nativeTestID, "--json"}, stub)
	if err == nil || !strings.Contains(err.Error(), "running app") || strings.Contains(err.Error(), "secret") || out != "" || len(stub.calls) != 1 {
		t.Fatalf("out=%q err=%v calls=%v", out, err, stub.calls)
	}
	stub = &nativeStub{results: []interface{}{nil}}
	_, err = executeNative(t, "set-status", []string{"--session=" + nativeTestID, "--json"}, stub)
	if err == nil || !strings.Contains(err.Error(), "may have applied") || len(stub.calls) != 1 {
		t.Fatalf("null result err=%v calls=%v", err, stub.calls)
	}
}

func TestNativeRemoteAndInheritedTmux(t *testing.T) {
	clearNativeEnvironment(t)
	for _, key := range []string{"IT2_SOCK", "SSH_CONNECTION", "SSH_CLIENT"} {
		t.Run(key, func(t *testing.T) {
			t.Setenv(key, "remote")
			stub := &nativeStub{}
			_, err := executeNative(t, "set-status", []string{"--tmux=/socket,1,0", "--tmux-pane=%0"}, stub)
			if err == nil || len(stub.calls) != 0 {
				t.Fatalf("remote err=%v calls=%v", err, stub.calls)
			}
		})
	}
	t.Setenv("TMUX", "/socket,1,0")
	t.Setenv("TERM_SESSION_ID", nativeTestID)
	stub := &nativeStub{}
	if _, err := executeNative(t, "set-status", nil, stub); err == nil || len(stub.calls) != 0 {
		t.Fatalf("inherited gateway targeted: %v %+v", err, stub.calls)
	}
}

func ExampleNewSetStatusCommand() {
	cmd := NewSetStatusCommand()
	fmt.Println(cmd.Name())
	// Output: set-status
}

func TestNativeExpirationAndConditionalResult(t *testing.T) {
	clearNativeEnvironment(t)
	// A failed server precondition returns the unchanged status. The CLI
	// reports that value rather than inventing an "applied" receipt.
	stub := &nativeStub{results: []interface{}{map[string]interface{}{"status": "working", "background_tasks": float64(4), "turn_open": true}}}
	out, err := executeNative(t, "set-status", []string{"--session=" + nativeTestID,
		"--status=done", "--dot-color=", "--text-color=", "--detail=-leading",
		"--expires-on=progress-end", "--then-status=idle", "--then-detail=",
		"--then-dot-color=#00ff00", "--then-text-color=", "--if-turn-open=false", "--json"}, stub)
	if err != nil {
		t.Fatal(err)
	}
	if len(stub.calls) != 1 {
		t.Fatalf("calls = %v", stub.calls)
	}
	for _, want := range []string{`dot_color: ""`, `text_color: ""`, `detail: "-leading"`, `expires_on: "progress-end"`, `then_status: "idle"`, `then_detail: ""`, `then_dot_color: "#00ff00"`, `then_text_color: ""`} {
		if !strings.Contains(stub.calls[0].invocation, want) {
			t.Errorf("call %q missing %q", stub.calls[0].invocation, want)
		}
	}
	if !strings.Contains(out, `"status":"working"`) || strings.Contains(out, "updated") {
		t.Errorf("output = %q", out)
	}
}
