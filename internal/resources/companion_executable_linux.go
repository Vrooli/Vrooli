//go:build linux

package resources

import (
	"fmt"
	"os"
)

// companionExecutableReplaced reports whether live process pid runs a
// different file than the installed command bin. Installs replace a CLI by
// rename, so a process started before the install keeps running the old,
// now unlinked inode while bin names the new one. Anything unreadable is
// "not replaced": the caller then keeps the running process.
func companionExecutableReplaced(pid int, bin string) bool {
	running, err := os.Stat(fmt.Sprintf("/proc/%d/exe", pid))
	if err != nil {
		return false
	}
	installed, err := os.Stat(bin)
	if err != nil {
		return false
	}
	return !os.SameFile(running, installed)
}
