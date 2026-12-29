package preflight

import (
	"errors"
	"fmt"
	"io/fs"
	"syscall"
	"testing"
)

func TestStartupExitCode(t *testing.T) {
	for _, tt := range []struct {
		err  error
		want int
	}{
		{nil, 0},
		{fmt.Errorf("setup: %w", &fs.PathError{Op: "write", Path: "private", Err: syscall.ENOSPC}), StartupStorageFull},
		{fmt.Errorf("profile: %w", fs.ErrPermission), StartupAccessDenied},
		{errors.New("no space left on device"), 1},
		{fs.ErrNotExist, 1},
	} {
		if got := StartupExitCode(tt.err); got != tt.want {
			t.Errorf("StartupExitCode(%v)=%d, want %d", tt.err, got, tt.want)
		}
	}
}
