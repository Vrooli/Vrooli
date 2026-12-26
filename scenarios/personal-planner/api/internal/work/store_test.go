package work_test

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/databasetest"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/schedule"

	"personal-planner/internal/modules"
	"personal-planner/internal/work"
)

const owner = "owner-subject"

// tickingClock moves forward a millisecond per read so every command has
// its own instant, as on a real clock.
type tickingClock struct{ *schedule.Fake }

func (c tickingClock) Now() time.Time {
	c.Advance(time.Millisecond)
	return c.Fake.Now()
}

type fixture struct {
	db    *sql.DB
	store *work.Store
	ctx   context.Context
	ids   int
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	db := databasetest.NewSQLite(t)
	require.NoError(t, database.EnsureSchemas(t.Context(), db, modules.AllSchemas()...))
	f := &fixture{db: db, ctx: identity.WithPrincipal(t.Context(), identity.Principal{
		Kind: identity.ActorHuman, Verified: true, Subject: owner,
		Source: identity.SourceScenarioAuthenticator, Issuer: "scenario-authenticator",
	})}
	clock := tickingClock{schedule.NewFake(time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC))}
	f.store = work.NewStore(db, clock, work.StoreOptions{IDGenerator: func() string { f.ids++; return fmt.Sprintf("id-%03d", f.ids) }})
	return f
}

func (f *fixture) capture(t *testing.T, title string, minutes int) work.WorkItem {
	t.Helper()
	result, err := f.store.Capture(f.ctx, work.CaptureInput{Title: title, RemainingMinutes: minutes, IdempotencyKey: "key-" + title})
	require.NoError(t, err)
	return result.Item
}

func (f *fixture) exec(t *testing.T, query string, args ...any) {
	t.Helper()
	_, err := f.db.ExecContext(f.ctx, query, args...)
	require.NoError(t, err)
}

func (f *fixture) goal(t *testing.T, id string) {
	t.Helper()
	f.exec(t, `INSERT INTO goals(id,title,status,progress_method,created_at,updated_at,revision) VALUES(?,?,'active','milestones',0,0,1)`, id, id)
	f.exec(t, `INSERT INTO goal_owners(goal_id,owner_subject) VALUES(?,?)`, id, owner)
}

func historyKinds(t *testing.T, f *fixture, id string) []work.HistoryKind {
	t.Helper()
	entries, err := f.store.History(f.ctx, id)
	require.NoError(t, err)
	kinds := make([]work.HistoryKind, 0, len(entries))
	for _, entry := range entries {
		kinds = append(kinds, entry.Kind)
	}
	return kinds
}

func TestCaptureIsIdempotentAndUndoRemovesTheWork(t *testing.T) {
	f := newFixture(t)
	in := work.CaptureInput{Title: "Call the plumber", RemainingMinutes: 15, Kind: work.KindErrand, DueDate: "2026-12-20", IdempotencyKey: "capture-1"}
	first, err := f.store.Capture(f.ctx, in)
	require.NoError(t, err)
	require.Equal(t, work.TriageInbox, first.Item.Triage)
	require.Equal(t, int64(1), first.Item.Revision)
	require.Equal(t, work.KindErrand, first.Item.Kind)
	require.Nil(t, first.Reservation)
	require.NotEmpty(t, first.UndoToken)

	replay, err := f.store.Capture(f.ctx, in)
	require.NoError(t, err)
	require.Equal(t, first.Item.ID, replay.Item.ID)
	changed := in
	changed.Title = "Something else"
	_, err = f.store.Capture(f.ctx, changed)
	require.ErrorAs(t, err, new(work.ErrCreateConflict))

	_, err = f.store.Undo(f.ctx, first.UndoToken)
	require.NoError(t, err)
	_, err = f.store.Get(f.ctx, first.Item.ID)
	require.ErrorAs(t, err, new(work.ErrWorkItemNotFound))
	// The key stays spent so a late retry cannot resurrect undone work.
	_, err = f.store.Capture(f.ctx, in)
	require.ErrorAs(t, err, new(work.ErrCreateConflict))
	_, err = f.store.Undo(f.ctx, first.UndoToken)
	require.ErrorIs(t, err, work.ErrUndoUnavailable)
}

func TestCaptureValidatesGoalOwnershipAndPlacement(t *testing.T) {
	f := newFixture(t)
	_, err := f.store.Capture(f.ctx, work.CaptureInput{Title: "A", RemainingMinutes: 10, GoalID: "missing", IdempotencyKey: "k1"})
	require.ErrorAs(t, err, new(work.ErrInvalidWorkItem))
	_, err = f.store.Capture(f.ctx, work.CaptureInput{Title: "A", Placement: &work.Placement{LocalDate: "2026-12-19"}, IdempotencyKey: "k2"})
	require.ErrorAs(t, err, new(work.ErrInvalidWorkItem), "a reservation needs an estimate")
	_, err = f.store.Capture(f.ctx, work.CaptureInput{Title: "A", RemainingMinutes: 10, Kind: "chore", IdempotencyKey: "k3"})
	require.ErrorAs(t, err, new(work.ErrInvalidWorkItem))
	_, err = f.store.Capture(f.ctx, work.CaptureInput{Title: "A", RemainingMinutes: 10})
	require.ErrorAs(t, err, new(work.ErrInvalidWorkItem), "capture requires an idempotency key")

	f.goal(t, "goal-1")
	result, err := f.store.Capture(f.ctx, work.CaptureInput{Title: "A", RemainingMinutes: 10, GoalID: "goal-1", IdempotencyKey: "k4"})
	require.NoError(t, err)
	require.Equal(t, "goal-1", result.Item.GoalID)
	require.Equal(t, work.TriageInbox, result.Item.Triage, "a goal link alone is not a triage decision")
	filed, err := f.store.Capture(f.ctx, work.CaptureInput{Title: "B", RemainingMinutes: 10, GoalID: "goal-1", FileUnderGoal: true, IdempotencyKey: "k5"})
	require.NoError(t, err)
	require.Equal(t, work.TriagePlanned, filed.Item.Triage)
}

func TestCompleteAdvancesMilestonesAndUndoReopensThem(t *testing.T) {
	f := newFixture(t)
	item := f.capture(t, "Draft", 60)
	f.goal(t, "goal-1")
	f.exec(t, `INSERT INTO milestones(id,goal_id,title,status,created_at,updated_at,revision) VALUES('m1','goal-1','M','open',0,0,1)`)
	f.exec(t, `INSERT INTO milestone_work_links(milestone_id,work_item_id,created_at) VALUES('m1',?,0)`, item.ID)

	const attempts = 4
	tokens := make(chan string, attempts)
	var workers sync.WaitGroup
	for range attempts {
		workers.Go(func() {
			_, token, err := f.store.Complete(f.ctx, item.ID, 0)
			require.NoError(t, err)
			tokens <- token
		})
	}
	workers.Wait()
	close(tokens)
	var token string
	for candidate := range tokens {
		if candidate != "" {
			require.Empty(t, token, "only the completing call returns an undo token")
			token = candidate
		}
	}
	require.NotEmpty(t, token)
	done, err := f.store.Get(f.ctx, item.ID)
	require.NoError(t, err)
	require.Equal(t, work.StatusComplete, done.Status)
	require.Zero(t, done.RemainingMinutes)
	require.Equal(t, 60, done.OriginalEstimateMinutes)
	require.False(t, done.CompletedAt.IsZero())
	var milestone, goal string
	require.NoError(t, f.db.QueryRow(`SELECT status FROM milestones WHERE id='m1'`).Scan(&milestone))
	require.NoError(t, f.db.QueryRow(`SELECT status FROM goals WHERE id='goal-1'`).Scan(&goal))
	require.Equal(t, "complete", milestone)
	require.Equal(t, "complete", goal)
	var actuals int
	require.NoError(t, f.db.QueryRow(`SELECT COUNT(*) FROM work_item_completion_history WHERE work_item_id=?`, item.ID).Scan(&actuals))
	require.Zero(t, actuals, "completion never manufactures an actual")

	reopened, err := f.store.Undo(f.ctx, token)
	require.NoError(t, err)
	require.Equal(t, work.StatusOpen, reopened.Status)
	require.Equal(t, 60, reopened.RemainingMinutes)
	require.True(t, reopened.CompletedAt.IsZero())
	require.NoError(t, f.db.QueryRow(`SELECT status FROM milestones WHERE id='m1'`).Scan(&milestone))
	require.NoError(t, f.db.QueryRow(`SELECT status FROM goals WHERE id='goal-1'`).Scan(&goal))
	require.Equal(t, "open", milestone)
	require.Equal(t, "active", goal)

	// Reopen is the same reversal without a token.
	_, _, err = f.store.Complete(f.ctx, item.ID, 0)
	require.NoError(t, err)
	reopened, err = f.store.Reopen(f.ctx, item.ID, 0)
	require.NoError(t, err)
	require.Equal(t, work.StatusOpen, reopened.Status)
	require.NoError(t, f.db.QueryRow(`SELECT status FROM milestones WHERE id='m1'`).Scan(&milestone))
	require.Equal(t, "open", milestone)
	require.Equal(t, []work.HistoryKind{work.HistoryReopened, work.HistoryCompleted, work.HistoryReopened, work.HistoryCompleted, work.HistoryCreated},
		historyKinds(t, f, item.ID))
}

func TestUndoExpiresOnceTheWorkChangesAgain(t *testing.T) {
	f := newFixture(t)
	item := f.capture(t, "Draft", 60)
	_, token, err := f.store.Complete(f.ctx, item.ID, 0)
	require.NoError(t, err)
	_, err = f.store.Reopen(f.ctx, item.ID, 0)
	require.NoError(t, err)
	_, err = f.store.Undo(f.ctx, token)
	require.ErrorIs(t, err, work.ErrUndoUnavailable)
}

func TestSnoozeSomedayAndUndo(t *testing.T) {
	f := newFixture(t)
	item := f.capture(t, "Learn piano", 30)
	result, err := f.store.Snooze(f.ctx, work.SnoozeInput{ID: item.ID, ExpectedRevision: item.Revision, Someday: true, Reason: "not this season"})
	require.NoError(t, err)
	require.Equal(t, work.TriageSomeday, result.Item.Triage)
	active, err := f.store.List(f.ctx, 50, work.ScopeActive)
	require.NoError(t, err)
	require.Empty(t, active)
	someday, err := f.store.ListInbox(f.ctx, work.TriageSomeday)
	require.NoError(t, err)
	require.Len(t, someday, 1)
	inbox, err := f.store.ListInbox(f.ctx, work.TriageInbox)
	require.NoError(t, err)
	require.Empty(t, inbox)

	restored, err := f.store.Undo(f.ctx, result.UndoToken)
	require.NoError(t, err)
	require.Equal(t, work.TriageInbox, restored.Triage)
	require.Equal(t, []work.HistoryKind{work.HistorySomeday, work.HistoryCreated}, historyKinds(t, f, item.ID))
}

func TestSnoozeUntilHidesTheWorkAndUndoClearsIt(t *testing.T) {
	f := newFixture(t)
	item := f.capture(t, "Taxes", 30)
	_, err := f.store.Snooze(f.ctx, work.SnoozeInput{ID: item.ID, Until: "2026-12-18"})
	require.ErrorAs(t, err, new(work.ErrInvalidWorkItem), "a snooze must end after today")
	_, err = f.store.Snooze(f.ctx, work.SnoozeInput{ID: item.ID, Until: "2026-12-22", Someday: true})
	require.ErrorAs(t, err, new(work.ErrInvalidWorkItem))

	result, err := f.store.Snooze(f.ctx, work.SnoozeInput{ID: item.ID, Until: "2026-12-22", Reason: "waiting on forms"})
	require.NoError(t, err)
	require.Equal(t, "2026-12-22", result.Item.SnoozedUntil)
	active, err := f.store.List(f.ctx, 50, work.ScopeActive)
	require.NoError(t, err)
	require.Empty(t, active, "snoozed work is hidden until its day")
	entries, err := f.store.History(f.ctx, item.ID)
	require.NoError(t, err)
	require.Equal(t, work.HistorySnoozed, entries[0].Kind)
	require.Equal(t, "waiting on forms", entries[0].Reason)
	require.Equal(t, "2026-12-22", entries[0].ToDate)

	restored, err := f.store.Undo(f.ctx, result.UndoToken)
	require.NoError(t, err)
	require.Empty(t, restored.SnoozedUntil)
	var snoozes int
	require.NoError(t, f.db.QueryRow(`SELECT COUNT(*) FROM work_item_snoozes WHERE work_item_id=?`, item.ID).Scan(&snoozes))
	require.Zero(t, snoozes)
}

func TestDropAndUndoRestoreTheWork(t *testing.T) {
	f := newFixture(t)
	item := f.capture(t, "Old idea", 30)
	result, err := f.store.Drop(f.ctx, item.ID, item.Revision)
	require.NoError(t, err)
	require.Equal(t, work.StatusCancelled, result.Item.Status)
	require.Equal(t, work.TriageDropped, result.Item.Triage)
	dropped, err := f.store.List(f.ctx, 50, work.ScopeDropped)
	require.NoError(t, err)
	require.Len(t, dropped, 1)
	_, err = f.store.Drop(f.ctx, item.ID, 0)
	require.ErrorIs(t, err, work.ErrNotApplicable)

	restored, err := f.store.Undo(f.ctx, result.UndoToken)
	require.NoError(t, err)
	require.Equal(t, work.StatusOpen, restored.Status)
	require.Equal(t, work.TriageInbox, restored.Triage)
	require.Equal(t, []work.HistoryKind{work.HistoryRestored, work.HistoryDropped, work.HistoryCreated}, historyKinds(t, f, item.ID))
}

func TestUpdateRequiresCurrentRevisionAndOwnerManagedWork(t *testing.T) {
	f := newFixture(t)
	item := f.capture(t, "Draft", 30)
	title, kind := "Draft the report", work.KindDeep
	_, err := f.store.Update(f.ctx, work.UpdateInput{ID: item.ID, Title: &title})
	require.ErrorAs(t, err, new(work.ErrInvalidWorkItem), "edits name the revision the owner saw")
	_, err = f.store.Update(f.ctx, work.UpdateInput{ID: item.ID, ExpectedRevision: item.Revision + 1, Title: &title})
	require.ErrorIs(t, err, work.ErrRevisionConflict)
	updated, err := f.store.Update(f.ctx, work.UpdateInput{ID: item.ID, ExpectedRevision: item.Revision, Title: &title, Kind: &kind})
	require.NoError(t, err)
	require.Equal(t, title, updated.Title)
	require.Equal(t, work.KindDeep, updated.Kind)
	require.Equal(t, item.Revision+1, updated.Revision)

	f.exec(t, `INSERT INTO work_items(id,title,status,remaining_minutes,created_at,updated_at) VALUES('source-1','Review','source_managed',30,'2026-12-18T00:00:00Z','2026-12-18T00:00:00Z')`)
	source, err := f.store.Get(f.ctx, "source-1")
	require.NoError(t, err)
	require.True(t, source.ReadOnly())
	_, err = f.store.Update(f.ctx, work.UpdateInput{ID: "source-1", ExpectedRevision: source.Revision, Title: &title})
	require.ErrorIs(t, err, work.ErrReadOnly)
	_, err = f.store.SetEstimate(f.ctx, "source-1", 10, "", 0)
	require.ErrorIs(t, err, work.ErrReadOnly)
	_, _, err = f.store.Complete(f.ctx, "source-1", 0)
	require.ErrorIs(t, err, work.ErrReadOnly)
	_, err = f.store.Drop(f.ctx, "source-1", 0)
	require.ErrorIs(t, err, work.ErrReadOnly)
	_, _, err = f.store.ReplaceSteps(f.ctx, "source-1", source.Revision, []work.Step{{Title: "x"}})
	require.ErrorIs(t, err, work.ErrReadOnly)
}

func TestGoalAssignmentIsHistoryAndFilingIsATriageDecision(t *testing.T) {
	f := newFixture(t)
	f.goal(t, "goal-1")
	item := f.capture(t, "Chapter one", 90)
	goal := "goal-1"
	updated, err := f.store.Update(f.ctx, work.UpdateInput{ID: item.ID, ExpectedRevision: item.Revision, GoalID: &goal})
	require.NoError(t, err)
	require.Equal(t, work.TriageInbox, updated.Triage)

	var result work.CommandResult
	require.NoError(t, f.store.InTx(f.ctx, func(tx *sql.Tx) error {
		result, err = f.store.FileUnderGoalTx(f.ctx, tx, item.ID, 0, "goal-1")
		return err
	}))
	require.Equal(t, work.TriagePlanned, result.Item.Triage)
	cleared := ""
	updated, err = f.store.Update(f.ctx, work.UpdateInput{ID: item.ID, ExpectedRevision: result.Item.Revision, GoalID: &cleared})
	require.NoError(t, err)
	require.Empty(t, updated.GoalID)
	require.Equal(t, work.TriageInbox, updated.Triage, "removing the goal returns filed work to the Inbox")
	entries, err := f.store.History(f.ctx, item.ID)
	require.NoError(t, err)
	require.Equal(t, work.HistoryGoalChanged, entries[0].Kind)
	require.Empty(t, entries[0].GoalID)
	require.Equal(t, "goal-1", entries[1].GoalID)
}

func TestEstimateHistoryKeepsTheOriginalAndTheReason(t *testing.T) {
	f := newFixture(t)
	item := f.capture(t, "Draft", 60)
	updated, err := f.store.SetEstimate(f.ctx, item.ID, 90, "bigger than it looked", item.Revision)
	require.NoError(t, err)
	require.Equal(t, 90, updated.RemainingMinutes)
	require.Equal(t, 60, updated.OriginalEstimateMinutes)
	_, err = f.store.SetEstimate(f.ctx, item.ID, 30, "", item.Revision)
	require.ErrorIs(t, err, work.ErrRevisionConflict)
	_, err = f.store.SetEstimate(f.ctx, item.ID, -5, "", 0)
	require.ErrorAs(t, err, new(work.ErrInvalidWorkItem))
	entries, err := f.store.History(f.ctx, item.ID)
	require.NoError(t, err)
	require.Equal(t, work.HistoryEstimateChanged, entries[0].Kind)
	require.Equal(t, "bigger than it looked", entries[0].Reason)
	require.Equal(t, 60, entries[0].PreviousMinutes)
	require.Equal(t, 90, entries[0].NewMinutes)
}

func TestStepsKeepTheirIdentityAndCountTowardTheItem(t *testing.T) {
	f := newFixture(t)
	item := f.capture(t, "Move house", 240)
	updated, steps, err := f.store.ReplaceSteps(f.ctx, item.ID, item.Revision, []work.Step{{Title: "Book van"}, {Title: "Pack books"}})
	require.NoError(t, err)
	require.Len(t, steps, 2)
	require.Equal(t, 2, updated.StepsTotal)
	updated, steps, err = f.store.SetStepDone(f.ctx, item.ID, steps[0].ID, true)
	require.NoError(t, err)
	require.Equal(t, 1, updated.StepsDone)
	kept := steps[0]
	updated, steps, err = f.store.ReplaceSteps(f.ctx, item.ID, updated.Revision, []work.Step{{Title: "Label boxes"}, kept})
	require.NoError(t, err)
	require.Equal(t, "Label boxes", steps[0].Title)
	require.Equal(t, kept.ID, steps[1].ID)
	require.True(t, steps[1].Done)
	require.Equal(t, 2, updated.StepsTotal)
	_, _, err = f.store.ReplaceSteps(f.ctx, item.ID, updated.Revision, []work.Step{{ID: "foreign", Title: "x"}, {ID: "foreign", Title: "y"}})
	require.ErrorAs(t, err, new(work.ErrInvalidWorkItem))
	_, _, err = f.store.SetStepDone(f.ctx, item.ID, "missing", true)
	require.Error(t, err)
}

func TestListScopesSeparateActiveSomedayCompletedAndDropped(t *testing.T) {
	f := newFixture(t)
	active := f.capture(t, "Active", 10)
	someday := f.capture(t, "Someday", 10)
	done := f.capture(t, "Done", 10)
	dropped := f.capture(t, "Dropped", 10)
	_, err := f.store.Snooze(f.ctx, work.SnoozeInput{ID: someday.ID, Someday: true})
	require.NoError(t, err)
	_, _, err = f.store.Complete(f.ctx, done.ID, 0)
	require.NoError(t, err)
	_, err = f.store.Drop(f.ctx, dropped.ID, 0)
	require.NoError(t, err)
	for scope, want := range map[work.ListScope][]string{
		work.ScopeActive:    {active.ID},
		work.ScopeSomeday:   {someday.ID},
		work.ScopeCompleted: {done.ID},
		work.ScopeDropped:   {dropped.ID},
	} {
		items, err := f.store.List(f.ctx, 50, scope)
		require.NoError(t, err)
		ids := make([]string, 0, len(items))
		for _, item := range items {
			ids = append(ids, item.ID)
		}
		require.Equal(t, want, ids, "scope %d", scope)
	}
	mixed, err := f.store.List(f.ctx, 50, work.ScopeMixed)
	require.NoError(t, err)
	require.True(t, slices.ContainsFunc(mixed, func(item work.WorkItem) bool { return item.ID == done.ID }))
}

func TestCapturePadsOnlyEstimatesTheOwnerTyped(t *testing.T) {
	f := newFixture(t)
	for i := range 8 {
		id := fmt.Sprintf("errand-%d", i)
		day := fmt.Sprintf("2026-12-%02d", 10+i%4)
		f.exec(t, `INSERT INTO work_items(id,title,kind,status,original_estimate_minutes,completed_at,created_at,updated_at) VALUES (?,?,'errand','complete',30,?,'x','x')`, id, id, day+"T15:00:00Z")
		f.exec(t, `INSERT INTO manual_actuals(id,title,certainty,created_at,reported_minutes,local_date,work_item_id) VALUES (?,?,'user_reported_approximate',1,45,?,?)`, "a-"+id, id, day, id)
	}
	typed := work.CaptureInput{Title: "Post office", RemainingMinutes: 20, Kind: work.KindErrand, IdempotencyKey: "before"}
	before, err := f.store.Capture(f.ctx, typed)
	require.NoError(t, err)
	require.Equal(t, 20, before.Item.RemainingMinutes, "padding is off until the owner turns it on")

	f.exec(t, `INSERT INTO estimate_padding_settings(id,kinds_json,revision,updated_at) VALUES('workspace','["errand"]',1,'x')`)
	typed.IdempotencyKey = "after"
	after, err := f.store.Capture(f.ctx, typed)
	require.NoError(t, err)
	require.Equal(t, 30, after.Item.RemainingMinutes)
	require.Equal(t, 30, after.Item.OriginalEstimateMinutes)
	replay, err := f.store.Capture(f.ctx, typed)
	require.NoError(t, err)
	require.Equal(t, after.Item.ID, replay.Item.ID, "the retry matches the typed request, not the padded one")

	published := work.CaptureInput{Title: "From Portfolio", RemainingMinutes: 20, Kind: work.KindErrand, IdempotencyKey: "source", EstimateFromSource: true}
	source, err := f.store.Capture(f.ctx, published)
	require.NoError(t, err)
	require.Equal(t, 20, source.Item.RemainingMinutes)
}
