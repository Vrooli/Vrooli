package main

import (
	"errors"
	"os"
	"path/filepath"
)

func checkLifecycleControlSocket(path string) error {
	if !filepath.IsAbs(path) {
		return errors.New("private lifecycle control socket path is invalid")
	}
	info, err := os.Lstat(path)
	if err != nil {
		return errors.New("private lifecycle control socket is unavailable")
	}
	if info.Mode()&os.ModeSocket == 0 || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm()&0077 != 0 {
		return errors.New("private lifecycle control endpoint is not a socket")
	}
	parent, err := os.Lstat(filepath.Dir(path))
	if err != nil || !parent.IsDir() || parent.Mode().Perm()&0077 != 0 {
		return errors.New("private lifecycle control directory is unavailable or insecure")
	}
	return nil
}
