//go:build aix || darwin || dragonfly || freebsd || linux || netbsd || openbsd || solaris

package androidsdk

import (
	"errors"
	"os"
	"syscall"
)

func lockAVD(path string) (func(), error) {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = file.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, errAVDBusy
		}
		return nil, err
	}
	return func() { _ = file.Close() }, nil
}
