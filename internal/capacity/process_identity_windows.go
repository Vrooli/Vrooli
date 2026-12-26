package capacity

import (
	"errors"

	"golang.org/x/sys/windows"
)

func nativeDiskProcessAbsent(_ int, err error) bool {
	// OpenProcess returns ERROR_INVALID_PARAMETER for an absent nonzero PID.
	// The caller has already validated the PID range.
	return errors.Is(err, windows.ERROR_INVALID_PARAMETER)
}
