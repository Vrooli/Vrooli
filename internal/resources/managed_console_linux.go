//go:build linux

package resources

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

func prepareManagedConsole(stateDir string) (*os.File, error) {
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		return nil, err
	}
	path := filepath.Join(stateDir, managedConsoleFIFO)
	if err := unix.Mkfifo(path, 0o600); err != nil && !errors.Is(err, unix.EEXIST) {
		return nil, fmt.Errorf("create Pumpkin console: %w", err)
	}
	fd, err := openManagedConsole(path, unix.O_RDWR)
	if err != nil {
		return nil, err
	}
	if err := unix.SetNonblock(fd, false); err != nil {
		_ = unix.Close(fd)
		return nil, err
	}
	return os.NewFile(uintptr(fd), path), nil
}

func openManagedConsole(path string, access int) (int, error) {
	fd, err := unix.Open(path, access|unix.O_NONBLOCK|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
	if err != nil {
		return -1, fmt.Errorf("open Pumpkin console: %w", err)
	}
	var stat unix.Stat_t
	err = unix.Fstat(fd, &stat)
	if err != nil || stat.Mode&unix.S_IFMT != unix.S_IFIFO || stat.Uid != uint32(os.Geteuid()) || stat.Mode&0o777 != 0o600 {
		_ = unix.Close(fd)
		return -1, fmt.Errorf("Pumpkin console must be a private FIFO owned by the current user")
	}
	return fd, nil
}

func writeManagedConsole(stateDir, line string) error {
	fd, err := openManagedConsole(filepath.Join(stateDir, managedConsoleFIFO), unix.O_WRONLY)
	if err != nil {
		return err
	}
	defer unix.Close(fd)
	// Use the raw nonblocking descriptor so a stalled console returns EAGAIN
	// instead of waiting inside Go's poller. One write preserves line boundaries.
	if _, err := unix.Write(fd, []byte(line)); err != nil {
		return fmt.Errorf("submit Pumpkin console command: %w", err)
	}
	return nil
}
