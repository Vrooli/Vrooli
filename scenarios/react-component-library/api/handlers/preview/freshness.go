package preview

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// RenderingDigest fingerprints everything besides the harness code and the
// component's own source that decides how a story paints in the browser a
// component test drives: the design-system CSS the page inlines for the
// default kit (shared token vocabulary, kit tokens, compiled utilities) and
// the React runtime it mounts the story with (the pin, the set of runtimes the
// server will vendor, and the versions actually installed). A token or contrast
// change, or a React upgrade, therefore moves every stored size, contrast and
// clip verdict from current to stale.
//
// It reads the same cached composition the page serves, so it follows an edit
// to a stylesheet without a restart. An unavailable stylesheet hashes as such:
// a report taken without the design system never matches one taken with it.
func RenderingDigest(repoRoot string) string {
	return renderingDigest(repoRoot, defaultReactRuntimeVersion)
}

func renderingDigest(repoRoot, reactPin string) string {
	sum := sha256.New()
	section := func(name, body string) {
		sum.Write([]byte(name))
		sum.Write([]byte{0})
		sum.Write([]byte(body))
		sum.Write([]byte{0})
	}
	css, err := previewDesignSystemCSS(repoRoot, defaultPreviewKit)
	if err != nil {
		css = "unavailable"
	}
	section("design-css:"+defaultPreviewKit, css)
	section("react-pin", reactPin)
	vendored := make([]string, 0, len(vendoredReactRuntimeVersions))
	for version := range vendoredReactRuntimeVersions {
		vendored = append(vendored, version)
	}
	sort.Strings(vendored)
	section("react-vendored", strings.Join(vendored, ","))
	for _, name := range []string{"react", "react-dom"} {
		section("installed:"+name, installedUIModuleVersion(repoRoot, name))
	}
	return hex.EncodeToString(sum.Sum(nil))
}

// installedUIModuleVersion is the version of a package under the scenario's
// ui/node_modules, the tree the vendored React runtime is bundled from. It is
// empty when the package is not installed.
func installedUIModuleVersion(repoRoot, name string) string {
	raw, err := os.ReadFile(filepath.Join(repoRoot, "scenarios", "react-component-library", "ui", "node_modules", name, "package.json"))
	if err != nil {
		return ""
	}
	var pkg struct {
		Version string `json:"version"`
	}
	if json.Unmarshal(raw, &pkg) != nil {
		return ""
	}
	return strings.TrimSpace(pkg.Version)
}
