package preflight

import (
	"fmt"
	"os"
	"syscall"
	"testing"
)

func TestStartupWindowsErrorCodes(t *testing.T) {
	for _, test := range []struct {
		win32 syscall.Errno
		want  int
	}{
		{39, StartupStorageFull},   // ERROR_HANDLE_DISK_FULL
		{112, StartupStorageFull},  // ERROR_DISK_FULL
		{1295, StartupStorageFull}, // ERROR_DISK_QUOTA_EXCEEDED
		{5, StartupAccessDenied},   // ERROR_ACCESS_DENIED
		{32, 1},                    // A sharing violation does not establish an account permission problem.
	} {
		err := fmt.Errorf("prepare app storage: %w", &os.PathError{Op: "write", Path: "account", Err: test.win32})
		if got := StartupExitCode(err); got != test.want {
			t.Errorf("Win32 %d produced %d, want %d", test.win32, got, test.want)
		}
	}
}
