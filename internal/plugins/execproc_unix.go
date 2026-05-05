//go:build unix

package plugins

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
)

func configurePluginCommand(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

func terminatePluginCommand(cmd *exec.Cmd) {
	pid := cmd.Process.Pid
	if pid <= 0 {
		return
	}
	_ = syscall.Kill(-pid, syscall.SIGTERM)
}

func killPluginCommand(cmd *exec.Cmd) {
	pid := cmd.Process.Pid
	if pid <= 0 {
		return
	}
	if err := syscall.Kill(-pid, syscall.SIGKILL); err != nil && !errors.Is(err, os.ErrProcessDone) {
		_ = err
	}
}
