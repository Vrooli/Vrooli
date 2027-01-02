package capacity

import (
	"github.com/vrooli/vrooli/packages/capacity/kernel"
)

// This file is the one place a resident claim's amounts are derived from
// evidence (kernel.Sized). Admission, adoption, the companion claim path, fit,
// the claim view and reconciliation all read a ladder sized here; none of them
// restates the rule.
//
// Evidence per rung:
//   - declared: the manifest amount of the rung (a profile step, or the
//     preferred/floor pair when there is no profile);
//   - peak: the durable measured footprint for exactly this resource, rung,
//     footprint-scaling tunables and GPU;
//   - settled: that footprint has at least policy.SizingSettleSamples samples
//     and its measurement covers the whole lease (MeasuresCompletely).
//
// A settled measurement sets the rung in both directions; an unsettled one can
// only raise the declared amount; no measurement leaves the declared amount. A
// row whose peak is exactly the rung's declared amount is a seed an earlier
// binary wrote, not a measurement, and counts as none (SeedEqual).

const (
	// DefaultSizingHeadroomPct is the margin, in percent, added above a measured
	// peak when it sizes a rung.
	DefaultSizingHeadroomPct = 10
	// DefaultSizingSettleSamples is how many measured samples make a footprint
	// settled: one hour of 10-second sweeps.
	DefaultSizingSettleSamples = 360

	// FootprintRungDynamic names an amount that matches no declared rung: the
	// owner set it (a companion resize or an exact owner reservation). It is
	// recorded so it is visible, and never sizes a declared rung.
	FootprintRungDynamic = "dynamic"

	// FootprintRungOperation is the one rung of an operation family. An
	// operation's RAM footprint is keyed by its owner family, this rung and GPU 0.
	// OperationFootprint distinguishes component builds by tunables key.
	FootprintRungOperation = "operation"

	rungPreferred = "preferred"
	rungFloor     = "floor"
)

// MeasuresCompletely says whether a footprint's measurement covers all of the
// use its lease stands for. It is the one place that decides whether measured
// evidence is complete. Resident GPU attribution reads every process on the
// device that belongs to the resident, so after the dwell and the settle count
// its peak is the lease's use. An operation's footprint is read from its
// holder's process tree (operation_memory.go), and the work may run outside
// that tree: in a daemon, a transient unit or a resource server. Its peak is
// only a lower bound. Evidence that is only a lower bound is never settled,
// however many samples it has, so it can raise a declared amount and never
// lower it (the model's unsettledNeverShrinks).
func MeasuresCompletely(rung string) bool {
	return rung != FootprintRungOperation
}

// FootprintConfig is one measured configuration of a resource, except the
// rung: the resource, the values of its footprint-scaling tunables, and the GPU.
type FootprintConfig struct {
	Resource    string
	TunablesKey string
	GPUIndex    int
}

// SizedRung is one rung of a resource ladder after sizing.
type SizedRung struct {
	Label         string       `json:"label"`
	DeclaredBytes int64        `json:"declared_bytes"`
	AmountBytes   int64        `json:"amount_bytes"`
	Basis         kernel.Basis `json:"basis"`
	// PeakBytes and Samples describe the measured footprint for this rung. Both
	// are zero when there is none.
	PeakBytes int64 `json:"peak_bytes,omitempty"`
	Samples   int64 `json:"samples,omitempty"`
	Settled   bool  `json:"settled,omitempty"`
	// Partial marks a footprint whose measurement may not cover the whole
	// lease (MeasuresCompletely): it never settles and can only raise.
	Partial bool `json:"partial,omitempty"`
	// SeedEqual marks a footprint row that was ignored because its peak is
	// exactly the declared amount (see SeedEqual).
	SeedEqual bool `json:"seed_equal,omitempty"`
}

// SizedLadder is a resource's ladder with every rung sized. Unresolved is
// non-empty when the footprint configuration could not be resolved: every rung
// is then its declared amount and Unresolved says why.
type SizedLadder struct {
	Rungs      []SizedRung `json:"rungs"`
	Unresolved string      `json:"unresolved,omitempty"`
}

// sizingHeadroomPct is the policy margin; a negative value means the default.
func sizingHeadroomPct(policy Policy) int64 {
	if policy.SizingHeadroomPct < 0 {
		return DefaultSizingHeadroomPct
	}
	return int64(policy.SizingHeadroomPct)
}

// sizingSettleSamples is the policy settle count; zero or less means the default.
func sizingSettleSamples(policy Policy) int64 {
	if policy.SizingSettleSamples <= 0 {
		return DefaultSizingSettleSamples
	}
	return int64(policy.SizingSettleSamples)
}

// claimSteps is the declared ladder of a claim spec: its profile steps, or the
// preferred rung and, when distinct and positive, the floor rung. It mirrors
// the candidates admission decides over.
func claimSteps(claim *ResourceClaimSpec) []DegradeStep {
	if claim == nil {
		return []DegradeStep{{Label: "none", AmountBytes: 0}}
	}
	if claim.Profile != nil && len(claim.Profile.Steps) > 0 {
		return claim.Profile.Steps
	}
	steps := []DegradeStep{{Label: rungPreferred, AmountBytes: claim.PreferredBytes}}
	if claim.FloorBytes > 0 && claim.FloorBytes < claim.PreferredBytes {
		steps = append(steps, DegradeStep{Label: rungFloor, AmountBytes: claim.FloorBytes})
	}
	return steps
}

// measuredFootprint finds the measured footprint of one rung of one
// configuration. A manifest_default row is not a measurement.
// SeedEqual reports whether a footprint row's peak is exactly the declared
// amount of its rung. Earlier binaries wrote the manifest amount into the
// footprint as a measured seed, and a real peak landing on the declared byte is
// not credible, so such a row is not a measurement: sizing ignores it and
// `vrooli capacity footprint list` marks it.
func SeedEqual(row Footprint, declared int64) bool {
	return declared > 0 && row.PeakBytes == declared
}

func measuredFootprint(rows []Footprint, config FootprintConfig, rung string) (Footprint, bool) {
	for _, row := range rows {
		if row.Resource == config.Resource && row.Rung == rung && row.TunablesKey == config.TunablesKey &&
			row.GPUIndex == config.GPUIndex && row.Source == FootprintSourceMeasured && row.Samples > 0 {
			return row, true
		}
	}
	return Footprint{}, false
}

// A GPU observation at a declared zero-VRAM placement is drift. It cannot
// turn the CPU or unloaded alternative into a GPU work budget.
func nonGPUPlacement(label string) bool {
	return label == "cpu" || label == ResidencyBackendUnloaded
}

// SizeLadder sizes every rung of a declared ladder from the footprints of one
// configuration. It is the only sizing rule.
func SizeLadder(spec ResourceClaimSpec, config FootprintConfig, footprints []Footprint, policy Policy) SizedLadder {
	pct, settle := sizingHeadroomPct(policy), sizingSettleSamples(policy)
	steps := claimSteps(&spec)
	out := SizedLadder{Rungs: make([]SizedRung, 0, len(steps))}
	for _, step := range steps {
		rung := SizedRung{Label: step.Label, DeclaredBytes: step.AmountBytes}
		if step.AmountBytes == 0 && nonGPUPlacement(step.Label) {
			rung.Basis = kernel.Sourced
			out.Rungs = append(out.Rungs, rung)
			continue
		}
		evidence := kernel.Evidence{Declared: step.AmountBytes, Peak: kernel.Absent}
		if row, ok := measuredFootprint(footprints, config, step.Label); ok && SeedEqual(row, step.AmountBytes) {
			rung.PeakBytes, rung.Samples, rung.SeedEqual = row.PeakBytes, row.Samples, true
		} else if ok {
			complete := MeasuresCompletely(row.Rung)
			evidence.Peak, evidence.Settled = row.PeakBytes, complete && row.Samples >= settle
			rung.PeakBytes, rung.Samples, rung.Settled, rung.Partial = row.PeakBytes, row.Samples, evidence.Settled, !complete
		}
		rung.AmountBytes, rung.Basis, _ = kernel.Sized(pct, evidence)
		out.Rungs = append(out.Rungs, rung)
	}
	return out
}

// DeclaredLadder is a ladder whose footprints could not be consulted: every
// rung is its declared amount, and why is recorded.
func DeclaredLadder(spec ResourceClaimSpec, why string) SizedLadder {
	steps := claimSteps(&spec)
	out := SizedLadder{Rungs: make([]SizedRung, 0, len(steps)), Unresolved: why}
	for _, step := range steps {
		out.Rungs = append(out.Rungs, SizedRung{Label: step.Label, DeclaredBytes: step.AmountBytes, AmountBytes: step.AmountBytes, Basis: kernel.Sourced})
	}
	return out
}

// Rung finds a sized rung by label.
func (l SizedLadder) Rung(label string) (SizedRung, bool) {
	for _, rung := range l.Rungs {
		if rung.Label == label {
			return rung, true
		}
	}
	return SizedRung{}, false
}

// Apply returns the spec with each rung at its sized amount. Preferred is the
// sized amount of the first rung declared at the preferred amount; floor is the
// smallest sized amount among rungs declared at the floor amount, never above
// preferred. The spec's profile is copied, never mutated.
func (l SizedLadder) Apply(spec ResourceClaimSpec) ResourceClaimSpec {
	if len(l.Rungs) != len(claimSteps(&spec)) {
		return spec
	}
	out := spec
	preferred, floor := spec.PreferredBytes, int64(-1)
	preferredFound := false
	for _, rung := range l.Rungs {
		if !preferredFound && rung.DeclaredBytes == spec.PreferredBytes {
			preferred, preferredFound = rung.AmountBytes, true
		}
		if rung.DeclaredBytes == spec.FloorBytes && (floor < 0 || rung.AmountBytes < floor) {
			floor = rung.AmountBytes
		}
	}
	if floor < 0 {
		floor = spec.FloorBytes
	}
	if preferred > 0 && floor > preferred {
		floor = preferred
	}
	out.PreferredBytes, out.FloorBytes = preferred, floor
	if spec.Profile != nil && len(spec.Profile.Steps) > 0 {
		profile := *spec.Profile
		profile.Steps = make([]DegradeStep, len(spec.Profile.Steps))
		for i, step := range spec.Profile.Steps {
			profile.Steps[i] = DegradeStep{Label: step.Label, AmountBytes: l.Rungs[i].AmountBytes}
		}
		out.Profile = &profile
	}
	return out
}

// ClaimRung names the rung a recorded claim sits at: the step of its own
// profile whose amount it holds. A claim without a profile sits at "preferred"
// or "floor" when it holds its stored preferred or floor amount, the labels
// claimSteps gives a ladder without a profile. Sizing stores the sized amounts
// on the claim, so the match holds after sizing. Any other amount was set by
// its owner and is FootprintRungDynamic.
func ClaimRung(c CapacityClaim) string {
	if c.DegradeProfile != nil && len(c.DegradeProfile.Steps) > 0 {
		for _, step := range c.DegradeProfile.Steps {
			if step.AmountBytes == c.AmountBytes {
				return step.Label
			}
		}
		return FootprintRungDynamic
	}
	switch {
	case c.AmountBytes == c.PreferredBytes:
		return rungPreferred
	case c.FloorBytes > 0 && c.FloorBytes < c.PreferredBytes && c.AmountBytes == c.FloorBytes:
		return rungFloor
	}
	return FootprintRungDynamic
}
