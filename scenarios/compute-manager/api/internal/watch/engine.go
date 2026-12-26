package watch

import (
	"context"

	watchv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/watch"
	"google.golang.org/protobuf/types/known/timestamppb"

	"compute-manager/internal/provider"
	"compute-manager/internal/rental"
)

var _ rental.Watch = (*Service)(nil)

// Engine is the part of rental.Engine that keeps the list.
type Engine interface {
	List(context.Context) (rental.List, error)
	Take(context.Context, []rental.Result) ([]string, error)
	RaiseList(ctx context.Context, above int64) error
}

// From reads the list from the rental engine and gives results back to it.
func From(e Engine) Rentals { return engine{e} }

type engine struct{ Engine }

func (e engine) Entries(ctx context.Context) (int64, []*watchv1.WatchEntry, error) {
	list, err := e.List(ctx)
	if err != nil {
		return 0, nil, err
	}
	out := make([]*watchv1.WatchEntry, 0, len(list.Entries))
	for _, entry := range list.Entries {
		one := &watchv1.WatchEntry{RentalId: entry.RentalID, ProviderId: entry.Provider, Mark: entry.Mark, Account: entry.Account, EndAt: timestamppb.New(entry.EndsAt)}
		for _, r := range entry.Resources {
			one.Resources = append(one.Resources, &watchv1.Resource{Kind: string(r.Kind), Id: r.ID})
		}
		out = append(out, one)
	}
	return list.Version, out, nil
}

func (e engine) Take(ctx context.Context, result *watchv1.WatchResult) error {
	one := rental.Result{ID: result.GetId(), RentalID: result.GetRentalId(), Outcome: result.GetOutcome(), Reason: result.GetReason(), TriedAt: result.GetTriedAt().AsTime()}
	for _, r := range result.GetResources() {
		if r.GetConfirmedGoneAt() != nil {
			one.Gone = append(one.Gone, rental.GoneResource{Resource: provider.Resource{Kind: provider.ResourceKind(r.GetResource().GetKind()), ID: r.GetResource().GetId()}, At: r.GetConfirmedGoneAt().AsTime()})
		}
	}
	_, err := e.Engine.Take(ctx, []rental.Result{one})
	return err
}

func (e engine) Raise(ctx context.Context, above int64) error { return e.RaiseList(ctx, above) }
