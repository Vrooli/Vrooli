package capacity

import (
	"context"
	"math"
	"time"

	"github.com/vrooli/vrooli/internal/hostinventory"
)

// GPU process attribution is scoped to the snapshot that measured occupancy.
// Never give a new claim, a changed grant or an ambiguous holder credit for a
// different snapshot's process. An uncredited claim still holds its full grant.
type gpuObservations map[string]gpuObservation

type gpuObservation struct {
	generation int64
	bytes      int64
	at         time.Time
	complete   bool
}

func (u claimUsage) observations(claims []CapacityClaim, snapshot hostinventory.Snapshot, now time.Time) gpuObservations {
	samples := make(gpuObservations)
	at := snapshot.FieldProvenance["gpu_processes"].ObservedAt
	if !completeGPUProcessProbe(snapshot) || at.IsZero() || at.After(now) || now.Sub(at) > MaxAdmissionSensingAge {
		return samples
	}
	for _, c := range claims {
		if c.ResourceKind != ResourceKindVRAM || !IsActiveClaimStatus(c.Status) ||
			c.CreatedAt.After(at) || (c.AmountChangedAt != nil && c.AmountChangedAt.After(at)) {
			continue
		}
		n := u.shares[c.ClaimID]
		for _, proc := range u.assigned[c.ClaimID] {
			if n < 0 || proc.UsedBytes > uint64(math.MaxInt64-n) {
				n = 0
				break
			}
			n += int64(proc.UsedBytes)
		}
		if n > 0 {
			// Unidentified workers can hide more use by this resident, but
			// cannot invalidate an independently attributed process. Its
			// bytes overlap the grant. Only a complete per-owner reading
			// can authorize a reduction at the private work boundary.
			_, shared := u.shares[c.ClaimID]
			samples[c.ClaimID] = gpuObservation{generation: c.Generation, bytes: n, at: at,
				complete: !shared && !u.uncertain.Contains(c.ClaimID)}
		}
	}
	return samples
}

func (samples gpuObservations) apply(ledger []CapacityClaim) {
	for i := range ledger {
		c := &ledger[i]
		if c.ResourceKind != ResourceKindVRAM {
			continue
		}
		c.ObservedAt, c.ObservedBytes = nil, 0
		if obs, ok := samples[c.ClaimID]; ok && obs.generation == c.Generation {
			c.ObservedAt, c.ObservedBytes = &obs.at, obs.bytes
		}
	}
}

// ProjectGPUUsage attaches the snapshot's own observations to a private copy
// of the ledger for a read-only probe. AdmitWork already does this in Sweep.
func ProjectGPUUsage(ctx context.Context, ledger []CapacityClaim, snapshot hostinventory.Snapshot, attr Attributor, now time.Time) []CapacityClaim {
	out := append([]CapacityClaim(nil), ledger...)
	observeClaimUsage(ctx, ledger, snapshot, attr).observations(ledger, snapshot, now).apply(out)
	return out
}
