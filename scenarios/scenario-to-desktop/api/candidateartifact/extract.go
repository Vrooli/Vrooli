package candidateartifact

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/vrooli/binaryfetch"
)

func extractBundle(ctx context.Context, archivePath, destRoot string) error {
	_, err := binaryfetch.ExtractSourceSnapshotBounded(archivePath, "tar.gz", destRoot, binaryfetch.ExtractOptions{Context: ctx})
	return err
}

func verifyLPBSSourceTree(scenarioRoot string) error {
	for _, rel := range []string{
		"cloud-manifest.json",
		"ui/package.json", "ui/pnpm-lock.yaml", "ui/src",
		"platforms/electron/package.json", "platforms/electron/package-lock.json", "platforms/electron/src",
	} {
		info, err := os.Lstat(filepath.Join(scenarioRoot, filepath.FromSlash(rel)))
		if err != nil {
			return fmt.Errorf("pinned LPBS source omits %s: %w", rel, err)
		}
		if rel == "ui/src" || rel == "platforms/electron/src" {
			if !info.IsDir() {
				return fmt.Errorf("pinned LPBS source path %s is not a directory", rel)
			}
		} else if !info.Mode().IsRegular() {
			return fmt.Errorf("pinned LPBS source file %s is not regular", rel)
		}
	}
	return nil
}
