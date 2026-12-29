// Package uibuild resolves UI build inputs from a verified source checkout.
package uibuild

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
)

// Package describes a governed local UI dependency. Build contains the
// lifecycle.build argument vectors to execute from packages/<Name>.
type Package struct {
	Name  string
	Build [][]string
}

// Requirements resolves file dependencies and lifecycle.requires in build
// order. Mini-repositories include generated bindings but exclude installed
// dependencies. Read only the manifests in this snapshot.
func Requirements(root string, sections ...map[string]string) ([]Package, error) {
	tree, err := os.OpenRoot(root)
	if err != nil {
		return nil, err
	}
	defer tree.Close()
	var direct []string
	for _, deps := range sections {
		for _, spec := range deps {
			if !strings.HasPrefix(spec, "file:") {
				continue
			}
			name, ok := strings.CutPrefix(spec, "file:../../../packages/")
			if !ok {
				return nil, fmt.Errorf("pinned UI dependency is outside packages: %s", spec)
			}
			if name == "proto/gen/typescript" {
				if _, err := tree.Stat(filepath.Join("packages", name, "package.json")); err != nil {
					return nil, fmt.Errorf("missing generated proto bindings: %w", err)
				}
				continue
			}
			direct = append(direct, name)
		}
	}
	sort.Strings(direct)
	var order []Package
	visited := make(map[string]bool)
	var visit func(string) error
	visit = func(name string) error {
		if name == "" || strings.Trim(name, "abcdefghijklmnopqrstuvwxyz0123456789-") != "" || strings.HasPrefix(name, "-") {
			return fmt.Errorf("invalid pinned package name %q", name)
		}
		if built, seen := visited[name]; seen {
			if !built {
				return fmt.Errorf("cycle in lifecycle.requires for %s", name)
			}
			return nil
		}
		visited[name] = false
		var spec struct {
			Package struct {
				Name      string `json:"name"`
				Lifecycle struct {
					Requires []string `json:"requires"`
					Build    []struct {
						Run []string `json:"run"`
					} `json:"build"`
				} `json:"lifecycle"`
			} `json:"package"`
		}
		data, err := tree.ReadFile(filepath.Join("packages", name, ".vrooli", "package.json"))
		if err != nil {
			return fmt.Errorf("read pinned %s lifecycle: %w", name, err)
		}
		if json.Unmarshal(data, &spec) != nil || spec.Package.Name != name {
			return fmt.Errorf("invalid pinned %s lifecycle", name)
		}
		for _, required := range spec.Package.Lifecycle.Requires {
			if err := visit(required); err != nil {
				return err
			}
		}
		pkg := Package{Name: name}
		for _, step := range spec.Package.Lifecycle.Build {
			run, err := buildCommand(step.Run)
			if err != nil {
				return fmt.Errorf("pinned package %s: %w", name, err)
			}
			pkg.Build = append(pkg.Build, run)
		}
		visited[name] = true
		order = append(order, pkg)
		return nil
	}
	for _, name := range direct {
		if err := visit(name); err != nil {
			return nil, err
		}
	}
	return order, nil
}

// The snapshot can supply lifecycle inputs, never a shell or an unpinned
// installer. A full package build omits the optional scenario selector,
// matching packagegov.RunCommands' unscoped invocation.
func buildCommand(args []string) ([]string, error) {
	if n := len(args); n >= 2 && args[n-2] == "--scenario" && args[n-1] == "{scenario}" {
		args = args[:n-2]
	}
	for _, allowed := range [][]string{
		{"node", "scripts/build.mjs"},
		{"pnpm", "install", "--frozen-lockfile", "--ignore-workspace"},
		{"pnpm", "build"},
		{"pnpm", "build", "--runtime"},
	} {
		if slices.Equal(args, allowed) {
			return args, nil
		}
	}
	return nil, fmt.Errorf("unsupported UI package lifecycle command")
}
