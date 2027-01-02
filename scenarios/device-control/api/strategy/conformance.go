package strategy

import (
	"context"
	"fmt"
	"strings"

	"github.com/vrooli/platform-go/substrate"
)

type ConformanceReport struct {
	StrategyID          string   `json:"strategy_id"`
	Status              string   `json:"status"`
	Passed              []string `json:"passed"`
	Failed              []string `json:"failed"`
	Tiers               []string `json:"tiers"`
	ExecutableStepKinds []string `json:"executable_step_kinds"`
	// UnavailableStepKinds names, per step kind, the exact capability or
	// interface the adapter is missing. It is the negative image of
	// ExecutableStepKinds so a report answers "why is this step unavailable?".
	UnavailableStepKinds map[string]string `json:"unavailable_step_kinds,omitempty"`
	NextActions          []string          `json:"next_actions,omitempty"`
	Promotable           bool              `json:"promotable"`
	EvidenceClass        string            `json:"evidence_class"`
	MinimumUsefulFPS     float64           `json:"minimum_useful_fps"`
}

// ExecutableStepKinds returns only declaration-backed steps whose executor
// interfaces are present on the selected adapter. Unlike StepKinds, it is
// safe for runtime route selection and never calls Describe or an operation.
func ExecutableStepKinds(s Strategy, d Declaration) []string {
	if s == nil || d.Status != StatusAvailable || d.StrategyID != s.ID() {
		return []string{}
	}
	return checkDeclaration(s, d).ExecutableStepKinds
}

// Verify checks declaration and interface conformance. It does not call
// Observe or Actuate; live behavior belongs to a separately authorized,
// lease-scoped task. Describe may still perform adapter-specific probes.
func Verify(ctx context.Context, s Strategy) ConformanceReport {
	conformanceFixture := false
	if fixture, ok := s.(ConformanceTarget); ok {
		conformanceFixture = true
		s = fixture.ConformanceTarget()
	}
	d, err := s.Describe(ctx)
	r := ConformanceReport{StrategyID: s.ID(), Passed: []string{}, Failed: []string{}, NextActions: []string{}}
	if err != nil {
		r.Status = StatusUnavailable
		r.Failed = append(r.Failed, "describe: "+err.Error())
		return r
	}
	r = checkDeclaration(s, d)
	if conformanceFixture {
		// A synthetic or transport-isolated target can prove only structural
		// compatibility. Do not forward a release-grade evidence class or a
		// promotable claim from the live adapter's declaration.
		r.Promotable = false
		r.EvidenceClass = "structural-only"
	}
	return r
}

func checkDeclaration(s Strategy, d Declaration) ConformanceReport {
	r := ConformanceReport{StrategyID: s.ID(), Passed: []string{}, Failed: []string{}, ExecutableStepKinds: []string{}}
	if d.StrategyID != s.ID() {
		r.Failed = append(r.Failed, "identity: declaration strategy_id does not match selected strategy")
	}
	r.Status, r.Tiers, r.NextActions, r.Promotable, r.EvidenceClass, r.MinimumUsefulFPS = d.Status, Tiers(d), append([]string{}, d.NextActions...), d.Promotable, d.EvidenceClass, d.MinimumUsefulFPS
	// A declared substrate is a requirement the resolver matches against a fleet
	// inventory. An unknown kind can never be matched, so it must fail closed
	// here rather than resolve to a silent gap at placement time.
	for _, kind := range d.Substrates {
		if _, known := substrate.Lookup(substrate.SubstrateKind(strings.TrimSpace(kind))); !known {
			r.Failed = append(r.Failed, fmt.Sprintf("substrates: unknown execution substrate %q", kind))
		}
	}
	// A declared profile is the topology the control plane routes on. An unknown
	// scope or class would silently drop the adapter from a scan or a class
	// query, so it must fail closed here. An adapter that declares no profile is
	// asserting no topology (a synthetic fixture); the registry guard requires
	// every shipped adapter to declare one.
	if profiler, ok := s.(Profiler); ok {
		if profile := profiler.Profile(); !profile.Zero() {
			problems := ValidateProfile(profile)
			for _, problem := range problems {
				r.Failed = append(r.Failed, "profile: "+problem)
			}
			if len(problems) == 0 {
				r.Passed = append(r.Passed, "topology-profile")
			}
		}
	}
	if d.Status != StatusAvailable {
		r.Passed = append(r.Passed, "transcript-replay", "unavailable-disposition")
		return r
	}
	available := func(cap string) bool { return d.Capabilities[cap].Status == StatusAvailable }
	for _, contract := range contracts {
		if !available(contract.capability) {
			continue
		}
		if !contract.supports(s) {
			r.Failed = append(r.Failed, contract.capability+": declared capability without "+contract.required)
		} else if contract.proof != "" {
			r.Passed = append(r.Passed, contract.proof)
		}
	}
	if !available(CapInput) {
		if !implements[Observer](s) {
			r.Passed = append(r.Passed, "screenless-floor")
		}
		if !implements[InputActuator](s) {
			r.Passed = append(r.Passed, "non-actuating-floor")
		}
	}
	if available(CapProperty) && len(d.Properties) == 0 {
		r.Failed = append(r.Failed, "property: available property capability without descriptors")
	}
	for _, descriptor := range d.Properties {
		if descriptor.Name == "" || descriptor.ValueType == "" {
			r.Failed = append(r.Failed, "property: descriptor name and value type are required")
			break
		}
	}
	if len(d.Properties) > 0 {
		if implements[StateReader](s) {
			r.Passed = append(r.Passed, "state-reader")
		} else {
			r.Failed = append(r.Failed, "state-reader: property-bearing strategy without StateReader")
		}
	}
	observationMode := d.StateObservation.Mode
	if observationMode == "" {
		observationMode = d.ObservationMode
	}
	if observationMode == "push" {
		if _, ok := s.(StateObserver); !ok {
			r.Failed = append(r.Failed, "state-observation: push mode without StateObserver")
		} else {
			r.Passed = append(r.Passed, "state-observation")
		}
	}
	if len(r.Failed) > 0 {
		r.Status = StatusDegraded
		// ExecutableStepKinds is consumed as a route-selection hint. Once any
		// structural contract check fails, the declaration is not a safe basis
		// for advertising an executable route, even if unrelated steps might
		// happen to work. Keep the failure details, but fail the hint closed.
		r.ExecutableStepKinds = []string{}
	} else {
		r.ExecutableStepKinds = availableSteps(s, d)
	}
	r.UnavailableStepKinds = StepGapsFor(s, d)
	return r
}
