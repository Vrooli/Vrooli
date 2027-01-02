package browserclosure

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func releaseFixture(t *testing.T) (string, Release) {
	t.Helper()
	root := t.TempDir()
	if err := os.Chmod(root, 0700); err != nil {
		t.Fatal(err)
	}
	for rel, text := range map[string]string{
		"runtime/chrome/shell":            "chrome",
		"runtime/node":                    "node",
		"runtime/playwright/package.json": `{"name":"playwright-core","version":"1.65.0"}`,
		"driver/" + Entry:                 "driver",
	} {
		name := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(name), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, []byte(text), 0700); err != nil {
			t.Fatal(err)
		}
	}
	hash := func(dir string) string {
		digest, err := ComputeRuntimeDigest(filepath.Join(root, dir))
		if err != nil {
			t.Fatal(err)
		}
		return digest
	}
	r := Release{Platform: HostPlatform(), Identity: NewRuntimeIdentity("chrome", "159.0.8154.107", "playwright-core", "1.65.0", hash(RuntimeDir)), Browser: "chrome/shell", DriverSHA256: hash(DriverDir)}
	writeDescriptor(t, root, r)
	return root, r
}

func writeDescriptor(t *testing.T, dir string, r Release) {
	t.Helper()
	payload, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, Descriptor), payload, 0600); err != nil {
		t.Fatal(err)
	}
}

func TestVerifiedReleaseIsSelfContained(t *testing.T) {
	root, release := releaseFixture(t)
	got, err := VerifyRelease(root, &release.Identity)
	if err != nil {
		t.Fatal(err)
	}
	if got.Executable != filepath.Join(root, "runtime/chrome/shell") || got.Interpreter != filepath.Join(root, "runtime/node") || got.Driver != filepath.Join(root, "driver") {
		t.Fatal(got)
	}
	proof := got.Evidence()
	if err = proof.Validate(); err != nil {
		t.Fatal(err)
	}
	payload, err := json.Marshal(proof)
	if err != nil || strings.Contains(string(payload), root) {
		t.Fatal("path leaked in receipt")
	}
	invalid := release.Identity
	invalid.SHA256 = strings.Repeat("0", 64)
	if _, err = VerifyRelease(root, &invalid); err == nil {
		t.Fatal("ignored supplied pin")
	}
	proof.DriverSHA256 = ""
	if proof.Validate() == nil {
		t.Fatal("accepted release without the driver")
	}
}

func TestVerifiedReleaseRejectsMalformedPackages(t *testing.T) {
	for name, change := range map[string]func(*Release){
		"foreign platform": func(r *Release) { r.Platform = "elsewhere" },
		"alias to node":    func(r *Release) { r.Browser = "node" },
		"traversal":        func(r *Release) { r.Browser = "../runtime/chrome/shell" },
		"absolute browser": func(r *Release) { r.Browser = "/usr/local/bin/chrome" },
		"unversioned driver": func(r *Release) {
			r.Identity = NewRuntimeIdentity("chrome", r.Identity.BrowserVersion, "playwright-core", "unknown", r.Identity.SHA256)
		},
		"version mismatch": func(r *Release) {
			r.Identity = NewRuntimeIdentity("chrome", r.Identity.BrowserVersion, "playwright-core", "9.9.9", r.Identity.SHA256)
		},
		"wrong driver": func(r *Release) { r.DriverSHA256 = strings.Repeat("0", 64) },
	} {
		t.Run(name, func(t *testing.T) {
			root, r := releaseFixture(t)
			change(&r)
			writeDescriptor(t, root, r)
			if _, err := VerifyRelease(root, nil); err == nil {
				t.Errorf("accepted %s", name)
			}
		})
	}
	for name, change := range map[string]func(string) error{
		"unexpected parent module": func(dir string) error { return os.Mkdir(filepath.Join(dir, "node_modules"), 0700) },
		"unexpected runtime file":  func(dir string) error { return os.WriteFile(filepath.Join(dir, "runtime/cache"), nil, 0600) },
		"driver symlink":           func(dir string) error { return os.Symlink("../runtime/node", filepath.Join(dir, "driver/link")) },
		"browser permissions":      func(dir string) error { return os.Chmod(filepath.Join(dir, "runtime/chrome/shell"), 0600) },
		"invalid descriptor":       func(dir string) error { return os.WriteFile(filepath.Join(dir, Descriptor), []byte("{"), 0600) },
		"driver mutation": func(dir string) error {
			return os.WriteFile(filepath.Join(dir, DriverDir, Entry), []byte("changed"), 0700)
		},
	} {
		t.Run(name, func(t *testing.T) {
			root, r := releaseFixture(t)
			if err := change(root); err != nil {
				t.Fatal(err)
			}
			if _, err := VerifyRelease(root, &r.Identity); err == nil {
				t.Errorf("accepted %s", name)
			}
		})
	}
}

// A package user can read immutable application files. Public executables
// must never be accepted by the strict private cache verifier.
func TestDesktopModesMatchInstallerWithoutWeakeningPrivateDigest(t *testing.T) {
	root, r := releaseFixture(t)
	if err := filepath.WalkDir(root, func(path string, e os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		mode := os.FileMode(0755)
		if e.Name() == Descriptor {
			mode = 0644
		}
		return os.Chmod(path, mode)
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := VerifyRelease(root, &r.Identity); err != nil {
		t.Fatal(err)
	}
	if digest, err := ComputeRuntimeDigest(filepath.Join(root, RuntimeDir)); err != nil || digest == r.Identity.SHA256 {
		t.Fatal("private hash accepted the public distribution", err)
	}
	for _, mode := range []os.FileMode{0700, 0775, 0777, 0644, 0755 | os.ModeSetuid} {
		if err := os.Chmod(filepath.Join(root, RuntimeDir, "node"), mode); err != nil {
			t.Fatal(err)
		}
		if _, err := VerifyRelease(root, &r.Identity); err == nil {
			t.Fatalf("accepted invalid installed executable mode %v", mode)
		}
	}
}
