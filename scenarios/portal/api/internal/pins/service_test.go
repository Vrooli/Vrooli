package pins_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	apidb "github.com/vrooli/api-core/database"
	dbtest "github.com/vrooli/api-core/databasetest"
	"portal/internal/pins"
)

func TestPinsAreActorScopedDurableAndRejectPortalIdentity(t *testing.T) {
	ctx := context.Background()
	db := dbtest.NewSQLite(t)
	require.NoError(t, apidb.EnsureSchemas(ctx, db, apidb.SchemaProviderFunc(pins.Schema)))
	now := time.Date(2026, 11, 21, 12, 0, 0, 0, time.UTC)
	service := pins.NewService(pins.NewSQLiteRepository(db), func() time.Time { return now })

	alice, err := service.Set(ctx, "alice", "app-monitor", true)
	require.NoError(t, err)
	require.Equal(t, []string{"app-monitor"}, alice)
	bob, err := service.List(ctx, "bob")
	require.NoError(t, err)
	require.Empty(t, bob)

	// Recreate the domain objects over the same durable database handle.
	restarted := pins.NewService(pins.NewSQLiteRepository(db), func() time.Time { return now.Add(time.Second) })
	got, err := restarted.List(ctx, "alice")
	require.NoError(t, err)
	require.Equal(t, []string{"app-monitor"}, got)

	_, err = restarted.Set(ctx, "alice", "portal", true)
	require.ErrorIs(t, err, pins.ErrInvalidPin)
	got, err = restarted.Set(ctx, "alice", "app-monitor", false)
	require.NoError(t, err)
	require.Empty(t, got)
}

func TestPinCountIsBoundedPerActor(t *testing.T) {
	ctx := context.Background()
	db := dbtest.NewSQLite(t)
	require.NoError(t, apidb.EnsureSchemas(ctx, db, apidb.SchemaProviderFunc(pins.Schema)))
	service := pins.NewService(pins.NewSQLiteRepository(db), nil)
	for index := 0; index < 105; index++ {
		_, err := service.Set(ctx, "alice", "app-"+letters(index), true)
		require.NoError(t, err)
	}
	items, err := service.List(ctx, "alice")
	require.NoError(t, err)
	require.Len(t, items, 100)
	items, err = service.List(ctx, "bob")
	require.NoError(t, err)
	require.Empty(t, items)
}

func letters(index int) string {
	const alphabet = "abcdefghijklmnopqrstuvwxyz"
	if index < len(alphabet) {
		return string(alphabet[index])
	}
	return string(alphabet[index/len(alphabet)]) + string(alphabet[index%len(alphabet)])
}
