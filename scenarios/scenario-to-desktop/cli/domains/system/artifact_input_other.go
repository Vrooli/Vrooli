//go:build !windows

package system

import "os"

func openValidationFile(path string) (*os.File, error) {
	return os.Open(path)
}
