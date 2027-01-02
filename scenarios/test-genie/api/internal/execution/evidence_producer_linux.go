//go:build linux

package execution

import (
	"fmt"
	"path/filepath"
)

func producerOutputFDPath(fd uintptr, relative string) (string, error) {
	return filepath.Join("/proc/self/fd", fmt.Sprint(fd), relative), nil
}
