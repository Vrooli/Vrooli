package pipeline

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"github.com/vrooli/api-core/targetmodel"
	"github.com/vrooli/envkit-go"
	repocontract "github.com/vrooli/repo-contract-go"
)

// cleanServiceManifest is the small, shared part of the service manifest that
// names build owners. The lifecycle and app-package builders use the same
// declaration; reading it here avoids maintaining a scenario-specific file
// list for release candidates.
type cleanServiceManifest struct {
	Components map[string]struct {
		Role  string `json:"role"`
		Build struct {
			Kind string   `json:"kind"`
			Dir  string   `json:"dir"`
			Tags []string `json:"tags"`
		} `json:"build"`
	} `json:"components"`
	CLI *struct {
		Enabled bool `json:"enabled"`
		Adapter struct {
			Kind      string `json:"kind"`
			ModuleDir string `json:"module_dir"`
		} `json:"adapter"`
	} `json:"cli"`
	Dependencies struct {
		Scenarios map[string]struct {
			BundlePolicy string `json:"bundle_policy"`
		} `json:"scenarios"`
	} `json:"dependencies"`
}

type goModuleSource struct {
	dir   string
	label string
	tags  string
}

// Check verifies that the clean pinned checkout contains the source inputs
// needed by the target scenario before the candidate owner performs expensive
// UI or desktop packaging. It follows the scenario's declared build owners
// (components, CLI and embedded scenario peers) together with the shared
// repository and desktop runtime modules; it does not consult a working tree,
// a Go workspace, or a scenario-specific allowlist.
func (p CandidateProject) Check(ctx context.Context, root, scenario, platform string) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	root = filepath.Clean(root)
	if !filepath.IsAbs(root) {
		return errors.New("a pinned candidate source directory is required")
	}
	contractRel := filepath.ToSlash(filepath.Join(".vrooli", "repo-contract.json"))
	contract, err := repocontract.Load(repocontract.ContractPath(root))
	if err != nil {
		return fmt.Errorf("incomplete pinned source: load pinned repository contract %s: %w", contractRel, err)
	}
	if _, err := contract.RuntimeHomeEntry(root, repocontract.HomeKeyApps); err != nil {
		return fmt.Errorf("incomplete pinned source: pinned repository contract %s has no usable %q runtime-home entry: %w", contractRel, repocontract.HomeKeyApps, err)
	}
	goos, goarch, err := cleanCheckPlatform(platform)
	if err != nil {
		return err
	}
	checked := make(map[string]struct{})
	modules := make(map[string]goModuleSource)
	addModule := func(dir, label, tags string) {
		existing, ok := modules[dir]
		if !ok {
			modules[dir] = goModuleSource{dir: dir, label: label, tags: cleanTags(strings.Split(tags, ","))}
			return
		}
		existing.tags = cleanTags(strings.Split(strings.Trim(existing.tags+","+tags, ","), ","))
		modules[dir] = existing
	}
	addModule(root, "shared source repository", "")
	runtimeRoot, err := candidateRuntime(root).Resolve()
	if err != nil {
		return err
	}
	addModule(runtimeRoot, "scenario-to-desktop runtime", "")
	var visit func(string) error
	visit = func(name string) error {
		if !validCleanScenarioName(name) {
			return fmt.Errorf("invalid pinned target scenario %q", name)
		}
		if _, ok := checked[name]; ok {
			return nil
		}
		checked[name] = struct{}{}
		scenarioRoot := filepath.Join(root, "scenarios", name)
		manifestRel := filepath.ToSlash(filepath.Join("scenarios", name, ".vrooli", "service.json"))
		data, err := os.ReadFile(filepath.Join(scenarioRoot, ".vrooli", "service.json"))
		if err != nil {
			return fmt.Errorf("incomplete pinned source for scenario %q: read %s: %w", name, manifestRel, err)
		}
		var manifest cleanServiceManifest
		if err := json.Unmarshal(data, &manifest); err != nil {
			return fmt.Errorf("incomplete pinned source for scenario %q: parse %s: %w", name, manifestRel, err)
		}
		if len(manifest.Components) == 0 && (manifest.CLI == nil || !manifest.CLI.Enabled) {
			return fmt.Errorf("incomplete pinned source for scenario %q: no declared build components", name)
		}
		componentNames := make([]string, 0, len(manifest.Components))
		for componentName := range manifest.Components {
			componentNames = append(componentNames, componentName)
		}
		sort.Strings(componentNames)
		for _, componentName := range componentNames {
			component := manifest.Components[componentName]
			kind := strings.ToLower(strings.TrimSpace(component.Build.Kind))
			switch kind {
			case "go_module":
				dir, err := cleanSourceDir(root, scenarioRoot, name, "component "+fmt.Sprintf("%q", componentName), component.Build.Dir)
				if err != nil {
					return err
				}
				addModule(dir, fmt.Sprintf("%s component %q", name, componentName), strings.Join(component.Build.Tags, ","))
			case "pnpm_vite":
				if err := checkPNPMSource(root, scenarioRoot, name, componentName, component.Build.Dir); err != nil {
					return err
				}
			default:
				// Other kinds are owned by their registered lifecycle builder.
				// Still verify that their declared source directory exists so a
				// clean checkout cannot silently omit a whole component tree.
				if strings.TrimSpace(component.Build.Dir) != "" {
					if _, err := cleanSourceDir(root, scenarioRoot, name, "component "+fmt.Sprintf("%q", componentName), component.Build.Dir); err != nil {
						return err
					}
				}
			}
		}
		if manifest.CLI != nil && manifest.CLI.Enabled {
			switch strings.ToLower(strings.TrimSpace(manifest.CLI.Adapter.Kind)) {
			case "go_module":
				dir, err := cleanSourceDir(root, scenarioRoot, name, "CLI", manifest.CLI.Adapter.ModuleDir)
				if err != nil {
					return err
				}
				addModule(dir, fmt.Sprintf("%s CLI", name), "")
			default:
				return fmt.Errorf("incomplete pinned source for scenario %q: unsupported CLI build kind %q", name, manifest.CLI.Adapter.Kind)
			}
		}
		var peers []string
		for peer, dependency := range manifest.Dependencies.Scenarios {
			policy := strings.ToLower(strings.TrimSpace(dependency.BundlePolicy))
			if policy == "embed" {
				peers = append(peers, peer)
				continue
			}
			if policy == "either" {
				if _, err := os.Stat(filepath.Join(root, "scenarios", peer)); err == nil {
					peers = append(peers, peer)
				} else if !os.IsNotExist(err) {
					return fmt.Errorf("incomplete pinned source for scenario %q: inspect embedded peer %q: %w", name, peer, err)
				}
			}
		}
		sort.Strings(peers)
		for _, peer := range peers {
			if err := visit(peer); err != nil {
				return err
			}
		}
		return nil
	}
	if err := visit(scenario); err != nil {
		return err
	}
	ordered := make([]goModuleSource, 0, len(modules))
	for _, module := range modules {
		ordered = append(ordered, module)
	}
	sort.Slice(ordered, func(i, j int) bool { return ordered[i].dir < ordered[j].dir })
	for _, module := range ordered {
		if err := checkGoModuleSource(ctx, root, module, goos, goarch); err != nil {
			return err
		}
	}
	return nil
}

func cleanCheckPlatform(platform string) (string, string, error) {
	osName, arch, err := targetmodel.ProjectDesktopPlatform(platform)
	if err != nil {
		return "", "", fmt.Errorf("resolve clean source target %q: %w", platform, err)
	}
	if arch == "" {
		return "", "", fmt.Errorf("resolve clean source target %q: an architecture is required", platform)
	}
	goos := osName
	if osName == targetmodel.DesktopOSMac {
		goos = "darwin"
	}
	return goos, arch, nil
}

func validCleanScenarioName(name string) bool {
	name = strings.TrimSpace(name)
	return name != "" && name != "." && name != ".." && filepath.Base(name) == name && !strings.ContainsAny(name, `/\`)
}

func cleanSourceDir(root, scenarioRoot, scenario, owner, relative string) (string, error) {
	relative = strings.TrimSpace(relative)
	if relative == "" {
		return "", fmt.Errorf("incomplete pinned source for scenario %q %s: build directory is required", scenario, owner)
	}
	clean := filepath.Clean(filepath.FromSlash(relative))
	if !filepath.IsLocal(clean) {
		return "", fmt.Errorf("incomplete pinned source for scenario %q %s: build directory %q escapes the scenario source", scenario, owner, relative)
	}
	dir := filepath.Join(scenarioRoot, clean)
	rel, err := filepath.Rel(root, dir)
	if err != nil || !filepath.IsLocal(rel) {
		return "", fmt.Errorf("incomplete pinned source for scenario %q %s: build directory %q escapes the scenario source", scenario, owner, relative)
	}
	info, err := os.Stat(dir)
	if err != nil {
		return "", fmt.Errorf("incomplete pinned source for scenario %q %s: source directory %s: %w", scenario, owner, filepath.ToSlash(rel), err)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("incomplete pinned source for scenario %q %s: %s is not a directory", scenario, owner, filepath.ToSlash(rel))
	}
	return dir, nil
}

func checkPNPMSource(root, scenarioRoot, scenario, component, relative string) error {
	dir, err := cleanSourceDir(root, scenarioRoot, scenario, "component "+fmt.Sprintf("%q", component), relative)
	if err != nil {
		return err
	}
	for _, name := range []string{"package.json", "pnpm-lock.yaml"} {
		info, err := os.Lstat(filepath.Join(dir, name))
		if err != nil {
			return fmt.Errorf("incomplete pinned source for scenario %q component %q: %s is missing: %w", scenario, component, name, err)
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("incomplete pinned source for scenario %q component %q: %s is not a regular file", scenario, component, name)
		}
	}
	return nil
}

func checkGoModuleSource(ctx context.Context, root string, module goModuleSource, goos, goarch string) error {
	rel, err := filepath.Rel(root, module.dir)
	if err != nil {
		rel = module.dir
	}
	rel = filepath.ToSlash(rel)
	if info, err := os.Stat(filepath.Join(module.dir, "go.mod")); err != nil || !info.Mode().IsRegular() {
		if err == nil {
			err = errors.New("not a regular file")
		}
		return fmt.Errorf("incomplete pinned source for %s at %s: go.mod: %w", module.label, rel, err)
	}
	args := []string{"list", "-deps", "-mod=readonly", "-buildvcs=false"}
	if module.tags != "" {
		args = append(args, "-tags", module.tags)
	}
	args = append(args, "./...")
	cmd := exec.CommandContext(ctx, "go", args...)
	cmd.Dir = module.dir
	cmd.Env = envkit.Toolchain(envkit.WithOverlay(envkit.Env(os.Environ()), envkit.SameScenario, envkit.Env{
		"GOWORK=off",
		"GOOS=" + goos,
		"GOARCH=" + goarch,
		"CGO_ENABLED=0",
		"GOPROXY=off",
		"GOFLAGS=-mod=readonly",
	}), envkit.ToolchainOptions{})
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err = cmd.Run()
	if ctxErr := ctx.Err(); ctxErr != nil {
		return ctxErr
	}
	if err != nil {
		detail := strings.TrimSpace(stderr.String())
		if detail == "" {
			detail = strings.TrimSpace(stdout.String())
		}
		if detail == "" {
			detail = err.Error()
		}
		if len(detail) > 2000 {
			detail = detail[:2000] + "..."
		}
		return fmt.Errorf("incomplete pinned source for %s at %s: %s", module.label, rel, detail)
	}
	if strings.TrimSpace(stdout.String()) == "" {
		return fmt.Errorf("incomplete pinned source for %s at %s: no Go packages found", module.label, rel)
	}
	return nil
}

func cleanTags(tags []string) string {
	if len(tags) == 0 {
		return ""
	}
	unique := make(map[string]struct{}, len(tags))
	ordered := make([]string, 0, len(tags))
	for _, tag := range tags {
		tag = strings.TrimSpace(tag)
		if tag == "" {
			continue
		}
		if _, ok := unique[tag]; ok {
			continue
		}
		unique[tag] = struct{}{}
		ordered = append(ordered, tag)
	}
	sort.Strings(ordered)
	return strings.Join(ordered, ",")
}
