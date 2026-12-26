package browserclosure

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

const RuntimeIdentitySchema = "v1"

var runtimeIdentityToken = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9.+_-]{0,63}$`)

// RuntimeIdentity is the single version and digest contract shared by the
// managed browser resource, Device Control closure transfer and desktop launch path.
// SHA256 covers every regular payload file in a closure tree, including file
// paths and modes. The manifest is stored outside the covered tree.
type RuntimeIdentity struct {
	SchemaVersion  string `json:"schema_version"`
	Engine         string `json:"engine"`
	BrowserVersion string `json:"browser_version"`
	Driver         string `json:"driver"`
	DriverVersion  string `json:"driver_version"`
	BundleVersion  string `json:"bundle_version"`
	SHA256         string `json:"sha256"`
}

func NewRuntimeIdentity(engine, browserVersion, driver, driverVersion, sha256 string) RuntimeIdentity {
	i := RuntimeIdentity{
		SchemaVersion: RuntimeIdentitySchema,
		Engine:        strings.TrimSpace(engine), BrowserVersion: strings.TrimSpace(browserVersion),
		Driver: strings.TrimSpace(driver), DriverVersion: strings.TrimSpace(driverVersion), SHA256: strings.TrimSpace(sha256),
	}
	i.BundleVersion = runtimeBundleVersion(i.Engine, i.BrowserVersion, i.Driver, i.DriverVersion)
	return i
}

func (i RuntimeIdentity) Validate() error {
	if i.SchemaVersion != RuntimeIdentitySchema {
		return fmt.Errorf("browser runtime identity schema must be %s", RuntimeIdentitySchema)
	}
	switch i.Engine {
	case "chromium", "chrome", "camoufox":
	default:
		return fmt.Errorf("unsupported browser runtime engine %q", i.Engine)
	}
	for label, value := range map[string]string{
		"browser version": i.BrowserVersion,
		"driver":          i.Driver,
		"driver version":  i.DriverVersion,
	} {
		if !runtimeIdentityToken.MatchString(value) {
			return fmt.Errorf("browser runtime %s must be a pinned path-safe token", label)
		}
	}
	for _, value := range []string{i.BrowserVersion, i.DriverVersion} {
		switch strings.ToLower(value) {
		case "latest", "stable", "current", "tip", "nightly":
			return fmt.Errorf("browser runtime versions must be immutable pins, not %q", value)
		}
	}
	if i.BundleVersion != runtimeBundleVersion(i.Engine, i.BrowserVersion, i.Driver, i.DriverVersion) || len(i.BundleVersion) > 255 || !validDigest(i.SHA256) {
		return fmt.Errorf("browser runtime bundle version or SHA-256 does not match its pinned pair")
	}
	return nil
}

func runtimeBundleVersion(engine, browserVersion, driver, driverVersion string) string {
	return fmt.Sprintf("br1-%s-%s-%s-%s", engine, browserVersion, driver, driverVersion)
}

func validDigest(digest string) bool {
	if len(digest) != sha256.Size*2 || strings.ToLower(digest) != digest {
		return false
	}
	_, err := hex.DecodeString(digest)
	return err == nil
}

// ComputeRuntimeDigest hashes every payload file by path, mode, size and bytes.
func ComputeRuntimeDigest(root string) (string, error) {
	return computeDigest(root, nil)
}

// Private caches and retained launches always hash the exact on-disk mode.
// A desktop installer must additionally enforce its uniform permission policy.
func computeDigest(root string, permissions func(os.FileMode) (os.FileMode, error)) (string, error) {
	rootInfo, err := os.Lstat(root)
	if err != nil {
		return "", err
	}
	if rootInfo.Mode()&os.ModeSymlink != 0 || !rootInfo.IsDir() {
		return "", fmt.Errorf("browser runtime digest root must be a real directory")
	}
	type fileEntry struct {
		path string
		mode os.FileMode
		size int64
		sum  string
	}
	entries := make([]fileEntry, 0)
	err = filepath.WalkDir(root, func(file string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if file == root {
			return nil
		}
		if entry.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("browser runtime digest rejects symlink: %s", file)
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		mode := info.Mode().Perm()
		if permissions != nil {
			if info.IsDir() {
				if mode&0022 != 0 {
					return fmt.Errorf("browser package directory is writable by other users")
				}
				return nil
			}
			mode, err = permissions(mode)
			if err != nil {
				return err
			}
		}
		if info.IsDir() {
			return nil
		}
		if info.Mode()&(os.ModeSetuid|os.ModeSetgid|os.ModeSticky) != 0 {
			return fmt.Errorf("browser runtime rejects special file permissions: %s", file)
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("browser runtime digest rejects non-regular file: %s", file)
		}
		rel, err := filepath.Rel(root, file)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if rel == "" || strings.HasPrefix(rel, "../") || filepath.IsAbs(rel) || strings.Contains(rel, "\\") {
			return fmt.Errorf("browser runtime digest encountered unsafe path %q", rel)
		}
		f, err := os.Open(file)
		if err != nil {
			return err
		}
		h := sha256.New()
		_, copyErr := io.Copy(h, f)
		closeErr := f.Close()
		if copyErr != nil {
			return copyErr
		}
		if closeErr != nil {
			return closeErr
		}
		entries = append(entries, fileEntry{path: rel, mode: mode, size: info.Size(), sum: hex.EncodeToString(h.Sum(nil))})
		return nil
	})
	if err != nil {
		return "", err
	}
	if len(entries) == 0 {
		return "", fmt.Errorf("browser runtime payload is empty")
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].path < entries[j].path })
	h := sha256.New()
	for _, entry := range entries {
		_, _ = fmt.Fprintf(h, "%d:%s:%04o:%d:%s\n", len(entry.path), entry.path, entry.mode, entry.size, entry.sum)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
