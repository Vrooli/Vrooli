//go:build !windows

package storage

import (
	"errors"
	"os"
)

func createPrivateDirectory(path string) error {
	return EnsureDirectory(path, 0700)
}

func checkDirectoryAccess(_ string, info os.FileInfo) error {
	if info.Mode().Perm()&0077 != 0 {
		return errors.New("private storage directory grants group or other access")
	}
	return nil
}
