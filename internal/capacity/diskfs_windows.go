package capacity

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
)

func diskFilesystem(dir string) (string, string, int64, error) {
	if dir == "" {
		return "", "", 0, fmt.Errorf("disk reservation path is required")
	}
	canonical, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return "", "", 0, fmt.Errorf("resolve disk reservation path: %w", err)
	}
	info, err := os.Stat(canonical)
	if err != nil {
		return "", "", 0, fmt.Errorf("stat disk reservation path: %w", err)
	}
	if !info.IsDir() {
		return "", "", 0, fmt.Errorf("disk reservation path must be a directory")
	}
	path, err := windows.UTF16PtrFromString(canonical)
	if err != nil {
		return "", "", 0, fmt.Errorf("encode disk reservation path: %w", err)
	}
	mountPath := make([]uint16, 32768) // Windows extended-length path limit.
	if err := windows.GetVolumePathName(path, &mountPath[0], uint32(len(mountPath))); err != nil {
		return "", "", 0, fmt.Errorf("find disk reservation volume mount: %w", err)
	}
	var volume [windows.MAX_PATH + 1]uint16
	if err := windows.GetVolumeNameForVolumeMountPoint(&mountPath[0], &volume[0], uint32(len(volume))); err != nil {
		return "", "", 0, fmt.Errorf("identify disk reservation volume: %w", err)
	}
	var available uint64
	if err := windows.GetDiskFreeSpaceEx(path, &available, nil, nil); err != nil {
		return "", "", 0, fmt.Errorf("measure disk reservation volume: %w", err)
	}
	if available > math.MaxInt64 {
		return "", "", 0, fmt.Errorf("filesystem reports invalid available capacity")
	}
	return canonical, "volume:" + strings.ToLower(windows.UTF16ToString(volume[:])), int64(available), nil
}
