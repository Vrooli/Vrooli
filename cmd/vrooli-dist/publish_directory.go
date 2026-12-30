package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// publishReleaseDirectory moves one verified staging directory to its final
// path with kernel-backed no-replace semantics, never deleting existing work.
func publishReleaseDirectory(source, destination string) error {
	source = strings.TrimSpace(source)
	destination = strings.TrimSpace(destination)
	if source == "" || destination == "" {
		return errors.New("--publish-directory requires <source> <destination>")
	}
	if !filepath.IsAbs(source) || !filepath.IsAbs(destination) {
		return errors.New("publish release directory requires absolute source and destination paths")
	}
	source = filepath.Clean(source)
	destination = filepath.Clean(destination)
	if source == destination {
		return errors.New("publish release directory source and destination must differ")
	}
	sourceInfo, err := os.Lstat(source)
	if err != nil {
		return fmt.Errorf("inspect staged release directory: %w", err)
	}
	if !sourceInfo.IsDir() || sourceInfo.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("staged release directory must be a non-linked directory: %s", source)
	}
	if _, err := os.Lstat(destination); err == nil {
		return fmt.Errorf("publish release directory refuses existing destination: %s", destination)
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("inspect release destination: %w", err)
	}
	if err := publishDirectoryNoReplace(source, destination); err != nil {
		return fmt.Errorf("atomic publish release directory: %w", err)
	}
	return nil
}
