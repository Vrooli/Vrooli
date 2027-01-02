//go:build windows

package resources

import (
	"path/filepath"

	"golang.org/x/sys/windows"
)

func nativeOpenRGBMachineRoot() (string, error) {
	root, err := windows.KnownFolderPath(windows.FOLDERID_ProgramData, 0)
	if err != nil {
		return "", err
	}
	return filepath.Join(root, "Vrooli", "resources", "openrgb"), nil
}
