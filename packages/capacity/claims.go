package capacity

import (
	"context"
	"errors"

	internalcapacity "github.com/vrooli/vrooli/internal/capacity"
)

// ClaimInfo is a read-only view of one ledger claim: what an owner needs to
// decide whether a claim it finds is its own.
type ClaimInfo struct {
	ClaimID      string
	OwnerKind    string
	OwnerID      string
	ResourceKind string
	Status       string
	GPUIndex     *int
	AmountBytes  int64
}

// ActiveClaims lists the live claims (reserved, granted or degraded) of one
// owner id; an empty ownerID lists every owner's.
func (b *Broker) ActiveClaims(ctx context.Context, ownerID string) ([]ClaimInfo, error) {
	if b == nil || b.store == nil {
		return nil, errors.New("capacity broker is unavailable")
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	claims, err := b.store.ListClaims(ctx, internalcapacity.ClaimFilter{OwnerID: ownerID, Statuses: internalcapacity.ActiveClaimStatuses()})
	if err != nil {
		return nil, err
	}
	out := make([]ClaimInfo, 0, len(claims))
	for _, claim := range claims {
		out = append(out, ClaimInfo{
			ClaimID: claim.ClaimID, OwnerKind: claim.OwnerKind, OwnerID: claim.OwnerID,
			ResourceKind: claim.ResourceKind, Status: claim.Status, GPUIndex: claim.GPUIndex, AmountBytes: claim.AmountBytes,
		})
	}
	return out, nil
}

// ReleaseClaim releases one claim by id, for an owner that lost the lease that
// held it and found the row by listing. Work that holds a lease releases the
// lease instead.
func (b *Broker) ReleaseClaim(ctx context.Context, claimID string) error {
	if b == nil || b.store == nil {
		return errors.New("capacity broker is unavailable")
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	_, err := b.store.ReleaseClaim(ctx, claimID)
	return err
}
