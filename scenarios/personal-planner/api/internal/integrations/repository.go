package integrations

import "context"

type Repository interface {
	List(context.Context) ([]Connection, error)
	CreateFixture(context.Context, string) (Connection, error)
	get(context.Context, string) (Connection, error)
	SyncFixture(context.Context, SyncInput) (Connection, error)
	Disconnect(ctx context.Context, in SyncInput, configuredProvider bool) (Connection, error)
	calendarCursor(context.Context, string, string, string) (string, error)
	claimProviderRefresh(context.Context, bool, int64, int64) (refreshLease, error)
	releaseProviderRefresh(context.Context, string) error
	commitProviderSync(context.Context, SyncInput, refreshLease, refreshBatch) (Connection, error)
	recordProviderFailure(context.Context, SyncInput, refreshLease, string, string) (Connection, error)
}
