//go:build !linux

package quint

import (
	"context"
	"os/exec"
)

// Non-Linux platforms retain the standard direct-child cancellation behavior.
// Linux uses process-group cancellation because this host's Quint launcher
// starts Apalache as a child process.
func runCommand(ctx context.Context, cmd *exec.Cmd) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	wait := make(chan error, 1)
	go func() { wait <- cmd.Wait() }()
	select {
	case err := <-wait:
		return err
	case <-ctx.Done():
		_ = cmd.Process.Kill()
		<-wait
		return ctx.Err()
	}
}
