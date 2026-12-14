package quint

import (
	"context"
	"os/exec"
	"syscall"
	"time"
)

const processGroupGrace = 2 * time.Second

// runCommand gives each Quint invocation its own process group. Quint's Node
// launcher starts Apalache as a separate process; CommandContext alone kills
// only Node on cancellation, leaving the JVM behind to consume CPU.
func runCommand(ctx context.Context, cmd *exec.Cmd) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		return err
	}
	wait := make(chan error, 1)
	go func() { wait <- cmd.Wait() }()

	select {
	case err := <-wait:
		return err
	case <-ctx.Done():
		pgid := cmd.Process.Pid
		_ = syscall.Kill(-pgid, syscall.SIGTERM)
		timer := time.NewTimer(processGroupGrace)
		defer timer.Stop()
		select {
		case <-wait:
			// The direct command can exit before a child that detached its
			// standard streams. The process group still identifies that child.
			_ = syscall.Kill(-pgid, syscall.SIGKILL)
		case <-timer.C:
			_ = syscall.Kill(-pgid, syscall.SIGKILL)
			<-wait
		}
		return ctx.Err()
	}
}
