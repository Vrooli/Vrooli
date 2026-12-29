package capacity

import (
	"context"
	"math"
	"time"

	"github.com/vrooli/vrooli/internal/hostinventory"
)

const (
	halfLifeDecayBase = 0.5
)

// DecayedPeak folds a new observed sample into a decaying high-water mark
// (VRAM is non-compressible, so we size to the peak, not an
// average). The prior peak decays geometrically — losing half its value every
// halflife — but the result is NEVER below the new observed sample (a real
// working-set reading always wins). A first sample (zero prior / unknown prevAt)
// yields exactly the observed value.
func DecayedPeak(prevPeak, observed int64, prevAt, now time.Time, halflife time.Duration) int64 {
	decayed := prevPeak
	if halflife > 0 && !prevAt.IsZero() && now.After(prevAt) {
		factor := math.Pow(halfLifeDecayBase, float64(now.Sub(prevAt))/float64(halflife))
		decayed = int64(float64(prevPeak) * factor)
	}
	if decayed < 0 {
		decayed = 0
	}
	if observed > decayed {
		return observed
	}
	return decayed
}

// SampleObservedUsage records per-claim observed GPU usage + the decaying peak for
// every active VRAM claim in `claims`, using the live snapshot and attributor
// It is best-effort telemetry: a RecordObserved error on one claim is
// skipped (the next sweep retries), never fatal. The per-claim decaying sample
// never sets an amount; the durable footprint the resolver variant records does,
// through sizing (sizing.go). Returns the number of claims sampled.
func SampleObservedUsage(ctx context.Context, store ClaimRepository, claims []CapacityClaim, snapshot hostinventory.Snapshot, attr Attributor, policy Policy, now time.Time) int {
	return SampleObservedUsageWithFootprints(ctx, store, claims, snapshot, attr, policy, now, nil)
}

// FootprintIdentity names the durable footprint row a claim's sample belongs to.
type FootprintIdentity struct {
	Resource    string
	Rung        string
	TunablesKey string
	GPUIndex    int
}

// FootprintResolver identifies a claim's footprint. Sizer.Resolver is the one
// production resolver; an error means the sample records no footprint.
type FootprintResolver func(CapacityClaim) (FootprintIdentity, error)

func SampleObservedUsageWithFootprints(ctx context.Context, store ClaimRepository, claims []CapacityClaim, snapshot hostinventory.Snapshot, attr Attributor, policy Policy, now time.Time, resolve FootprintResolver) int {
	if attr == nil {
		attr = unknownAttributor{}
	}
	return sampleClaimUsage(ctx, store, claims, snapshot, observeClaimUsage(ctx, claims, snapshot, attr), policy, now, resolve)
}

func sampleClaimUsage(ctx context.Context, store ClaimRepository, claims []CapacityClaim, snapshot hostinventory.Snapshot, usage claimUsage, policy Policy, now time.Time, resolve FootprintResolver) int {
	halflife := policy.ObservedPeakHalflife
	if halflife <= 0 {
		halflife = DefaultObservedPeakHalflife
	}
	sampled := 0
	for _, claim := range claims {
		if !IsActiveClaimStatus(claim.Status) || claim.ResourceKind != ResourceKindVRAM {
			continue
		}
		workers := usage.assigned[claim.ClaimID]
		share, shared := usage.shares[claim.ClaimID]
		if usage.uncertain.Contains(claim.ClaimID) || (len(workers) == 0 && !shared && !gpuProcessAbsenceVerified(snapshot, claim, now)) {
			continue
		}
		observed := share
		for _, proc := range workers {
			observed += int64(proc.UsedBytes)
		}
		if shared && observed == 0 {
			// A zero share is not absence: the holder's processes went to its
			// earlier claims.
			continue
		}
		var prevAt time.Time
		if claim.ObservedAt != nil {
			prevAt = *claim.ObservedAt
		}
		peak := DecayedPeak(claim.ObservedPeakBytes, observed, prevAt, now, halflife)
		var absence *AbsenceProof
		if observed == 0 {
			absence = &AbsenceProof{Generation: claim.Generation, ObservedAt: snapshot.FieldProvenance["gpu_processes"].ObservedAt}
		}
		updated, err := store.RecordObserved(ctx, claim.ClaimID, observed, peak, now, absence)
		if err != nil || !IsActiveClaimStatus(updated.Status) {
			continue
		}
		// A share is not a per-claim measurement, so it never becomes a
		// durable footprint. Only measurements are recorded: a declared amount
		// written as a seed would win the monotonic peak and hide every smaller
		// measurement, so sizing could never lower a rung. A claim that only just
		// changed rung is still unloading or loading the previous one, so its
		// use is not yet the new rung's footprint.
		if footprints, ok := store.(FootprintRepository); ok && resolve != nil && !shared && observed > 0 &&
			claim.Generation == updated.Generation && heldRung(updated, policy, now) {
			if identity, err := resolve(claim); err == nil {
				_, _ = footprints.RecordFootprint(ctx, FootprintObservation{
					Resource: identity.Resource, Rung: identity.Rung, TunablesKey: identity.TunablesKey,
					GPUIndex: identity.GPUIndex, Bytes: observed,
					Source: FootprintSourceMeasured, ObservedAt: now,
				})
			}
		}
		sampled++
	}
	return sampled
}

// heldRung reports whether a claim has held its current amount for at least
// policy.DegradeDebounce, the dwell the broker itself waits before moving a
// claim again. The clock is AmountChangedAt, which only creation and an amount
// change set; a row written before that column existed falls back to
// UpdatedAt, which is never earlier than the last amount change and so only
// waits longer.
func heldRung(claim CapacityClaim, policy Policy, now time.Time) bool {
	if policy.DegradeDebounce <= 0 {
		return true
	}
	changed := claim.UpdatedAt
	if claim.AmountChangedAt != nil {
		changed = *claim.AmountChangedAt
	}
	return now.Sub(changed) >= policy.DegradeDebounce
}
