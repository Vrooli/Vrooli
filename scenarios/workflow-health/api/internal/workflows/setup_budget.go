package workflows

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

const (
	maxSetupSourceFiles = 500
	maxSetupSourceBytes = 32 << 20
)

// CheckTestSetupBudget preflights BAS assets without reading their contents.
// Symlink entries are ignored, and the scanner is bounded before cataloging.
func CheckTestSetupBudget(scenarioDir string) error {
	root := filepath.Join(scenarioDir, "bas")
	rootInfo, rootErr := os.Lstat(root)
	if rootErr != nil && !os.IsNotExist(rootErr) {
		return rootErr
	}
	if rootErr == nil && rootInfo.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("BAS root cannot be a symlink")
	}
	registry := filepath.Join(root, registryFileName)
	if registryInfo, err := os.Lstat(registry); err == nil && registryInfo.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("BAS registry cannot be a symlink")
	}
	count := 0
	var size int64
	for _, scanRoot := range []string{root, filepath.Join(scenarioDir, "requirements")} {
		err := filepath.WalkDir(scanRoot, func(path string, entry fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				if os.IsNotExist(walkErr) {
					return nil
				}
				return walkErr
			}
			if entry.IsDir() {
				if path != root && (entry.Name() == ".git" || strings.HasPrefix(entry.Name(), "__")) {
					return filepath.SkipDir
				}
				return nil
			}
			if entry.Type()&os.ModeSymlink != 0 {
				return fmt.Errorf("setup source symlink is unsupported: %s", filepath.Base(path))
			}
			info, err := entry.Info()
			if err != nil {
				return err
			}
			count++
			size += info.Size()
			if count > maxSetupSourceFiles || size > maxSetupSourceBytes {
				return fmt.Errorf("BAS setup source exceeds bounded scan (%d files, %d bytes)", maxSetupSourceFiles, maxSetupSourceBytes)
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	return nil
}
