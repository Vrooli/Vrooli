package inbox_test

import (
	"context"
	"database/sql"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/databasetest"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/schedule"

	"personal-planner/internal/calendar"
	"personal-planner/internal/commitments"
	"personal-planner/internal/inbox"
	"personal-planner/internal/modules"
	"personal-planner/internal/portfolioread"
	"personal-planner/internal/requests"
	"personal-planner/internal/work"
)

const ownerSubject = "inbox-owner"

var now = time.Date(2026, 12, 18, 14, 0, 0, 0, time.UTC)

type fixture struct {
	db       *sql.DB
	ctx      context.Context
	work     *work.Store
	requests *requests.Store
	promises commitments.Service
	calendar calendar.Service
	inbox    *inbox.Service
	keys     int
}

// existingWork lets promises link any work in the fixture database.
type existingWork struct{ db *sql.DB }

func (w existingWork) ExistingWorkItemIDs(ctx context.Context, ids []string) (map[string]bool, error) {
	out := map[string]bool{}
	for _, id := range ids {
		var found int
		err := w.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM work_items WHERE id=?`, id).Scan(&found)
		if err != nil {
			return nil, err
		}
		out[id] = found == 1
	}
	return out, nil
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	db := databasetest.NewSQLite(t)
	require.NoError(t, database.EnsureSchemas(t.Context(), db, modules.AllSchemas()...))
	clock := schedule.NewFake(now)
	f := &fixture{db: db, ctx: identity.WithPrincipal(t.Context(), identity.Principal{
		Kind: identity.ActorHuman, Verified: true, Subject: ownerSubject,
		Source: identity.SourceScenarioAuthenticator, Issuer: "scenario-authenticator",
	})}
	f.work = work.NewStore(db, clock, work.StoreOptions{})
	f.requests = requests.NewStore(db, clock, nil)
	f.promises = commitments.NewService(commitments.NewSQLiteRepository(db, clock), existingWork{db}, portfolioread.NewStore(db))
	f.calendar = calendar.NewService(calendar.NewSQLiteRepository(db, clock))
	f.inbox = inbox.NewService(db, clock, inbox.Deps{Work: f.work, Requests: f.requests, Promises: f.promises, Moves: f.calendar})
	return f
}

func (f *fixture) key() string { f.keys++; return fmt.Sprintf("triage-%d", f.keys) }

func (f *fixture) triage(t *testing.T, ref inbox.Ref, action inbox.Action, edit func(*inbox.TriageInput)) inbox.TriageResult {
	t.Helper()
	in := inbox.TriageInput{Ref: ref, Action: action, IdempotencyKey: f.key()}
	if edit != nil {
		edit(&in)
	}
	result, err := f.inbox.Triage(f.ctx, in)
	require.NoError(t, err)
	require.NotEmpty(t, result.UndoToken)
	return result
}

func (f *fixture) refs(t *testing.T, view inbox.View) []inbox.Ref {
	t.Helper()
	list, err := f.inbox.List(f.ctx, view)
	require.NoError(t, err)
	refs := make([]inbox.Ref, 0, len(list.Items))
	for _, item := range list.Items {
		refs = append(refs, item.Ref)
	}
	return refs
}

func (f *fixture) captured(t *testing.T, title string) inbox.Ref {
	t.Helper()
	result, err := f.work.Capture(f.ctx, work.CaptureInput{Title: title, RemainingMinutes: 30, IdempotencyKey: "capture-" + title})
	require.NoError(t, err)
	return inbox.Ref{Kind: inbox.KindWork, ID: result.Item.ID}
}

// request files an app's request that waits for the owner's answer.
func (f *fixture) request(t *testing.T, externalID string) inbox.Ref {
	t.Helper()
	view, err := f.requests.Upsert(f.ctx, "agent-manager", requests.Input{ExternalID: externalID, SourceRevision: "r1",
		Title: "Review " + externalID, Kind: "run_review", OpenRoute: "/runs/" + externalID, DueDate: "2026-12-21"})
	require.NoError(t, err)
	require.Equal(t, requests.StateWaiting, view.State)
	return inbox.Ref{Kind: inbox.KindSourceRequest, ID: view.ID}
}

func (f *fixture) portfolio(t *testing.T, events string) {
	t.Helper()
	feed := `{"contract":"portfolio.schedule","producer":"portfolio","version":2,"revision":"r1","observedAt":"2026-12-18T13:00:00Z",
		"freshUntil":"2026-12-19T13:00:00Z","availability":"available","completeness":"complete","timezone":"UTC","roadmap":[],
		"sources":[{"id":"portfolio.operator-schedule","revision":"r1","observedAt":"2026-12-18T13:00:00Z","availability":"available","completeness":"complete"}],
		"events":` + events + `}`
	_, err := portfolioread.NewScheduleStore(f.db).Observe(f.ctx, []byte(feed), now)
	require.NoError(t, err)
}

const portfolioEvents = `[{"id":"evt-1","title":"Approve the offer brief","at":"2026-12-21T00:00:00Z","timeMeaning":"unspecified",
	"operator_action":"Approve one offer-page brief","source":{"id":"portfolio.operator-schedule"},"portfolioRef":{"line":"SEO","milestone":"M2"}}]`

func TestListUnionsUnplacedWorkAndWaitingRequests(t *testing.T) {
	f := newFixture(t)
	work := f.captured(t, "Call the bank")
	f.portfolio(t, portfolioEvents)
	list, err := f.inbox.List(f.ctx, inbox.ViewInbox)
	require.NoError(t, err)
	require.Equal(t, portfolioread.SyncCurrent, list.Portfolio.State)
	require.Equal(t, []inbox.Ref{work}, f.refs(t, inbox.ViewInbox), "work the planner has not placed yet waits here")
	require.Equal(t, inbox.PlaceActions, list.Items[0].Allowed)

	// A placement pass (here the request's) places the owner's work and
	// Portfolio's action; only the request that asks first stays.
	request := f.request(t, "run-1")
	list, err = f.inbox.List(f.ctx, inbox.ViewInbox)
	require.NoError(t, err)
	require.Len(t, list.Items, 1, "placed work is on the calendar, not in the Inbox: %+v", list.Items)
	waiting := list.Items[0]
	require.Equal(t, request, waiting.Ref)
	require.Equal(t, "Agent Manager", waiting.SourceLabel)
	require.Equal(t, "Run review", waiting.Line, "the kind reads as its registered label")
	require.Equal(t, 30, *waiting.EstimateMinutes, "the kind's length")
	require.Equal(t, "2026-12-21", waiting.DueDate)
	require.Equal(t, inbox.RequestActions, waiting.Allowed)
	// The row names the app that owns its route, so the handler can resolve it.
	require.Equal(t, "agent-manager", waiting.OwnerApp)
	require.Equal(t, "/runs/run-1", waiting.OwnerRoute)

	count, err := f.inbox.Count(f.ctx)
	require.NoError(t, err)
	require.Equal(t, 1, count)
	placed, err := f.work.Get(f.ctx, work.ID)
	require.NoError(t, err)
	require.Equal(t, "planned", string(placed.Triage))
}

func TestWorkTriageGoalSomedayDropAndUndo(t *testing.T) {
	f := newFixture(t)
	_, err := f.db.ExecContext(f.ctx, `INSERT INTO goals(id,title,status,progress_method,created_at,updated_at,revision) VALUES('goal-1','Goal','active','milestones',0,0,1)`)
	require.NoError(t, err)
	_, err = f.db.ExecContext(f.ctx, `INSERT INTO goal_owners(goal_id,owner_subject) VALUES('goal-1',?)`, ownerSubject)
	require.NoError(t, err)
	ref := f.captured(t, "Draft chapter")

	filed := f.triage(t, ref, inbox.ActionGoal, func(in *inbox.TriageInput) { in.GoalID = "goal-1" })
	require.Empty(t, f.refs(t, inbox.ViewInbox))
	item, err := f.work.Get(f.ctx, ref.ID)
	require.NoError(t, err)
	require.Equal(t, "goal-1", item.GoalID)
	back, err := f.inbox.Undo(f.ctx, filed.UndoToken)
	require.NoError(t, err)
	require.Equal(t, ref, back)
	require.Equal(t, []inbox.Ref{ref}, f.refs(t, inbox.ViewInbox))
	item, err = f.work.Get(f.ctx, ref.ID)
	require.NoError(t, err)
	require.Empty(t, item.GoalID)
	_, err = f.inbox.Undo(f.ctx, filed.UndoToken)
	require.ErrorIs(t, err, inbox.ErrUndoUnavailable)

	someday := f.triage(t, ref, inbox.ActionSomeday, nil)
	require.Empty(t, f.refs(t, inbox.ViewInbox))
	require.Equal(t, []inbox.Ref{ref}, f.refs(t, inbox.ViewSomeday))
	_, err = f.inbox.Undo(f.ctx, someday.UndoToken)
	require.NoError(t, err)

	dropped := f.triage(t, ref, inbox.ActionDrop, nil)
	require.Empty(t, f.refs(t, inbox.ViewInbox))
	require.Empty(t, f.refs(t, inbox.ViewSomeday))
	_, err = f.inbox.Undo(f.ctx, dropped.UndoToken)
	require.NoError(t, err)
	item, err = f.work.Get(f.ctx, ref.ID)
	require.NoError(t, err)
	require.Equal(t, work.StatusOpen, item.Status)
}

// Someday work goes back to the planner with Place, and undo puts it off again.
func TestSomedayWorkReturnsToThePlanner(t *testing.T) {
	f := newFixture(t)
	ref := f.captured(t, "Sort the garage")
	f.triage(t, ref, inbox.ActionSomeday, nil)
	list, err := f.inbox.List(f.ctx, inbox.ViewSomeday)
	require.NoError(t, err)
	require.Equal(t, inbox.SomedayActions, list.Items[0].Allowed)

	placed := f.triage(t, ref, inbox.ActionPlace, nil)
	require.Empty(t, f.refs(t, inbox.ViewSomeday))
	item, err := f.work.Get(f.ctx, ref.ID)
	require.NoError(t, err)
	require.NotEqual(t, work.DecisionSomeday, item.Decision)
	_, err = f.inbox.Undo(f.ctx, placed.UndoToken)
	require.NoError(t, err)
	require.Equal(t, []inbox.Ref{ref}, f.refs(t, inbox.ViewSomeday))
}

func TestTriageIsIdempotentPerKey(t *testing.T) {
	f := newFixture(t)
	ref := f.captured(t, "Errand")
	in := inbox.TriageInput{Ref: ref, Action: inbox.ActionSomeday, IdempotencyKey: "same"}
	first, err := f.inbox.Triage(f.ctx, in)
	require.NoError(t, err)
	again, err := f.inbox.Triage(f.ctx, in)
	require.NoError(t, err)
	require.Equal(t, first, again)
	in.Action = inbox.ActionDrop
	_, err = f.inbox.Triage(f.ctx, in)
	require.ErrorIs(t, err, inbox.ErrKeyConflict)
	_, err = f.inbox.Triage(f.ctx, inbox.TriageInput{Ref: ref, Action: inbox.ActionSchedule, IdempotencyKey: "k"})
	require.ErrorAs(t, err, new(inbox.ErrInvalid), "schedule needs a day")
}

func TestRequestAnswersAreDurableAndUndoable(t *testing.T) {
	f := newFixture(t)
	ref := f.request(t, "run-2")
	_, err := f.inbox.Triage(f.ctx, inbox.TriageInput{Ref: ref, Action: inbox.ActionGoal, GoalID: "g", IdempotencyKey: "goal"})
	require.ErrorIs(t, err, inbox.ErrNotAllowed)

	// Yes: the planner places it as the owner's flexible work.
	placed := f.triage(t, ref, inbox.ActionPlace, nil)
	require.NotEmpty(t, placed.WorkItemID)
	require.Empty(t, f.refs(t, inbox.ViewInbox))
	view, err := f.requests.GetByID(f.ctx, ref.ID)
	require.NoError(t, err)
	require.Equal(t, requests.StatePlaced, view.State)
	_, err = f.inbox.Triage(f.ctx, inbox.TriageInput{Ref: ref, Action: inbox.ActionDrop, IdempotencyKey: "late-drop"})
	require.ErrorIs(t, err, inbox.ErrNotFound, "an answered request is no longer waiting")

	// Undo asks again and lets the work go.
	_, err = f.inbox.Undo(f.ctx, placed.UndoToken)
	require.NoError(t, err)
	require.Equal(t, []inbox.Ref{ref}, f.refs(t, inbox.ViewInbox))
	item, err := f.work.Get(f.ctx, placed.WorkItemID)
	require.NoError(t, err)
	require.Equal(t, work.StatusCancelled, item.Status)

	// No: declined until undone.
	dropped := f.triage(t, ref, inbox.ActionDrop, nil)
	require.Empty(t, f.refs(t, inbox.ViewInbox))
	view, err = f.requests.GetByID(f.ctx, ref.ID)
	require.NoError(t, err)
	require.Equal(t, requests.StateDeclined, view.State)
	_, err = f.inbox.Undo(f.ctx, dropped.UndoToken)
	require.NoError(t, err)
	require.Equal(t, []inbox.Ref{ref}, f.refs(t, inbox.ViewInbox))
}
