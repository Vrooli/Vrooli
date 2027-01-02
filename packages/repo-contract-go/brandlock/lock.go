// Package brandlock checks delivered files against a scenario's pinned release.
// It has no dependency on the Brand Manager service or private design files.
package brandlock

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"sort"
)

const Path = ".vrooli/brand.lock.json"
const Master = "ui/public/mobile-icon.png"

type Release struct {
	Blocking bool              `json:"blocking,omitempty"`
	Brand    string            `json:"brand"`
	Version  int               `json:"version"`
	Files    map[string]string `json:"files"`
}

func New(brand string, version int, files map[string][]byte) Release {
	r := Release{Brand: brand, Version: version, Files: map[string]string{}}
	for path, data := range files {
		digest := sha256.Sum256(data)
		r.Files[path] = hex.EncodeToString(digest[:])
	}
	return r
}

// Verify accepts unpinned legacy declarations. A pin and its receipt must
// always travel together. An error identifies the first mismatched file.
func Verify(dir string) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	var service struct {
		Branding struct {
			Brand   string
			Version int
		}
	}
	data, err := root.ReadFile(".vrooli/service.json")
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err == nil {
		if err = json.Unmarshal(data, &service); err != nil {
			return fmt.Errorf("read service branding: %w", err)
		}
	}
	data, err = root.ReadFile(Path)
	if errors.Is(err, fs.ErrNotExist) && service.Branding.Version == 0 {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read brand lock: %w", err)
	}
	var release Release
	if err = json.Unmarshal(data, &release); err != nil {
		return fmt.Errorf("read brand lock: %w", err)
	}
	if release.Brand == "" || release.Version < 1 || release.Brand != service.Branding.Brand || release.Version != service.Branding.Version {
		return errors.New("brand lock and service.json disagree on the brand or approved version")
	}
	if len(release.Files) == 0 {
		return errors.New("brand lock lists no delivered files")
	}
	names := make([]string, 0, len(release.Files))
	for name := range release.Files {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if !fs.ValidPath(name) {
			return fmt.Errorf("invalid brand file %q", name)
		}
		info, err := root.Lstat(name)
		if err != nil || !info.Mode().IsRegular() {
			return fmt.Errorf("missing or invalid brand file %s", name)
		}
		f, err := root.Open(name)
		if err != nil {
			return err
		}
		h := sha256.New()
		_, err = io.Copy(h, f)
		f.Close()
		if err != nil {
			return err
		}
		if hex.EncodeToString(h.Sum(nil)) != release.Files[name] {
			return fmt.Errorf("%s differs from %s version %d", name, release.Brand, release.Version)
		}
	}
	return nil
}
