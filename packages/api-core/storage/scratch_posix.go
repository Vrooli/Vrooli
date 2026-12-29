//go:build !windows

package storage

import "os"

func openScratchFile(path string) (*os.File, error) {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	// Unlink before the first byte. The kernel releases storage on last close.
	if err := os.Remove(path); err != nil {
		file.Close()
		return nil, err
	}
	return file, nil
}
