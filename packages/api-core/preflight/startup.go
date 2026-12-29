package preflight

import (
	"errors"
	"io/fs"
	"syscall"
)

// Process exit codes shared by bundled Go APIs, the supervisor and the
// desktop launcher. These describe startup only. Never infer free bytes,
// permission scope or remediation from the text of an OS error.
const (
	StartupStorageFull  = 85
	StartupAccessDenied = 86
)

// StartupExitCode preserves a wrapped filesystem cause across the process
// boundary, even when the service cannot write another log entry.
func StartupExitCode(err error) int {
	switch {
	case err == nil:
		return 0
	case errors.Is(err, syscall.ENOSPC) || storageQuotaError(err):
		return StartupStorageFull
	case errors.Is(err, fs.ErrPermission):
		return StartupAccessDenied
	default:
		return 1
	}
}
