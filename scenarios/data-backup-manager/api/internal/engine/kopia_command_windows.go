package engine

import (
	"context"
	"os/exec"
	"strconv"
)

func configureKopiaConnectProcess(cmd *exec.Cmd) {
	// Cancellation must stop the resource CLI and its native Kopia child.
	// Windows ends one process at a time, and taskkill follows the parents.
	cmd.Cancel = func() error {
		if err := exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(cmd.Process.Pid)).Run(); err != nil {
			return cmd.Process.Kill()
		}
		return nil
	}
}

// awaitKopiaProcesses has nothing left to wait for: taskkill returns when the
// processes it names have ended.
func awaitKopiaProcesses(context.Context, int) {}

// ProcessTreeCancellationSupported reports whether command cancellation also
// terminates subprocesses spawned by resource-kopia.
func ProcessTreeCancellationSupported() bool { return true }
