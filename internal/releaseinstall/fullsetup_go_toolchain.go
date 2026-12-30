package releaseinstall

import (
	"debug/buildinfo"
	"encoding/json"
	"fmt"
	"go/version"
	"io"
	"os"
	"path/filepath"
	"strings"

	vroolibuild "github.com/vrooli/vrooli/internal/buildinfo"
	"github.com/vrooli/vrooli/internal/hostreqkit"
	"golang.org/x/mod/modfile"
)

// Read the source requirement during the existing authenticated archive walk.
// The toolchain directive is a preference. Only the go directive sets a floor.
func sourceGoMinimum(reader io.Reader) (string, error) {
	const limit = 4 << 20
	data, err := io.ReadAll(io.LimitReader(reader, limit+1))
	if err != nil {
		return "", fmt.Errorf("read Vrooli/go.mod: %w", err)
	}
	if len(data) > limit {
		return "", fmt.Errorf("Vrooli/go.mod exceeds %d bytes", limit)
	}
	mod, err := modfile.ParseLax("Vrooli/go.mod", data, nil)
	if err != nil {
		return "", fmt.Errorf("parse authenticated Vrooli/go.mod: %w", err)
	}
	if mod.Go == nil {
		return "", nil
	}
	return "go" + mod.Go.Version, nil
}

// Inspect the reviewed tool, never invoke it. Running go in a checkout can
// download a toolchain before the user has approved any changes. Missing tools
// and unrecognized launchers remain the setup bootstrap's responsibility.
func fullSetupGoPrerequisite(minimum string, plan FullSetupPlan) *FullSetupBlocker {
	if !plan.Selection.RunSetup || minimum == "" {
		return nil
	}
	for _, dep := range plan.Dependencies {
		if dep.Name != "go" || !dep.Present || !filepath.IsAbs(dep.Detail) {
			continue
		}
		info, err := os.Stat(dep.Detail)
		if err != nil || !info.Mode().IsRegular() {
			return nil
		}
		driver, err := vroolibuild.ResolveGoToolchainInvocation(dep.Detail, os.Environ())
		if err != nil {
			return nil
		}
		binary, err := buildinfo.ReadFile(driver.Command)
		if err != nil || binary.Path != "cmd/go" {
			return nil
		}
		return goVersionBlocker(minimum, binary.GoVersion)
	}
	return nil
}

func goVersionBlocker(minimum, installed string) *FullSetupBlocker {
	if !version.IsValid(minimum) || !version.IsValid(installed) || version.Compare(installed, minimum) >= 0 {
		return nil
	}
	return &FullSetupBlocker{
		Code: "go-toolchain-too-old", Owner: "releaseinstall", Recoverable: true,
		Detail: fmt.Sprintf("This release needs Go %s or later. The selected version is Go %s.",
			strings.TrimPrefix(minimum, "go"), strings.TrimPrefix(installed, "go")),
	}
}

const sourceToolManifestLimit = 1 << 20

// relevantToolManifest identifies one selected bootstrap tool manifest inside
// the authenticated source archive walk.
func relevantToolManifest(clean string, relevant map[string]bool) (string, bool) {
	rest, ok := strings.CutPrefix(clean, "Vrooli/internal/tools/")
	if !ok {
		return "", false
	}
	name, file, ok := strings.Cut(rest, "/")
	if !ok || file != "tool.json" || name == "" || !relevant[name] {
		return "", false
	}
	return name, true
}

// sourceToolVersion reads one selected tool manifest with a bounded read.
// Legacy unpinned manifests report an unknown version instead of an error.
func sourceToolVersion(reader io.Reader, toolName string) (string, error) {
	const limit = sourceToolManifestLimit
	data, err := io.ReadAll(io.LimitReader(reader, limit+1))
	if err != nil {
		return "", fmt.Errorf("read Vrooli/internal/tools/%s/tool.json: %w", toolName, err)
	}
	if len(data) > limit {
		return "", fmt.Errorf("Vrooli/internal/tools/%s/tool.json exceeds %d bytes", toolName, limit)
	}
	var manifest hostreqkit.ToolManifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		return "", fmt.Errorf("parse authenticated Vrooli/internal/tools/%s/tool.json: %w", toolName, err)
	}
	if manifest.Name != toolName {
		return "", fmt.Errorf("authenticated Vrooli/internal/tools/%s/tool.json names tool %q", toolName, manifest.Name)
	}
	return safeToolVersion(manifest.Version), nil
}

// safeToolVersion keeps the reviewed pin printable and bounded for display.
// Empty or unsafe legacy values remain unknown.
func safeToolVersion(version string) string {
	version = strings.TrimSpace(version)
	if version == "" || len(version) > 64 {
		return ""
	}
	for _, r := range version {
		if r < 0x20 || r == 0x7f {
			return ""
		}
	}
	return version
}
