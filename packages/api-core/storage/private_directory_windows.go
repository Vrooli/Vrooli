package storage

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/vrooli/api-core/storage/privatepath"
)

func createPrivateDirectory(path string) error {
	return (privatepath.Policy{}).EnsureWindowsDirectory(path)
}

func checkDirectoryAccess(path string, info os.FileInfo) error {
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil || !strings.EqualFold(resolved, path) {
		return errors.Join(errors.New("private storage directory is redirected"), err)
	}
	if err := privatepath.VerifyWindowsOwnerDirectory(path); err != nil {
		return err
	}
	current, err := os.Lstat(path)
	if err != nil || !os.SameFile(info, current) {
		return errors.Join(errors.New("private storage directory changed during access check"), err)
	}
	return nil
}
