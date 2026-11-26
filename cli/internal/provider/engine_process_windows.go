//go:build windows

package provider

import (
	"errors"
	"os"
	"os/exec"
)

// Windows has no process groups to signal; the engine is ended directly.
func inOwnGroup(cmd *exec.Cmd) {}

func terminateGroup(cmd *exec.Cmd) error {
	if cmd.Process == nil {
		return os.ErrProcessDone
	}
	if err := cmd.Process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
		return err
	}
	return nil
}

func killGroup(cmd *exec.Cmd) {}
