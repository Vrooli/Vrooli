package capacity

import (
	"context"
	"sort"
	"time"
)

// Operation memory is measured the way resident GPU memory is: each sweep
// reads what a holder's work holds now and records it as the claim's sample,
// so the lease is seen instead of counted again on top of the observation.
//
// Only work the holder started after a claim was created is that claim's. A
// holder's direct children are its pieces of work: each child, with all its
// descendants, belongs to the most recent live RAM claim of that holder created
// at or before the child started. The holder process itself, and any child that
// predates every live claim, is attributed to nothing: a long-lived server that
// holds a claim for in-process work stays unmeasured and keeps counting in
// full. Attribution may undercount a claim, never overcount it, which is what
// keeps occupied above real use.

// sampleOperationMemory measures every live RAM claim that has a holder this
// process can probe. A claim with no attributed process is sampled as zero,
// which leaves it counting in full. With recordFootprints, an operation's
// measured use also becomes its family's footprint under the same dwell rule
// resident samples use. Returns the number of claims sampled.
func sampleOperationMemory(ctx context.Context, store ClaimRepository, claims []CapacityClaim, memory ProcessMemory, policy Policy, now time.Time, recordFootprints bool) int {
	byHolder := map[Holder][]CapacityClaim{}
	for _, c := range claims {
		if IsActiveClaimStatus(c.Status) && c.ResourceKind == ResourceKindRAM && c.Holder.local() {
			byHolder[c.Holder] = append(byHolder[c.Holder], c)
		}
	}
	if len(byHolder) == 0 {
		return 0
	}
	halflife := policy.ObservedPeakHalflife
	if halflife <= 0 {
		halflife = DefaultObservedPeakHalflife
	}
	footprints, _ := store.(FootprintRepository)
	sampled := 0
	for holder, held := range byHolder {
		procs, ok := memory.Descendants(ctx, holder)
		if !ok {
			continue
		}
		measured := attributeDescendants(held, procs)
		for _, claim := range held {
			observed := measured[claim.ClaimID]
			var prevAt time.Time
			if claim.ObservedAt != nil {
				prevAt = *claim.ObservedAt
			}
			peak := DecayedPeak(claim.ObservedPeakBytes, observed, prevAt, now, halflife)
			var absence *AbsenceProof
			if observed == 0 {
				// The whole tree was read now; nothing in it is this claim's.
				absence = &AbsenceProof{Generation: claim.Generation, ObservedAt: now}
			}
			updated, err := store.RecordObserved(ctx, claim.ClaimID, observed, peak, now, absence)
			if err != nil || !IsActiveClaimStatus(updated.Status) {
				continue
			}
			if recordFootprints && footprints != nil && claim.OwnerKind == OwnerKindOp && observed > 0 && heldRung(updated, policy, now) {
				identity := OperationFootprint(claim.OwnerID)
				_, _ = footprints.RecordFootprint(ctx, FootprintObservation{
					Resource: identity.Resource, Rung: identity.Rung, TunablesKey: identity.TunablesKey,
					GPUIndex: identity.GPUIndex, Bytes: observed,
					Source: FootprintSourceMeasured, ObservedAt: now,
				})
			}
			sampled++
		}
	}
	return sampled
}

// attributeDescendants sums each holder descendant's memory into the claim its
// branch belongs to. Every process counts toward at most one claim.
func attributeDescendants(claims []CapacityClaim, procs []ProcessUse) map[string]int64 {
	ordered := append([]CapacityClaim(nil), claims...)
	sort.SliceStable(ordered, func(i, j int) bool {
		if !ordered[i].CreatedAt.Equal(ordered[j].CreatedAt) {
			return ordered[i].CreatedAt.Before(ordered[j].CreatedAt)
		}
		return ordered[i].ClaimID < ordered[j].ClaimID
	})
	branchStart := map[int]time.Time{}
	for _, p := range procs {
		if p.PID == p.Branch {
			branchStart[p.Branch] = p.StartedAt
		}
	}
	out := map[string]int64{}
	for _, p := range procs {
		started, ok := branchStart[p.Branch]
		if !ok || !p.Known || p.StartedAt.Before(started) {
			// A branch without its root, or a process older than its branch (a
			// reused PID), cannot be placed.
			continue
		}
		owner := ""
		for _, c := range ordered {
			if c.CreatedAt.After(started) {
				break
			}
			owner = c.ClaimID
		}
		if owner != "" {
			out[owner] += p.Bytes
		}
	}
	return out
}
