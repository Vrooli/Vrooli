package release

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"scenario-to-cloud/apierrors"
	"scenario-to-cloud/domain"
	"scenario-to-cloud/internal/filedigest"
)

// releaseScenarioBinaries compiles the Go components of every scenario that
// will run from the release. A release is deployed in artifact mode, so the
// target must receive executable API/UI binaries in the immutable bundle; it
// cannot be expected to rebuild scenario modules after extraction.
//
// Source-only modules (for example a Go module carried because another
// scenario replaces it locally) are not runtime scenarios and are not built.
func releaseScenarioBinaries(ctx context.Context, in BuildInputs, work string) (map[string][]byte, map[string]int64, []domain.ReleaseScenarioBinary, error) {
	scenarios, err := runtimeScenarioIDs(in)
	if err != nil {
		return nil, nil, nil, err
	}
	temp, err := os.MkdirTemp(work, ".scenario-binaries-")
	if err != nil {
		return nil, nil, nil, apierrors.Internal("create scenario binary work dir", err)
	}
	defer os.RemoveAll(temp)

	files := map[string][]byte{}
	modes := map[string]int64{}
	records := make([]domain.ReleaseScenarioBinary, 0)
	for _, scenarioID := range scenarios {
		scenarioRoot := filepath.Join(in.RepoRoot, "scenarios", scenarioID)
		manifestPath := filepath.Join(scenarioRoot, ".vrooli", "service.json")
		raw, err := os.ReadFile(manifestPath)
		if err != nil {
			if os.IsNotExist(err) {
				// Minimal fixture repositories may omit a service manifest;
				// they have no Go components to package.
				continue
			}
			return nil, nil, nil, apierrors.Internal("read scenario service manifest", err)
		}
		var manifest serviceComponentManifest
		if err := json.Unmarshal(raw, &manifest); err != nil {
			return nil, nil, nil, apierrors.Internal("parse scenario service manifest", err)
		}
		componentNames := make([]string, 0, len(manifest.Components))
		for name := range manifest.Components {
			componentNames = append(componentNames, name)
		}
		sort.Strings(componentNames)
		for _, name := range componentNames {
			component := manifest.Components[name]
			if strings.TrimSpace(component.Build.Kind) != "go_module" {
				continue
			}
			// Dependency UIs are intentionally excluded from mini bundles.
			if strings.EqualFold(strings.TrimSpace(component.Role), "ui") && scenarioID != in.Manifest.Scenario.ID && !containsString(in.Manifest.Bundle.UIScenarios, scenarioID) {
				continue
			}
			output, err := scenarioComponentOutput(scenarioRoot, scenarioID, name, component)
			if err != nil {
				return nil, nil, nil, apierrors.Internal("resolve scenario component output", err)
			}
			moduleDir := scenarioRoot
			if dir := strings.TrimSpace(component.Build.Dir); dir != "" {
				moduleDir = filepath.Join(scenarioRoot, filepath.FromSlash(dir))
			}
			entry := strings.TrimSpace(component.Build.Entry)
			if entry == "" {
				entry = "."
			}
			absoluteOutput := output
			if !filepath.IsAbs(absoluteOutput) {
				absoluteOutput = filepath.Join(scenarioRoot, filepath.FromSlash(absoluteOutput))
			}
			if err := os.MkdirAll(filepath.Dir(absoluteOutput), 0o755); err != nil {
				return nil, nil, nil, apierrors.Internal("create scenario binary output dir", err)
			}
			buildOutput := filepath.Join(temp, scenarioID+"-"+name)
			args := []string{"build", "-trimpath", "-buildvcs=false", "-ldflags=-buildid="}
			if tags := nonEmptyStrings(component.Build.Tags); len(tags) > 0 {
				args = append(args, "-tags="+strings.Join(tags, ","))
			}
			args = append(args, "-o", buildOutput, entry)
			cmd := exec.CommandContext(ctx, scenarioGoBinary(in), args...)
			cmd.Dir = moduleDir
			cmd.Env = scenarioBuildEnv(in.Platform)
			if out, err := cmd.CombinedOutput(); err != nil {
				return nil, nil, nil, apierrors.Newf(apierrors.CodeInternal, "build scenario %s component %s for %s: %v", scenarioID, name, in.Platform, err).
					WithDetail("output", strings.TrimSpace(string(out)))
			}
			contents, err := os.ReadFile(buildOutput)
			if err != nil {
				return nil, nil, nil, apierrors.Internal("read built scenario binary", err)
			}
			sum, size, err := filedigest.SHA256File(buildOutput)
			if err != nil {
				return nil, nil, nil, apierrors.Internal("hash built scenario binary", err)
			}
			rel, err := filepath.Rel(scenarioRoot, absoluteOutput)
			if err != nil || strings.HasPrefix(rel, "..") || filepath.IsAbs(rel) {
				return nil, nil, nil, apierrors.Internal("scenario component output escapes scenario root", fmt.Errorf("output %q", output))
			}
			bundlePath := filepath.ToSlash(filepath.Join("scenarios", scenarioID, rel))
			files[bundlePath] = contents
			modes[bundlePath] = 0o755
			moduleRel := ""
			if relModule, relErr := filepath.Rel(in.RepoRoot, moduleDir); relErr == nil && !strings.HasPrefix(relModule, "..") {
				moduleRel = filepath.ToSlash(relModule)
			}
			records = append(records, domain.ReleaseScenarioBinary{
				Scenario: scenarioID, Component: name, Path: bundlePath, SHA256: sum, SizeBytes: size,
				GOOS: in.Platform.GOOS, GOARCH: in.Platform.GOARCH, Package: entry, ModuleDir: moduleRel,
			})
		}
	}
	sort.Slice(records, func(i, j int) bool { return records[i].Path < records[j].Path })
	return files, modes, records, nil
}

type serviceComponentManifest struct {
	Components map[string]serviceComponent `json:"components"`
}

type serviceComponent struct {
	Role  string `json:"role"`
	Build struct {
		Kind   string   `json:"kind"`
		Dir    string   `json:"dir"`
		Entry  string   `json:"entry"`
		Output string   `json:"output"`
		Tags   []string `json:"tags"`
	} `json:"build"`
}

// runtimeScenarioIDs returns the target scenario, explicit manifest
// dependencies, and the dependency graph declared by their service manifests.
func runtimeScenarioIDs(in BuildInputs) ([]string, error) {
	seen := map[string]bool{}
	queue := []string{in.Manifest.Scenario.ID}
	queue = append(queue, in.Manifest.Dependencies.Scenarios...)
	ids := []string{}
	for len(queue) > 0 {
		id := strings.TrimSpace(queue[0])
		queue = queue[1:]
		if id == "" || id == "vrooli-autoheal" || seen[id] {
			continue
		}
		seen[id] = true
		ids = append(ids, id)
		raw, err := os.ReadFile(filepath.Join(in.RepoRoot, "scenarios", id, ".vrooli", "service.json"))
		if err != nil {
			continue
		}
		var doc struct {
			Dependencies struct {
				Scenarios map[string]struct {
					Enabled       *bool  `json:"enabled"`
					Required      bool   `json:"required"`
					StartupPolicy string `json:"startup_policy"`
				} `json:"scenarios"`
			} `json:"dependencies"`
		}
		if json.Unmarshal(raw, &doc) != nil {
			continue
		}
		for dependency, declaration := range doc.Dependencies.Scenarios {
			if declaration.Enabled != nil && !*declaration.Enabled {
				continue
			}
			// Optional try_start dependencies (for example AI conformance
			// evidence collectors) are not part of the required activation
			// closure. Only required or must_start scenarios ship binaries.
			if !declaration.Required && strings.TrimSpace(declaration.StartupPolicy) != "must_start" {
				continue
			}
			queue = append(queue, dependency)
		}
	}
	sort.Strings(ids)
	return ids, nil
}

func scenarioComponentOutput(scenarioRoot, scenarioID, componentName string, component serviceComponent) (string, error) {
	output := strings.TrimSpace(component.Build.Output)
	if output == "" {
		output = "{dir}/{scenario}-api{{ext}}"
	}
	output = strings.NewReplacer(
		"{dir}", strings.TrimSpace(component.Build.Dir),
		"{scenario}", scenarioID,
		"{component}", componentName,
		"{variant}", "live",
		"{{ext}}", "",
	).Replace(output)
	if strings.TrimSpace(output) == "" {
		return "", fmt.Errorf("component %q build output resolved empty", componentName)
	}
	if filepath.IsAbs(output) {
		return "", fmt.Errorf("component %q build output must be relative: %q", componentName, output)
	}
	cleaned := filepath.Clean(filepath.FromSlash(output))
	if cleaned == "." || strings.HasPrefix(cleaned, "..") {
		return "", fmt.Errorf("component %q build output escapes scenario root: %q", componentName, output)
	}
	return cleaned, nil
}

// scenarioBuildEnv uses the platform pins from buildEnv but permits the Go
// toolchain directive in a scenario module to select its required compiler.
func scenarioBuildEnv(platform Platform) []string {
	base := buildEnv(platform)
	out := make([]string, 0, len(base)+1)
	for _, entry := range base {
		if !strings.HasPrefix(entry, "GOTOOLCHAIN=") {
			out = append(out, entry)
		}
	}
	return append(out, "GOTOOLCHAIN=auto")
}

func scenarioGoBinary(in BuildInputs) string {
	if binary := strings.TrimSpace(in.NativeCLI.GoBinary); binary != "" {
		return binary
	}
	return "go"
}

func nonEmptyStrings(values []string) []string {
	out := make([]string, 0, len(values))
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func containsString(values []string, want string) bool {
	for _, value := range values {
		if strings.TrimSpace(value) == want {
			return true
		}
	}
	return false
}
