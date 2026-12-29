// Package assets names the offline runtime shared by local and dedicated
// verification. Build it explicitly. No job or listener downloads software.
package assets

import (
	_ "embed"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	browserclosure "github.com/vrooli/vrooli/packages/browser-closure"
)

//go:embed go.version
var compiler string

func Toolchain() string { return strings.TrimSpace(compiler) }

const (
	OwnerScenario  = "device-control"
	Browser        = "chrome-headless-shell-linux64"
	Executable     = "chrome-headless-shell"
	BrowserVersion = "159.0.8154.107"
	NodeVersion    = "v24.24.0"
	DriverVersion  = "1.65.0"
	AxeVersion     = "4.11.4"
	// Includes headless shell, unmodified Playwright core, Node, axe,
	// UI Health document geometry and licenses. Inspect before pinning.
	Pin = "1db446e80ca03a9a6cb7276bd984f52a82ed434b92e9afae84a233542ab6d937"
)

func Identity() browserclosure.RuntimeIdentity {
	return browserclosure.NewRuntimeIdentity("chrome", BrowserVersion, "playwright-core", DriverVersion, Pin)
}

// DesktopLaunch binds both executable paths to this build's reviewed pins.
// A valid digest alone cannot select another executable inside the release.
func DesktopLaunch(dir string) (browserclosure.Launch, error) {
	identity := Identity()
	launch, err := browserclosure.VerifyRelease(dir, &identity)
	if err != nil {
		return browserclosure.Launch{}, err
	}
	if launch.Browser != Browser+"/"+Executable {
		return browserclosure.Launch{}, errors.New("unexpected browser executable")
	}
	return launch, nil
}

type Paths struct {
	Core, Shell, Node, Axe, Geometry string
}

func CacheRoot() (string, error) {
	cache, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return CacheRootAt(cache), nil
}

// CacheRootAt locates the pinned verification assets in an isolated user cache.
func CacheRootAt(cache string) string {
	return filepath.Join(cache, "vrooli", OwnerScenario, "verification", Pin)
}

func Packaged(dir string) Paths {
	return Paths{
		Core:     filepath.Join(dir, "playwright"),
		Shell:    filepath.Join(dir, Browser),
		Node:     filepath.Join(dir, "node"),
		Axe:      filepath.Join(dir, "axe.min.js"),
		Geometry: filepath.Join(dir, "geometry.js"),
	}
}

func Verify(root string) (Paths, error) {
	p := Packaged(root)
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" || !filepath.IsAbs(root) {
		return Paths{}, errors.New("worker requires a Linux x64 asset directory")
	}
	for _, path := range []string{p.Node, filepath.Join(p.Shell, Executable)} {
		info, err := os.Lstat(path)
		if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0o700 {
			return Paths{}, fmt.Errorf("worker requires a private executable %s", filepath.Base(path))
		}
	}
	digest, err := browserclosure.ComputeRuntimeDigest(root)
	if err != nil || digest != Pin {
		return Paths{}, errors.New("worker assets differ from the qualified release")
	}
	return p, nil
}

// VariantRoot names the immutable browser payload in one retained release.
// A packaged worker and the local interactive driver both consume this root.
func VariantRoot(root, variant string) (string, error) {
	if !filepath.IsAbs(root) || !filepath.IsLocal(variant) || filepath.Base(variant) != variant || variant == "." {
		return "", errors.New("invalid browser payload location")
	}
	return filepath.Join(root, "verification/runtime", variant), nil
}
