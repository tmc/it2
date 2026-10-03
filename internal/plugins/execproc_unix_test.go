//go:build unix

package plugins

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"syscall"
	"testing"
	"time"
)

func TestRunPluginCancellationKillsChildProcess(t *testing.T) {
	// Cancel only once the child is running. Process startup is not part
	// of the cancellation behavior under test.

	dir := t.TempDir()
	pidFile := filepath.Join(dir, "child.pid")
	t.Setenv("IT2_CHILD_PID_FILE", pidFile)

	pluginPath := filepath.Join(dir, "it2-session-hang-child")
	script := `#!/bin/sh
sleep 30 &
echo "$!" > "$IT2_CHILD_PID_FILE.ready"
mv "$IT2_CHILD_PID_FILE.ready" "$IT2_CHILD_PID_FILE"
wait
`
	if err := os.WriteFile(pluginPath, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cmd := newPluginCommand(pluginPath)
	done := make(chan error, 1)
	go func() {
		_, _, err := runPlugin(ctx, cmd)
		done <- err
	}()
	t.Cleanup(func() {
		cancel()
	})
	pid := readPID(t, pidFile)
	cancel()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("plugin succeeded after cancellation")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("plugin did not stop after cancellation")
	}

	waitForDeadProcess(t, pid)
}

func readPID(t *testing.T, path string) int {
	t.Helper()

	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		data, err := os.ReadFile(path)
		if err == nil {
			pid, err := strconv.Atoi(string(bytesTrimSpace(data)))
			if err != nil {
				t.Fatalf("parse pid: %v", err)
			}
			return pid
		}
		if !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("read pid file: %v", err)
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("pid file was not written")
	return 0
}

func waitForDeadProcess(t *testing.T, pid int) {
	t.Helper()

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if err := syscall.Kill(pid, 0); err != nil {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("child process %d still exists after plugin timeout", pid)
}

func bytesTrimSpace(b []byte) []byte {
	for len(b) > 0 && (b[0] == ' ' || b[0] == '\n' || b[0] == '\t' || b[0] == '\r') {
		b = b[1:]
	}
	for len(b) > 0 {
		c := b[len(b)-1]
		if c != ' ' && c != '\n' && c != '\t' && c != '\r' {
			break
		}
		b = b[:len(b)-1]
	}
	return b
}
