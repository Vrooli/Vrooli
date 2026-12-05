// Package supervision computes the database-free supervision set from the
// operator-granted core/important roots and canonical scenario manifests.
package supervision

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	apicoreset "github.com/vrooli/api-core/coreset"
	scenariomodel "github.com/vrooli/vrooli/internal/scenario"
)

// Service is the in-process API used by the control plane and scenarios. It
// deliberately has no database dependency and introduces no stored authority.
type Service struct{}

// Read computes the supervision set rooted at repoRoot.
func (Service) Read(repoRoot string) (apicoreset.Report, error) {
	repoRoot = strings.TrimSpace(repoRoot)
	if repoRoot == "" {
		return apicoreset.Report{}, fmt.Errorf("repository root is required")
	}
	authority, err := apicoreset.Load(repoRoot)
	if err != nil {
		return apicoreset.Report{}, fmt.Errorf("load operator core authority: %w", err)
	}
	return Compute(filepath.Join(repoRoot, "scenarios"), authority), nil
}

// Compute walks canonical manifests under scenariosDir. It always retains the
// seed, including when a seed manifest is absent or invalid.
func Compute(scenariosDir string, authority apicoreset.Authority) apicoreset.Report {
	// The recovery plane is a control-plane invariant. Normalize here as well
	// as at onboarding so stale or hand-authored operator state cannot remove
	// the supervisors required to repair the system that performs recovery.
	authority = apicoreset.NormalizeOperationalAuthority(authority)
	seed := normalized(authority.Seed)
	important := normalizeImportant(authority.Important)
	coreSeed := stringSet(seed)
	coreMembers := normalizeImportant(authority.CoreMembers)
	coreMemberSet := make(map[apicoreset.ComponentID]struct{}, len(coreMembers))
	for _, member := range coreMembers {
		coreMemberSet[member] = struct{}{}
	}
	for _, name := range seed {
		coreMemberSet[apicoreset.ComponentID{Kind: apicoreset.MemberKindScenario, Name: name}] = struct{}{}
	}
	importantRoots := make(map[apicoreset.ComponentID]struct{}, len(important))
	trusted := normalized(authority.TrustedBase)
	loadErrors := map[string]string{}
	trustedViolations := map[string][]string{}
	trustedSet := stringSet(trusted)

	roots := make([]apicoreset.ComponentID, 0, len(seed)+len(coreMembers)+len(important))
	for _, name := range seed {
		roots = append(roots, apicoreset.ComponentID{Kind: apicoreset.MemberKindScenario, Name: name})
	}
	for _, member := range coreMembers {
		roots = append(roots, member)
	}
	for _, member := range important {
		if _, isCore := coreMemberSet[member]; isCore {
			continue // core is the stronger tier and already supplies this root
		}
		importantRoots[member] = struct{}{}
		roots = append(roots, member)
	}
	dependencySource := apicoreset.DependencySourceFunc(func(id apicoreset.ComponentID) ([]apicoreset.DependencyEdge, error) {
		if strings.TrimSpace(scenariosDir) == "" || id.Kind != apicoreset.MemberKindScenario {
			return nil, nil
		}
		name := normalize(id.Name)
		manifest, err := scenariomodel.ReadService(filepath.Join(scenariosDir, name, ".vrooli", "service.json"))
		if err != nil {
			loadErrors[name] = err.Error()
			return nil, nil // preserve the seed/node and report the owner load failure
		}
		if _, isTrusted := trustedSet[name]; isTrusted {
			for dependencyName, dependency := range manifest.Dependencies.Scenarios {
				dependencyName = normalize(dependencyName)
				if dependency.SupervisionIntent() == apicoreset.IntentMustStart {
					if _, remainsTrusted := trustedSet[dependencyName]; !remainsTrusted {
						trustedViolations[name] = append(trustedViolations[name], dependencyName)
					}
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
			dependencyName := normalize(declared.name)
			if dependencyName == "" {
				continue
			}
			edges = append(edges, apicoreset.DependencyEdge{
				From: id, To: apicoreset.ComponentID{Kind: declared.kind, Name: dependencyName},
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
		// The adapter constructs a closed graph from the manifests it can read;
		// an error here indicates an internal contract failure. Keep the seed
		// visible and report it as a catalog error rather than returning a false
		// empty closure.
		loadErrors["closure"] = err.Error()
		members := seedMembers(seed)
		coreSet := append([]string(nil), seed...)
		scenarioCount, resourceCount := len(seed), 0
		for _, member := range coreMembers {
			intent := apicoreset.IntentMustStart
			members = append(members, apicoreset.Member{Name: member.Name, Kind: member.Kind, SupervisionIntent: intent, AttributionChain: []apicoreset.AttributionStep{{Name: member.Name, Kind: member.Kind, SupervisionIntent: intent, Source: "core.members"}}})
			if member.Kind == apicoreset.MemberKindScenario {
				coreSet = append(coreSet, member.Name)
				scenarioCount++
			} else {
				resourceCount++
			}
		}
		for _, member := range important {
			if _, isCore := coreMemberSet[member]; isCore {
				continue
			}
			members = append(members, apicoreset.Member{Name: member.Name, Kind: member.Kind, SupervisionIntent: apicoreset.IntentTryStart, AttributionChain: []apicoreset.AttributionStep{{Name: member.Name, Kind: member.Kind, SupervisionIntent: apicoreset.IntentTryStart, Source: "core.important"}}})
			if member.Kind == apicoreset.MemberKindScenario {
				scenarioCount++
			} else {
				resourceCount++
			}
		}
		return apicoreset.Report{
			Source: "fallback", CoreSet: coreSet, Seed: seed, TrustedBase: trustedBaseSubset(coreSet, trusted),
			Members: members, MemberCounts: map[string]int{apicoreset.MemberKindScenario: scenarioCount, apicoreset.MemberKindResource: resourceCount},
			LoadErrors: loadErrors,
		}
	}

	members := make([]apicoreset.Member, 0, len(closure.Members))
	added := make([]string, 0)
	coreSet := make([]string, 0)
	resourceCount := 0
	scenarioCount := 0
	for _, resolved := range closure.Members {
		component := resolved.Component
		member := apicoreset.Member{Name: component.Name, Kind: component.Kind}
		if component.Kind == apicoreset.MemberKindScenario {
			scenarioCount++
			member.SupervisionIntent = apicoreset.IntentMustStart
		} else {
			resourceCount++
			member.SupervisionIntent = apicoreset.IntentTryStart
		}
		for _, reason := range resolved.Reasons {
			if reason.Required {
				member.SupervisionIntent = apicoreset.IntentMustStart
			}
		}
		if resolved.Selected {
			if _, importantOnly := importantRoots[component]; importantOnly {
				member.SupervisionIntent = apicoreset.IntentTryStart
			} else {
				member.SupervisionIntent = apicoreset.IntentMustStart
			}
		}
		if component.Kind == apicoreset.MemberKindScenario && member.SupervisionIntent == apicoreset.IntentMustStart {
			coreSet = append(coreSet, component.Name)
			if !resolved.Selected {
				if _, fromImportant := importantRoots[resolved.Root]; !fromImportant {
					added = append(added, component.Name)
				}
			}
		}
		rootSource := "core.seed"
		rootIntent := apicoreset.IntentMustStart
		if _, ok := coreMemberSet[resolved.Root]; ok && !(resolved.Root.Kind == apicoreset.MemberKindScenario && has(coreSeed, resolved.Root.Name)) {
			rootSource = "core.members"
		}
		if _, ok := importantRoots[resolved.Root]; ok {
			rootSource = "core.important"
			rootIntent = apicoreset.IntentTryStart
		}
		member.AttributionChain = attributionFor(resolved, rootSource, rootIntent)
		members = append(members, member)
	}
	sort.Strings(coreSet)
	sort.Strings(added)
	source := "computed"
	if strings.TrimSpace(scenariosDir) == "" {
		source = "fallback"
	}
	report := apicoreset.Report{
		Source: source, ClosureDigest: closure.Digest, CoreSet: coreSet, Seed: seed,
		AddedByClosure: added, TrustedBase: trustedBaseSubset(coreSet, trusted), Members: members,
		MemberCounts: map[string]int{apicoreset.MemberKindScenario: scenarioCount, apicoreset.MemberKindResource: resourceCount},
	}
	if len(loadErrors) > 0 {
		report.LoadErrors = loadErrors
	}
	if len(trustedViolations) > 0 {
		report.TrustedBaseViolations = trustedViolations
	}
	return report
}

func attributionFor(member apicoreset.ClosureMember, rootSource, rootIntent string) []apicoreset.AttributionStep {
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
	root := member.Root
	steps = append(steps, apicoreset.AttributionStep{
		Name: root.Name, Kind: root.Kind, SupervisionIntent: rootIntent, Source: rootSource,
	})
	return steps
}

func normalizeImportant(values []apicoreset.ComponentID) []apicoreset.ComponentID {
	set := make(map[apicoreset.ComponentID]struct{}, len(values))
	for _, value := range values {
		value.Kind, value.Name = normalize(value.Kind), normalize(value.Name)
		if value.Name != "" && (value.Kind == apicoreset.MemberKindScenario || value.Kind == apicoreset.MemberKindResource) {
			set[value] = struct{}{}
		}
	}
	out := make([]apicoreset.ComponentID, 0, len(set))
	for value := range set {
		out = append(out, value)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Kind == out[j].Kind {
			return out[i].Name < out[j].Name
		}
		return out[i].Kind < out[j].Kind
	})
	return out
}

func has(values map[string]struct{}, value string) bool { _, ok := values[value]; return ok }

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

func seedMember(name string) apicoreset.Member {
	return apicoreset.Member{
		Name:              name,
		Kind:              apicoreset.MemberKindScenario,
		SupervisionIntent: apicoreset.IntentMustStart,
		AttributionChain: []apicoreset.AttributionStep{{
			Name: name, Kind: apicoreset.MemberKindScenario,
			SupervisionIntent: apicoreset.IntentMustStart, Source: "core.seed",
		}},
	}
}

func seedMembers(seed []string) []apicoreset.Member {
	index := make(map[string]apicoreset.Member, len(seed))
	for _, name := range seed {
		index[memberKey(apicoreset.MemberKindScenario, name)] = seedMember(name)
	}
	return sortedMembers(index)
}

func sortedMembers(index map[string]apicoreset.Member) []apicoreset.Member {
	members := make([]apicoreset.Member, 0, len(index))
	for _, member := range index {
		members = append(members, member)
	}
	sort.Slice(members, func(i, j int) bool {
		if members[i].Kind == members[j].Kind {
			return members[i].Name < members[j].Name
		}
		return members[i].Kind < members[j].Kind
	})
	return members
}

func trustedBaseSubset(values, trusted []string) []string {
	present := stringSet(values)
	out := make([]string, 0, len(trusted))
	for _, name := range trusted {
		if _, ok := present[name]; ok {
			out = append(out, name)
		}
	}
	sort.Strings(out)
	return out
}

func normalized(values []string) []string {
	return sortedKeys(stringSet(values))
}

func stringSet(values []string) map[string]struct{} {
	set := make(map[string]struct{}, len(values))
	for _, value := range values {
		if value = normalize(value); value != "" {
			set[value] = struct{}{}
		}
	}
	return set
}

func normalize(value string) string      { return strings.ToLower(strings.TrimSpace(value)) }
func memberKey(kind, name string) string { return kind + ":" + name }

func sortedKeys(set map[string]struct{}) []string {
	values := make([]string, 0, len(set))
	for value := range set {
		values = append(values, value)
	}
	sort.Strings(values)
	return values
}
