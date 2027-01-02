// Package toolrun owns the lifecycle of external measurement commands.
package toolrun

import (
	"errors"
	"os/exec"
	"time"

	platform "github.com/vrooli/platform-go"
)

// Run contains a context-bound command and releases its process tree on
// completion or cancellation, including CLI tools launched through npx.
func Run(cmd *exec.Cmd) error {
	cmd.WaitDelay = 3 * time.Second
	if err := platform.ConfigureCommand(cmd, platform.ProcessOptions{Detached: true}); err != nil {
		return err
	}
	cmd.Cancel = func() error { return platform.GracefulStopProcess(cmd.Process) }
	if err := cmd.Start(); err != nil {
		return err
	}
	// Kill only this command's owned tree, using the existing platform owner.
	defer func() { _ = platform.SignalProcessGroup(cmd.Process.Pid, true) }()
	release, err := platform.AssignProcessContainment(cmd.Process)
	if err != nil {
		_ = platform.SignalProcessGroup(cmd.Process.Pid, true)
		return errors.Join(err, cmd.Wait())
	}
	defer release()
	return cmd.Wait()
}
