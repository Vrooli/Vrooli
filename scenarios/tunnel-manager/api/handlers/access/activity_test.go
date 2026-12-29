package access_test

import (
	"context"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/databasetest"
	"github.com/vrooli/api-core/filerouting"
	"github.com/vrooli/api-core/schedule"
	"github.com/vrooli/api-core/storage"
	accessv1 "github.com/vrooli/vrooli/packages/proto/gen/go/tunnel-manager/v1/access"

	"tunnel-manager/handlers/access"
	"tunnel-manager/handlers/config"
	"tunnel-manager/internal/exposure"
	"tunnel-manager/internal/modules"
	"tunnel-manager/internal/routes"
)

// Exercise the composition used in main, including every registered schema.
// No watcher or connector starts, and retrieving history has no network side effects.
func TestProductionHistoryMergesBrokerAndSignInEvents(t *testing.T) {
	ctx := context.Background()
	db := database.NewFromPrimary(databasetest.NewSQLite(t))
	require.NoError(t, database.EnsureSchemas(ctx, db.Primary(), modules.AllSchemas()...))
	clock := schedule.System()
	manifest := routes.NewService(routes.NewSQLiteRepository(db, clock))
	domain, err := access.NewProduction(db, clock, manifest, config.NewProductionService(db, clock, manifest, filerouting.New(storage.Paths{StateDir: t.TempDir()})), nil)
	require.NoError(t, err)
	handler := access.NewConnectHandler(access.Deps{Service: domain.Service})
	repo := exposure.NewSQLiteRepository(db, clock)
	l, err := repo.Create(ctx, exposure.Lease{Scenario: "notes", RequestedBy: "private", ExpiresAt: time.Now().Add(time.Hour)})
	require.NoError(t, err)
	revoked := l
	revoked.Status = exposure.LeaseRevoked
	_, err = repo.Save(ctx, revoked, l)
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, `INSERT INTO access_events(at, hostname, text) VALUES(?, 'notes.example.org','Sign-in checked')`, time.Now().Add(time.Second).UTC().Format(time.RFC3339Nano))
	require.NoError(t, err)
	response, err := handler.GetAccessHistory(ctx, connect.NewRequest(&accessv1.GetAccessHistoryRequest{Limit: 2}))
	require.NoError(t, err)
	events := response.Msg.Events
	require.Len(t, events, 2)
	require.Equal(t, "Sign-in checked", events[0].Text)
	require.Equal(t, "notes · Remote access grant revoked", events[1].Text)
	require.Empty(t, events[1].Hostname)
	require.NotNil(t, events[1].At)
}
