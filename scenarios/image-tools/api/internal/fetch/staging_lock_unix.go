//go:build unix

package fetch

import (
	"errors"
	"os"

	corestorage "github.com/vrooli/api-core/storage"
	"golang.org/x/sys/unix"
)

func tryStageFileLock(stage string, create bool) (func(), bool, error) {
	path, err := stageLockPath(stage, create)
	if err != nil {
		return nil, false, err
	}
	flags := os.O_RDWR
	if create {
		flags |= os.O_CREATE
	}
	f, err := corestorage.OpenFile(path, flags, 0o600)
	if err != nil {
		return nil, false, err
	}
	if err = unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		_ = f.Close()
		if errors.Is(err, unix.EWOULDBLOCK) || errors.Is(err, unix.EAGAIN) {
			return nil, false, nil
		}
		return nil, false, err
	}
	return func() { _ = unix.Flock(int(f.Fd()), unix.LOCK_UN); _ = f.Close() }, true, nil
}
