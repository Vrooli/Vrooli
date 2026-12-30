//go:build !windows

package appdata

import "os"

func createCopyFile(path string, mode os.FileMode, _ bool) (*os.File, error) {
	return os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
}
