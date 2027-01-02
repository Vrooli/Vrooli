package capacity

import (
	"errors"

	"golang.org/x/sys/unix"
)

func nativeDiskProcessAbsent(pid int, _ error) bool {
	return errors.Is(unix.Kill(pid, 0), unix.ESRCH)
}
