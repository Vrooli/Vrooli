package releaseinstall

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func (o Options) installSource(manifest Manifest) (string, error) {
	digest, ok := manifest[SourceAsset]
	if !ok || !isHexSHA256(digest) {
		return "", errors.New("Vrooli release manifest has no valid source archive digest")
	}
	sourceRoot := ""
	explicitSource := strings.TrimSpace(o.SourceDir) != ""
	if explicitSource {
		sourceRoot = o.SourceDir
		if _, err := os.Lstat(sourceRoot); err == nil {
			return "", fmt.Errorf("refusing to replace existing VROOLI_SOURCE_DIR: %s", sourceRoot)
		} else if !os.IsNotExist(err) {
			return "", fmt.Errorf("inspect VROOLI_SOURCE_DIR: %w", err)
		}
	} else {
		sourceParent := filepath.Join(o.Home, ".vrooli", "src", digest)
		sourceRoot = filepath.Join(sourceParent, "Vrooli")
	}
	if info, err := os.Stat(filepath.Join(sourceRoot, "go.mod")); err == nil && !info.IsDir() {
		if err := writeSourceRootPointer(o.Home, sourceRoot); err != nil {
			return "", err
		}
		return sourceRoot, nil
	}
	archivePath, cleanup, err := o.downloadVerified(manifest, SourceAsset)
	if err != nil {
		return "", err
	}
	defer cleanup()
	if err := extractSourceTo(archivePath, sourceRoot, explicitSource, o.Home, digest); err != nil {
		return "", err
	}
	if err := writeSourceRootPointer(o.Home, sourceRoot); err != nil {
		return "", err
	}
	return sourceRoot, nil
}

func extractSourceTo(archivePath, sourceRoot string, explicitSource bool, home, digest string) error {
	if explicitSource {
		parent := filepath.Dir(sourceRoot)
		if err := os.MkdirAll(parent, 0o755); err != nil {
			return fmt.Errorf("create source parent directory: %w", err)
		}
		stage, err := os.MkdirTemp(parent, ".vrooli-source-*")
		if err != nil {
			return fmt.Errorf("create source staging directory: %w", err)
		}
		defer os.RemoveAll(stage)
		root, err := extractSourceArchive(archivePath, stage)
		if err != nil {
			return err
		}
		if err := os.Rename(root, sourceRoot); err != nil {
			return fmt.Errorf("move source tree into %s: %w", sourceRoot, err)
		}
		return nil
	}
	srcBase := filepath.Join(home, ".vrooli", "src")
	if err := os.MkdirAll(srcBase, 0o755); err != nil {
		return fmt.Errorf("create source cache: %w", err)
	}
	sourceParent := filepath.Join(srcBase, digest)
	stage, err := os.MkdirTemp(srcBase, digest+".new.*")
	if err != nil {
		return fmt.Errorf("create source staging directory: %w", err)
	}
	defer os.RemoveAll(stage)
	if _, err := extractSourceArchive(archivePath, stage); err != nil {
		return err
	}
	if err := os.RemoveAll(sourceParent); err != nil {
		return fmt.Errorf("replace cached source tree: %w", err)
	}
	if err := os.Rename(stage, sourceParent); err != nil {
		return fmt.Errorf("publish source tree: %w", err)
	}
	return nil
}

func writeSourceRootPointer(home, sourceRoot string) error {
	pointerDir := filepath.Join(home, ".vrooli")
	if err := os.MkdirAll(pointerDir, 0o755); err != nil {
		return fmt.Errorf("create source pointer directory: %w", err)
	}
	return writeFileAtomic(filepath.Join(pointerDir, "source-root"), []byte(sourceRoot+"\n"), 0o644)
}
