// Package portfoliostatus maps how current the Portfolio rows are onto the wire.
package portfoliostatus

import (
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/shared"
	"google.golang.org/protobuf/types/known/timestamppb"

	d "personal-planner/internal/portfolioread"
)

var syncStates = map[d.SyncState]sharedv1.PortfolioSyncState{
	d.SyncNone:        sharedv1.PortfolioSyncState_PORTFOLIO_SYNC_STATE_UNSPECIFIED,
	d.SyncCurrent:     sharedv1.PortfolioSyncState_PORTFOLIO_SYNC_STATE_CURRENT,
	d.SyncStale:       sharedv1.PortfolioSyncState_PORTFOLIO_SYNC_STATE_STALE,
	d.SyncUnavailable: sharedv1.PortfolioSyncState_PORTFOLIO_SYNC_STATE_UNAVAILABLE,
}

// ToProto is how current the Portfolio rows of a response are; nil when
// the workspace has no Portfolio.
func ToProto(status d.SyncStatus) *sharedv1.PortfolioSync {
	if status.State == d.SyncNone {
		return nil
	}
	out := &sharedv1.PortfolioSync{State: syncStates[status.State]}
	if !status.ObservedAt.IsZero() {
		out.ObservedAt = timestamppb.New(status.ObservedAt.UTC())
	}
	return out
}
