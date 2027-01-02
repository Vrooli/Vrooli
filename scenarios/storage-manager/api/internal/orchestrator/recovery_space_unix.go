//go:build !windows

package orchestrator

import (
	"syscall"
)

func measureRecoveryFreeBytes(path string) (int64, error) {
	_, available, err := measureRecoveryCapacity(path)
	return available, err
}

func measureRecoveryCapacity(path string) (int64, int64, error) {
	var stat syscall.Statfs_t
	if err := syscall.Statfs(path, &stat); err != nil {
		return 0, 0, err
	}
	return usableSpace(uint64(stat.Blocks), uint64(stat.Bfree), uint64(stat.Bavail), uint64(stat.Bsize))
}
