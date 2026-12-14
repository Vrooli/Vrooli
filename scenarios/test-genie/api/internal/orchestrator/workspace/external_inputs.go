package workspace

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	scenariovalidationv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-validation/v1"
)

var externalInputName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]*$`)

type externalInputDeclaration struct {
	Name     string   `json:"name"`
	Path     string   `json:"path"`
	Inputs   []string `json:"inputs"`
	GoModule bool     `json:"go_module"`
	Tags     []string `json:"tags"`
}

type externalInputConfig struct {
	Phases map[string]struct {
		ExternalInputs []externalInputDeclaration `json:"external_inputs"`
	} `json:"phases"`
}

// PhaseExternalInputs returns validated repository-relative input roots for a
// provider phase. The provider receives declarations, not a caller-computed
// digest, and remains responsible for hashing them into its evidence identity.
func PhaseExternalInputs(scenarioDir, repoRoot, phase string) ([]*scenariovalidationv1.ExternalInputRoot, error) {
	configPath := filepath.Join(scenarioDir, ".vrooli", "testing.json")
	data, err := os.ReadFile(configPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("read external input declarations: %w", err)
	}
	var config externalInputConfig
	if err := json.Unmarshal(data, &config); err != nil {
		return nil, fmt.Errorf("parse external input declarations: %w", err)
	}
	var declarations []externalInputDeclaration
	for name, settings := range config.Phases {
		if strings.EqualFold(strings.TrimSpace(name), strings.TrimSpace(phase)) {
			for _, dependency := range settings.ExternalInputs {
				declarations = append(declarations, dependency)
			}
			break
		}
	}
	if len(declarations) == 0 {
		return nil, nil
	}
	repoRoot = strings.TrimSpace(repoRoot)
	if repoRoot == "" {
		return nil, fmt.Errorf("repository root is required for external inputs")
	}
	repoRoot, err = filepath.Abs(repoRoot)
	if err != nil {
		return nil, fmt.Errorf("resolve repository root for external inputs: %w", err)
	}
	realRepoRoot, err := filepath.EvalSymlinks(repoRoot)
	if err != nil {
		return nil, fmt.Errorf("resolve repository root for external inputs: %w", err)
	}
	inputs := make([]*scenariovalidationv1.ExternalInputRoot, 0, len(declarations))
	seen := make(map[string]struct{}, len(declarations))
	for _, declaration := range declarations {
		name := strings.TrimSpace(declaration.Name)
		if !externalInputName.MatchString(name) {
			return nil, fmt.Errorf("external input name %q is invalid", declaration.Name)
		}
		if _, ok := seen[name]; ok {
			return nil, fmt.Errorf("external input name %q is duplicated", name)
		}
		seen[name] = struct{}{}
		rootRel := filepath.Clean(filepath.FromSlash(strings.TrimSpace(declaration.Path)))
		if rootRel == "." || filepath.IsAbs(rootRel) || rootRel == ".." || strings.HasPrefix(rootRel, ".."+string(filepath.Separator)) {
			return nil, fmt.Errorf("external input %q path must stay within the repository", name)
		}
		realRoot, err := filepath.EvalSymlinks(filepath.Join(repoRoot, rootRel))
		if err != nil {
			return nil, fmt.Errorf("resolve external input %q: %w", name, err)
		}
		if !pathWithin(realRepoRoot, realRoot) {
			return nil, fmt.Errorf("external input %q resolves outside the repository", name)
		}
		if len(declaration.Inputs) == 0 {
			return nil, fmt.Errorf("external input %q has no input globs", name)
		}
		patterns := make([]string, 0, len(declaration.Inputs))
		for _, raw := range declaration.Inputs {
			pattern := strings.TrimSpace(strings.ReplaceAll(raw, "\\", "/"))
			if pattern == "" || strings.HasPrefix(pattern, "!") || filepath.IsAbs(pattern) || hasParentPathSegment(pattern) {
				return nil, fmt.Errorf("external input %q has invalid glob %q", name, raw)
			}
			patterns = append(patterns, pattern)
		}
		sort.Strings(patterns)
		inputs = append(inputs, &scenariovalidationv1.ExternalInputRoot{
			Name: name, Path: filepath.ToSlash(rootRel), Inputs: patterns,
		})
		if declaration.GoModule {
			moduleRoots, err := GoModuleInputRoots(realRepoRoot, realRoot, name, declaration.Tags)
			if err != nil {
				return nil, fmt.Errorf("resolve Go external input %q: %w", name, err)
			}
			for _, moduleRoot := range moduleRoots {
				moduleRel, err := filepath.Rel(realRepoRoot, moduleRoot.Path)
				if err != nil || moduleRel == ".." || strings.HasPrefix(moduleRel, ".."+string(filepath.Separator)) || filepath.IsAbs(moduleRel) {
					return nil, fmt.Errorf("Go external input root %q escapes the repository", moduleRoot.Path)
				}
				moduleName := "go-module." + name + "." + strings.ReplaceAll(filepath.ToSlash(moduleRel), "/", ".")
				inputs = append(inputs, &scenariovalidationv1.ExternalInputRoot{
					Name: moduleName, Path: filepath.ToSlash(moduleRel), Files: append([]string(nil), moduleRoot.Files...),
				})
			}
		}
	}
	sort.Slice(inputs, func(i, j int) bool { return inputs[i].GetName() < inputs[j].GetName() })
	return inputs, nil
}

func pathWithin(root, candidate string) bool {
	rel, err := filepath.Rel(root, candidate)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func hasParentPathSegment(path string) bool {
	for _, segment := range strings.Split(filepath.ToSlash(path), "/") {
		if segment == ".." {
			return true
		}
	}
	return false
}
