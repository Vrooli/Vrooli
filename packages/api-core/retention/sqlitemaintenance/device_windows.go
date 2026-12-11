//go:build windows

package sqlitemaintenance

import "os"

// Directories can reside on mounted volumes on the same drive letter.
func sameFilesystem(string, string) (same, known bool) { return false, false }

func sqliteTempDir(preferred string) (string, error) {
	if preferred != "" {
		return preferred, nil
	}
	return os.TempDir(), nil
}
