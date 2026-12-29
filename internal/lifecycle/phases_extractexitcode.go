package lifecycle

import (
	"errors"
)

// extractExitCode is the exit code of a phase. A failure without a code of its
// own is still a failure.
func extractExitCode(err error) int {
	if err == nil {
		return 0
	}
	var withCode interface{ ExitCode() int }
	if errors.As(err, &withCode) {
		if code := withCode.ExitCode(); code != 0 {
			return code
		}
	}
	return 1
}
