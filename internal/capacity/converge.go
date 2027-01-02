package capacity

import (
	"context"
	"fmt"
	"reflect"
	"time"
)

// claimRung names a resource claim's rung as sizing reads it: ClaimRung,
// kept only when the resource's declared ladder has that label. A label the
// ladder does not declare (an exact owner reservation of a resource that
// declares a profile holds "preferred" by ClaimRung) is the owner's amount,
// FootprintRungDynamic, so it is neither measured under nor sized as a rung.
func (s Sizer) claimRung(c CapacityClaim) string {
	rung := ClaimRung(c)
	if rung == FootprintRungDynamic || c.OwnerKind != OwnerKindResource {
		return rung
	}
	m, ok := s.manifest(c.OwnerID)
	if !ok || m.Claim == nil {
		return rung
	}
	for _, step := range claimSteps(m.Claim) {
		if step.Label == rung {
			// A granted GPU worker can retain exactly its old CPU/unloaded
			// floor. Only a placement change can put it on that zero rung.
			if step.AmountBytes == 0 && legacyResidentFloor(c) {
				return FootprintRungDynamic
			}
			return rung
		}
	}
	return FootprintRungDynamic
}

// idlePastGrace reports whether a claim's owner has reported it idle for at
// least its idle grace: the only time sizing may take capacity back from it.
func idlePastGrace(c CapacityClaim, policy Policy, now time.Time) bool {
	return c.ActivityState == ActivityIdle && !now.Before(IdleSince(c).Add(effectiveIdleGrace(c, policy)))
}

// convergeTo is the amount a live claim holds once sized to target. It is the
// one rule re-admission and the sweep share: a claim grows to its sized amount
// at once, and shrinks only once its owner has been idle past its grace.
// Running work is never shrunk.
func convergeTo(c CapacityClaim, target int64, policy Policy, now time.Time) int64 {
	if target < c.AmountBytes && !idlePastGrace(c, policy, now) {
		return c.AmountBytes
	}
	return target
}

// Convergence is the sized form of a live resident claim: the amount, ladder
// and profile it should hold now.
type Convergence struct {
	Rung           string
	FromBytes      int64
	AmountBytes    int64
	PreferredBytes int64
	FloorBytes     int64
	Profile        *DegradeProfile
}

// Converge sizes a live resident claim in place. ok is false when there is
// nothing to write: the claim is not a resource claim at a declared rung, its
// configuration cannot be identified, it already holds its sized ladder, or it
// holds more than its sized amount under running work (kept as it is, so its
// rung stays recognisable).
func (s Sizer) Converge(c CapacityClaim, policy Policy, now time.Time) (Convergence, bool) {
	if c.OwnerKind != OwnerKindResource || !IsActiveClaimStatus(c.Status) || c.Status == StatusReserved {
		return Convergence{}, false
	}
	rung := s.claimRung(c)
	m, ok := s.residentManifest(c)
	if rung == FootprintRungDynamic || !ok || m.Claim == nil {
		return Convergence{}, false
	}
	ladder := s.Ladder(c.OwnerID, c.GPUIndex, *m.Claim)
	sized, found := ladder.Rung(rung)
	if ladder.Unresolved != "" || !found {
		return Convergence{}, false
	}
	if convergeTo(c, sized.AmountBytes, policy, now) != sized.AmountBytes {
		return Convergence{}, false
	}
	applied := ladder.Apply(*m.Claim)
	out := Convergence{Rung: rung, FromBytes: c.AmountBytes, AmountBytes: sized.AmountBytes,
		PreferredBytes: applied.PreferredBytes, FloorBytes: applied.FloorBytes, Profile: applied.Profile}
	if out.AmountBytes == c.AmountBytes && out.PreferredBytes == c.PreferredBytes && out.FloorBytes == c.FloorBytes && reflect.DeepEqual(out.Profile, c.DegradeProfile) {
		return Convergence{}, false
	}
	return out, true
}

// ClaimConverger writes a convergence. It keeps the claim's amount clock: the
// claim stays at the same rung, so footprint recording continues.
type ClaimConverger interface {
	ConvergeClaim(ctx context.Context, claimID string, generation int64, to Convergence) (CapacityClaim, error)
}

// ConvergeResidents sizes every live resident claim to its current evidence.
// The maintenance pass runs it after each sweep, so a measured footprint
// corrects a resident's reservation without waiting for a restart.
//
// Growth needs no admission and is never refused: the resident already uses
// that memory, the sweep attributes the use to its claim, and the pool already
// counts attributed use as occupied. Growing the claim to its measured size
// reserves only the part not in use right now (the headroom above the current
// sample), so it never reclaims anyone. A shrink waits until the owner has
// been idle past its grace.
func ConvergeResidents(ctx context.Context, store ClaimRepository, sizer Sizer, policy Policy, now time.Time) ([]Convergence, error) {
	writer, ok := store.(ClaimConverger)
	if !ok {
		return nil, fmt.Errorf("the capacity store cannot converge claims")
	}
	claims, err := store.ListClaims(ctx, ClaimFilter{OwnerKind: OwnerKindResource, Statuses: ActiveClaimStatuses()})
	if err != nil {
		return nil, err
	}
	var out []Convergence
	for _, c := range claims {
		to, ok := sizer.Converge(c, policy, now)
		if !ok {
			continue
		}
		// A lost generation race (the owner reported activity meanwhile) is
		// left to the next pass, which reads the claim afresh.
		if _, err := writer.ConvergeClaim(ctx, c.ClaimID, c.Generation, to); err == nil {
			out = append(out, to)
		}
	}
	return out, nil
}

// OwnerRung sizes one rung an owner names, such as the model an Ollama
// reservation loads. The declared figure is the rung's amount in the
// resource's ladder when the ladder declares that label, and otherwise the
// owner's own estimate; the footprint of that rung is the evidence. The
// unresolved reason is non-empty when the configuration could not be
// identified, and the amount is then the declared one.
func (s Sizer) OwnerRung(resource string, gpu *int, label string, estimate int64) (SizedRung, string) {
	if m, ok := s.manifest(resource); ok && m.Claim != nil {
		ladder := s.Ladder(resource, gpu, *m.Claim)
		if rung, found := ladder.Rung(label); found {
			return rung, ladder.Unresolved
		}
	}
	spec := ResourceClaimSpec{PreferredBytes: estimate, FloorBytes: estimate,
		Profile: &DegradeProfile{Steps: []DegradeStep{{Label: label, AmountBytes: estimate}}}}
	ladder := s.Ladder(resource, gpu, spec)
	return ladder.Rungs[0], ladder.Unresolved
}

// SizeOwnerRungOptions names one owner rung and where to read its evidence.
type SizeOwnerRungOptions struct {
	Root     string
	Resource string
	GPUIndex *int
	Rung     string
	Estimate int64
	// OpenStore opens the ledger; nil opens the host ledger.
	OpenStore func(context.Context) (AdmitStore, error)
	// OperatorChoices loads the operator's per-resource choices; they identify
	// a footprint that depends on a tunable.
	OperatorChoices func(context.Context) (map[string]FitResourceChoice, error)
}

// SizeOwnerRung reads the ledger's footprints and sizes one owner rung with
// OwnerRung. It fails only when the ledger cannot be opened or read.
func SizeOwnerRung(ctx context.Context, opts SizeOwnerRungOptions) (SizedRung, string, error) {
	store, err := openAdmitStore(ctx, AdmitOptions{OpenStore: opts.OpenStore})
	if err != nil {
		return SizedRung{}, "", err
	}
	defer store.Close()
	policy, err := store.GetPolicy(ctx)
	if err != nil {
		return SizedRung{}, "", err
	}
	rung, unresolved := NewSizer(ctx, store, opts.Root, opts.OperatorChoices, policy).OwnerRung(opts.Resource, opts.GPUIndex, opts.Rung, opts.Estimate)
	return rung, unresolved, nil
}
