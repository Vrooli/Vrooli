//go:build darwin

package collectors

import (
	"fmt"

	"golang.org/x/sys/unix"
)

func readPlatformMounts() ([]procMount, error) {
	count, err := unix.Getfsstat(nil, unix.MNT_NOWAIT)
	if err != nil {
		return nil, fmt.Errorf("enumerate macOS mounted filesystems: %w", err)
	}
	if count <= 0 {
		return nil, nil
	}
	stats := make([]unix.Statfs_t, count)
	count, err = unix.Getfsstat(stats, unix.MNT_NOWAIT)
	if err != nil {
		return nil, fmt.Errorf("read macOS mounted filesystem table: %w", err)
	}
	if count > len(stats) {
		count = len(stats)
	}
	mounts := make([]procMount, 0, count)
	for _, stat := range stats[:count] {
		mountPoint := unix.ByteSliceToString(stat.Mntonname[:])
		device := unix.ByteSliceToString(stat.Mntfromname[:])
		if mountPoint != "" {
			filesystemType := unix.ByteSliceToString(stat.Fstypename[:])
			mounts = append(mounts, procMount{device: device, deviceID: device, mountPoint: mountPoint, filesystemType: filesystemType})
		}
	}
	return mounts, nil
}
