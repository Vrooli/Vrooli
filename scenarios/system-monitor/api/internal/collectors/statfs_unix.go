//go:build !windows

package collectors

import "golang.org/x/sys/unix"

// statfsBytes reports filesystem capacity for the mount containing path.
//
// free and available are deliberately distinct: free counts every unallocated
// block including the superuser reserve, while available counts only what an
// unprivileged writer may consume. Callers must derive pressure from
// available — see diskUsedPercent.
func statfsBytes(path string) (total, free, available int64, err error) {
	var stat unix.Statfs_t
	if err := unix.Statfs(path, &stat); err != nil {
		return 0, 0, 0, err
	}
	blockSize := int64(stat.Bsize)
	total, err = checkedBlockBytes(uint64(stat.Blocks), blockSize)
	if err != nil {
		return 0, 0, 0, err
	}
	free, err = checkedBlockBytes(uint64(stat.Bfree), blockSize)
	if err != nil {
		return 0, 0, 0, err
	}
	available, err = checkedBlockBytes(uint64(stat.Bavail), blockSize)
	if err != nil {
		return 0, 0, 0, err
	}
	return total, free, available, nil
}
