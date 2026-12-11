package commitments

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/databasetest"
	"github.com/vrooli/api-core/schedule"
)

func TestCommitmentAndHistoryRollbackTogether(t *testing.T) {
	db := databasetest.NewSQLite(t)
	db.SetMaxOpenConns(1)
	_, err := db.ExecContext(t.Context(), Schema())
	require.NoError(t, err)
	store := NewService(NewSQLiteRepository(db, schedule.System()))
	ctx := t.Context()
	create := CreateInput{Result: "Synthetic promise", PromisedBoundary: "2031-03-14"}
	_, err = db.ExecContext(ctx, `CREATE TRIGGER fail_promise_history BEFORE INSERT ON commitment_revisions
		BEGIN SELECT RAISE(ABORT, 'fixture forced history write failure'); END`)
	require.NoError(t, err)

	_, err = store.Create(ctx, create)
	require.ErrorContains(t, err, "fixture forced history write failure")
	items, err := store.List(ctx)
	require.NoError(t, err)
	require.Empty(t, items)

	_, err = db.ExecContext(ctx, "DROP TRIGGER fail_promise_history")
	require.NoError(t, err)
	first, err := store.Create(ctx, create)
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, `CREATE TRIGGER fail_revision_history BEFORE INSERT ON commitment_revisions
		BEGIN SELECT RAISE(ABORT, 'fixture forced revision write failure'); END`)
	require.NoError(t, err)
	_, _, err = store.Revise(ctx, ReviseInput{ID: first.ID, PromisedBoundary: "2031-03-17", ExpectedRevision: first.Revision})
	require.ErrorContains(t, err, "fixture forced revision write failure")

	items, err = store.List(ctx)
	require.NoError(t, err)
	require.Equal(t, []Commitment{first}, items)
	revisions, err := store.ListRevisions(ctx, first.ID)
	require.NoError(t, err)
	require.Len(t, revisions, 1)
	require.Equal(t, first.PromisedBoundary, revisions[0].PromisedBoundary)
	require.Equal(t, first.Revision, revisions[0].Revision)
}

func TestDateOnlyCommitmentKeepsCivilBoundaryAndTimezoneAcrossRevision(t *testing.T) {
	db := databasetest.NewSQLite(t)
	_, err := db.Exec(Schema())
	require.NoError(t, err)
	ctx := t.Context()
	service := NewService(NewSQLiteRepository(db, schedule.System()))
	first, err := service.Create(ctx, CreateInput{
		Result: "Send the itinerary", PromisedBoundary: "2026-11-01", Timezone: "Pacific/Kiritimati",
	})
	require.NoError(t, err)
	require.Equal(t, "2026-11-01", first.PromisedBoundary)
	require.Equal(t, "Pacific/Kiritimati", first.Timezone)

	second, _, err := service.Revise(ctx, ReviseInput{
		ID: first.ID, ExpectedRevision: first.Revision, PromisedBoundary: "2026-11-02", Reason: "Recipient chose the next civil day",
	})
	require.NoError(t, err)
	require.Equal(t, "Pacific/Kiritimati", second.Timezone)
	require.Equal(t, "2026-11-02", second.PromisedBoundary)
	history, err := service.ListRevisions(ctx, first.ID)
	require.NoError(t, err)
	require.Len(t, history, 2)
	var dates []string
	for _, snapshot := range history {
		dates = append(dates, snapshot.PromisedBoundary)
	}
	require.ElementsMatch(t, []string{"2026-11-01", "2026-11-02"}, dates)
}
