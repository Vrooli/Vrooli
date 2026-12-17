package storage

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/google/uuid"
)

var ErrInvalidAsset = errors.New("invalid recording asset")

func ValidAssetPath(name string) bool {
	return name != "." && fs.ValidPath(name) && !strings.ContainsAny(name, "\\:\x00") && filepath.IsLocal(name)
}

// Keep each directory open during traversal. A moved entry or a symlink
// cannot substitute another execution's files or an adjacent protected tree.
func OpenAssetDirectory(base string, dirs ...string) (*os.Root, error) {
	return assetDirectory(base, false, dirs...)
}

func assetDirectory(base string, create bool, dirs ...string) (*os.Root, error) {
	baseInfo, err := os.Lstat(base)
	if err != nil {
		return nil, err
	}
	if !baseInfo.IsDir() {
		return nil, ErrInvalidAsset
	}
	root, err := os.OpenRoot(base)
	if err != nil {
		return nil, err
	}
	current, err := root.Stat(".")
	if err != nil || !os.SameFile(baseInfo, current) {
		root.Close()
		return nil, ErrInvalidAsset
	}
	for _, part := range dirs {
		if !ValidAssetPath(part) || strings.Contains(part, "/") {
			root.Close()
			return nil, ErrInvalidAsset
		}
		info, err := root.Lstat(part)
		if create && errors.Is(err, os.ErrNotExist) {
			if err := root.Mkdir(part, 0700); err != nil && !errors.Is(err, os.ErrExist) {
				root.Close()
				return nil, err
			}
			info, err = root.Lstat(part)
		}
		if err != nil || !info.IsDir() {
			root.Close()
			if err != nil {
				return nil, err
			}
			return nil, ErrInvalidAsset
		}
		child, err := root.OpenRoot(part)
		root.Close()
		if err != nil {
			return nil, err
		}
		current, err := child.Stat(".")
		if err != nil || !os.SameFile(info, current) {
			child.Close()
			return nil, ErrInvalidAsset
		}
		root = child
	}
	return root, nil
}

func OpenAssetFile(root *os.Root, name string) (*os.File, error) {
	if !ValidAssetPath(name) || strings.Contains(name, "/") {
		return nil, ErrInvalidAsset
	}
	info, err := root.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, ErrInvalidAsset
	}
	file, err := root.Open(name)
	if err != nil {
		return nil, err
	}
	opened, err := file.Stat()
	if err != nil || !os.SameFile(info, opened) {
		file.Close()
		return nil, ErrInvalidAsset
	}
	return file, nil
}

// readableObject recognizes the namespaces emitted by the object writers.
// A local recordings directory also holds private state and raw evidence,
// which do not belong to the screenshot and artifact APIs.
func readableObject(name string, screenshot bool) bool {
	if !ValidAssetPath(name) || strings.ContainsAny(name, "?#%\r\n") {
		return false
	}
	parts := strings.Split(name, "/")
	if len(parts) == 3 && parts[0] == "artifacts" && !screenshot {
		// Explicitly published artifacts from StoreArtifactFromFile.
		id, err := uuid.Parse(parts[1])
		return err == nil && id != uuid.Nil && id.String() == parts[1] && !strings.EqualFold(filepath.Ext(name), ".har")
	}
	if len(parts) != 4 || parts[1] != "artifacts" {
		return false
	}
	id, err := uuid.Parse(parts[0])
	if err != nil || id == uuid.Nil || id.String() != parts[0] {
		return false
	}
	ext := strings.ToLower(filepath.Ext(parts[3]))
	if screenshot {
		return parts[2] == "screenshots" && (ext == ".png" || ext == ".jpg" || ext == ".jpeg" || ext == ".webp")
	}
	switch parts[2] {
	case "network", "console":
		return ext == ".json"
	case "dom":
		return ext == ".html"
	case "har":
		suffix := ".sanitized.har"
		if !strings.HasSuffix(parts[3], suffix) {
			return false
		}
		name := strings.TrimSuffix(parts[3], suffix)
		artifact, err := uuid.Parse(name)
		return err == nil && artifact != uuid.Nil && artifact.String() == name
	}
	return false
}
