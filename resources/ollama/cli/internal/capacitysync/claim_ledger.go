package capacitysync

import (
	"context"
	"errors"
	"fmt"

	sharedcapacity "github.com/vrooli/vrooli/packages/capacity"
)

// ClaimLedger is the slice of the host capacity ledger the reservation handoff
// reads and releases: Ollama's own live claims.
type ClaimLedger interface {
	ActiveClaims(ctx context.Context, ownerID string) ([]sharedcapacity.ClaimInfo, error)
	ReleaseClaim(ctx context.Context, claimID string) error
}

// HostClaims reads and releases claims in the shared host ledger, opening it
// for each call: the commands that use it run once and exit.
type HostClaims struct{}

func (HostClaims) ActiveClaims(ctx context.Context, ownerID string) (claims []sharedcapacity.ClaimInfo, err error) {
	err = withHostBroker(ctx, func(b *sharedcapacity.Broker) (err error) {
		claims, err = b.ActiveClaims(ctx, ownerID)
		return err
	})
	return claims, err
}

func (HostClaims) ReleaseClaim(ctx context.Context, claimID string) error {
	return withHostBroker(ctx, func(b *sharedcapacity.Broker) error { return b.ReleaseClaim(ctx, claimID) })
}

func withHostBroker(ctx context.Context, use func(*sharedcapacity.Broker) error) error {
	broker, err := sharedcapacity.NewBroker(ctx, "")
	if err != nil {
		return fmt.Errorf("open host capacity ledger: %w", err)
	}
	return errors.Join(use(broker), broker.Close())
}

func (h *Handlers) claims() ClaimLedger {
	if h.Claims == nil {
		return HostClaims{}
	}
	return h.Claims
}
