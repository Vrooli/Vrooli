//go:build windows

package appdata

import (
	"os"

	"github.com/vrooli/vrooli/internal/config"
)

func createCopyFile(path string, mode os.FileMode, private bool) (*os.File, error) {
	if private {
		return (config.PrivatePathPolicy{}).CreateWindowsFile(path)
	}
	return os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
}
