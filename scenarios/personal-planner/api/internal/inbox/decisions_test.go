package inbox_test

import (
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/schedule"

	"personal-planner/internal/calendar"
	"personal-planner/internal/commitments"
	"personal-planner/internal/inbox"
	"personal-planner/internal/portfolioread"
	"personal-planner/internal/sourceintake"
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

func (f *fixture) ownerWorkFeed(t *testing.T, items ...map[string]any) {
	t.Helper()
	_, err := portfolioread.NewScheduleStore(f.db).Observe(f.ctx, ownerWorkSchedule(t, items...), now)
	require.NoError(t, err)
}

// observe reads a schedule the way both Portfolio refreshes do.
func (f *fixture) observe(t *testing.T, items ...map[string]any) {
	t.Helper()
	_, err := sourceintake.ObservePortfolioSchedule(f.ctx, f.db, schedule.NewFake(now), ownerWorkSchedule(t, items...), nil)
	require.NoError(t, err)
}

func ownerWorkSchedule(t *testing.T, items ...map[string]any) []byte {
	t.Helper()
	ownerWork, err := json.Marshal(map[string]any{
		"contract": portfolioread.OwnerWorkContract, "version": portfolioread.OwnerWorkVersion, "availability": "available", "completeness": "complete",
		"sourceStates": []map[string]any{{"sourceId": "content-desk", "availability": "available", "completeness": "complete", "freshness": "fresh"}},
		"items":        items,
	})
	require.NoError(t, err)
	feed := `{"contract":"portfolio.schedule","producer":"portfolio","version":2,"revision":"r1","observedAt":"2026-12-18T13:00:00Z",
		"freshUntil":"2026-12-19T13:00:00Z","availability":"available","completeness":"complete","timezone":"UTC","roadmap":[],
		"sources":[{"id":"portfolio.operator-schedule","revision":"r1","observedAt":"2026-12-18T13:00:00Z","availability":"available","completeness":"complete"}],
		"events":` + portfolioEvents + `,"ownerWork":` + string(ownerWork) + `}`
	return []byte(feed)
}

func contentDeskWork(id string, effort any, line, milestone string) map[string]any {
	item := map[string]any{
		"id": "ow-" + id, "sourceId": "content-desk", "sourceItemId": id, "revision": 1, "sourceRevisionId": "srv-" + id,
		"sourceFreshness": "fresh", "sourceCompleteness": "complete", "ownerLifecycle": "open",
		"workIntent": map[string]any{"semanticType": "approve", "status": "open"},
		"eventTime":  map[string]any{"value": monday, "meaning": "wanted-by", "precision": "date", "timeZone": "UTC"},
		"ownerRoute": "http://127.0.0.1:3999/content?workIntentId=" + id, "ownerRouteState": "available",
		"ownerMetadata": map[string]any{"completionMeaning": "The brief is approved", "observedAt": "2026-12-18T12:00:00Z",
			"privacyClass": portfolioread.ApprovedOwnerPrivacyClass},
		"effort": effort,
	}
	if line != "" {
		item["portfolioRef"] = map[string]any{"line": line, "milestone": milestone}
	}
	return item
}

func TestContentDeskOwnerWorkIsTakenInByTheOwnersDecision(t *testing.T) {
	f := newFixture(t)
	f.ownerWorkFeed(t,
		contentDeskWork("cd-known", map[string]any{"state": "known", "minutes": 45}, "SEO", "M2"),
		contentDeskWork("cd-unknown", map[string]any{"state": "unknown"}, "", ""))
	known := inbox.Ref{Kind: inbox.KindOwnerWork, ID: "cd-known"}
	unknown := inbox.Ref{Kind: inbox.KindOwnerWork, ID: "cd-unknown"}

	require.ElementsMatch(t, []inbox.Ref{known, unknown}, f.refs(t, inbox.ViewInbox),
		"the Portfolio row for the same work enters as owner work, not twice")
	item := f.item(t, known)
	require.Equal(t, "Approve the offer brief", item.Title, "Portfolio's schedule names the work")
	require.Equal(t, "Content work", item.Line)
	require.Equal(t, "The brief is approved", item.Note)
	require.Equal(t, "/content?workIntentId=cd-known", item.OwnerRoute)
	require.Equal(t, monday, item.Date)
	require.Equal(t, 45, *item.EstimateMinutes)
	require.Equal(t, []inbox.Action{inbox.ActionToday, inbox.ActionSchedule, inbox.ActionSomeday, inbox.ActionDrop}, item.Allowed)
	require.Equal(t, []inbox.Action{inbox.ActionEstimate, inbox.ActionSomeday, inbox.ActionDrop}, f.item(t, unknown).Allowed)
	_, err := f.inbox.Triage(f.ctx, "", inbox.TriageInput{Ref: unknown, Action: inbox.ActionToday, IdempotencyKey: "no-estimate"})
	require.ErrorIs(t, err, inbox.ErrNotAllowed, "work of unknown length needs an estimate first")

	// Scheduling is the owner's acceptance: Planner takes the work in and holds time.
	scheduled := f.triage(t, known, inbox.ActionSchedule, func(in *inbox.TriageInput) { in.LocalDate = monday })
	require.NotNil(t, scheduled.Reservation)
	require.Equal(t, monday, scheduled.Reservation.LocalDate)
	require.Equal(t, 45, scheduled.Reservation.DurationMinutes)
	require.Equal(t, []inbox.Ref{unknown}, f.refs(t, inbox.ViewInbox), "taken-in work leaves the Inbox")
	requests, err := f.sources.List(f.ctx, sourceintake.ContentDeskSource)
	require.NoError(t, err)
	require.Len(t, requests, 1)
	require.Equal(t, "scheduled", requests[0].State)

	// Undo frees the time and the estimate; the work stays taken in, waiting.
	_, err = f.inbox.Undo(f.ctx, "", scheduled.UndoToken)
	require.NoError(t, err)
	request := inbox.Ref{Kind: inbox.KindSourceRequest, ID: requests[0].ID}
	require.ElementsMatch(t, []inbox.Ref{unknown, request}, f.refs(t, inbox.ViewInbox))
	waiting := f.item(t, request)
	require.Nil(t, waiting.EstimateMinutes)
	require.Equal(t, "pending", waiting.SourceState)
	require.Equal(t, []inbox.Action{inbox.ActionEstimate, inbox.ActionSomeday, inbox.ActionDrop}, waiting.Allowed)

	// Saying how long work of unknown length takes takes it in too.
	estimated := f.triage(t, unknown, inbox.ActionEstimate, func(in *inbox.TriageInput) { minutes := 40; in.EstimateMinutes = &minutes })
	var takenIn inbox.Item
	list, err := f.inbox.List(f.ctx, inbox.ViewInbox)
	require.NoError(t, err)
	for _, candidate := range list.Items {
		if candidate.Ref.Kind == inbox.KindSourceRequest && candidate.Ref.ID != request.ID {
			takenIn = candidate
		}
	}
	require.Equal(t, 40, *takenIn.EstimateMinutes)
	require.Equal(t, "ready", takenIn.SourceState)
	require.Equal(t, []inbox.Action{inbox.ActionToday, inbox.ActionSchedule, inbox.ActionEstimate, inbox.ActionSomeday, inbox.ActionDrop}, takenIn.Allowed)
	_, err = f.inbox.Undo(f.ctx, "", estimated.UndoToken)
	require.NoError(t, err)
	require.Nil(t, f.item(t, takenIn.Ref).EstimateMinutes)

	// The request's own estimate action, with undo.
	again := f.triage(t, request, inbox.ActionEstimate, func(in *inbox.TriageInput) { minutes := 30; in.EstimateMinutes = &minutes })
	require.Equal(t, 30, *f.item(t, request).EstimateMinutes)
	_, err = f.inbox.Undo(f.ctx, "", again.UndoToken)
	require.NoError(t, err)
	require.Nil(t, f.item(t, request).EstimateMinutes)
}

// bookable delivers a run review Planner can hold on Monday morning.
func (f *fixture) bookable(t *testing.T, objectID, revision string, sequence int64) sourceintake.Entry {
	t.Helper()
	minutes := 30
	day, err := time.Parse(time.DateOnly, monday)
	require.NoError(t, err)
	entry, err := f.sources.Deliver(f.ctx, sourceintake.Delivery{CommandKey: "deliver-" + objectID + "-" + revision, Intent: sourceintake.Intent{
		SchemaVersion: 1, Title: "Review " + objectID, Kind: "human_work", Attention: "exclusive",
		Source: sourceintake.Reference{AppID: sourceintake.AgentWorkSource, ObjectType: "run_review", ObjectID: objectID, SourceRevision: revision, Sequence: sequence},
		Effort: &sourceintake.Effort{Basis: "source", Remaining: sourceintake.Remaining{Central: &minutes}},
		Timing: &sourceintake.Timing{Zone: "UTC", PreferredDate: monday, EligibleWindows: []sourceintake.Window{
			{Start: day.Add(9 * time.Hour), End: day.Add(13 * time.Hour)}}},
		Constraints: &sourceintake.Constraints{Version: "c1", ValidatedAt: now, ValidUntil: now.Add(96 * time.Hour), AllowedActions: []string{"reserve_review"}},
	}})
	require.NoError(t, err)
	return entry
}

func TestChangedBookingAsksToKeepOrRelease(t *testing.T) {
	f := newFixture(t)
	entry := f.bookable(t, "run-9", "r1", 1)
	request := inbox.Ref{Kind: inbox.KindSourceRequest, ID: entry.ID}
	require.Equal(t, "Run review", f.item(t, request).Line, "the object type reads as its registered label")
	booked := f.triage(t, request, inbox.ActionSchedule, func(in *inbox.TriageInput) { in.LocalDate = monday })
	require.Equal(t, 9*60, *booked.Reservation.StartMinutes)
	require.Empty(t, f.refs(t, inbox.ViewInbox))

	f.bookable(t, "run-9", "r2", 2)
	review := inbox.Ref{Kind: inbox.KindReservationReview, ID: entry.ID}
	require.Equal(t, []inbox.Ref{review}, f.refs(t, inbox.ViewInbox), "a changed request with held time asks for a look")
	item := f.item(t, review)
	require.Equal(t, inbox.ReservationReview{Reason: inbox.ReviewChanged, LocalDate: monday, StartMinutes: 9 * 60, Minutes: 30, AllocationRevision: 1}, *item.Review)
	require.Equal(t, []inbox.Action{inbox.ActionKeep, inbox.ActionRelease}, item.Allowed)
	require.Equal(t, "needs_review", item.SourceState)

	kept := f.triage(t, review, inbox.ActionKeep, nil)
	require.Empty(t, f.refs(t, inbox.ViewInbox))
	require.Empty(t, f.refs(t, inbox.ViewSomeday))
	_, err := f.inbox.Undo(f.ctx, "", kept.UndoToken)
	require.NoError(t, err)
	require.Equal(t, []inbox.Ref{review}, f.refs(t, inbox.ViewInbox))
	f.triage(t, review, inbox.ActionKeep, nil)
	f.bookable(t, "run-9", "r3", 3)
	require.Equal(t, []inbox.Ref{review}, f.refs(t, inbox.ViewInbox), "keeping one version does not answer the next")

	released := f.triage(t, review, inbox.ActionRelease, nil)
	require.Equal(t, []inbox.Ref{request}, f.refs(t, inbox.ViewInbox), "released time returns the request to the Inbox")
	current, err := f.sources.Get(f.ctx, sourceintake.AgentWorkSource, entry.ID)
	require.NoError(t, err)
	require.Empty(t, current.AllocationID)

	_, err = f.inbox.Undo(f.ctx, "", released.UndoToken)
	require.NoError(t, err)
	current, err = f.sources.Get(f.ctx, sourceintake.AgentWorkSource, entry.ID)
	require.NoError(t, err)
	require.Equal(t, "scheduled", current.State, "undo holds the same time again under the current version")
	require.Equal(t, sourceintake.Placement{Date: monday, Start: 9 * 60}, current.Reservation.Placement)
	require.Empty(t, f.refs(t, inbox.ViewInbox))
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
	_, err = f.inbox.Undo(f.ctx, "", moved.UndoToken)
	require.NoError(t, err)
	require.Len(t, f.item(t, ref).Change.Affected, 1, "undo puts the block back")

	accepted, err := f.inbox.Triage(f.ctx, "", inbox.TriageInput{Ref: ref, Action: inbox.ActionAccept, IdempotencyKey: "accept"})
	require.NoError(t, err)
	require.Empty(t, accepted.UndoToken, "a revised promise keeps its own history")
	require.Empty(t, f.refs(t, inbox.ViewInbox))
	promises, err := f.promises.List(f.ctx)
	require.NoError(t, err)
	require.Len(t, promises, 1)
	require.Equal(t, "2026-12-21", promises[0].PromisedBoundary)
	retried, err := f.inbox.Triage(f.ctx, "", inbox.TriageInput{Ref: ref, Action: inbox.ActionAccept, IdempotencyKey: "accept"})
	require.NoError(t, err)
	require.Equal(t, accepted, retried)
	_, err = f.inbox.Undo(f.ctx, "", "")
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
	_, err = f.inbox.Triage(f.ctx, "", inbox.TriageInput{Ref: ref, Action: inbox.ActionAccept, IdempotencyKey: "accept"})
	require.ErrorIs(t, err, inbox.ErrNotAllowed, "withdrawn work has no date to adopt")

	released := f.triage(t, ref, inbox.ActionRelease, nil)
	require.Empty(t, f.refs(t, inbox.ViewInbox))
	_, err = f.inbox.Undo(f.ctx, "", released.UndoToken)
	require.NoError(t, err)
	require.Equal(t, []inbox.Ref{ref}, f.refs(t, inbox.ViewInbox), "undo restores the accepted baseline")
	snapshot, err := baselines.Current(f.ctx)
	require.NoError(t, err)
	require.Equal(t, "2026-12-23", snapshot.Items[0].AcceptedItem.TargetDate)
}

func TestTakenInContentDeskWorkFollowsNewRevisions(t *testing.T) {
	f := newFixture(t)
	first := contentDeskWork("cd-follow", map[string]any{"state": "known", "minutes": 30}, "SEO", "M2")
	f.ownerWorkFeed(t, first)
	booked := f.triage(t, inbox.Ref{Kind: inbox.KindOwnerWork, ID: "cd-follow"}, inbox.ActionSchedule, func(in *inbox.TriageInput) { in.LocalDate = monday })
	require.NotNil(t, booked.Reservation)
	require.Empty(t, f.refs(t, inbox.ViewInbox))

	second := contentDeskWork("cd-follow", map[string]any{"state": "known", "minutes": 30}, "SEO", "M2")
	second["revision"], second["sourceRevisionId"] = 2, "srv-cd-follow-2"
	f.observe(t, second)
	f.observe(t, second) // following is idempotent per revision

	requests, err := f.sources.List(f.ctx, sourceintake.ContentDeskSource)
	require.NoError(t, err)
	require.Len(t, requests, 1)
	review := inbox.Ref{Kind: inbox.KindReservationReview, ID: requests[0].ID}
	require.Equal(t, []inbox.Ref{review}, f.refs(t, inbox.ViewInbox), "the newer revision asks about the booked time")
	require.Equal(t, inbox.ReviewChanged, f.item(t, review).Review.Reason)
}

func TestWithdrawnBookingKeepsItsTitleAndReleasesForGood(t *testing.T) {
	f := newFixture(t)
	entry := f.bookable(t, "run-gone", "r1", 1)
	request := inbox.Ref{Kind: inbox.KindSourceRequest, ID: entry.ID}
	f.triage(t, request, inbox.ActionSchedule, func(in *inbox.TriageInput) { in.LocalDate = monday })
	_, err := f.sources.Deliver(f.ctx, sourceintake.Delivery{CommandKey: "withdraw-run-gone", Intent: sourceintake.Intent{SchemaVersion: 1, Removed: true,
		Source: sourceintake.Reference{AppID: sourceintake.AgentWorkSource, ObjectType: "run_review", ObjectID: "run-gone", SourceRevision: "r2", Sequence: 2}}})
	require.NoError(t, err)

	review := inbox.Ref{Kind: inbox.KindReservationReview, ID: entry.ID}
	item := f.item(t, review)
	require.Equal(t, inbox.ReviewWithdrawn, item.Review.Reason)
	require.Equal(t, "Review run-gone", item.Title, "a withdrawal carries no title; the booked work's title stays")

	released, err := f.inbox.Triage(f.ctx, "", inbox.TriageInput{Ref: review, Action: inbox.ActionRelease, IdempotencyKey: "release-gone"})
	require.NoError(t, err)
	require.Empty(t, released.UndoToken, "withdrawn work cannot be held again, so there is nothing to undo")
	require.Empty(t, f.refs(t, inbox.ViewInbox))
	current, err := f.sources.Get(f.ctx, sourceintake.AgentWorkSource, entry.ID)
	require.NoError(t, err)
	require.Empty(t, current.AllocationID)
}

func TestWithdrawnContentDeskWorkIsWithdrawnInPlanner(t *testing.T) {
	f := newFixture(t)
	booked := contentDeskWork("cd-booked", map[string]any{"state": "known", "minutes": 30}, "SEO", "M2")
	waiting := contentDeskWork("cd-waiting", map[string]any{"state": "unknown"}, "", "")
	f.ownerWorkFeed(t, booked, waiting)
	f.triage(t, inbox.Ref{Kind: inbox.KindOwnerWork, ID: "cd-booked"}, inbox.ActionSchedule, func(in *inbox.TriageInput) { in.LocalDate = monday })
	f.triage(t, inbox.Ref{Kind: inbox.KindOwnerWork, ID: "cd-waiting"}, inbox.ActionEstimate, func(in *inbox.TriageInput) { minutes := 20; in.EstimateMinutes = &minutes })
	require.Len(t, f.refs(t, inbox.ViewInbox), 1, "the estimated request waits")

	withdraw := func(item map[string]any) map[string]any {
		item["revision"], item["ownerLifecycle"] = 2, "withdrawn"
		item["workIntent"] = map[string]any{"semanticType": "approve", "status": "withdrawn"}
		return item
	}
	f.observe(t, withdraw(booked), withdraw(waiting))

	requests, err := f.sources.List(f.ctx, sourceintake.ContentDeskSource)
	require.NoError(t, err)
	states := map[string]string{}
	for _, entry := range requests {
		states[entry.Intent.Source.ObjectID] = entry.State
	}
	require.Equal(t, map[string]string{"cd-booked": "needs_review", "cd-waiting": "withdrawn"}, states)
	// Withdrawn work no longer stands in for Portfolio's own event (evt-1).
	var reviews []inbox.Ref
	for _, ref := range f.refs(t, inbox.ViewInbox) {
		require.NotEqual(t, inbox.KindSourceRequest, ref.Kind, "withdrawn waiting work leaves the Inbox")
		require.NotEqual(t, inbox.KindOwnerWork, ref.Kind, "withdrawn work is not owner work")
		if ref.Kind == inbox.KindReservationReview {
			reviews = append(reviews, ref)
		}
	}
	require.Len(t, reviews, 1, "only the booked time asks for a look")
	require.Equal(t, inbox.ReviewWithdrawn, f.item(t, reviews[0]).Review.Reason)
}
