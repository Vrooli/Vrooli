//go:build unix

package engine

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"syscall"
	"time"

	platform "github.com/vrooli/platform-go"
)

func configureKopiaConnectProcess(cmd *exec.Cmd) {
	// Cancellation must stop the resource CLI and its native Kopia child. A
	// private process group keeps cancellation away from concurrent jobs.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		if errors.Is(err, syscall.ESRCH) {
			return os.ErrProcessDone
		}
		return err
	}
}

func awaitKopiaProcesses(ctx context.Context, group int) {
	_ = platform.WaitProcessGroupContext(ctx, group, 50*time.Millisecond)
}

// ProcessTreeCancellationSupported reports whether command cancellation also
// terminates subprocesses spawned by resource-kopia.
func ProcessTreeCancellationSupported() bool { return true }
