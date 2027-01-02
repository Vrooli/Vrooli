package phasecacheidentity

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/vrooli/freshness-go/treedigest"
	workspacepkg "test-genie/internal/orchestrator/workspace"
)

var cacheDependencyName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]*$`)

type declaredExternalInput struct {
	Name     string   `json:"name"`
	Path     string   `json:"path"`
	Inputs   []string `json:"inputs"`
	GoModule bool     `json:"go_module,omitempty"`
	Tags     []string `json:"tags,omitempty"`
}

type targetCacheConfiguration struct {
	Phases map[string]struct {
		ExternalInputs []declaredExternalInput `json:"external_inputs"`
	} `json:"phases"`
}

// configuredExternalInputs reads target-owned external input roots. A
// malformed declaration or unavailable root makes the phase uncacheable;
// silently dropping an input would make the cache identity unsound.
func configuredExternalInputs(env workspacepkg.Environment, phase string) ([]treedigest.RootSpec, map[string]string, error) {
	configPath := filepath.Join(env.ScenarioDir, ".vrooli", "testing.json")
	data, err := os.ReadFile(configPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil, nil
		}
		return nil, nil, fmt.Errorf("read cache input declarations: %w", err)
	}
	var config targetCacheConfiguration
	if err := json.Unmarshal(data, &config); err != nil {
		return nil, nil, fmt.Errorf("parse cache input declarations: %w", err)
	}
	var declarations []declaredExternalInput
	for name, settings := range config.Phases {
		if strings.EqualFold(strings.TrimSpace(name), strings.TrimSpace(phase)) {
			declarations = settings.ExternalInputs
			break
		}
	}
	if len(declarations) == 0 {
		return nil, nil, nil
	}
	repoRoot := strings.TrimSpace(env.PhysicalAppRoot)
	if repoRoot == "" {
		return nil, nil, fmt.Errorf("repository root is required for declared cache dependencies")
	}
	repoRoot, err = filepath.Abs(repoRoot)
	if err != nil {
		return nil, nil, fmt.Errorf("resolve cache dependency repository root: %w", err)
	}
	realRepoRoot, err := filepath.EvalSymlinks(repoRoot)
	if err != nil {
		return nil, nil, fmt.Errorf("resolve cache dependency repository root: %w", err)
	}
	dependencies := make([]treedigest.RootSpec, 0, len(declarations))
	seenNames := make(map[string]struct{}, len(declarations))
	canonical, err := json.Marshal(declarations)
	if err != nil {
		return nil, nil, fmt.Errorf("encode cache dependency declarations: %w", err)
	}
	for _, declaration := range declarations {
		name := strings.TrimSpace(declaration.Name)
		if !cacheDependencyName.MatchString(name) {
			return nil, nil, fmt.Errorf("cache dependency name %q is invalid", declaration.Name)
		}
		if _, exists := seenNames[name]; exists {
			return nil, nil, fmt.Errorf("cache dependency name %q is duplicated", name)
		}
		seenNames[name] = struct{}{}
		rootRel := filepath.Clean(filepath.FromSlash(strings.TrimSpace(declaration.Path)))
		if rootRel == "" || filepath.IsAbs(rootRel) || rootRel == ".." || strings.HasPrefix(rootRel, ".."+string(filepath.Separator)) {
			return nil, nil, fmt.Errorf("cache dependency %q path must stay within the repository", name)
		}
		rootPath := filepath.Join(repoRoot, rootRel)
		realRoot, err := filepath.EvalSymlinks(rootPath)
		if err != nil {
			return nil, nil, fmt.Errorf("resolve cache dependency %q: %w", name, err)
		}
		if !withinPath(realRepoRoot, realRoot) {
			return nil, nil, fmt.Errorf("cache dependency %q resolves outside the repository", name)
		}
		if len(declaration.Inputs) == 0 && !declaration.GoModule {
			return nil, nil, fmt.Errorf("cache dependency %q must declare input globs or a Go module", name)
		}
		if len(declaration.Inputs) > 0 {
			selections := make([]treedigest.InputSelection, 0, len(declaration.Inputs))
			for _, input := range declaration.Inputs {
				pattern := strings.TrimSpace(strings.ReplaceAll(input, "\\", "/"))
				if pattern == "" || strings.HasPrefix(pattern, "!") || filepath.IsAbs(pattern) || hasParentSegment(pattern) {
					return nil, nil, fmt.Errorf("cache dependency %q has invalid input glob %q", name, input)
				}
				selections = append(selections, treedigest.InputSelection{Glob: pattern, Required: true})
			}
			dependencies = append(dependencies, treedigest.RootSpec{
				Name: "target-cache-dependency:" + name, Path: realRoot, Selections: selections,
			})
		}
		if declaration.GoModule {
			moduleRoots, err := goModuleInputRoots(realRepoRoot, realRoot, name, declaration.Tags)
			if err != nil {
				return nil, nil, fmt.Errorf("resolve Go cache dependency %q: %w", name, err)
			}
			dependencies, err = mergeGoModuleRoots(dependencies, moduleRoots)
			if err != nil {
				return nil, nil, err
			}
		}
	}
	return dependencies, map[string]string{
		"phase":           strings.TrimSpace(phase),
		"external_inputs": string(canonical),
	}, nil
}

func mergeGoModuleRoots(existing, incoming []treedigest.RootSpec) ([]treedigest.RootSpec, error) {
	indices := make(map[string]int, len(existing))
	for i, root := range existing {
		if strings.HasPrefix(root.Name, "local-go-module:") {
			indices[root.Name] = i
		}
	}
	for _, root := range incoming {
		index, found := indices[root.Name]
		if !found {
			indices[root.Name] = len(existing)
			existing = append(existing, root)
			continue
		}
		if filepath.Clean(existing[index].Path) != filepath.Clean(root.Path) {
			return nil, fmt.Errorf("Go module input root %q resolved to multiple paths", root.Name)
		}
		seen := make(map[string]struct{}, len(existing[index].Files)+len(root.Files))
		for _, file := range existing[index].Files {
			seen[file] = struct{}{}
		}
		for _, file := range root.Files {
			seen[file] = struct{}{}
		}
		files := make([]string, 0, len(seen))
		for file := range seen {
			files = append(files, file)
		}
		sort.Strings(files)
		existing[index].Files = files
	}
	return existing, nil
}

func hasParentSegment(pattern string) bool {
	for _, segment := range strings.Split(filepath.ToSlash(pattern), "/") {
		if segment == ".." {
			return true
		}
	}
	return false
}
