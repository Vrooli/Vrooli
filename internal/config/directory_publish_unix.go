//go:build !windows

package config

import (
	"os"
	"path/filepath"
)

// PublishOwnedDirectory places a fully written and synced staging directory.
// The caller serializes publications and owns both parents. An existing
// release, even an empty directory, must never be displaced.
func PublishOwnedDirectory(staged, target string) error {
	if _, err := os.Lstat(target); !os.IsNotExist(err) {
		if err == nil {
			return os.ErrExist
		}
		return err
	}
	if err := os.Rename(staged, target); err != nil {
		return err
	}
	return SyncOwnedDirectoryChain(filepath.Dir(target))
}
