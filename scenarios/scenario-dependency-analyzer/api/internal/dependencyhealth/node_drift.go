package dependencyhealth

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	healthv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-dependency-analyzer/v1/dependency_health"
)

// nodeDependencyDrift compares declared ranges with lockfile root specifiers.
// It compares ranges, not resolved versions, so repair cannot silently upgrade.
func nodeDependencyDrift(surface *healthv1.DependencyHealthSurface) ([]string, error) {
	root := packageRoot(surface)
	manifest, err := readNodeManifest(filepath.Join(root, "package.json"))
	if err != nil {
		return nil, err
	}
	manager := packageManagerForSurface(surface)
	lock, err := readLockSpecifiers(manager, filepath.Join(root, lockfileName(manager)))
	if err != nil {
		return nil, err
	}
	if len(lock) == 0 {
		// Older pnpm locks can omit root specifiers, but lockfile v9 still
		// carries enough importer/snapshot data to validate local file packages.
		if manager != "pnpm" {
			return nil, nil
		}
	}
	var drift []string
	if len(lock) > 0 {
		for name, want := range manifest {
			got, ok := lock[name]
			if !ok || strings.TrimSpace(got) != strings.TrimSpace(want) {
				drift = append(drift, name)
			}
		}
		for name := range lock {
			if _, ok := manifest[name]; !ok {
				drift = append(drift, name)
			}
		}
	}
	if manager == "pnpm" {
		localDrift, err := pnpmLocalRuntimeDependencyDrift(root, manifest)
		if err != nil {
			return nil, err
		}
		drift = append(drift, localDrift...)
	}
	sort.Strings(drift)
	return uniqueStrings(drift), nil
}

// pnpmLocalRuntimeDependencyDrift detects a lockfile class that root
// specifier comparisons cannot see: a local file dependency can keep the same
// file: range while its own runtime dependency graph changes. In that case
// pnpm's importer still matches package.json, but the consumer snapshot is
// stale and a frozen install refuses to proceed.
func pnpmLocalRuntimeDependencyDrift(root string, manifest map[string]string) ([]string, error) {
	lockPath := filepath.Join(root, "pnpm-lock.yaml")
	data, err := os.ReadFile(lockPath)
	if err != nil {
		return nil, fmt.Errorf("read pnpm lockfile %s: %w", lockPath, err)
	}
	var lock struct {
		Importers map[string]struct {
			Dependencies         map[string]pnpmImporterDependency `yaml:"dependencies"`
			DevDependencies      map[string]pnpmImporterDependency `yaml:"devDependencies"`
			OptionalDependencies map[string]pnpmImporterDependency `yaml:"optionalDependencies"`
		} `yaml:"importers"`
		Snapshots map[string]struct {
			Dependencies         map[string]string `yaml:"dependencies"`
			OptionalDependencies map[string]string `yaml:"optionalDependencies"`
		} `yaml:"snapshots"`
	}
	if err := yaml.Unmarshal(data, &lock); err != nil {
		return nil, fmt.Errorf("decode pnpm lockfile %s: %w", lockPath, err)
	}
	importer, ok := lock.Importers["."]
	if !ok || len(lock.Snapshots) == 0 {
		return nil, nil // Legacy/minimal fixtures have no comparable snapshot contract.
	}
	imports := map[string]pnpmImporterDependency{}
	for _, group := range []map[string]pnpmImporterDependency{importer.Dependencies, importer.DevDependencies, importer.OptionalDependencies} {
		for name, dep := range group {
			imports[name] = dep
		}
	}
	var drift []string
	for name, spec := range manifest {
		if !strings.HasPrefix(spec, "file:") {
			continue
		}
		dependency, ok := imports[name]
		if !ok || !strings.HasPrefix(dependency.Version, "file:") {
			continue
		}
		localRoot := filepath.Clean(filepath.Join(root, strings.TrimPrefix(spec, "file:")))
		localManifest, err := readNodeManifestParts(filepath.Join(localRoot, "package.json"))
		if err != nil {
			// Not every file: package is a Vrooli workspace package. Only inspect
			// local packages with a readable package manifest; other file links
			// remain governed by the package manager's ordinary lock behavior.
			if os.IsNotExist(err) {
				continue
			}
			return nil, err
		}
		snapshot, found := pnpmLocalSnapshot(name, dependency.Version, lock.Snapshots)
		if !found {
			drift = append(drift, name)
			continue
		}
		locked := map[string]struct{}{}
		for depName := range snapshot.Dependencies {
			locked[depName] = struct{}{}
		}
		for depName := range snapshot.OptionalDependencies {
			locked[depName] = struct{}{}
		}
		// pnpm may materialize auto-installed peers in snapshot dependencies;
		// peers are a separate manifest contract and are not runtime deps here.
		for depName := range localManifest.PeerDependencies {
			delete(locked, depName)
		}
		declared := map[string]struct{}{}
		for _, group := range []map[string]string{localManifest.Dependencies, localManifest.OptionalDependencies} {
			for depName := range group {
				declared[depName] = struct{}{}
			}
		}
		if !sameDependencyNames(declared, locked) {
			drift = append(drift, name)
		}
	}
	return uniqueStrings(drift), nil
}

type pnpmImporterDependency struct {
	Specifier string `yaml:"specifier"`
	Version   string `yaml:"version"`
}

func pnpmLocalSnapshot(name, version string, snapshots map[string]struct {
	Dependencies         map[string]string `yaml:"dependencies"`
	OptionalDependencies map[string]string `yaml:"optionalDependencies"`
}) (struct {
	Dependencies         map[string]string `yaml:"dependencies"`
	OptionalDependencies map[string]string `yaml:"optionalDependencies"`
}, bool) {
	prefix := name + "@" + version
	for key, snapshot := range snapshots {
		if key == prefix || strings.HasPrefix(key, prefix+"(") {
			return snapshot, true
		}
	}
	return struct {
		Dependencies         map[string]string `yaml:"dependencies"`
		OptionalDependencies map[string]string `yaml:"optionalDependencies"`
	}{}, false
}

func sameDependencyNames(left, right map[string]struct{}) bool {
	if len(left) != len(right) {
		return false
	}
	for name := range left {
		if _, ok := right[name]; !ok {
			return false
		}
	}
	return true
}

func readNodeManifest(path string) (map[string]string, error) {
	parts, err := readNodeManifestParts(path)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, group := range []map[string]string{parts.Dependencies, parts.DevDependencies, parts.OptionalDependencies, parts.PeerDependencies} {
		for name, spec := range group {
			out[name] = spec
		}
	}
	return out, nil
}

type nodeManifestParts struct {
	Dependencies         map[string]string `json:"dependencies"`
	DevDependencies      map[string]string `json:"devDependencies"`
	OptionalDependencies map[string]string `json:"optionalDependencies"`
	PeerDependencies     map[string]string `json:"peerDependencies"`
}

func readNodeManifestParts(path string) (nodeManifestParts, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nodeManifestParts{}, fmt.Errorf("read package manifest %s: %w", path, err)
	}
	var raw nodeManifestParts
	if err := json.Unmarshal(data, &raw); err != nil {
		return nodeManifestParts{}, fmt.Errorf("decode package manifest %s: %w", path, err)
	}
	return raw, nil
}

func readLockSpecifiers(manager, path string) (map[string]string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read %s lockfile: %w", manager, err)
	}
	switch manager {
	case "pnpm":
		if !strings.Contains(string(data), "specifiers:") {
			return map[string]string{}, nil
		}
		var raw struct {
			Specifiers map[string]string `yaml:"specifiers"`
		}
		if err := yaml.Unmarshal(data, &raw); err != nil {
			return nil, fmt.Errorf("decode pnpm lockfile %s: %w", path, err)
		}
		// Older pnpm lockfiles and intentionally minimal health fixtures may
		// omit root specifiers. They are not evidence of divergence; report
		// drift only when the lockfile actually records a comparable contract.
		if len(raw.Specifiers) == 0 {
			return map[string]string{}, nil
		}
		return raw.Specifiers, nil
	case "npm":
		var raw struct {
			Packages map[string]struct {
				Dependencies         map[string]string `json:"dependencies"`
				DevDependencies      map[string]string `json:"devDependencies"`
				OptionalDependencies map[string]string `json:"optionalDependencies"`
			} `json:"packages"`
		}
		if err := json.Unmarshal(data, &raw); err != nil {
			return nil, fmt.Errorf("decode npm lockfile %s: %w", path, err)
		}
		root := raw.Packages[""]
		out := map[string]string{}
		for _, group := range []map[string]string{root.Dependencies, root.DevDependencies, root.OptionalDependencies} {
			for name, spec := range group {
				out[name] = spec
			}
		}
		return out, nil
	default:
		return nil, fmt.Errorf("lockfile specifier drift is not supported for %s", manager)
	}
}

func lockfileName(manager string) string {
	switch manager {
	case "npm":
		return "package-lock.json"
	case "yarn":
		return "yarn.lock"
	default:
		return "pnpm-lock.yaml"
	}
}

func uniqueStrings(values []string) []string {
	out := values[:0]
	for _, value := range values {
		if len(out) == 0 || out[len(out)-1] != value {
			out = append(out, value)
		}
	}
	return out
}
