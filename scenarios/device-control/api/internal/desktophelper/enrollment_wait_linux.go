//go:build linux

package desktophelper

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/environment"
	"golang.org/x/sys/unix"
)

// Watch the parent first so publishing a complete directory between checks
// cannot lose the wakeup. Neither the parent nor the owner's files are created
// by an idle sidecar.
func waitForEnrollment(ctx context.Context, dir string, env environment.Reader) (environment.Reader, error) {
	fd, err := unix.InotifyInit1(unix.IN_CLOEXEC | unix.IN_NONBLOCK)
	if err != nil {
		return nil, err
	}
	events := os.NewFile(uintptr(fd), "desktop enrollment")
	defer events.Close()
	stop := context.AfterFunc(ctx, func() { _ = events.SetReadDeadline(time.Now()) })
	defer stop()
	const mask = unix.IN_DONT_FOLLOW | unix.IN_ONLYDIR | unix.IN_MOVED_TO | unix.IN_CREATE | unix.IN_ATTRIB
	if _, err := unix.InotifyAddWatch(fd, filepath.Dir(dir), mask); err != nil {
		return nil, err
	}
	var buffer [4096]byte
	for ctx.Err() == nil {
		if _, err := unix.InotifyAddWatch(fd, dir, mask|unix.IN_CLOSE_WRITE); err != nil && !errors.Is(err, unix.ENOENT) {
			return nil, err
		}
		selected := WithRuntimeOwner(env)
		if environment.Value(selected, HelperEnv) != "" {
			return selected, nil
		}
		if _, err := events.Read(buffer[:]); err != nil && ctx.Err() == nil {
			return nil, err
		}
	}
	return nil, ctx.Err()
}
