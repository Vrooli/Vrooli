package resources

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/vrooli/vrooli/internal/tuning"
)

func archiveSourcesFromDir(root, targetPrefix string) (archiveCollection, error) {
	items := make([]archiveSource, 0)
	skipped := make([]ArchiveSkippedPath, 0)
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		rel, relErr := filepath.Rel(root, path)
		if relErr != nil {
			return relErr
		}
		rel = filepath.ToSlash(rel)
		if err != nil {
			if os.IsPermission(err) {
				skipped = append(skipped, ArchiveSkippedPath{Path: rel, Reason: "permission-denied"})
				return filepath.SkipDir
			}
			return err
		}
		if rel != "." {
			if reason, skip := archiveSkipReason(rel); skip {
				skipped = append(skipped, ArchiveSkippedPath{Path: rel, Reason: reason})
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
		}
		if d.IsDir() {
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			info, statErr := os.Stat(path)
			if statErr != nil {
				if os.IsPermission(statErr) || os.IsNotExist(statErr) {
					skipped = append(skipped, ArchiveSkippedPath{Path: rel, Reason: "unreadable-symlink"})
					return nil
				}
				return statErr
			}
			if info.IsDir() {
				skipped = append(skipped, ArchiveSkippedPath{Path: rel, Reason: "symlinked-directory"})
				return nil
			}
		}
		data, readErr := os.ReadFile(path)
		if readErr != nil {
			if os.IsPermission(readErr) {
				skipped = append(skipped, ArchiveSkippedPath{Path: rel, Reason: "permission-denied"})
				return nil
			}
			if strings.Contains(readErr.Error(), "is a directory") {
				skipped = append(skipped, ArchiveSkippedPath{Path: rel, Reason: "directory-like-entry"})
				return nil
			}
			return readErr
		}
		items = append(items, archiveSource{
			kind:       "resource",
			sourcePath: path,
			targetPath: filepath.Join(targetPrefix, rel),
			bytes:      data,
		})
		return nil
	})
	if err != nil {
		return archiveCollection{}, fmt.Errorf("collect archive sources from %s: %w", root, err)
	}
	sort.Slice(items, func(i, j int) bool {
		return items[i].targetPath < items[j].targetPath
	})
	sort.Slice(skipped, func(i, j int) bool {
		return skipped[i].Path < skipped[j].Path
	})
	return archiveCollection{Sources: items, Skipped: skipped}, nil
}

func archiveSkipReason(rel string) (string, bool) {
	for _, segment := range strings.Split(rel, "/") {
		switch segment {
		case ".venv":
			return "generated-virtualenv", true
		case "node_modules":
			return "generated-node-modules", true
		case "__pycache__":
			return "generated-python-cache", true
		case ".pytest_cache":
			return "generated-pytest-cache", true
		case ".mypy_cache":
			return "generated-mypy-cache", true
		}
	}
	return "", false
}

func writeArchive(dir string, sources []archiveSource) (string, error) {
	if err := os.MkdirAll(filepath.Join(dir, "files"), tuning.PermDir); err != nil {
		return "", fmt.Errorf("create archive files dir %s: %w", filepath.Join(dir, "files"), err)
	}
	hash := sha256.New()
	for _, source := range sources {
		target := filepath.Join(dir, "files", source.targetPath)
		if err := os.MkdirAll(filepath.Dir(target), tuning.PermDir); err != nil {
			return "", fmt.Errorf("create archive path %s: %w", filepath.Dir(target), err)
		}
		if err := os.WriteFile(target, source.bytes, tuning.PermFile); err != nil {
			return "", fmt.Errorf("write archive file %s: %w", target, err)
		}
		_, _ = io.WriteString(hash, filepath.ToSlash(source.targetPath))
		_, _ = hash.Write(source.bytes)
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

func writeArchiveMetadata(path string, item DeprecatedResource) error {
	return writeJSONMetadata(path, item)
}

func writeJSONMetadata(path string, item any) error {
	data, err := json.MarshalIndent(item, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return os.WriteFile(path, data, tuning.PermFile)
}

func copyDir(src, dst string) error {
	return filepath.WalkDir(src, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, tuning.PermDir)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, tuning.PermFile)
	})
}
