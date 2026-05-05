package plugins

import (
	"bytes"
	"context"
	"os/exec"
	"time"
)

const pluginKillGrace = 200 * time.Millisecond

func newPluginCommand(executable string, args ...string) *exec.Cmd {
	cmd := exec.Command(executable, args...)
	configurePluginCommand(cmd)
	return cmd
}

// runPlugin executes the command and returns stdout and stderr separately.
// This avoids the CombinedOutput bug where stderr warnings corrupt JSON on stdout.
func runPlugin(ctx context.Context, cmd *exec.Cmd) (stdout, stderr []byte, err error) {
	return runCommandBuffers(ctx, cmd)
}

func runCommandBuffers(ctx context.Context, cmd *exec.Cmd) (stdout, stderr []byte, err error) {
	var outBuf, errBuf bytes.Buffer
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf
	if err := cmd.Start(); err != nil {
		return outBuf.Bytes(), errBuf.Bytes(), err
	}

	done := make(chan error, 1)
	go func() {
		done <- cmd.Wait()
	}()

	select {
	case err := <-done:
		return outBuf.Bytes(), errBuf.Bytes(), err
	case <-ctx.Done():
		terminatePluginCommand(cmd)
		timer := time.NewTimer(pluginKillGrace)
		defer timer.Stop()
		select {
		case err := <-done:
			if err == nil {
				err = ctx.Err()
			}
			return outBuf.Bytes(), errBuf.Bytes(), err
		case <-timer.C:
			killPluginCommand(cmd)
			err := <-done
			if err == nil {
				err = ctx.Err()
			}
			return outBuf.Bytes(), errBuf.Bytes(), err
		}
	}
}
