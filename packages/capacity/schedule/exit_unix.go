//go:build unix

package schedule

import (
	"os"
	"runtime"
	"syscall"
)

// exitStatus is the exit status a shell would report: 128 plus the signal for
// a child a signal ended.
func exitStatus(state *os.ProcessState) int {
	if status, ok := state.Sys().(syscall.WaitStatus); ok && status.Signaled() {
		return 128 + int(status.Signal())
	}
	return state.ExitCode()
}

// largestProcessBytes is the resident peak of the largest process the child
// was or waited for. Linux reports kilobytes, Darwin bytes.
func largestProcessBytes(state *os.ProcessState) int64 {
	usage, ok := state.SysUsage().(*syscall.Rusage)
	if !ok || usage == nil {
		return 0
	}
	if runtime.GOOS == "darwin" {
		return int64(usage.Maxrss)
	}
	return int64(usage.Maxrss) * 1024
}
