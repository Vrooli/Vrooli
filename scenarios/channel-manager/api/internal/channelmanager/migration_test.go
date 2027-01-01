package channelmanager

import (
	"database/sql"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// Simulate an installation from before the split ledger. Exercise the same
// migration twice, once after restoring a private snapshot of the old format.
func TestLegacyCutoverAndRollback(t *testing.T) {
	ctx := t.Context()
	original := filepath.Join(t.TempDir(), "prior.db")
	restored := filepath.Join(t.TempDir(), "restored.db")
	db, err := sql.Open("sqlite", original)
	require.NoError(t, err)
	defer db.Close()
	_, err = db.ExecContext(ctx, "CREATE TABLE channel_manager_state (id INTEGER PRIMARY KEY CHECK(id=1),state_json TEXT NOT NULL)")
	require.NoError(t, err)
	platform := []Platform{{ID: "x", DailyCeiling: 6, ActionKinds: []string{"engage", "publish"}, Formats: testFormats()}}
	old, err := New(platform, nil)
	require.NoError(t, err)
	require.NoError(t, old.CreateIdentity(Identity{ID: "prior", PlatformID: "x", Purpose: "brand", EnvironmentRef: "fixture", Status: "active", LaneGrants: []string{"main"}}))
	at := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	done, err := old.Release("prior", "main", "historical", "completed-key", at)
	require.NoError(t, err)
	_, err = old.CompleteRelease(done.ActionID, "123456", "https://x.com/example/status/123456", "not_requested", "", at)
	require.NoError(t, err)
	held, err := old.ReleaseWithOptions("prior", "main", "held", "held-key", ReleaseOptions{DraftRevisionID: "pinned"}, at.Add(time.Hour))
	require.NoError(t, err)
	_, err = old.RecordProviderReleaseState(held.ID, "provider_held", "prior-hold", time.Time{}, at)
	require.NoError(t, err)
	pending, err := old.Enqueue("prior", "engage", at, 1, "prior-browser")
	require.NoError(t, err)
	pending.FailureClass = "manual_fallback"
	pending.ExecutionError = "fixture raw response"
	acked, err := old.Enqueue("prior", "engage", at, 2, "prior-ack")
	require.NoError(t, err)
	acked.ExecutionID = "execution-known"
	raw, err := json.Marshal(old.State())
	require.NoError(t, err)
	var fields map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(raw, &fields))
	delete(fields, "revision")
	raw, err = json.Marshal(fields)
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, "INSERT INTO channel_manager_state VALUES(1,?)", string(raw))
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, "VACUUM INTO ?", restored)
	require.NoError(t, err)
	require.NoError(t, db.Close())

	var first State
	for _, path := range []string{original, restored} {
		db, err := sql.Open("sqlite", path)
		require.NoError(t, err)
		defer db.Close()
		_, err = db.ExecContext(ctx, Schema())
		require.NoError(t, err)
		store := NewStore(db)
		template, err := New(platform, nil)
		require.NoError(t, err)
		var state *Service
		for range 2 {
			state, err = store.Snapshot(ctx, template)
			require.NoError(t, err)
			require.Equal(t, done, state.Releases["completed-key"])
			require.Equal(t, held, state.Releases["held-key"])
			require.Equal(t, "inspect_legacy", state.Releases["held-key"].NextAction(at))
			require.Equal(t, Executing, state.Actions[pending.ID].Status)
			require.Empty(t, state.Actions[pending.ID].ExecutionError)
			require.ErrorIs(t, state.Complete(pending.ID, "ambiguous", at), ErrReconcile)
			require.Equal(t, Executing, state.Actions[acked.ID].Status)
			require.Equal(t, "execution-known", state.Actions[acked.ID].ExecutionID)
			var untouched string
			require.NoError(t, db.QueryRowContext(ctx, "SELECT state_json FROM channel_manager_state").Scan(&untouched))
			require.Equal(t, string(raw), untouched)
		}
		require.NoError(t, store.Save(ctx, state))
		var n int
		require.NoError(t, db.QueryRowContext(ctx, "SELECT count(*) FROM channel_release").Scan(&n))
		require.Equal(t, 2, n)
		_, err = db.ExecContext(ctx, "UPDATE channel_manager_state SET state_json=?", string(raw))
		require.Error(t, err)
		_, err = db.ExecContext(ctx, "INSERT OR REPLACE INTO channel_manager_state VALUES(1,?)", string(raw))
		require.Error(t, err)
		_, err = db.ExecContext(ctx, "DELETE FROM channel_manager_state")
		require.Error(t, err)
		after, err := store.Snapshot(ctx, template)
		require.NoError(t, err)
		require.Equal(t, state.State(), after.State())
		if path == original {
			first = after.State()
		} else {
			require.Equal(t, first, after.State())
		}
		var check string
		require.NoError(t, db.QueryRowContext(ctx, "PRAGMA integrity_check").Scan(&check))
		require.Equal(t, "ok", check)
	}
	t.Log("Both pre-cutover copies remained byte-identical during reads. A private commit preserved 2 receipts and 4 actions including one held schedule, one ambiguous browser operation and one prior acknowledgement. Replacing or deleting the ledger with an old writer was refused. Restored and original projections agree.")
}
