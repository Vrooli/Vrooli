//go:build linux

package benchmarks

import (
	"os/exec"
	"syscall"
)

// configureSupervisorChild ties the CUDA server to the supervisor process.
// The supervisor intentionally survives API restarts; if the supervisor
// itself dies, the kernel terminates its child so no unaccounted GPU worker
// remains. The child inherits the supervisor process group so group cleanup
// still reaches both processes.
func configureSupervisorChild(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGTERM}
}
