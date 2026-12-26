package sourcepolicy_test

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	apidb "github.com/vrooli/api-core/database"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/source-ledger/v1/shared"
	_ "modernc.org/sqlite"

	"source-ledger/internal/journal"
	"source-ledger/internal/sourcepolicy"
)

func TestTrustDecisionsReadAndWriteOnlyTheLeasedTestDatabase(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	testPath := filepath.Join(dir, "test.db")
	primaryPath := filepath.Join(dir, "primary.db")
	open := func(path string) *apidb.RoutedDB {
		t.Helper()
		db, err := apidb.Open(ctx, apidb.Config{Driver: apidb.DriverSQLite, DSN: path})
		require.NoError(t, err)
		require.NoError(t, apidb.EnsureSchemas(ctx, db.Primary(), apidb.SchemaProviderFunc(journal.Schema)))
		return db
	}
	db := open(primaryPath)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	fixture := open(testPath)
	require.NoError(t, fixture.Close())
	require.NoError(t, db.InstallTestPool(ctx, testPath, "source-trust-test", 0))

	testCtx := apidb.WithTestMode(ctx)
	repo := sourcepolicy.NewRepository(db, db.Reader())
	res, _, err := repo.Set(testCtx, "agent-memory", sourcepolicy.Decision{
		Target: sourcepolicy.Target{Kind: "publisher", ID: "publisher"},
		State:  sharedv1.TrustState_TRUST_STATE_DISPUTED, Reviewer: "test-reviewer", Reason: "fixture",
	}, 0)
	require.NoError(t, err)
	require.EqualValues(t, 1, res.Revision)
	decisions, revision, err := repo.List(testCtx, "agent-memory", 0, 1)
	require.NoError(t, err)
	require.EqualValues(t, 1, revision)
	require.Len(t, decisions, 1)

	decisions, revision, err = repo.List(ctx, "agent-memory", 0, 1)
	require.NoError(t, err)
	require.Zero(t, revision)
	require.Empty(t, decisions)
}
