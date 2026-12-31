package channelmanager

import (
	"database/sql"
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func openCampaignStore(t *testing.T, path string) Store {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	db.SetMaxOpenConns(1)
	_, err = db.Exec(Schema())
	require.NoError(t, err)
	return NewStore(db)
}

// [REQ:CHANMGR-P0-029] Two independent API processes may read the same
// revision before either of them finishes checking an external asset.
func TestWorkspaceConflictPreservesWinningRevisionAcrossConnections(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "workspace.db")
	first, second := openCampaignStore(t, path), openCampaignStore(t, path)
	empty, err := first.LoadWorkspace(ctx)
	require.NoError(t, err)
	require.Equal(t, Workspace{}, empty)
	start := Workspace{State: json.RawMessage(`{"s":{"name":"Spring"}}`)}
	saved, err := first.SaveWorkspace(ctx, start)
	require.NoError(t, err)
	require.EqualValues(t, 1, saved.Revision)
	_, err = second.SaveWorkspace(ctx, start)
	require.ErrorIs(t, err, ErrWorkspaceConflict)
	stale, err := second.LoadWorkspace(ctx)
	require.NoError(t, err)
	require.Equal(t, saved, stale)
	saved.State = json.RawMessage(`{"s":{"name":"Fall"}}`)
	updated, err := first.SaveWorkspace(ctx, saved)
	require.NoError(t, err)
	require.EqualValues(t, 2, updated.Revision)
	_, err = second.SaveWorkspace(ctx, stale)
	require.ErrorIs(t, err, ErrWorkspaceConflict)
	_, err = second.SaveWorkspace(ctx, Workspace{Revision: 2, State: json.RawMessage("{")})
	require.Error(t, err)
	require.NotErrorIs(t, err, ErrWorkspaceConflict)
	current, err := second.LoadWorkspace(ctx)
	require.NoError(t, err)
	require.Equal(t, updated, current)
}

func TestWorkspaceOutageCannotMasqueradeAsFirstVisit(t *testing.T) {
	store := openCampaignStore(t, ":memory:")
	_, err := store.db.ExecContext(t.Context(), "DROP TABLE channel_manager_workspace")
	require.NoError(t, err)
	_, err = store.LoadWorkspace(t.Context())
	require.Error(t, err)
	_, err = store.SaveWorkspace(t.Context(), Workspace{State: json.RawMessage("{}")})
	require.Error(t, err)
	require.NotErrorIs(t, err, ErrWorkspaceConflict)
}
