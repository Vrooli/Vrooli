//go:build !unix

package engine

import "os/exec"

func configureKopiaConnectProcess(_ *exec.Cmd) {}

// ProcessTreeCancellationSupported reports whether command cancellation also
// terminates subprocesses spawned by resource-kopia.
func ProcessTreeCancellationSupported() bool { return false }
