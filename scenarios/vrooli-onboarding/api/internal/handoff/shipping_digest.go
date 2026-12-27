package handoff

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/vrooli/api-core/coreset"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/hostcheck"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/installation"
)

// The digest of a handoff names everything that is shipped to another computer:
// also what the chosen apps can do without. scenario-to-cloud ships that same
// graph and Vrooli Bridge compares the two digests, so every edge and every word
// in it is part of that agreement. What is set up there is resolveClosure.

type shippingManifest struct {
	Dependencies         shippingDependencies    `json:"dependencies"`
	OptionalDependencies shippingDependencies    `json:"optional_dependencies"`
	HostTools            []hostcheck.Requirement `json:"hostTools"`
	HostSafeguards       []hostcheck.Requirement `json:"hostSafeguards"`
}

type shippingDependencies struct {
	Scenarios map[string]installation.Dependency `json:"scenarios"`
	Resources map[string]installation.Dependency `json:"resources"`
}

// both joins two lists. The other one wins.
func (d shippingDependencies) both(other shippingDependencies) (scenarios, resources map[string]installation.Dependency) {
	scenarios, resources = map[string]installation.Dependency{}, map[string]installation.Dependency{}
	maps.Copy(scenarios, d.Scenarios)
	maps.Copy(scenarios, other.Scenarios)
	maps.Copy(resources, d.Resources)
	maps.Copy(resources, other.Resources)
	return scenarios, resources
}

func readShippingManifest(root, name string) (shippingManifest, error) {
	var manifest shippingManifest
	err := installation.ReadManifest(filepath.Join(root, "scenarios", name, ".vrooli", "service.json"), &manifest)
	if os.IsNotExist(err) {
		return shippingManifest{}, fmt.Errorf("scenario dependency %q has no manifest", name)
	}
	return manifest, err
}

func shippingDigest(root string, models []installation.App, state installation.Settings) (string, error) {
	var roots []coreset.ComponentID
	for _, model := range models {
		if name := strings.ToLower(strings.TrimSpace(model.Name)); model.Selected() && name != "" {
			roots = append(roots, coreset.ComponentID{Kind: "scenario", Name: name})
		}
	}
	var projectTools, projectSafeguards []hostcheck.Requirement
	dependencySource := coreset.DependencySourceFunc(func(from coreset.ComponentID) ([]coreset.DependencyEdge, error) {
		if from.Kind == "scenario" {
			manifest, err := readShippingManifest(root, from.Name)
			if err != nil {
				return nil, err
			}
			scenarios, resources := manifest.OptionalDependencies.both(manifest.Dependencies)
			graph := coreset.DependencyGraph{}
			appendHostRequirementEdges(&graph, from, from.Name, manifest.HostTools, manifest.HostSafeguards)
			out := graph.Edges
			for _, depName := range slices.Sorted(maps.Keys(resources)) {
				spec := resources[depName]
				policy := spec.Policy()
				if spec.Policy() == "ignore" {
					continue
				}
				if spec.Enabled != nil && !*spec.Enabled {
					if spec.Required {
						return nil, fmt.Errorf("required resource %q from scenario %q is disabled", depName, from.Name)
					}
					continue
				}
				if !spec.Required {
					if choice, ok := state.Resources[depName]; ok && choice.Enabled != nil && !*choice.Enabled {
						continue
					}
				}
				target := coreset.ComponentID{Kind: "resource", Name: depName}
				out = append(out, coreset.DependencyEdge{
					From: from, To: target, Relation: "resource", DeclaredBy: from.Name,
					Required: spec.Required, Policy: policy,
				})
			}
			for _, depName := range slices.Sorted(maps.Keys(scenarios)) {
				spec := scenarios[depName]
				policy := spec.Policy()
				if spec.Policy() == "ignore" {
					continue
				}
				if spec.Enabled != nil && !*spec.Enabled {
					if spec.Required {
						return nil, fmt.Errorf("required scenario %q from scenario %q is disabled", depName, from.Name)
					}
					continue
				}
				targetName := strings.ToLower(strings.TrimSpace(depName))
				target := coreset.ComponentID{Kind: "scenario", Name: targetName}
				out = append(out, coreset.DependencyEdge{
					From: from, To: target, Relation: "scenario", DeclaredBy: from.Name,
					Required: spec.Required, Policy: policy,
				})
			}
			return out, nil
		}
		if from.Kind == "resource" {
			manifestPath := filepath.Join(root, "resources", from.Name, "resource.json")
			data, err := os.ReadFile(manifestPath)
			if err != nil {
				if os.IsNotExist(err) {
					return nil, nil
				}
				return nil, err
			}
			var manifest struct {
				Dependencies []string `json:"dependencies"`
			}
			if err := json.Unmarshal(data, &manifest); err != nil {
				return nil, fmt.Errorf("decode %s: %w", manifestPath, err)
			}
			var graph coreset.DependencyGraph
			resourceTools, resourceSafeguards, err := hostcheck.Load(manifestPath)
			if err != nil && !os.IsNotExist(err) {
				return nil, err
			}
			appendHostRequirementEdges(&graph, from, "resource:"+from.Name, resourceTools, resourceSafeguards)
			out := graph.Edges
			dependencies := append([]string(nil), manifest.Dependencies...)
			sort.Strings(dependencies)
			for _, dependency := range dependencies {
				dependency = strings.ToLower(strings.TrimSpace(dependency))
				if dependency == "" {
					continue
				}
				out = append(out, coreset.DependencyEdge{From: from, To: coreset.ComponentID{Kind: "resource", Name: dependency}, Relation: "resource", DeclaredBy: "resource:" + from.Name, Detail: "declared in resource.json", Required: true, Policy: "must_start"})
			}
			return out, nil
		}
		if from.Kind == "project" {
			var graph coreset.DependencyGraph
			appendHostRequirementEdges(&graph, from, "project", projectTools, projectSafeguards)
			return graph.Edges, nil
		}
		return nil, nil
	})

	for name, choice := range state.Resources {
		name = strings.ToLower(strings.TrimSpace(name))
		if choice.Enabled == nil || !*choice.Enabled {
			continue
		}
		if _, err := os.Stat(filepath.Join(root, "resources", name, "resource.json")); os.IsNotExist(err) {
			continue
		} else if err != nil {
			return "", err
		}
		roots = append(roots, coreset.ComponentID{Kind: "resource", Name: name})
	}
	// A packaged copy has no project of its own by design.
	if installation.IsRepository() {
		var err error
		projectTools, projectSafeguards, err = hostcheck.Load(filepath.Join(root, ".vrooli", "service.json"))
		if err != nil && !os.IsNotExist(err) {
			return "", fmt.Errorf("read project host requirements: %w", err)
		}
		if err == nil && len(projectTools)+len(projectSafeguards) > 0 {
			roots = append(roots, coreset.ComponentID{Kind: "project", Name: "repository"})
		}
	}
	// Two apps may use each other. Only a circle of needs is refused.
	closure, err := coreset.ResolveFromSource(dependencySource, roots, coreset.ResolveOptions{AllowCyclesWithOptionalEdges: true})
	return closure.Digest, err
}

func appendHostRequirementEdges(graph *coreset.DependencyGraph, from coreset.ComponentID, declaredBy string, tools, safeguards []hostcheck.Requirement) {
	appendItems := func(kind string, items []hostcheck.Requirement) {
		for _, item := range items {
			name := strings.ToLower(strings.TrimSpace(item.Name))
			if name == "" {
				continue
			}
			to := coreset.ComponentID{Kind: kind, Name: name}
			policy := "optional"
			if item.Required {
				policy = "required"
			}
			graph.Components = append(graph.Components, to)
			graph.Edges = append(graph.Edges, coreset.DependencyEdge{
				From: from, To: to, Relation: kind, DeclaredBy: declaredBy,
				Detail: item.Reason, Required: item.Required, Policy: policy,
			})
		}
	}
	appendItems("tool", tools)
	appendItems("safeguard", safeguards)
}
