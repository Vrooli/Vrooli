//go:build unix

package retention

import (
	"fmt"
	"syscall"
)

// The device number groups bind mounts and symlinked locations, while
// Statfs supplies the conservative allocation unit for their files.
func identifyVolume(dir string) (string, uint64, error) {
	var info syscall.Stat_t
	if err := syscall.Stat(dir, &info); err != nil {
		return "", 0, err
	}
	var fs syscall.Statfs_t
	if err := syscall.Statfs(dir, &fs); err != nil {
		return "", 0, err
	}
	return fmt.Sprintf("dev-%d", info.Dev), uint64(fs.Bsize), nil
}
