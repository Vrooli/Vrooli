//go:build !windows

package database

import (
	"errors"
	"os"
	"syscall"
)

// lockPlace locks a file until the returned function runs or this program ends.
// It returns nil when another connection has the lock. It uses nothing but the
// standard library, so that no app needs another module to open its database.
func lockPlace(path string) (func(), error) {
	file, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|syscall.O_NOFOLLOW, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = file.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, nil
		}
		return nil, err
	}
	return func() { _ = file.Close() }, nil
}
