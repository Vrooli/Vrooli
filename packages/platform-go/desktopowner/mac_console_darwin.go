package desktopowner

import (
	"os"
	"syscall"
)

// CheckMacConsole compares the console device owner with this process. A
// match alone cannot establish a Quartz session, unlock or any permission.
func CheckMacConsole() MacSessionIssue {
	var st syscall.Stat_t
	if err := syscall.Stat("/dev/console", &st); err != nil || st.Mode&syscall.S_IFMT != syscall.S_IFCHR {
		return MacConsoleUnverified
	}
	return macConsoleIssue(int(st.Uid), os.Geteuid())
}
