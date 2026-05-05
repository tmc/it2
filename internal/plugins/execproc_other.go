//go:build !unix

package plugins

import (
	"os/exec"
)

func configurePluginCommand(cmd *exec.Cmd) {}

func terminatePluginCommand(cmd *exec.Cmd) {
	if cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
}

func killPluginCommand(cmd *exec.Cmd) {
	terminatePluginCommand(cmd)
}
