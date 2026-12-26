package duplex

import (
	"context"
	"errors"
	"sync"

	sharedcapacity "github.com/vrooli/vrooli/packages/capacity"
)

// SharedCapacityGate delegates hosted-session admission to the shared
// capacity broker. It holds a small host claim for the lifetime of the hosted
// session and releases it on close/cancel, so hosted spend never bypasses the
// one capacity owner.
type SharedCapacityGate struct {
	// Demand is the host capacity reserved per hosted session. A realtime
	// audio session holds a modest interactive claim; it is configurable so
	// AU10 can tune it from measured profiles.
	Demand sharedcapacity.Demand

	once   sync.Once
	broker *sharedcapacity.Broker
	err    error
}

func NewSharedCapacityGate() *SharedCapacityGate {
	return &SharedCapacityGate{Demand: sharedcapacity.Demand{RAMBytes: 64 << 20, CPUMilli: 100}}
}

func (g *SharedCapacityGate) Admit(ctx context.Context, request CapacityRequest) (CapacityLease, error) {
	if ctx == nil {
		return nil, ErrNilContext
	}
	g.once.Do(func() {
		g.broker, g.err = sharedcapacity.NewBroker(context.Background(), "")
	})
	if g.err != nil || g.broker == nil {
		return nil, errors.Join(ErrCapacityUnavailable, g.err)
	}
	work := sharedcapacity.Work{
		OwnerID: "audio-tools:duplex:" + request.OperationID,
		Tier:    "interactive",
		Demand:  g.Demand,
	}
	lease, verdict, err := g.broker.Admit(ctx, work)
	if err != nil {
		return nil, errors.Join(ErrCapacityUnavailable, err)
	}
	if lease == nil || !verdictGranted(verdict) {
		return nil, ErrCapacityUnavailable
	}
	return &sharedCapacityLease{lease: lease}, nil
}

type sharedCapacityLease struct {
	lease sharedcapacity.Lease
	once  sync.Once
}

func (l *sharedCapacityLease) Release(ctx context.Context) error {
	var err error
	l.once.Do(func() {
		if ctx == nil {
			ctx = context.Background()
		}
		err = l.lease.Release(ctx)
	})
	return err
}

func verdictGranted(v sharedcapacity.Verdict) bool {
	switch v.Kind {
	case "grant", "granted":
		return true
	}
	return false
}
