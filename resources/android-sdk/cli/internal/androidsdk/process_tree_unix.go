//go:build aix || darwin || dragonfly || freebsd || linux || netbsd || openbsd || solaris

package androidsdk

import (
	"errors"
	"os"
	"syscall"
)

// attachProcessTree returns a cleanup that terminates the detached guest
// process and its process group. Guests are started as session leaders, so a
// negative PID reaches helpers the emulator spawned under that session.
func attachProcessTree(process *os.Process) (func(), error) {
	if process == nil {
		return nil, errors.New("guest process is missing")
	}
	pid := process.Pid
	return func() {
		_ = syscall.Kill(-pid, syscall.SIGKILL)
		_ = process.Kill()
	}, nil
}
