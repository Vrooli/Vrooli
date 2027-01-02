//go:build linux

package collectors

import "os"

func readPlatformMounts() ([]procMount, error) { return readProcMounts() }

func readProcMounts() ([]procMount, error) {
	file, err := os.Open("/proc/self/mountinfo")
	if err != nil {
		return nil, err
	}
	defer file.Close()
	return parseProcMountInfo(file)
}
