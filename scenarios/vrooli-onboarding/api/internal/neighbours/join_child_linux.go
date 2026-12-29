//go:build linux

package neighbours

import (
	"os/exec"
	"syscall"
)

// configureChild stops a join agent if Onboarding dies, so a restart cannot
// leave an orphan pairing request polling in the background.
func configureChild(command *exec.Cmd) {
	command.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}
}
