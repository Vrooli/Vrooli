// Package supervision computes everything that is kept up on this computer: the
// apps that are kept up for their own sake, and what they need.
package supervision

import (
	"fmt"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	apicoreset "github.com/vrooli/api-core/coreset"
	"github.com/vrooli/vrooli/internal/config"
	scenariomodel "github.com/vrooli/vrooli/internal/scenario"
)

// Service is the in-process API used by the control plane and scenarios. It
// has no database and stores nothing.
type Service struct{}

// Read computes what is kept up, for the installation at repoRoot.
func (Service) Read(repoRoot string) (apicoreset.Report, error) {
	repoRoot = strings.TrimSpace(repoRoot)
	if repoRoot == "" {
		return apicoreset.Report{}, fmt.Errorf("repository root is required")
	}
	locked, err := apicoreset.LockedScenarios(repoRoot)
	if err != nil {
		return apicoreset.Report{}, fmt.Errorf("read which apps are locked: %w", err)
	}
	choices, err := apicoreset.LoadChoices()
	if err != nil {
		return apicoreset.Report{}, fmt.Errorf("read which apps are always on: %w", err)
	}
	home, err := config.HomeDir()
	if err != nil {
		return apicoreset.Report{}, err
	}
	return Compute(Input{
		Authority: apicoreset.AuthorityFor(locked, choices),
		Refuses:   choices.Refuses,
		Sleeps:    choices.Sleeps,
		Load: func(name string) (scenariomodel.ServiceManifest, error) {
			item, err := scenariomodel.LoadFrom(repoRoot, home, name, scenariomodel.SandboxEnv{})
			return item.Manifest, err
		},
	}), nil
}

// FromFolder loads apps from one folder of apps.
func FromFolder(scenariosDir string) func(string) (scenariomodel.ServiceManifest, error) {
	return func(name string) (scenariomodel.ServiceManifest, error) {
		return scenariomodel.ReadService(filepath.Join(scenariosDir, name, ".vrooli", "service.json"))
	}
}

// Input is what the computation depends on.
type Input struct {
	Authority apicoreset.Authority
	// Load reads one app's own file.
	Load func(name string) (scenariomodel.ServiceManifest, error)
	// Refuses reports what a person decided must not run. It is never kept up,
	// even when something that is kept up asks for it. Nil refuses nothing.
	Refuses func(apicoreset.ComponentID) bool
	// Sleeps reports what runs only while something needs it. An optional wish
	// does not keep it up. Nil means nothing sleeps.
	Sleeps func(apicoreset.ComponentID) bool
}

// Compute walks from the kept-up apps through what they declare they need. An
// app whose file is missing or broken stays in the set, with the reason.
func Compute(in Input) apicoreset.Report {
	seed, trusted := normalized(in.Authority.Seed), normalized(in.Authority.TrustedBase)
	loadErrors := map[string]string{}
	trustedViolations := map[string][]string{}

	roots := make([]apicoreset.ComponentID, 0, len(seed))
	for _, name := range seed {
		roots = append(roots, apicoreset.ComponentID{Kind: apicoreset.MemberKindScenario, Name: name})
	}
	dependencySource := apicoreset.DependencySourceFunc(func(id apicoreset.ComponentID) ([]apicoreset.DependencyEdge, error) {
		if id.Kind != apicoreset.MemberKindScenario {
			return nil, nil
		}
		name := normalize(id.Name)
		manifest, err := in.Load(name)
		if err != nil {
			loadErrors[name] = err.Error()
			return nil, nil // keep the app itself and report why its needs are unknown
		}
		if slices.Contains(trusted, name) {
			for dependencyName, dependency := range manifest.Dependencies.Scenarios {
				dependencyName = normalize(dependencyName)
				if dependency.SupervisionIntent() == apicoreset.IntentMustStart && !slices.Contains(trusted, dependencyName) {
					trustedViolations[name] = append(trustedViolations[name], dependencyName)
				}
			}
			sort.Strings(trustedViolations[name])
		}
		edges := make([]apicoreset.DependencyEdge, 0)
		for _, declared := range sortedEdges(manifest) {
			intent := declared.dependency.SupervisionIntent()
			if intent != apicoreset.IntentMustStart && intent != apicoreset.IntentTryStart {
				continue
			}
			target := apicoreset.ComponentID{Kind: declared.kind, Name: normalize(declared.name)}
			if target.Name == "" || (in.Refuses != nil && in.Refuses(target)) {
				continue
			}
			if intent == apicoreset.IntentTryStart && in.Sleeps != nil && in.Sleeps(target) {
				continue
			}
			edges = append(edges, apicoreset.DependencyEdge{
				From: id, To: target,
				Relation: declared.kind, DeclaredBy: name,
				Required: intent == apicoreset.IntentMustStart, Policy: intent,
			})
		}
		return edges, nil
	})
	// A cycle made only of optional (try_start) edges is legal for supervision: each member is still watched.
	// Rejecting it collapsed the set from 62 members to the 4-member fallback on 2026-11-20 (agent-manager <-> program-runtime).
	closure, err := apicoreset.ResolveFromSource(dependencySource, roots, apicoreset.ResolveOptions{AllowCyclesWithOptionalEdges: true})
	if err != nil {
		// Two apps that each require the other cannot be ordered. Keep the apps
		// themselves visible and say so, rather than return a false empty set.
		loadErrors["closure"] = err.Error()
		members := make([]apicoreset.Member, 0, len(roots))
		for _, root := range roots {
			members = append(members, apicoreset.Member{
				Name: root.Name, Kind: root.Kind, SupervisionIntent: apicoreset.IntentMustStart,
				AttributionChain: attributionFor(apicoreset.ClosureMember{Component: root, Root: root}, trusted),
			})
		}
		return apicoreset.Report{
			Source: "fallback", CoreSet: seed, Seed: seed, TrustedBase: trusted, Members: members,
			MemberCounts: map[string]int{apicoreset.MemberKindScenario: len(seed), apicoreset.MemberKindResource: 0},
			LoadErrors:   loadErrors,
		}
	}

	members := make([]apicoreset.Member, 0, len(closure.Members))
	added := make([]string, 0)
	coreSet := make([]string, 0)
	counts := map[string]int{apicoreset.MemberKindScenario: 0, apicoreset.MemberKindResource: 0}
	for _, resolved := range closure.Members {
		component := resolved.Component
		counts[component.Kind]++
		member := apicoreset.Member{Name: component.Name, Kind: component.Kind, SupervisionIntent: apicoreset.IntentTryStart}
		if component.Kind == apicoreset.MemberKindScenario || slices.ContainsFunc(resolved.Reasons, func(reason apicoreset.ClosureReason) bool { return reason.Required }) {
			member.SupervisionIntent = apicoreset.IntentMustStart
		}
		if component.Kind == apicoreset.MemberKindScenario {
			coreSet = append(coreSet, component.Name)
			if !resolved.Selected {
				added = append(added, component.Name)
			}
		}
		member.AttributionChain = attributionFor(resolved, trusted)
		members = append(members, member)
	}
	sort.Strings(coreSet)
	sort.Strings(added)
	report := apicoreset.Report{
		Source: "computed", ClosureDigest: closure.Digest, CoreSet: coreSet, Seed: seed,
		AddedByClosure: added, TrustedBase: trusted, Members: members, MemberCounts: counts,
	}
	if len(loadErrors) > 0 {
		report.LoadErrors = loadErrors
	}
	if len(trustedViolations) > 0 {
		report.TrustedBaseViolations = trustedViolations
	}
	return report
}

func attributionFor(member apicoreset.ClosureMember, locked []string) []apicoreset.AttributionStep {
	steps := make([]apicoreset.AttributionStep, 0, len(member.Path)+1)
	for i := len(member.Path) - 1; i >= 0; i-- {
		edge := member.Path[i]
		kind := edge.Relation
		if kind == "" {
			kind = edge.To.Kind
		}
		intent := apicoreset.IntentTryStart
		if edge.Required {
			intent = apicoreset.IntentMustStart
		}
		steps = append(steps, apicoreset.AttributionStep{
			Name: edge.To.Name, Kind: kind, DeclaredBy: edge.DeclaredBy,
			SupervisionIntent: intent, Source: "manifest.dependencies." + kind + "s",
		})
	}
	root, source := member.Root, apicoreset.SourceAlwaysOn
	if slices.Contains(locked, root.Name) {
		source = apicoreset.SourceLocked
	}
	steps = append(steps, apicoreset.AttributionStep{
		Name: root.Name, Kind: root.Kind, SupervisionIntent: apicoreset.IntentMustStart, Source: source,
	})
	return steps
}

type dependencyEdge struct {
	name       string
	kind       string
	dependency scenariomodel.Dependency
}

func sortedEdges(manifest scenariomodel.ServiceManifest) []dependencyEdge {
	edges := make([]dependencyEdge, 0, len(manifest.Dependencies.Resources)+len(manifest.Dependencies.Scenarios))
	for name, dependency := range manifest.Dependencies.Resources {
		edges = append(edges, dependencyEdge{name: name, kind: apicoreset.MemberKindResource, dependency: dependency})
	}
	for name, dependency := range manifest.Dependencies.Scenarios {
		edges = append(edges, dependencyEdge{name: name, kind: apicoreset.MemberKindScenario, dependency: dependency})
	}
	sort.Slice(edges, func(i, j int) bool {
		if edges[i].kind == edges[j].kind {
			return edges[i].name < edges[j].name
		}
		return edges[i].kind < edges[j].kind
	})
	return edges
}

func normalized(values []string) []string {
	out := make([]string, 0, len(values))
	for _, value := range values {
		if value = normalize(value); value != "" {
			out = append(out, value)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

func normalize(value string) string { return strings.ToLower(strings.TrimSpace(value)) }
