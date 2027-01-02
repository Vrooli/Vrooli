//go:build windows

package readings

import "os"

// mainVolume is the drive Windows is installed on.
func mainVolume() string {
	drive := os.Getenv("SystemDrive")
	if drive == "" {
		drive = "C:"
	}
	return drive + `\`
}
