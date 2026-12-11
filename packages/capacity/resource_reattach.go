package capacity

import (
	"context"
	"errors"
	"fmt"
	"time"

	internalcapacity "github.com/vrooli/vrooli/internal/capacity"
)

// ErrResourceClaimsNotReusable indicates that an owner's existing active
// RAM/CPU claims are not the exact set requested. Callers may acquire a new
// set only when ReattachResources reports found=false; malformed existing
// sets return this error and must not be silently replaced.
var ErrResourceClaimsNotReusable = errors.New("capacity: existing resource claims are not reusable")

// ReattachResources resumes the exact active RAM/CPU claim set for a stable
// owner after its previous process has exited. It performs no admission,
// reclamation, sweep, heartbeat, or ledger mutation. found=false with nil
// error means the owner has no active RAM/CPU claims and may use
// AcquireNoReclaim to create a new set. Any partial, duplicate, or amount-
// mismatched set fails closed with ErrResourceClaimsNotReusable.
//
// Both amounts must be positive: this contract is specifically for an owner
// holding one RAM claim and one CPU claim together.
func (b *Broker) ReattachResources(ctx context.Context, ownerID string, ramBytes, cpuMilli int64) (RenewableLease, bool, error) {
	if b == nil || b.store == nil {
		return nil, false, errors.New("capacity broker is unavailable")
	}
	if ownerID == "" || ramBytes <= 0 || cpuMilli <= 0 {
		return nil, false, errors.New("capacity: reattachment requires an owner and positive RAM and CPU amounts")
	}
	claims, err := b.store.ListClaims(ctx, internalcapacity.ClaimFilter{
		OwnerKind: internalcapacity.OwnerKindOp,
		OwnerID:   ownerID,
		Statuses:  internalcapacity.ActiveClaimStatuses(),
	})
	if err != nil {
		return nil, false, fmt.Errorf("list existing capacity claims: %w", err)
	}
	var ramClaim, cpuClaim *internalcapacity.CapacityClaim
	for i := range claims {
		claim := &claims[i]
		switch claim.ResourceKind {
		case internalcapacity.ResourceKindRAM:
			if ramClaim != nil {
				return nil, true, fmt.Errorf("%w: duplicate RAM claims for owner %q", ErrResourceClaimsNotReusable, ownerID)
			}
			ramClaim = claim
		case internalcapacity.ResourceKindCPU:
			if cpuClaim != nil {
				return nil, true, fmt.Errorf("%w: duplicate CPU claims for owner %q", ErrResourceClaimsNotReusable, ownerID)
			}
			cpuClaim = claim
		}
	}
	if ramClaim == nil && cpuClaim == nil {
		return nil, false, nil
	}
	if ramClaim == nil || cpuClaim == nil || ramClaim.AmountBytes != ramBytes || cpuClaim.AmountBytes != cpuMilli {
		return nil, true, fmt.Errorf("%w: owner %q has RAM/CPU claims that do not match the requested pair", ErrResourceClaimsNotReusable, ownerID)
	}
	now := time.Now().UTC()
	if b.now != nil {
		now = b.now().UTC()
	}
	for _, claim := range []*internalcapacity.CapacityClaim{ramClaim, cpuClaim} {
		if claim.HeartbeatDeadlineAt == nil || !claim.HeartbeatDeadlineAt.After(now) {
			return nil, true, fmt.Errorf("%w: owner %q has an expired %s claim", ErrResourceClaimsNotReusable, ownerID, claim.ResourceKind)
		}
	}
	return &lease{broker: b, claims: []leaseClaim{
		{id: ramClaim.ClaimID, generation: ramClaim.Generation},
		{id: cpuClaim.ClaimID, generation: cpuClaim.Generation},
	}}, true, nil
}
