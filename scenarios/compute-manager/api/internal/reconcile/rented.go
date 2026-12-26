package reconcile

import (
	"context"
	"time"

	"compute-manager/internal/limit"
	"compute-manager/internal/provider"

	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/shared"
)

// Rented is what accounts, costs and the comparison read about one rental. The
// rental engine owns the record.
type Rented struct {
	ID, Provider, Name string
	// Purpose is deployment for a server another app looks after.
	Deployment bool
	Payer      sharedv1.Payer
	// Live until every part of it is confirmed gone.
	Live bool
	// Kept on by a person, so nothing has to end it.
	Kept          bool
	Parked        bool
	StillCharging bool
	ServerID      string
	Mark          string
	Offer         provider.Offer
	StartedAt     time.Time
	// EndsAt is when it has to end. Zero for one that is kept or parked.
	EndsAt    time.Time
	EndedAt   time.Time
	Resources []provider.Resource
	// Costs are what it was charged and may be charged, one for each server it
	// has had.
	Costs []limit.Commitment
}

func (r Rented) ComputerID() string { return "rental:" + r.ID }

// Rentals lists every rental there ever was.
type Rentals interface {
	Rented(ctx context.Context) ([]Rented, error)
}
