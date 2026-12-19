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
	"personal-planner/internal/sourceintake"
	"personal-planner/internal/work"
)

const ownerSubject = "inbox-owner"

var now = time.Date(2026, 12, 18, 14, 0, 0, 0, time.UTC)

type fixture struct {
	db       *sql.DB
	ctx      context.Context
	work     *work.Store
	sources  *sourceintake.Store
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
	f.sources = sourceintake.NewStore(db, clock)
	f.promises = commitments.NewService(commitments.NewSQLiteRepository(db, clock), existingWork{db}, portfolioread.NewStore(db))
	f.calendar = calendar.NewService(calendar.NewSQLiteRepository(db, clock))
	f.inbox = inbox.NewService(db, clock, inbox.Deps{Work: f.work, Sources: f.sources, Promises: f.promises, Moves: f.calendar})
	return f
}

func (f *fixture) key() string { f.keys++; return fmt.Sprintf("triage-%d", f.keys) }

func (f *fixture) triage(t *testing.T, ref inbox.Ref, action inbox.Action, edit func(*inbox.TriageInput)) inbox.TriageResult {
	t.Helper()
	in := inbox.TriageInput{Ref: ref, Action: action, IdempotencyKey: f.key()}
	if edit != nil {
		edit(&in)
	}
	result, err := f.inbox.Triage(f.ctx, "", in)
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

func (f *fixture) sourceRequest(t *testing.T, objectID string) inbox.Ref {
	t.Helper()
	minutes := 25
	tomorrow := now.AddDate(0, 0, 1)
	entry, err := f.sources.Deliver(f.ctx, sourceintake.Delivery{CommandKey: "deliver-" + objectID, Intent: sourceintake.Intent{
		SchemaVersion: 1, Title: "Review " + objectID, Kind: "human_work", Attention: "exclusive",
		Source: sourceintake.Reference{AppID: sourceintake.AgentWorkSource, ObjectType: "run_review", ObjectID: objectID, SourceRevision: "r1", Sequence: 1},
		Effort: &sourceintake.Effort{Basis: "source", Remaining: sourceintake.Remaining{Central: &minutes}},
		Timing: &sourceintake.Timing{Zone: "UTC", PreferredDate: tomorrow.Format(time.DateOnly), EligibleWindows: []sourceintake.Window{
			{Start: tomorrow.Add(9 * time.Hour), End: tomorrow.Add(13 * time.Hour)}}},
		Constraints: &sourceintake.Constraints{Version: "c1", ValidatedAt: now, ValidUntil: now.Add(48 * time.Hour), AllowedActions: []string{"reserve_review"}},
	}})
	require.NoError(t, err)
	return inbox.Ref{Kind: inbox.KindSourceRequest, ID: entry.ID}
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

const portfolioEvents = `[{"id":"evt-1","title":"Approve the offer brief","at":"2026-12-17T00:00:00Z","timeMeaning":"unspecified",
	"operator_action":"Approve one offer-page brief","source":{"id":"portfolio.operator-schedule"},"portfolioRef":{"line":"SEO","milestone":"M2"}},
	{"id":"evt-2","title":"Agent slot","at":"2026-12-18T00:00:00Z","timeMeaning":"unspecified",
	"operator_action":"No operator action for this slot","source":{"id":"portfolio.operator-schedule"}}]`

func TestListUnionsWorkSourceRequestsAndPortfolioActions(t *testing.T) {
	f := newFixture(t)
	work := f.captured(t, "Call the bank")
	request := f.sourceRequest(t, "run-1")
	f.portfolio(t, portfolioEvents)

	list, err := f.inbox.List(f.ctx, inbox.ViewInbox)
	require.NoError(t, err)
	require.Equal(t, portfolioread.SyncCurrent, list.Portfolio.State)
	require.Len(t, list.Items, 3)
	byKind := map[inbox.ItemKind]inbox.Item{}
	for _, item := range list.Items {
		byKind[item.Ref.Kind] = item
	}
	require.Equal(t, work, byKind[inbox.KindWork].Ref)
	require.Equal(t, inbox.SourcePlanner, list.Items[0].SourceID, "Planner work leads the queue")
	require.Equal(t, inbox.PlaceActions, byKind[inbox.KindWork].Allowed)

	source := byKind[inbox.KindSourceRequest]
	require.Equal(t, request, source.Ref)
	require.Equal(t, "Agent work (fixture)", source.SourceLabel)
	require.Equal(t, 25, *source.EstimateMinutes)
	require.NotContains(t, source.Allowed, inbox.ActionGoal, "source work has no goal until it is Planner work")

	action := byKind[inbox.KindPortfolioAction]
	require.Equal(t, "evt-1", action.Ref.ID)
	require.Equal(t, "Approve one offer-page brief", action.Note)
	require.Equal(t, "SEO", action.PortfolioLine)
	require.Equal(t, "M2", action.PortfolioMilestone)
	require.Equal(t, "2026-12-17", action.Date)
	require.True(t, action.Late)
	require.Nil(t, action.StartMinutes)

	count, err := f.inbox.Count(f.ctx)
	require.NoError(t, err)
	require.Equal(t, 3, count)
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
	back, err := f.inbox.Undo(f.ctx, "", filed.UndoToken)
	require.NoError(t, err)
	require.Equal(t, ref, back)
	require.Equal(t, []inbox.Ref{ref}, f.refs(t, inbox.ViewInbox))
	item, err = f.work.Get(f.ctx, ref.ID)
	require.NoError(t, err)
	require.Empty(t, item.GoalID)
	_, err = f.inbox.Undo(f.ctx, "", filed.UndoToken)
	require.ErrorIs(t, err, inbox.ErrUndoUnavailable)

	someday := f.triage(t, ref, inbox.ActionSomeday, nil)
	require.Empty(t, f.refs(t, inbox.ViewInbox))
	require.Equal(t, []inbox.Ref{ref}, f.refs(t, inbox.ViewSomeday))
	_, err = f.inbox.Undo(f.ctx, "", someday.UndoToken)
	require.NoError(t, err)

	dropped := f.triage(t, ref, inbox.ActionDrop, nil)
	require.Empty(t, f.refs(t, inbox.ViewInbox))
	require.Empty(t, f.refs(t, inbox.ViewSomeday))
	_, err = f.inbox.Undo(f.ctx, "", dropped.UndoToken)
	require.NoError(t, err)
	item, err = f.work.Get(f.ctx, ref.ID)
	require.NoError(t, err)
	require.Equal(t, work.StatusOpen, item.Status)
}

func TestTriageIsIdempotentPerKey(t *testing.T) {
	f := newFixture(t)
	ref := f.captured(t, "Errand")
	in := inbox.TriageInput{Ref: ref, Action: inbox.ActionSomeday, IdempotencyKey: "same"}
	first, err := f.inbox.Triage(f.ctx, "", in)
	require.NoError(t, err)
	again, err := f.inbox.Triage(f.ctx, "", in)
	require.NoError(t, err)
	require.Equal(t, first, again)
	in.Action = inbox.ActionDrop
	_, err = f.inbox.Triage(f.ctx, "", in)
	require.ErrorIs(t, err, inbox.ErrKeyConflict)
	_, err = f.inbox.Triage(f.ctx, "", inbox.TriageInput{Ref: ref, Action: inbox.ActionSchedule, IdempotencyKey: "k"})
	require.ErrorAs(t, err, new(inbox.ErrInvalid), "schedule needs a day")
}

func TestSourceRequestDecisionsAreDurableAndUndoable(t *testing.T) {
	f := newFixture(t)
	ref := f.sourceRequest(t, "run-2")
	_, err := f.inbox.Triage(f.ctx, "", inbox.TriageInput{Ref: ref, Action: inbox.ActionGoal, GoalID: "g", IdempotencyKey: "goal"})
	require.ErrorIs(t, err, inbox.ErrNotAllowed)

	someday := f.triage(t, ref, inbox.ActionSomeday, nil)
	require.Empty(t, f.refs(t, inbox.ViewInbox))
	require.Equal(t, []inbox.Ref{ref}, f.refs(t, inbox.ViewSomeday))
	// A Someday item can still be dropped from the Someday view.
	dropped := f.triage(t, ref, inbox.ActionDrop, nil)
	require.Empty(t, f.refs(t, inbox.ViewSomeday))
	_, err = f.inbox.Triage(f.ctx, "", inbox.TriageInput{Ref: ref, Action: inbox.ActionSomeday, IdempotencyKey: "again"})
	require.ErrorIs(t, err, inbox.ErrNotFound, "a declined request stays declined")

	_, err = f.inbox.Undo(f.ctx, "", dropped.UndoToken)
	require.NoError(t, err)
	require.Empty(t, f.refs(t, inbox.ViewInbox), "undoing the drop does not undo the earlier Someday")
	_, err = f.inbox.Undo(f.ctx, "", someday.UndoToken)
	require.NoError(t, err)
	require.Equal(t, []inbox.Ref{ref}, f.refs(t, inbox.ViewInbox))
}

func TestPortfolioActionBecomesPlannerWorkUnderAGoalAndUndoRemovesIt(t *testing.T) {
	f := newFixture(t)
	f.portfolio(t, portfolioEvents)
	_, err := f.db.ExecContext(f.ctx, `INSERT INTO goals(id,title,status,progress_method,created_at,updated_at,revision) VALUES('goal-1','Goal','active','milestones',0,0,1)`)
	require.NoError(t, err)
	_, err = f.db.ExecContext(f.ctx, `INSERT INTO goal_owners(goal_id,owner_subject) VALUES('goal-1',?)`, ownerSubject)
	require.NoError(t, err)
	ref := inbox.Ref{Kind: inbox.KindPortfolioAction, ID: "evt-1"}

	result := f.triage(t, ref, inbox.ActionGoal, func(in *inbox.TriageInput) { in.GoalID = "goal-1" })
	require.NotEmpty(t, result.WorkItemID)
	created, err := f.work.Get(f.ctx, result.WorkItemID)
	require.NoError(t, err)
	require.Equal(t, "Approve the offer brief", created.Title)
	require.Equal(t, "portfolio:evt-1", created.OriginRef)
	require.Equal(t, "Portfolio · SEO", created.SourceLabel)
	require.Equal(t, 30, created.RemainingMinutes, "Portfolio published no effort")
	require.Equal(t, work.TriagePlanned, created.Triage)
	require.Empty(t, f.refs(t, inbox.ViewInbox), "the Portfolio row is converted, not duplicated")

	_, err = f.inbox.Undo(f.ctx, "", result.UndoToken)
	require.NoError(t, err)
	_, err = f.work.Get(f.ctx, result.WorkItemID)
	require.ErrorAs(t, err, new(work.ErrWorkItemNotFound))
	require.Equal(t, []inbox.Ref{ref}, f.refs(t, inbox.ViewInbox))

	_, err = f.inbox.Triage(f.ctx, "", inbox.TriageInput{Ref: inbox.Ref{Kind: inbox.KindPortfolioAction, ID: "evt-2"}, Action: inbox.ActionDrop, IdempotencyKey: "agent"})
	require.ErrorIs(t, err, inbox.ErrNotFound, "agent-only slots are not owner actions")
}
