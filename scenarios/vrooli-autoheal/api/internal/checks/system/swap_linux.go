//go:build linux

package system

import "os"

func readVMStat() ([]byte, error) {
	return os.ReadFile("/proc/vmstat")
}
