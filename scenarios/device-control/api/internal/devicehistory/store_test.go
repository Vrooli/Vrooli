package devicehistory

import (
	"database/sql"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	_ "modernc.org/sqlite"
)

func TestCheckpointPublicationAndRetention(t *testing.T) {
	ctx := t.Context()
	db, err := sql.Open("sqlite", ":memory:")
	require.NoError(t, err)
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	_, err = db.ExecContext(ctx, Schema())
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, `CREATE TABLE device_control_sessions (
		id TEXT, device_id TEXT, actor TEXT, state TEXT, expires_at TEXT, observation_only BOOLEAN
	)`)
	require.NoError(t, err)
	now := time.Now().UTC()
	expires := now.Add(time.Minute).Format(time.RFC3339Nano)
	for _, row := range [][]any{
		{"held", "target", "agent", "held", expires, false},
		{"other", "different", "agent", "held", expires, false},
		{"ended", "target", "agent", "released", expires, false},
		{"old", "target", "agent", "held", now.Add(-time.Minute).Format(time.RFC3339Nano), false},
		{"observe", "target", "agent", "held", expires, true},
	} {
		_, err := db.ExecContext(ctx, `INSERT INTO device_control_sessions VALUES (?, ?, ?, ?, ?, ?)`, row...)
		require.NoError(t, err)
	}
	store := New(db)
	makeEntry := func(when time.Time) Checkpoint {
		return Checkpoint{ID: uuid.NewString(), AgentRunID: uuid.NewString(), Action: "tap", CapturedAt: when, Availability: Available, Width: 1, Height: 1}
	}
	image := []byte{0x89, 'P', 'N', 'G'}
	for _, epoch := range []string{"other", "ended", "old", "observe", ""} {
		require.NoError(t, store.AppendIfHeld(ctx, "owner", "target", epoch, "agent", makeEntry(now), image))
	}
	require.NoError(t, store.AppendIfHeld(ctx, "owner", "target", "held", "wrong", makeEntry(now), image))
	entries, err := store.List(ctx, "owner", "target", now)
	require.NoError(t, err)
	require.Empty(t, entries)
	old := makeEntry(now.Add(-maxAge))
	require.NoError(t, store.AppendIfHeld(ctx, "owner", "target", "held", "agent", old, image))
	_, err = store.Image(ctx, "owner", "target", old.ID, now)
	require.ErrorIs(t, err, ErrCheckpointNotFound)
	require.NoError(t, store.Prune(ctx, now))
	var count int
	require.NoError(t, db.QueryRowContext(ctx, "SELECT count(*) FROM device_target_checkpoints").Scan(&count))
	require.Zero(t, count)

	attach := makeEntry(now)
	attach.Action = "attach"
	require.NoError(t, store.AppendIfHeld(ctx, "owner", "target", "held", "agent", attach, image))
	duplicate := makeEntry(now.Add(time.Millisecond))
	duplicate.Action = "attach"
	require.NoError(t, store.AppendIfHeld(ctx, "owner", "target", "held", "agent", duplicate, image))
	entries, err = store.List(ctx, "owner", "target", now)
	require.NoError(t, err)
	require.Len(t, entries, 1)
	require.Equal(t, attach.ID, entries[0].ID)

	var first, last Checkpoint
	for i := range 42 {
		entry := makeEntry(now.Add(time.Duration(i) * time.Millisecond))
		if i == 0 {
			first = entry
		}
		last = entry
		require.NoError(t, store.AppendIfHeld(ctx, "owner", "target", "held", "agent", entry, image))
	}
	entries, err = store.List(ctx, "owner", "target", now)
	require.NoError(t, err)
	require.Len(t, entries, 40)
	require.Equal(t, last.ID, entries[39].ID)
	require.True(t, entries[0].CapturedAt.Before(entries[39].CapturedAt))
	_, err = store.Image(ctx, "owner", "target", first.ID, now)
	require.ErrorIs(t, err, ErrCheckpointNotFound)
	got, err := store.Image(ctx, "owner", "target", last.ID, now)
	require.NoError(t, err)
	require.Equal(t, image, got)
	_, err = store.Image(ctx, "other", "target", last.ID, now)
	require.ErrorIs(t, err, ErrCheckpointNotFound)
	_, err = store.Image(ctx, "owner", "different", last.ID, now)
	require.ErrorIs(t, err, ErrCheckpointNotFound)
	for i := range 130 {
		require.NoError(t, store.AppendIfHeld(ctx, uuid.NewString(), "target", "held", "agent", makeEntry(now.Add(time.Duration(i)*time.Millisecond)), image))
	}
	require.NoError(t, db.QueryRowContext(ctx, "SELECT count(*) FROM device_target_checkpoints").Scan(&count))
	require.Equal(t, 120, count)
	_, err = store.Image(ctx, "owner", "target", last.ID, now)
	require.ErrorIs(t, err, ErrCheckpointNotFound)
}
