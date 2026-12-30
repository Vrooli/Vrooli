package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	publicbundle "github.com/vrooli/vrooli/packages/node-bundle"
)

var nodeBundlePrivateLock = regexp.MustCompile(`^\.vrooli-bundle-[0-9a-f]{64}\.lock$`)

// stageReleaseNodeBundle copies only the exact signed-release node payload from
// a private build scratch directory. Known private build files stay behind in
// scratch; any unrecognized entry is refused rather than published.
func stageReleaseNodeBundle(source, outDir string) error {
	source = strings.TrimSpace(source)
	outDir = strings.TrimSpace(outDir)
	if source == "" || outDir == "" {
		return errors.New("--stage-release-node-bundle requires --source and --out-dir")
	}
	sourceInfo, err := os.Lstat(source)
	if err != nil {
		return fmt.Errorf("inspect node bundle scratch directory: %w", err)
	}
	if !sourceInfo.IsDir() || sourceInfo.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("node bundle scratch directory must be a non-linked directory: %s", source)
	}
	outInfo, err := os.Lstat(outDir)
	if err != nil {
		return fmt.Errorf("inspect node bundle payload directory: %w", err)
	}
	if !outInfo.IsDir() || outInfo.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("node bundle payload directory must be a non-linked directory: %s", outDir)
	}

	expected := releaseNodeBundleAssets()
	entries, err := os.ReadDir(source)
	if err != nil {
		return fmt.Errorf("list node bundle scratch directory: %w", err)
	}
	present := make(map[string]bool, len(expected))
	for _, entry := range entries {
		name := entry.Name()
		info, statErr := os.Lstat(filepath.Join(source, name))
		if statErr != nil {
			return fmt.Errorf("inspect node bundle scratch entry %s: %w", name, statErr)
		}
		if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
			return fmt.Errorf("node bundle scratch entry %s must be a regular, non-linked file", name)
		}
		if expected[name] {
			if info.Size() <= 0 {
				return fmt.Errorf("node bundle scratch asset %s is empty", name)
			}
			present[name] = true
			continue
		}
		if isPrivateNodeBundleScratchFile(name, info) {
			continue
		}
		return fmt.Errorf("node bundle scratch contains unauthorized entry %s", name)
	}
	for name := range expected {
		if !present[name] {
			return fmt.Errorf("node bundle scratch is missing required release asset %s", name)
		}
	}
	for name := range expected {
		if err := copyReleaseNodeAsset(filepath.Join(source, name), filepath.Join(outDir, name)); err != nil {
			return err
		}
	}
	return nil
}

func releaseNodeBundleAssets() map[string]bool {
	assets := make(map[string]bool)
	for _, target := range publicbundle.Targets() {
		for _, file := range publicbundle.RuntimeFiles(target) {
			assets[file.Asset] = true
		}
		if publicbundle.RuntimeTarget(target) {
			assets[publicbundle.RuntimeAssetName(target)] = true
		}
	}
	return assets
}

func isPrivateNodeBundleScratchFile(name string, info os.FileInfo) bool {
	if nodeBundlePrivateLock.MatchString(name) {
		return info.Size() == 0
	}
	for _, target := range publicbundle.Targets() {
		if name == publicbundle.CLIAssetName(target)+".build.json" {
			return info.Size() > 0
		}
	}
	return false
}

func copyReleaseNodeAsset(source, destination string) error {
	sourceFile, err := os.Open(source)
	if err != nil {
		return fmt.Errorf("open node bundle asset %s: %w", filepath.Base(source), err)
	}
	defer sourceFile.Close()
	info, err := sourceFile.Stat()
	if err != nil {
		return fmt.Errorf("inspect node bundle asset %s: %w", filepath.Base(source), err)
	}
	destinationFile, err := os.OpenFile(destination, os.O_WRONLY|os.O_CREATE|os.O_EXCL, info.Mode().Perm())
	if err != nil {
		return fmt.Errorf("stage node bundle asset %s: %w", filepath.Base(destination), err)
	}
	_, copyErr := io.Copy(destinationFile, sourceFile)
	closeErr := destinationFile.Close()
	if copyErr != nil {
		_ = os.Remove(destination)
		return fmt.Errorf("copy node bundle asset %s: %w", filepath.Base(source), copyErr)
	}
	if closeErr != nil {
		_ = os.Remove(destination)
		return fmt.Errorf("close node bundle asset %s: %w", filepath.Base(destination), closeErr)
	}
	return nil
}
