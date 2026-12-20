//go:build !linux

package system

import "fmt"

func readVMStat() ([]byte, error) {
	return nil, fmt.Errorf("swap paging counters are available only on Linux")
}
