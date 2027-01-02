//go:build windows

package mcpcatalog

import "os/exec"

func configureProbeCommand(_ *exec.Cmd) {}

func killProbeCommand(cmd *exec.Cmd) {
	if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
}
