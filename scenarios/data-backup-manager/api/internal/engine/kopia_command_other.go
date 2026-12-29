//go:build !unix && !windows

package engine

import (
	"context"
	"os/exec"
)

func configureKopiaConnectProcess(_ *exec.Cmd) {}

func awaitKopiaProcesses(context.Context, int) {}

// ProcessTreeCancellationSupported reports whether command cancellation also
// terminates subprocesses spawned by resource-kopia.
func ProcessTreeCancellationSupported() bool { return false }
