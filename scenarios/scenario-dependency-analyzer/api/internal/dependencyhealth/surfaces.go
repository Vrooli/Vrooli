package dependencyhealth

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/vrooli/api-core/codefacts"

	factsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/code-facts/v1/facts"
	healthv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-dependency-analyzer/v1/dependency_health"
)

type surfaceInventory struct {
	Surfaces       []*healthv1.DependencyHealthSurface
	DegradedReason string
}

type codeFactsSurfaceDiscoverer struct{}

func (codeFactsSurfaceDiscoverer) Discover(ctx context.Context, scenario, scenarioDir, repoRoot string, useCache bool) (surfaceInventory, error) {
	report, err := (codefacts.Client{}).Describe(ctx, codefacts.SurfaceInventoryRequest(&factsv1.CodeTarget{
		Kind:     factsv1.TargetKind_TARGET_KIND_SCENARIO,
		Scenario: scenario,
		Path:     scenarioDir,
		RepoRoot: repoRoot,
	}, useCache))
	if err != nil {
		return fallbackSurfaceInventory(scenarioDir, fmt.Sprintf("Code Facts unavailable: %v", err)), nil
	}
	return surfacesFromCodeFacts(report, scenarioDir), nil
}

func surfacesFromCodeFacts(report *factsv1.CodeFactsReport, scenarioDir string) surfaceInventory {
	if report == nil {
		return fallbackSurfaceInventory(scenarioDir, "Code Facts returned an empty report")
	}
	projection := codefacts.ProjectSurfaces(report, scenarioDir)
	var surfaces []*healthv1.DependencyHealthSurface
	for _, src := range projection.Surfaces {
		language := src.Language
		kind, status := src.Kind, src.Status
		if kind == "unspecified" {
			kind = "unknown"
		}
		if status == "unspecified" {
			status = "unknown"
		}
		if strings.TrimSpace(language) != "" {
			language = normalizedLanguage(language)
		} else {
			language = languageFromRoot(src.Path)
		}
		surfaces = append(surfaces, &healthv1.DependencyHealthSurface{
			Id: firstNonEmpty(src.ID, filepath.Base(src.Path)), Kind: kind, Language: language,
			Framework: frameworkFromRoot(src.Path), RootPath: src.Path,
			ParseUnitRoot: src.ParseUnitRoot, ConfigPath: src.ConfigPath, Status: status,
			PackageManager: packageManagerFromRoot(src.Path), Confidence: src.Confidence,
		})
	}
	if len(surfaces) == 0 {
		return fallbackSurfaceInventory(scenarioDir, "Code Facts returned no surfaces")
	}
	sort.Slice(surfaces, func(i, j int) bool { return surfaces[i].GetId() < surfaces[j].GetId() })
	return surfaceInventory{Surfaces: surfaces}
}

func fallbackSurfaceInventory(scenarioDir, reason string) surfaceInventory {
	var surfaces []*healthv1.DependencyHealthSurface
	for _, spec := range []struct {
		id   string
		kind string
		dir  string
	}{
		{id: "api", kind: "api", dir: "api"},
		{id: "cli", kind: "cli", dir: "cli"},
		{id: "ui", kind: "ui", dir: "ui"},
	} {
		root := filepath.Join(scenarioDir, spec.dir)
		if !dirExists(root) {
			continue
		}
		surfaces = append(surfaces, &healthv1.DependencyHealthSurface{
			Id:             spec.id,
			Kind:           spec.kind,
			Language:       languageFromRoot(root),
			Framework:      frameworkFromRoot(root),
			RootPath:       root,
			ParseUnitRoot:  root,
			ConfigPath:     configPathFromRoot(root),
			Status:         "known",
			PackageManager: packageManagerFromRoot(root),
			Confidence:     0.4,
		})
	}
	return surfaceInventory{Surfaces: surfaces, DegradedReason: reason}
}

func normalizedLanguage(language string) string {
	value := strings.ToLower(strings.TrimSpace(language))
	switch value {
	case "js", "javascript":
		return "javascript"
	case "ts", "typescript":
		return "typescript"
	case "py", "python3":
		return "python"
	default:
		return value
	}
}

func languageFromRoot(root string) string {
	switch {
	case fileExists(filepath.Join(root, "go.mod")):
		return "go"
	case fileExists(filepath.Join(root, "tsconfig.json")):
		return "typescript"
	case fileExists(filepath.Join(root, "package.json")):
		return "javascript"
	case fileExists(filepath.Join(root, "pyproject.toml")), fileExists(filepath.Join(root, "requirements.txt")):
		return "python"
	default:
		return "unknown"
	}
}

func frameworkFromRoot(root string) string {
	data, err := os.ReadFile(filepath.Join(root, "package.json"))
	if err != nil {
		return ""
	}
	text := string(data)
	switch {
	case strings.Contains(text, `"vite"`) && strings.Contains(text, `"react"`):
		return "react-vite"
	case strings.Contains(text, `"react"`):
		return "react"
	case strings.Contains(text, `"vite"`):
		return "vite"
	default:
		return "node"
	}
}

func packageManagerFromRoot(root string) string {
	switch {
	case fileExists(filepath.Join(root, "pnpm-lock.yaml")):
		return "pnpm"
	case fileExists(filepath.Join(root, "package-lock.json")):
		return "npm"
	case fileExists(filepath.Join(root, "yarn.lock")):
		return "yarn"
	case fileExists(filepath.Join(root, "go.mod")):
		return "go"
	case fileExists(filepath.Join(root, "poetry.lock")), fileExists(filepath.Join(root, "pyproject.toml")):
		return "poetry"
	case fileExists(filepath.Join(root, "requirements.txt")):
		return "pip"
	default:
		return ""
	}
}

func packageManagerForSurface(surface *healthv1.DependencyHealthSurface) string {
	if manager := strings.TrimSpace(surface.GetPackageManager()); manager != "" {
		return manager
	}
	return "pnpm"
}

func configPathFromRoot(root string) string {
	for _, name := range []string{"go.mod", "tsconfig.json", "package.json", "pyproject.toml", "requirements.txt"} {
		path := filepath.Join(root, name)
		if fileExists(path) {
			return path
		}
	}
	return ""
}
