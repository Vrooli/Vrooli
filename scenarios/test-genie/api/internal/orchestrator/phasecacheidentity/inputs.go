package phasecacheidentity

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/vrooli/freshness-go/treedigest"
)

type packageManifest struct {
	Dependencies         map[string]string `json:"dependencies"`
	DevDependencies      map[string]string `json:"devDependencies"`
	OptionalDependencies map[string]string `json:"optionalDependencies"`
	PeerDependencies     map[string]string `json:"peerDependencies"`
}

// inputManifestIdentity composes the phase's target-scoped inputs with the
// exact installed contents of local Node packages declared by that target.
// A target's package.json and lockfile do not describe local file: package
// bytes, and its node_modules tree is intentionally outside the target digest.
func inputManifestIdentity(ctx context.Context, scenarioDir string, inputs []string, declared []treedigest.RootSpec, configuration map[string]string) (string, error) {
	selections := make([]treedigest.InputSelection, 0, len(inputs))
	for _, input := range inputs {
		input = strings.TrimSpace(strings.ReplaceAll(input, "\\", "/"))
		if input == "" || strings.HasPrefix(input, "!") {
			continue
		}
		// Existing phase scopes permit a glob to match no files. A later file
		// addition still changes the manifest; an empty initial scope remains a
		// valid (and stable) input set.
		selections = append(selections, treedigest.InputSelection{Glob: input})
	}
	if len(selections) == 0 {
		return "", fmt.Errorf("at least one phase input glob is required")
	}
	dependencies, err := localNodeDependencyRoots(scenarioDir)
	if err != nil {
		return "", err
	}
	dependencies = append(dependencies, declared...)
	manifest, err := treedigest.BuildInputManifestContext(ctx, treedigest.ManifestRequest{
		Primary:       treedigest.RootSpec{Name: "scenario", Path: scenarioDir, Selections: selections},
		Dependencies:  dependencies,
		Configuration: configuration,
	})
	if err != nil {
		return "", err
	}
	return manifest.Identity, nil
}

func localNodeDependencyRoots(scenarioDir string) ([]treedigest.RootSpec, error) {
	scenarioDir = strings.TrimSpace(scenarioDir)
	if scenarioDir == "" {
		return nil, fmt.Errorf("scenario input root is required")
	}
	scenarioDir, err := filepath.Abs(scenarioDir)
	if err != nil {
		return nil, fmt.Errorf("resolve scenario input root: %w", err)
	}
	manifests := make([]string, 0)
	err = filepath.WalkDir(scenarioDir, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() && path != scenarioDir && excludedScenarioDir(entry.Name()) {
			return filepath.SkipDir
		}
		if !entry.IsDir() && entry.Name() == "package.json" {
			manifests = append(manifests, path)
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("discover target package manifests: %w", err)
	}
	sort.Strings(manifests)

	roots := make([]treedigest.RootSpec, 0)
	seen := make(map[string]struct{})
	for _, manifestPath := range manifests {
		data, err := os.ReadFile(manifestPath)
		if err != nil {
			return nil, fmt.Errorf("read package manifest %q: %w", manifestPath, err)
		}
		var manifest packageManifest
		if err := json.Unmarshal(data, &manifest); err != nil {
			return nil, fmt.Errorf("parse package manifest %q: %w", manifestPath, err)
		}
		workspaceDir := filepath.Dir(manifestPath)
		workspaceRel, err := filepath.Rel(scenarioDir, workspaceDir)
		if err != nil {
			return nil, fmt.Errorf("relativize package workspace %q: %w", workspaceDir, err)
		}
		for _, group := range []map[string]string{manifest.Dependencies, manifest.DevDependencies, manifest.OptionalDependencies, manifest.PeerDependencies} {
			for name, version := range group {
				if !isLocalNodePackage(version) {
					continue
				}
				installed, err := findInstalledNodePackage(workspaceDir, scenarioDir, name)
				if err != nil {
					return nil, fmt.Errorf("resolve local Node dependency %q from %q: %w", name, manifestPath, err)
				}
				key := filepath.Clean(installed) + "\x00" + name
				if _, ok := seen[key]; ok {
					continue
				}
				seen[key] = struct{}{}
				files, err := materializedPackageFiles(installed)
				if err != nil {
					return nil, fmt.Errorf("enumerate local Node dependency %q: %w", name, err)
				}
				rootName := "node-package:" + filepath.ToSlash(workspaceRel) + ":" + name
				roots = append(roots, treedigest.RootSpec{Name: rootName, Path: installed, Files: files})
			}
		}
	}
	return roots, nil
}

func isLocalNodePackage(version string) bool {
	version = strings.TrimSpace(version)
	for _, prefix := range []string{"file:", "link:", "workspace:"} {
		if strings.HasPrefix(version, prefix) {
			return true
		}
	}
	return false
}

func findInstalledNodePackage(workspaceDir, scenarioDir, packageName string) (string, error) {
	packageName = filepath.FromSlash(strings.TrimSpace(packageName))
	cleanName := filepath.Clean(packageName)
	if packageName == "" || filepath.IsAbs(packageName) || cleanName != packageName || cleanName == "." || cleanName == ".." || strings.HasPrefix(cleanName, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("package name is invalid")
	}
	packageName = cleanName
	for dir := workspaceDir; ; dir = filepath.Dir(dir) {
		candidate := filepath.Join(dir, "node_modules", filepath.FromSlash(packageName))
		if info, err := os.Stat(candidate); err == nil && info.IsDir() {
			resolved, err := filepath.EvalSymlinks(candidate)
			if err != nil {
				return "", err
			}
			return filepath.Clean(resolved), nil
		} else if err != nil && !os.IsNotExist(err) {
			return "", err
		}
		if dir == scenarioDir {
			break
		}
		parent := filepath.Dir(dir)
		if parent == dir || !withinPath(scenarioDir, parent) {
			break
		}
	}
	return "", fmt.Errorf("installed package snapshot is missing")
}

func materializedPackageFiles(root string) ([]string, error) {
	files := make([]string, 0)
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() && path != root && excludedDependencyDir(entry.Name()) {
			return filepath.SkipDir
		}
		if path == root || entry.IsDir() {
			return nil
		}
		if entry.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("materialized package contains symlink %q", path)
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		files = append(files, filepath.ToSlash(rel))
		return nil
	})
	if err != nil {
		return nil, err
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("materialized package contains no regular files")
	}
	sort.Strings(files)
	return files, nil
}

func excludedDependencyDir(name string) bool {
	switch name {
	case ".git", "node_modules", "coverage", "data", "logs", "tmp", ".cache", "phase-cache":
		return true
	default:
		return false
	}
}

func excludedScenarioDir(name string) bool {
	if excludedDependencyDir(name) {
		return true
	}
	return name == "dist" || name == "build"
}

func withinPath(root, candidate string) bool {
	rel, err := filepath.Rel(root, candidate)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}
