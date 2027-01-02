package capacity

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/vrooli/vrooli/packages/capacity/kernel"
)

// Sizer holds what sizing reads: resource declarations, the operator's
// per-resource choices, the durable footprints and the policy levers. Callers
// load these; Sizer never reads the host.
type Sizer struct {
	Manifests []DeclaredResource
	// Choices are the operator's per-resource capacity choices. ChoicesKnown is
	// false when operator state could not be read: a resource whose footprint
	// depends on a tunable then cannot be identified, and is never guessed.
	Choices      map[string]FitResourceChoice
	ChoicesKnown bool
	Footprints   []Footprint
	Policy       Policy
	// unavailable is why declarations or footprints could not be read; every
	// configuration is then unresolved.
	unavailable string
	// footprintsUnavailable is why footprints could not be read. Operations
	// need no declarations, so only this leaves them unresolved.
	footprintsUnavailable string
}

// NewSizer loads what sizing reads: every accelerator declaration under root,
// the footprints the store keeps, and the operator's choices. A nil choices
// loader, or one that fails, leaves the choices unknown. A store that keeps no
// footprints, or a declaration that cannot be read, leaves every configuration
// unresolved, so callers use declared amounts and say why.
func NewSizer(ctx context.Context, store any, root string, choices func(context.Context) (map[string]FitResourceChoice, error), policy Policy) Sizer {
	s := Sizer{Policy: policy}
	manifests, err := LoadDeclaredResources(root)
	switch {
	case strings.TrimSpace(root) == "":
		s.unavailable = "no source root to read resource declarations from"
	case err != nil:
		s.unavailable = "resource declarations are unreadable: " + err.Error()
	}
	s.Manifests = manifests
	if repo, ok := store.(FootprintRepository); !ok {
		s.unavailable = "the capacity store keeps no footprints"
		s.footprintsUnavailable = s.unavailable
	} else if s.Footprints, err = repo.ListFootprints(ctx, FootprintFilter{}); err != nil {
		s.unavailable = "footprints are unreadable: " + err.Error()
		s.footprintsUnavailable = s.unavailable
	}
	// Operator choices identify only footprints that depend on a tunable, so
	// they are read only when some declaration has one.
	if choices != nil && anyScalingTunable(manifests) {
		if loaded, err := choices(ctx); err == nil {
			s.Choices, s.ChoicesKnown = loaded, true
		}
	} else if choices != nil {
		s.ChoicesKnown = true
	}
	return s
}

func anyScalingTunable(manifests []DeclaredResource) bool {
	for _, m := range manifests {
		for _, tunable := range m.Tunables {
			if tunable.scalesFootprint() {
				return true
			}
		}
	}
	return false
}

func (s Sizer) manifest(resource string) (DeclaredResource, bool) {
	m, ok := s.declaration(resource)
	if ok && resource == "whisper" && m.Claim != nil {
		selected, err := s.selectedSpec(resource, *m.Claim)
		if err != nil {
			return DeclaredResource{}, false
		}
		m.Claim = &selected
	}
	return m, ok
}

// Changing a preference cannot relabel a running process or its samples.
func (s Sizer) residentManifest(c CapacityClaim) (DeclaredResource, bool) {
	m, ok := s.manifest(c.OwnerID)
	if ok && c.OwnerID == "whisper" && m.Claim != nil && m.Claim.Profile != nil && m.Claim.Profile.Model.Complete() && (c.DegradeProfile == nil || c.DegradeProfile.Model != m.Claim.Profile.Model) {
		return DeclaredResource{}, false
	}
	return m, ok
}

func (s Sizer) declaration(resource string) (DeclaredResource, bool) {
	for _, m := range s.Manifests {
		if m.Name == resource {
			return m, true
		}
	}
	return DeclaredResource{}, false
}

// Config resolves the footprint configuration of a resource on a GPU (nil is
// GPU 0). It fails when the resource has no accelerator manifest, when its
// footprint-scaling tunables need operator state that is unavailable, or when an
// operator value is not one the manifest allows.
func (s Sizer) Config(resource string, gpu *int) (FootprintConfig, error) {
	if s.unavailable != "" {
		return FootprintConfig{}, errors.New(s.unavailable)
	}
	m, ok := s.manifest(resource)
	if !ok {
		return FootprintConfig{}, fmt.Errorf("resource %q has no accelerator manifest", resource)
	}
	declared := make(map[string]DeclaredCapacityTunable, len(m.Tunables))
	var scaling []string
	for _, tunable := range m.Tunables {
		if tunable.scalesFootprint() {
			declared[tunable.Name] = tunable
			scaling = append(scaling, tunable.Name)
		}
	}
	var overrides map[string]any
	if len(scaling) > 0 {
		if !s.ChoicesKnown {
			sort.Strings(scaling)
			return FootprintConfig{}, fmt.Errorf("operator state is unavailable and tunables %s decide %q's footprint", strings.Join(scaling, ","), resource)
		}
		overrides = s.Choices[resource].Tunables
		for name, value := range overrides {
			if tunable, ok := declared[name]; ok {
				if err := validateDeclaredTunable(tunable, value); err != nil {
					return FootprintConfig{}, fmt.Errorf("operator tunable %s for %q: %w", name, resource, err)
				}
			}
		}
	}
	return FootprintConfig{Resource: resource, TunablesKey: tunablesKey(effectiveTunables(m.Tunables, overrides)), GPUIndex: gpuIndexValue(gpu)}, nil
}

// Ladder sizes a declared ladder for one resource on one GPU. When the
// configuration cannot be resolved the ladder is the declared amounts and says
// why.
func (s Sizer) Ladder(resource string, gpu *int, spec ResourceClaimSpec) SizedLadder {
	config, err := s.Config(resource, gpu)
	if err != nil {
		return DeclaredLadder(spec, err.Error())
	}
	return SizeLadder(spec, config, s.Footprints, s.Policy)
}

// SeedEqual reports whether a footprint row's peak is exactly the declared
// amount of its rung in the resource's manifest, so sizing ignores it.
func (s Sizer) SeedEqual(row Footprint) bool {
	m, ok := s.manifest(row.Resource)
	if !ok || m.Claim == nil {
		return false
	}
	for _, step := range claimSteps(m.Claim) {
		if step.Label == row.Rung {
			return SeedEqual(row, step.AmountBytes)
		}
	}
	return false
}

// Resolver identifies the footprint a resource claim's sample belongs to. Only
// resource claims have a declared configuration.
func (s Sizer) Resolver() FootprintResolver {
	return func(claim CapacityClaim) (FootprintIdentity, error) {
		if claim.OwnerKind != OwnerKindResource {
			return FootprintIdentity{}, fmt.Errorf("owner kind %q has no declared configuration", claim.OwnerKind)
		}
		if _, ok := s.residentManifest(claim); !ok && claim.OwnerID == "whisper" {
			return FootprintIdentity{}, fmt.Errorf("resident Whisper model does not match the selected configuration")
		}
		config, err := s.Config(claim.OwnerID, claim.GPUIndex)
		if err != nil {
			return FootprintIdentity{}, err
		}
		return FootprintIdentity{Resource: config.Resource, Rung: s.claimRung(claim), TunablesKey: config.TunablesKey, GPUIndex: config.GPUIndex}, nil
	}
}

// SpecLoader reads a resource's declared claim under root and sizes it for GPU
// 0, where adoption places it.
func (s Sizer) SpecLoader(root string) SpecLoader {
	return func(name string) (ResourceClaimSpec, bool, error) {
		spec, ok, err := LoadResourceClaimSpec(root, name)
		if err != nil || !ok {
			return spec, ok, err
		}
		spec, err = s.selectedSpec(name, spec)
		if err != nil {
			return ResourceClaimSpec{}, false, err
		}
		return s.Ladder(name, nil, spec).Apply(spec), true, nil
	}
}

// OperationFootprint keeps lifecycle builds apart from the workload they
// compile. OwnerIDFor uses scenario:run:build-component. Only the component
// survives here so a new run can learn from the same build on an earlier run.
func OperationFootprint(ownerID string) FootprintIdentity {
	key := FootprintIdentity{Resource: ownerFamily(ownerID), Rung: FootprintRungOperation}
	_, rest, _ := strings.Cut(ownerID, ":")
	run, phase, ok := strings.Cut(rest, ":")
	if component, build := strings.CutPrefix(phase, "build-"); ok && run != "" && build && component != "" && !strings.Contains(component, ":") {
		key.TunablesKey = "build=" + component
	}
	return key
}

// OperationSizer loads what sizing an operation reads: the policy and the
// footprints of the operation's family. A store that keeps no footprints, or
// whose footprints cannot be read, leaves operations at their declared amounts.
func OperationSizer(ctx context.Context, store any, ownerID string, policy Policy) Sizer {
	s := Sizer{Policy: policy}
	repo, ok := store.(FootprintRepository)
	if !ok {
		s.footprintsUnavailable = "the capacity store keeps no footprints"
		return s
	}
	rows, err := repo.ListFootprints(ctx, FootprintFilter{Resource: ownerFamily(ownerID), Rung: FootprintRungOperation})
	if err != nil {
		s.footprintsUnavailable = "footprints are unreadable: " + err.Error()
		return s
	}
	s.Footprints = rows
	return s
}

// Operation sizes one operation's RAM amount. The caller's amount is the
// declared figure and the family footprint is the evidence, by the same rule
// as a resource rung. Unresolved is non-empty when footprints could not be
// read; the amount is then the declared one.
func (s Sizer) Operation(ownerID string, declared int64) (rung SizedRung, unresolved string) {
	spec := ResourceClaimSpec{ResourceKind: ResourceKindRAM, PreferredBytes: declared, FloorBytes: declared,
		Profile: &DegradeProfile{Steps: []DegradeStep{{Label: FootprintRungOperation, AmountBytes: declared}}}}
	ladder := DeclaredLadder(spec, s.footprintsUnavailable)
	if s.footprintsUnavailable == "" {
		identity := OperationFootprint(ownerID)
		ladder = SizeLadder(spec, FootprintConfig{Resource: identity.Resource, TunablesKey: identity.TunablesKey, GPUIndex: identity.GPUIndex}, s.Footprints, s.Policy)
	}
	return ladder.Rungs[0], ladder.Unresolved
}

// operationClaim sizes a recorded operation RAM claim. Its declared amount is
// the caller's figure, which admission records as the claim's preferred amount.
func (s Sizer) operationClaim(c CapacityClaim) ClaimSizing {
	sized, unresolved := s.Operation(c.OwnerID, c.PreferredBytes)
	out := ClaimSizing{Rung: FootprintRungOperation, DeclaredBytes: sized.DeclaredBytes, SizedBytes: sized.AmountBytes, Basis: kernel.Sourced, Partial: sized.Partial, Note: unresolved}
	if c.AmountBytes == sized.AmountBytes {
		out.Basis = sized.Basis
	} else if out.Note == "" {
		out.Note = "recorded before the current evidence; the next admission sizes it"
	}
	return out
}

// ClaimSizing is how a recorded resource claim relates to sizing: the rung it
// sits at, that rung's declared and sized amounts, and the basis of the
// recorded amount. Basis is measured only when the recorded amount is the
// sized amount and a settled measurement set it.
type ClaimSizing struct {
	Rung          string       `json:"rung"`
	DeclaredBytes int64        `json:"declared_bytes"`
	SizedBytes    int64        `json:"sized_bytes"`
	Basis         kernel.Basis `json:"basis"`
	// Partial marks a rung whose measured evidence may not cover the whole
	// lease: it raises the declared amount and never lowers it.
	Partial bool   `json:"partial,omitempty"`
	Note    string `json:"note,omitempty"`
}

// ClaimSizer sizes recorded claims for display and findings.
type ClaimSizer interface {
	Claim(CapacityClaim) (ClaimSizing, bool)
}

// Claim sizes one recorded claim. ok is false for claims that are neither
// resource claims nor operation RAM claims.
func (s Sizer) Claim(c CapacityClaim) (ClaimSizing, bool) {
	if c.OwnerKind == OwnerKindOp && c.ResourceKind == ResourceKindRAM {
		return s.operationClaim(c), true
	}
	if c.OwnerKind != OwnerKindResource {
		return ClaimSizing{}, false
	}
	rung := s.claimRung(c)
	owner := ClaimSizing{Rung: rung, DeclaredBytes: c.AmountBytes, SizedBytes: c.AmountBytes, Basis: kernel.Sourced}
	m, ok := s.residentManifest(c)
	if !ok || m.Claim == nil {
		owner.Note = "no manifest claim declaration"
		return owner, true
	}
	if rung == FootprintRungDynamic {
		owner.Note = "owner-managed amount outside the manifest ladder"
		if c.AmountBytes < c.PreferredBytes && c.YieldWhenIdle && c.ActivityState == ActivityIdle &&
			(validateResidentBudget(c) == nil || matchesLegacyResident(c, *m.Claim)) {
			owner.Note = "idle resident holds a smaller grant and must reacquire its full work budget before use"
		}
		return owner, true
	}
	ladder := s.Ladder(c.OwnerID, c.GPUIndex, *m.Claim)
	sized, found := ladder.Rung(rung)
	if !found {
		owner.Note = fmt.Sprintf("rung %q is not in the manifest ladder", rung)
		return owner, true
	}
	out := ClaimSizing{Rung: rung, DeclaredBytes: sized.DeclaredBytes, SizedBytes: sized.AmountBytes, Basis: kernel.Sourced, Note: ladder.Unresolved}
	switch {
	case c.AmountBytes == sized.AmountBytes:
		out.Basis = sized.Basis
	case out.Note != "":
	case c.AmountBytes > sized.AmountBytes:
		out.Note = "held above its sized amount until its owner has been idle past its grace"
	default:
		out.Note = "recorded before the current evidence; the next maintenance pass sizes it"
	}
	return out, true
}
