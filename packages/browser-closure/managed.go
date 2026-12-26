// Package browserclosure verifies the executable browser payload before a
// desktop bundle is accepted, launched or described to an agent.
package browserclosure

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

const (
	BrowserRoot = "resources/managed-browser"
	RuntimeDir  = "runtime"
	DriverDir   = "driver"
	Entry       = "dist/server.js"
	Descriptor  = "release.json"
)

// Release is generated during staging. The executable and the Playwright
// library it runs against live inside the same immutable runtime as Node.
// DriverSHA256 binds the scenario's compiled entry and its browser scripts.
// A descriptor establishes integrity, not publisher identity.
type Release struct {
	Platform     string          `json:"platform"`
	Identity     RuntimeIdentity `json:"runtime_identity"`
	Browser      string          `json:"browser"`
	DriverSHA256 string          `json:"driver_sha256"`
}

type Launch struct {
	Release
	Root        string
	Executable  string
	Interpreter string
	Driver      string
}

func HostPlatform() string { return runtime.GOOS + "-" + runtime.GOARCH }

// VerifyRelease accepts one self-contained package. Callers with an approved
// release pin must pass it, even when the package has already been inspected.
func VerifyRelease(dir string, pin *RuntimeIdentity) (Launch, error) {
	var empty Launch
	root, err := filepath.Abs(dir)
	if err != nil {
		return empty, err
	}
	if info, err := os.Lstat(root); err != nil || !info.IsDir() || info.Mode().Perm()&0022 != 0 {
		return empty, errors.New("missing browser package directory")
	}
	files, err := os.ReadDir(root)
	if err != nil || len(files) != 3 {
		return empty, errors.New("browser package must contain only its descriptor, runtime and driver")
	}
	marker, err := os.Lstat(filepath.Join(root, Descriptor))
	if err != nil || !marker.Mode().IsRegular() || (marker.Mode().Perm() != 0600 && marker.Mode().Perm() != 0644) {
		return empty, errors.New("invalid browser release descriptor mode")
	}
	permissions := desktopPermissions(marker.Mode().Perm())
	var release Release
	if err := readJSON(filepath.Join(root, Descriptor), &release); err != nil {
		return empty, err
	}
	identity := release.Identity
	if release.Platform != HostPlatform() || identity.Validate() != nil || identity.Engine != "chrome" ||
		(pin != nil && identity != *pin) {
		return empty, errors.New("browser and driver release mismatch")
	}
	if err := (Launch{Release: release}).Evidence().Validate(); err != nil {
		return empty, err
	}
	if !filepath.IsLocal(release.Browser) || release.Browser == "node" || filepath.ToSlash(filepath.Clean(release.Browser)) != release.Browser || strings.Contains(release.Browser, "\\") {
		return empty, errors.New("invalid browser executable path")
	}
	payload := filepath.Join(root, RuntimeDir)
	launch := Launch{Release: release, Root: payload, Executable: filepath.Join(payload, release.Browser), Interpreter: filepath.Join(payload, "node"), Driver: filepath.Join(root, DriverDir)}
	for _, p := range []string{launch.Executable, launch.Interpreter, filepath.Join(launch.Driver, Entry)} {
		info, err := os.Lstat(p)
		if err != nil || !info.Mode().IsRegular() || info.Size() == 0 || (runtime.GOOS != "windows" && p != filepath.Join(launch.Driver, Entry) && info.Mode().Perm()&0111 == 0) {
			return empty, fmt.Errorf("missing or invalid packaged file %s", filepath.Base(p))
		}
	}
	for _, tree := range []struct{ dir, expected string }{{launch.Driver, release.DriverSHA256}, {payload, identity.SHA256}} {
		info, err := os.Lstat(tree.dir)
		if err != nil || !info.IsDir() || info.Mode().Perm()&0022 != 0 {
			return empty, errors.New("invalid browser package directory permissions")
		}
		digest, err := computeDigest(tree.dir, permissions)
		if err != nil || digest != tree.expected {
			return empty, fmt.Errorf("browser package %s digest mismatch", filepath.Base(tree.dir))
		}
	}
	var library struct{ Name, Version string }
	if err := readJSON(filepath.Join(payload, "playwright", "package.json"), &library); err != nil {
		return empty, err
	}
	if library.Name != identity.Driver || library.Version != identity.DriverVersion {
		return empty, errors.New("Playwright package disagrees with verified release")
	}
	return launch, nil
}

func readJSON(path string, dest any) error {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 1<<20 {
		return fmt.Errorf("invalid browser package %s", filepath.Base(path))
	}
	b, err := os.ReadFile(path)
	if err != nil || json.Unmarshal(b, dest) != nil {
		return fmt.Errorf("cannot read browser package %s", filepath.Base(path))
	}
	return nil
}

// The builder seals owner-only artifacts (0600/0700). Electron publishes
// those files read-only to other users (0644/0755). Accept exactly one such
// pair per package, including the descriptor. Verify the original owner bits,
// including executability, in the same digest as the private runtime.
func desktopPermissions(data os.FileMode) func(os.FileMode) (os.FileMode, error) {
	executable := os.FileMode(0700)
	if data == 0644 {
		executable = 0755
	}
	return func(mode os.FileMode) (os.FileMode, error) {
		switch mode {
		case data:
			return 0600, nil
		case executable:
			return 0700, nil
		default:
			return 0, errors.New("inconsistent desktop browser permissions")
		}
	}
}
