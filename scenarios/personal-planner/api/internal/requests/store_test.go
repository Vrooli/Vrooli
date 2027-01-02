package requests_test

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/databasetest"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/schedule"

	"personal-planner/internal/modules"
	"personal-planner/internal/portfolioread"
	"personal-planner/internal/requests"
	"personal-planner/internal/work"
	"personal-planner/internal/workspace"
)

const ownerSubject = "requests-owner"

// now is Friday 18 December 2026, 14:00 UTC: four free hours left today.
var now = time.Date(2026, 12, 18, 14, 0, 0, 0, time.UTC)

type fixture struct {
	db    *sql.DB
	ctx   context.Context
	clock *schedule.Fake
	store *requests.Store
	work  *work.Store
	// covered is what the reminder rule answers, per app.
	covered map[string]bool
}

func (f *fixture) reminds(_ context.Context, _ database.SQLExecutor, app string) (bool, error) {
	return f.covered[app], nil
}

// newFixture is a workspace whose owner works 09:00-18:00 UTC every day.
func newFixture(t *testing.T) *fixture {
	t.Helper()
	db := databasetest.NewSQLite(t)
	require.NoError(t, database.EnsureSchemas(t.Context(), db, modules.AllSchemas()...))
	clock := schedule.NewFake(now)
	f := &fixture{db: db, clock: clock, covered: map[string]bool{"nutrition-planner": true, "agent-manager": true, "portfolio": true}, ctx: identity.WithPrincipal(t.Context(), identity.Principal{
		Kind: identity.ActorHuman, Verified: true, Subject: ownerSubject,
		Source: identity.SourceScenarioAuthenticator, Issuer: "scenario-authenticator",
	})}
	windows := make([]workspace.AvailabilityWindow, 0, 7)
	for weekday := 1; weekday <= 7; weekday++ {
		windows = append(windows, workspace.AvailabilityWindow{Weekday: weekday, StartMinute: 9 * 60, EndMinute: 18 * 60, Timezone: "UTC"})
	}
	hours := workspace.NewService(workspace.NewSQLiteRepository(db, clock))
	current, err := hours.ListAvailability(f.ctx)
	require.NoError(t, err)
	_, err = hours.ReplaceAvailability(f.ctx, workspace.AvailabilityInput{Windows: windows, ExpectedRevision: current.Revision})
	require.NoError(t, err)
	f.store = requests.NewStore(db, clock, f.reminds)
	f.work = work.NewStore(db, clock, work.StoreOptions{})
	return f
}

func (f *fixture) upsert(t *testing.T, app string, in requests.Input) requests.View {
	t.Helper()
	if in.SourceRevision == "" {
		in.SourceRevision = "r1"
	}
	view, err := f.store.Upsert(f.ctx, app, in)
	require.NoError(t, err)
	return view
}

func (f *fixture) get(t *testing.T, app, externalID string) requests.View {
	t.Helper()
	view, err := f.store.Get(f.ctx, app, externalID)
	require.NoError(t, err)
	return view
}

func evening(strength float64) []requests.Window {
	return []requests.Window{{StartMinute: 17 * 60, EndMinute: 18 * 60, Strength: strength}}
}

func TestNeedsMeRequestBecomesPlacedFlexibleWork(t *testing.T) {
	f := newFixture(t)
	view := f.upsert(t, "nutrition-planner", requests.Input{ExternalID: "prep-1", Title: "Meal prep", Kind: "meal_prep",
		DueDate: "2026-12-21", Preferred: evening(0.8)})

	require.Equal(t, requests.StatePlaced, view.State)
	require.Equal(t, 45, view.Minutes, "the kind's registered length")
	require.Equal(t, []requests.Block{{LocalDate: "2026-12-18", StartMinute: 17 * 60, Minutes: 45}}, view.Blocks,
		"the earliest free stretch inside the preferred window")
	require.True(t, view.PlannerReminds)
	require.True(t, view.NeedsMe)
	require.Empty(t, view.UnfitReason)

	item, err := f.work.Get(f.ctx, view.WorkItemID)
	require.NoError(t, err)
	require.Equal(t, "nutrition-planner:prep-1", item.OriginRef)
	require.Equal(t, "Nooch", item.SourceLabel)
	require.Equal(t, "2026-12-21", item.DueDate)

	// The same revision again is a no-op: same answer, same revision.
	again := f.upsert(t, "nutrition-planner", requests.Input{ExternalID: "prep-1", Title: "Meal prep", Kind: "meal_prep",
		DueDate: "2026-12-21", Preferred: evening(0.8)})
	require.Equal(t, view.Revision, again.Revision)
	require.Equal(t, view.Blocks, again.Blocks)

	// A new revision updates the work and its block in place.
	longer := f.upsert(t, "nutrition-planner", requests.Input{ExternalID: "prep-1", SourceRevision: "r2", Title: "Big meal prep",
		Kind: "meal_prep", Minutes: 60, DueDate: "2026-12-21", Preferred: evening(0.8)})
	require.Greater(t, longer.Revision, view.Revision)
	require.Equal(t, view.WorkItemID, longer.WorkItemID)
	require.Equal(t, []requests.Block{{LocalDate: "2026-12-18", StartMinute: 17 * 60, Minutes: 60}}, longer.Blocks)
}

func TestPlacedRequestsStayPutWhenMoreArrive(t *testing.T) {
	f := newFixture(t)
	first := f.upsert(t, "nutrition-planner", requests.Input{ExternalID: "shop", Title: "Shopping", Kind: "shopping", DueDate: "2026-12-24"})
	require.Equal(t, requests.StatePlaced, first.State)
	// A later request with an earlier due day fits around the first one.
	second := f.upsert(t, "nutrition-planner", requests.Input{ExternalID: "cook", Title: "Cooking", Kind: "cooking", DueDate: "2026-12-18"})
	require.Equal(t, requests.StatePlaced, second.State)
	require.Equal(t, first.Blocks, f.get(t, "nutrition-planner", "shop").Blocks, "stability first: placed work does not move")
	require.NotEqual(t, first.Blocks[0].StartMinute, second.Blocks[0].StartMinute)
}

func TestRequestThatCannotFitByItsDueDayIsFlagged(t *testing.T) {
	f := newFixture(t)
	view := f.upsert(t, "nutrition-planner", requests.Input{ExternalID: "feast", Title: "Holiday cooking", Kind: "cooking",
		Minutes: 300, DueDate: "2026-12-18"})
	require.Equal(t, "Won't fit by Dec 18.", view.UnfitReason, "four hours are left today")
	require.NotEmpty(t, view.Blocks, "it is still placed, after its due day")
	require.Greater(t, view.Blocks[len(view.Blocks)-1].LocalDate, "2026-12-18")
}

func TestAskFirstWaitsForTheOwnersAnswer(t *testing.T) {
	f := newFixture(t)
	view := f.upsert(t, "agent-manager", requests.Input{ExternalID: "run-1", Title: "Review run 1", Kind: "run_review", DueDate: "2026-12-19"})
	require.Equal(t, requests.StateWaiting, view.State)
	require.Empty(t, view.WorkItemID)
	require.False(t, view.PlannerReminds)
	waiting, err := f.store.Waiting(f.ctx)
	require.NoError(t, err)
	require.Len(t, waiting, 1)

	placed, err := f.store.Decide(f.ctx, view.ID, true)
	require.NoError(t, err)
	require.Equal(t, requests.StatePlaced, placed.State)
	require.Equal(t, 30, placed.Minutes)
	require.NotEmpty(t, placed.WorkItemID)
	_, err = f.store.Decide(f.ctx, view.ID, true)
	require.ErrorIs(t, err, requests.ErrNotWaiting)

	// Taking the yes back cancels the work and frees its time.
	back, err := f.store.Reopen(f.ctx, view.ID)
	require.NoError(t, err)
	require.Equal(t, requests.StateWaiting, back.State)
	item, err := f.work.Get(f.ctx, placed.WorkItemID)
	require.NoError(t, err)
	require.Equal(t, work.StatusCancelled, item.Status)

	declined, err := f.store.Decide(f.ctx, view.ID, false)
	require.NoError(t, err)
	require.Equal(t, requests.StateDeclined, declined.State)
	waiting, err = f.store.Waiting(f.ctx)
	require.NoError(t, err)
	require.Empty(t, waiting)
}

func TestOwnerPolicyOverridesTheAppDefault(t *testing.T) {
	f := newFixture(t)
	// The app may hint ask-first; the owner's choice wins over both.
	hinted := f.upsert(t, "nutrition-planner", requests.Input{ExternalID: "hinted", Title: "Shop", Kind: "shopping", Hint: requests.PolicyAsk})
	require.Equal(t, requests.StateWaiting, hinted.State)
	app, err := f.store.SetPolicy(f.ctx, "nutrition-planner", requests.PolicyAuto)
	require.NoError(t, err)
	require.Equal(t, requests.PolicyAuto, app.Effective)
	require.Equal(t, requests.StatePlaced, f.get(t, "nutrition-planner", "hinted").State)

	_, err = f.store.SetPolicy(f.ctx, "nutrition-planner", requests.PolicyOff)
	require.NoError(t, err)
	off := f.get(t, "nutrition-planner", "hinted")
	require.Equal(t, requests.StateDeclined, off.State, "an app turned off gets no time")
	require.Empty(t, off.Blocks)

	app, err = f.store.SetPolicy(f.ctx, "nutrition-planner", "")
	require.NoError(t, err)
	require.Empty(t, app.Policy)
	require.Equal(t, requests.PolicyAuto, app.Effective, "the registered default")
	require.Equal(t, requests.StateWaiting, f.get(t, "nutrition-planner", "hinted").State, "the request's own hint applies again")

	_, err = f.store.SetPolicy(f.ctx, "storage-manager", requests.PolicyAuto)
	require.ErrorIs(t, err, requests.ErrUnknownApp, "activity-only apps request no time")
}

func TestRequestThatDoesNotNeedTheOwnerTakesNoTime(t *testing.T) {
	f := newFixture(t)
	fyi := false
	beside := f.upsert(t, "nutrition-planner", requests.Input{ExternalID: "thaw", Title: "Thaw the stock", Kind: "cooking",
		Minutes: 60, NeedsMe: &fyi, Preferred: evening(1)})
	require.Equal(t, requests.StatePlaced, beside.State)
	require.False(t, beside.NeedsMe)
	require.False(t, beside.PlannerReminds, "the app reminds the owner itself")
	require.Empty(t, beside.WorkItemID)
	require.Equal(t, []requests.Block{{LocalDate: "2026-12-18", StartMinute: 17 * 60, Minutes: 60}}, beside.Blocks)

	// The owner's own work still gets the same hour.
	mine := f.upsert(t, "nutrition-planner", requests.Input{ExternalID: "cook", Title: "Cook", Kind: "cooking", Minutes: 60, Preferred: evening(1)})
	require.Equal(t, []requests.Block{{LocalDate: "2026-12-18", StartMinute: 17 * 60, Minutes: 60}}, mine.Blocks)

	placed, err := requests.PlacedBeside(f.ctx, f.db, "2026-12-18", "2026-12-18")
	require.NoError(t, err)
	require.Len(t, placed, 1)
	require.Equal(t, "Thaw the stock", placed[0].Title)
}

func TestWithdrawFreesTheTimeAndAskingAgainStartsFresh(t *testing.T) {
	f := newFixture(t)
	view := f.upsert(t, "nutrition-planner", requests.Input{ExternalID: "prep", Title: "Meal prep", Kind: "meal_prep"})
	gone, err := f.store.Withdraw(f.ctx, "nutrition-planner", "prep")
	require.NoError(t, err)
	require.Equal(t, requests.StateWithdrawn, gone.State)
	require.Empty(t, gone.Blocks)
	item, err := f.work.Get(f.ctx, view.WorkItemID)
	require.NoError(t, err)
	require.Equal(t, work.StatusCancelled, item.Status)

	back := f.upsert(t, "nutrition-planner", requests.Input{ExternalID: "prep", SourceRevision: "r2", Title: "Meal prep", Kind: "meal_prep"})
	require.Equal(t, requests.StatePlaced, back.State)
	require.NotEqual(t, view.WorkItemID, back.WorkItemID, "new work, not the cancelled item reopened")

	_, err = f.store.Withdraw(f.ctx, "nutrition-planner", "never-asked")
	require.ErrorIs(t, err, requests.ErrNotFound)
}

func TestOwnerFinishingTheWorkIsTheRequestsAnswer(t *testing.T) {
	f := newFixture(t)
	view := f.upsert(t, "nutrition-planner", requests.Input{ExternalID: "prep", Title: "Meal prep", Kind: "meal_prep"})
	item, err := f.work.Get(f.ctx, view.WorkItemID)
	require.NoError(t, err)
	_, _, err = f.work.Complete(f.ctx, item.ID, item.Revision)
	require.NoError(t, err)
	require.Equal(t, requests.StateDone, f.get(t, "nutrition-planner", "prep").State)
}

func TestListReturnsOnlyWhatChangedSinceTheAppLastLooked(t *testing.T) {
	f := newFixture(t)
	f.upsert(t, "nutrition-planner", requests.Input{ExternalID: "a", Title: "A", Kind: "cooking"})
	all, revision, err := f.store.List(f.ctx, "nutrition-planner", 0)
	require.NoError(t, err)
	require.Len(t, all, 1)
	none, same, err := f.store.List(f.ctx, "nutrition-planner", revision)
	require.NoError(t, err)
	require.Empty(t, none)
	require.Equal(t, revision, same)

	f.upsert(t, "nutrition-planner", requests.Input{ExternalID: "b", Title: "B", Kind: "cooking"})
	changed, _, err := f.store.List(f.ctx, "nutrition-planner", revision)
	require.NoError(t, err)
	require.Len(t, changed, 1)
	require.Equal(t, "b", changed[0].ExternalID)
	others, _, err := f.store.List(f.ctx, "content-desk", 0)
	require.NoError(t, err)
	require.Empty(t, others, "an app reads only its own requests")
}

func TestRequestsAreValidatedAgainstTheAppsRegistration(t *testing.T) {
	f := newFixture(t)
	for name, tc := range map[string]struct {
		app string
		in  requests.Input
	}{
		"unknown kind":        {"nutrition-planner", requests.Input{ExternalID: "x", SourceRevision: "r", Title: "X", Kind: "run_review"}},
		"no title":            {"nutrition-planner", requests.Input{ExternalID: "x", SourceRevision: "r", Kind: "cooking"}},
		"bad id":              {"nutrition-planner", requests.Input{ExternalID: "has space", SourceRevision: "r", Title: "X", Kind: "cooking"}},
		"too long":            {"nutrition-planner", requests.Input{ExternalID: "x", SourceRevision: "r", Title: "X", Kind: "cooking", Minutes: 481}},
		"due before earliest": {"nutrition-planner", requests.Input{ExternalID: "x", SourceRevision: "r", Title: "X", Kind: "cooking", EarliestDate: "2026-12-20", DueDate: "2026-12-19"}},
		"bad window":          {"nutrition-planner", requests.Input{ExternalID: "x", SourceRevision: "r", Title: "X", Kind: "cooking", Preferred: []requests.Window{{StartMinute: 600, EndMinute: 500, Strength: 1}}}},
		"script route":        {"nutrition-planner", requests.Input{ExternalID: "x", SourceRevision: "r", Title: "X", Kind: "cooking", OpenRoute: "javascript:alert(1)"}},
	} {
		_, err := f.store.Upsert(f.ctx, tc.app, tc.in)
		require.ErrorAs(t, err, new(requests.ErrInvalid), name)
	}
	_, err := f.store.Upsert(f.ctx, "storage-manager", requests.Input{ExternalID: "x", SourceRevision: "r", Title: "X", Kind: "cooking"})
	require.ErrorIs(t, err, requests.ErrUnknownApp)
	_, err = f.store.Upsert(f.ctx, "portfolio", requests.Input{ExternalID: "x", SourceRevision: "r", Title: "X", Kind: "action"})
	require.ErrorIs(t, err, requests.ErrUnknownApp, "Portfolio's requests come only from its schedule")
}

// portfolioSchedule is a v2.1 Portfolio schedule with one owner action, one
// agent-only slot, one milestone and weekly operator time on an active and
// a held line.
func portfolioSchedule(revision, events string) []byte {
	return []byte(`{"contract":"portfolio.schedule","producer":"portfolio","version":2,"minorVersion":1,"revision":"` + revision + `",
"observedAt":"2026-12-18T13:00:00Z","freshUntil":"2026-12-19T13:00:00Z","availability":"available","completeness":"complete","timezone":"UTC",
"roadmap":[],"events":` + events + `,
"milestones":[{"id":"O3:M1","line":"O3","lineTitle":"Books","lineStatus":"active","milestone":"M1","title":"Approve a book","status":"next","date":"2026-12-22","dateSource":"forecast"}],
"recurring":[
 {"id":"O1:recurring:a","line":"O1","lineTitle":"Freelance work","lineStatus":"active","title":"Exact decisions","kind":"web-form","minutes":60,"perWeek":1},
 {"id":"O2:recurring:b","line":"O2","lineTitle":"Partner","lineStatus":"held","title":"Review options","kind":"relationship","minutes":30,"perWeek":1}],
"sources":[
 {"id":"portfolio.operator-schedule","revision":"s1","observedAt":"2026-12-18T13:00:00Z","availability":"available","completeness":"complete"},
 {"id":"portfolio.plans","revision":"s2","observedAt":"2026-12-18T13:00:00Z","availability":"available","completeness":"complete"}]}`)
}

const ownerActions = `[
 {"id":"approve-copy","title":"Approve copy","at":"2026-12-21T17:00:00Z","operator_action":"Approve the landing copy","timeMeaning":"due-by-day","source":{"id":"portfolio.operator-schedule"}},
 {"id":"call","title":"Partner call","at":"2026-12-22T10:00:00Z","operator_action":"Join the call","timeMeaning":"appointment","source":{"id":"portfolio.operator-schedule"}},
 {"id":"agent-slot","title":"Agent slot","at":"2026-12-18T00:00:00Z","operator_action":"No operator action for this slot","source":{"id":"portfolio.operator-schedule"}}]`

func (f *fixture) observe(t *testing.T, schedule []byte) {
	t.Helper()
	_, err := portfolioread.NewScheduleStore(f.db).Observe(f.ctx, schedule, now)
	require.NoError(t, err)
	require.NoError(t, requests.PlaceNow(f.db, f.clock, f.reminds)(f.ctx))
}

func TestPortfolioActionsAndOperatorTimeBecomeFlexibleWork(t *testing.T) {
	f := newFixture(t)
	f.observe(t, portfolioSchedule("r1", ownerActions))

	views, _, err := f.store.List(f.ctx, "portfolio", 0)
	require.NoError(t, err)
	byID := map[string]requests.View{}
	for _, view := range views {
		byID[view.ExternalID] = view
	}
	approve := byID["approve-copy"]
	require.Equal(t, requests.StatePlaced, approve.State, "no Inbox step: Portfolio actions are placed automatically")
	require.Equal(t, "2026-12-21", approve.DueDate)
	require.Equal(t, 30, approve.Minutes, "Portfolio published no effort")
	require.Equal(t, "Approve the landing copy", approve.Note)

	call := byID["call"]
	require.Equal(t, []requests.Block{{LocalDate: "2026-12-22", StartMinute: 10 * 60, Minutes: 30}}, call.Blocks,
		"an appointment keeps its stated time")
	require.NotContains(t, byID, "agent-slot", "slots with no owner action ask for no time")

	// Weekly operator time of the active line: this week and next.
	require.Contains(t, byID, "O1:recurring:a:2026-W51:1")
	require.Contains(t, byID, "O1:recurring:a:2026-W52:1")
	thisWeek := byID["O1:recurring:a:2026-W51:1"]
	require.Equal(t, 60, thisWeek.Minutes)
	require.Equal(t, "2026-12-20", thisWeek.DueDate, "due by the end of its week")
	for id := range byID {
		require.NotContains(t, id, "O2:recurring", "a held line asks for no time")
	}
	require.Len(t, byID, 4, "milestones are day markers, not time")

	// The owner can still drop one; it stays dropped while Portfolio repeats it.
	item, err := f.work.Get(f.ctx, approve.WorkItemID)
	require.NoError(t, err)
	_, err = f.work.Drop(f.ctx, item.ID, item.Revision)
	require.NoError(t, err)
	f.observe(t, portfolioSchedule("r2", ownerActions))
	require.Equal(t, requests.StateDeclined, f.get(t, "portfolio", "approve-copy").State)

	// An action Portfolio no longer lists is withdrawn with its time.
	f.observe(t, portfolioSchedule("r3", `[]`))
	gone := f.get(t, "portfolio", "call")
	require.Equal(t, requests.StateWithdrawn, gone.State)
	require.Empty(t, gone.Blocks)
}

// planner_reminds follows the one reminder rule, and the app sees a new
// revision when the rule's answer changes.
func TestPlannerRemindsFollowsTheReminderRule(t *testing.T) {
	f := newFixture(t)
	f.covered["nutrition-planner"] = false
	view := f.upsert(t, "nutrition-planner", requests.Input{ExternalID: "prep", Title: "Meal prep", Kind: "meal_prep"})
	require.Equal(t, requests.StatePlaced, view.State)
	require.False(t, view.PlannerReminds, "Planner cannot reach the owner: the app reminds")

	f.covered["nutrition-planner"] = true
	require.NoError(t, requests.PlaceNow(f.db, f.clock, f.reminds)(f.ctx))
	now := f.get(t, "nutrition-planner", "prep")
	require.True(t, now.PlannerReminds)
	require.Greater(t, now.Revision, view.Revision, "the app's next List sees the change")
}

func TestStudioReviewShortensInsideAvailableHours(t *testing.T) {
	for _, app := range []string{"web-studio", "book-studio", "video-studio", "prose-studio"} {
		t.Run(app, func(t *testing.T) {
			f := newFixture(t)
			view := f.upsert(t, app, requests.Input{ExternalID: "review", Title: "Review", Kind: "studio_review",
				DueDate: "2026-12-18", NotBefore: 17*60 + 40, NotAfter: 1440})
			require.Equal(t, requests.StatePlaced, view.State)
			require.Equal(t, 30, view.Minutes)
			require.Equal(t, []requests.Block{{LocalDate: "2026-12-18", StartMinute: 17*60 + 40, Minutes: 20}}, view.Blocks)
			require.True(t, view.NeedsMe)
		})
	}
}
