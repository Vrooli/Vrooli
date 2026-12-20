package inbox_test

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	"personal-planner/internal/calendar"
	"personal-planner/internal/commitments"
	"personal-planner/internal/inbox"
	"personal-planner/internal/portfolioread"
	"personal-planner/internal/work"
)

// monday is the first working day after the fixture's Friday.
const monday = "2026-12-21"

func (f *fixture) item(t *testing.T, ref inbox.Ref) inbox.Item {
	t.Helper()
	list, err := f.inbox.List(f.ctx, inbox.ViewInbox)
	require.NoError(t, err)
	index := slices.IndexFunc(list.Items, func(item inbox.Item) bool { return item.Ref == ref })
	require.GreaterOrEqual(t, index, 0, "%v is in the Inbox: %+v", ref, list.Items)
	return list.Items[index]
}

func projection(revision string, items string) []byte {
	return []byte(`{"contract":"portfolio.schedule-projection","producer":"portfolio","version":1,"dateSemantics":"date-only","revision":"` + revision +
		`","observedAt":"2026-12-18T13:00:00Z","freshUntil":"2026-12-19T13:00:00Z","completeness":"complete","items":[` + items + `]}`)
}

func TestPortfolioChangeMovesAffectedBlocksAndAnswersPromises(t *testing.T) {
	f := newFixture(t)
	baselines := portfolioread.NewStore(f.db)
	_, _, err := baselines.Reconcile(f.ctx, projection("r1",
		`{"ref":"step:O10:M2","revision":"m1","title":"Release","status":"active","targetDate":"2026-12-22","uncertainty":"unknown"}`), now)
	require.NoError(t, err)
	require.NoError(t, baselines.SetAccepted(f.ctx, "step:O10:M2", true))
	promise, err := f.promises.Create(f.ctx, commitments.CreateInput{Result: "Ship the release", PromisedBoundary: "2026-12-22",
		State: commitments.StateActive, PortfolioRef: "step:O10:M2"})
	require.NoError(t, err)
	captured, err := f.work.Capture(f.ctx, work.CaptureInput{Title: "Prepare release", RemainingMinutes: 60, IdempotencyKey: "prepare"})
	require.NoError(t, err)
	_, err = f.promises.ReplaceWorkLinks(f.ctx, commitments.ReplaceWorkLinksInput{CommitmentID: promise.ID, WorkItemIDs: []string{captured.Item.ID}})
	require.NoError(t, err)
	block, err := f.calendar.Create(f.ctx, calendar.CreateInput{WorkItemID: captured.Item.ID, LocalDate: "2026-12-22", StartMinutes: 600, DurationMinutes: 60})
	require.NoError(t, err)

	_, _, err = baselines.Reconcile(f.ctx, projection("r2",
		`{"ref":"step:O10:M2","revision":"m2","title":"Release","status":"active","targetDate":"2026-12-21","uncertainty":"unknown",
		"targetHistory":{"first":"2026-12-22","current":"2026-12-21","moves":1,"reason":"Launch moved up"}}`), now)
	require.NoError(t, err)
	ref := inbox.Ref{Kind: inbox.KindPortfolioChange, ID: "step:O10:M2"}
	require.Equal(t, []inbox.Ref{ref}, f.refs(t, inbox.ViewInbox))
	item := f.item(t, ref)
	require.Equal(t, "Release", item.Title)
	require.Equal(t, "O10", item.PortfolioLine)
	require.Equal(t, "M2", item.PortfolioMilestone)
	require.Equal(t, []inbox.Action{inbox.ActionAccept, inbox.ActionKeep, inbox.ActionMove}, item.Allowed)
	require.Equal(t, inbox.PortfolioChange{Kind: "changed", BeforeTargetDate: "2026-12-22", AfterTargetDate: "2026-12-21", Reason: "Launch moved up",
		BaselineAccepted: true,
		Promises:         []inbox.FollowingPromise{{ID: promise.ID, Result: "Ship the release", PromisedDate: "2026-12-22", Revision: promise.Revision}},
		Affected: []inbox.AffectedBlock{{AllocationID: block.ID, WorkItemID: captured.Item.ID, Title: "Prepare release", LocalDate: "2026-12-22",
			StartMinutes: 600, Minutes: 60, Revision: block.Revision}}}, *item.Change)

	preview, err := f.inbox.PreviewMove(f.ctx, inbox.MovePreviewInput{Ref: ref, AllocationID: block.ID, LocalDate: monday, StartMinutes: 600})
	require.NoError(t, err)
	require.True(t, preview.Feasible, preview.Reason)
	require.Equal(t, monday, preview.LocalDate)
	_, err = f.inbox.PreviewMove(f.ctx, inbox.MovePreviewInput{Ref: ref, AllocationID: "another", LocalDate: monday, StartMinutes: 600})
	require.ErrorIs(t, err, inbox.ErrNotFound, "only the change's affected blocks move here")
	moved := f.triage(t, ref, inbox.ActionMove, func(in *inbox.TriageInput) {
		in.ProposalID, in.ExpectedScheduleRevision = preview.ProposalID, preview.BaseRevision
	})
	require.Equal(t, monday, moved.Reservation.LocalDate)
	require.Empty(t, f.item(t, ref).Change.Affected, "the moved block meets the target")
	require.Equal(t, []inbox.Action{inbox.ActionAccept, inbox.ActionKeep}, f.item(t, ref).Allowed)
	_, err = f.inbox.Undo(f.ctx, moved.UndoToken)
	require.NoError(t, err)
	require.Len(t, f.item(t, ref).Change.Affected, 1, "undo puts the block back")

	accepted, err := f.inbox.Triage(f.ctx, inbox.TriageInput{Ref: ref, Action: inbox.ActionAccept, IdempotencyKey: "accept"})
	require.NoError(t, err)
	require.Empty(t, accepted.UndoToken, "a revised promise keeps its own history")
	require.Empty(t, f.refs(t, inbox.ViewInbox))
	promises, err := f.promises.List(f.ctx)
	require.NoError(t, err)
	require.Len(t, promises, 1)
	require.Equal(t, "2026-12-21", promises[0].PromisedBoundary)
	retried, err := f.inbox.Triage(f.ctx, inbox.TriageInput{Ref: ref, Action: inbox.ActionAccept, IdempotencyKey: "accept"})
	require.NoError(t, err)
	require.Equal(t, accepted, retried)
	_, err = f.inbox.Undo(f.ctx, "")
	require.ErrorAs(t, err, new(inbox.ErrInvalid))
}

func TestWithdrawnBaselineIsReleasedWithUndo(t *testing.T) {
	f := newFixture(t)
	baselines := portfolioread.NewStore(f.db)
	_, _, err := baselines.Reconcile(f.ctx, projection("r1",
		`{"ref":"step:O10:M3","revision":"m1","title":"Research","status":"active","targetDate":"2026-12-23","uncertainty":"unknown"}`), now)
	require.NoError(t, err)
	require.NoError(t, baselines.SetAccepted(f.ctx, "step:O10:M3", true))
	_, _, err = baselines.Reconcile(f.ctx, projection("r2", `{"ref":"step:O10:M3","revision":"m2","change":"withdrawn"}`), now)
	require.NoError(t, err)

	ref := inbox.Ref{Kind: inbox.KindPortfolioChange, ID: "step:O10:M3"}
	item := f.item(t, ref)
	require.Equal(t, "withdrawn", item.Change.Kind)
	require.Equal(t, "2026-12-23", item.Change.BeforeTargetDate)
	require.Equal(t, []inbox.Action{inbox.ActionRelease}, item.Allowed)
	_, err = f.inbox.Triage(f.ctx, inbox.TriageInput{Ref: ref, Action: inbox.ActionAccept, IdempotencyKey: "accept"})
	require.ErrorIs(t, err, inbox.ErrNotAllowed, "withdrawn work has no date to adopt")

	released := f.triage(t, ref, inbox.ActionRelease, nil)
	require.Empty(t, f.refs(t, inbox.ViewInbox))
	_, err = f.inbox.Undo(f.ctx, released.UndoToken)
	require.NoError(t, err)
	require.Equal(t, []inbox.Ref{ref}, f.refs(t, inbox.ViewInbox), "undo restores the accepted baseline")
	snapshot, err := baselines.Current(f.ctx)
	require.NoError(t, err)
	require.Equal(t, "2026-12-23", snapshot.Items[0].AcceptedItem.TargetDate)
}
