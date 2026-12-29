package calendar

import (
	"context"
	"database/sql"
	"slices"
	"testing"
	"time"

	"connectrpc.com/connect"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/schedule"

	"personal-planner/internal/integrations"
)

// viewsFixture is one owner with Tuesday and Wednesday hours of 09:00-17:00
// and a connected calendar account that syncs two calendars: the owner's
// own Work calendar and a shared Family calendar (just so I know).
func viewsFixture(t *testing.T) (*sql.DB, Service, context.Context) {
	t.Helper()
	db, svc, events := setupScheduleTest(t)
	ctx := eventOwnerContext("owner")
	_, err := db.Exec(integrations.Schema())
	require.NoError(t, err)
	_, err = db.Exec(`
		INSERT INTO actor_planning_profiles(owner_subject,id,timezone,week_start,daily_capacity_minutes,reserve_minutes,focus_session_minutes,revision,updated_at) VALUES('owner','default','UTC','monday',480,60,45,1,0);
		INSERT INTO actor_availability_rules VALUES('owner','tue',2,540,1020,'UTC','','',0,1),('owner','wed',3,540,1020,'UTC','','',0,1);
		INSERT INTO provider_connections(id,provider,display_name,source_kind,status) VALUES('conn','google','me@example.test','fixture','synced');
		INSERT INTO provider_calendars VALUES('conn','work','Work','owner',1),('conn','family','Family','reader',0);
		INSERT INTO imported_events(id,connection_id,remote_event_id,local_date,start_minutes,duration_minutes,title,updated_at,calendar_id,occurrence_key,location,link) VALUES
			('standup','conn','standup','2026-12-01',600,60,'Standup','x','work','standup','Room 4','https://calendar.google.com/calendar/event?eid=standup'),
			('pickup','conn','pickup','2026-12-01',900,60,'Kids pickup','x','family','pickup','',''),
			('red-1','conn','red-1','2026-12-01',1380,60,'Red-eye','x','work','red','',''),
			('red-2','conn','red-2','2026-12-02',0,120,'Red-eye','x','work','red','','');`)
	require.NoError(t, err)
	_, err = events.Create(ctx, CreateEventInput{IdempotencyKey: "dentist", Event: Event{
		Title: "Dentist", Location: "12 Main St", Timezone: "UTC", Availability: "busy",
		StartAt: "2026-12-01T12:00:00Z", EndAt: "2026-12-01T13:00:00Z",
	}})
	require.NoError(t, err)
	return db, svc, ctx
}

func sourceByID(t *testing.T, sources []CalendarSource, id string) CalendarSource {
	t.Helper()
	i := slices.IndexFunc(sources, func(s CalendarSource) bool { return s.ID == id })
	require.GreaterOrEqual(t, i, 0, "source %s", id)
	return sources[i]
}

func TestCalendarSourcesDeriveKindsAndFYINeverCounts(t *testing.T) {
	_, svc, ctx := viewsFixture(t)
	sources, err := svc.ListSources(ctx)
	require.NoError(t, err)
	tasks := sourceByID(t, sources, SourcePlannerTasks)
	require.True(t, tasks.Locked)
	work := sourceByID(t, sources, ConnectedCalendarSourceID("conn", "work"))
	family := sourceByID(t, sources, ConnectedCalendarSourceID("conn", "family"))
	require.Equal(t, SourceKindMe, work.Kind)
	require.True(t, work.Primary)
	require.Equal(t, SourceKindFYI, family.Kind, "a shared calendar starts as just so I know")
	require.True(t, family.Shared)
	require.NotEqual(t, work.ColorToken, family.ColorToken)

	tuesday := func() DayCapacity {
		t.Helper()
		days, err := svc.ListDayCapacity(ctx, "2026-12-01", "2026-12-01")
		require.NoError(t, err)
		return days.Days[0]
	}
	day := tuesday()
	// D2: the 480-minute day is the hours, not a separate cap.
	require.Equal(t, 480, day.WholeDay.AvailabilityMinutes)
	require.Equal(t, 120, day.CountedBusyMinutes, "Standup and Dentist count")
	require.Equal(t, 60, day.UncountedBusyMinutes, "Family pickup is shown, never counted")
	require.Equal(t, []MinuteInterval{{540, 600}, {660, 720}, {780, 1020}}, day.FreeIntervals)
	require.Equal(t, []MinuteInterval{{540, 1020}}, day.WorkingWindows)

	fyi := SourceKindFYI
	_, err = svc.UpdateSource(ctx, UpdateSourceInput{ID: work.ID, ExpectedRevision: work.Revision, Kind: &fyi})
	require.NoError(t, err)
	day = tuesday()
	require.Equal(t, 60, day.CountedBusyMinutes, "only Dentist still counts")
	require.Equal(t, 120, day.UncountedBusyMinutes)

	_, err = svc.UpdateSource(ctx, UpdateSourceInput{ID: work.ID, ExpectedRevision: work.Revision, Kind: &fyi})
	require.ErrorAs(t, err, new(ErrSourceRevisionConflict))
	_, err = svc.UpdateSource(ctx, UpdateSourceInput{ID: SourcePlannerTasks, Kind: &fyi})
	require.Error(t, err, "your own tasks always need you")
	_, err = svc.UpdateSource(ctx, UpdateSourceInput{ID: "calendar:conn:gone", Kind: &fyi})
	require.ErrorAs(t, err, new(ErrSourceNotFound))
}

func TestCalendarFeedJoinsOvernightSlicesAndShowsOwnerTitles(t *testing.T) {
	_, svc, ctx := viewsFixture(t)
	feed, err := svc.ListFeed(ctx, "2026-12-01", "2026-12-02")
	require.NoError(t, err)
	require.Equal(t, "UTC", feed.Timezone)
	byTitle := map[string]FeedItem{}
	for _, item := range feed.Items {
		_, seen := byTitle[item.Title]
		require.False(t, seen, "%s appears once", item.Title)
		byTitle[item.Title] = item
	}
	redEye := byTitle["Red-eye"]
	require.Equal(t, FeedImportedEvent, redEye.Kind)
	require.Equal(t, [4]any{"2026-12-01", 1380, "2026-12-02", 120}, [4]any{redEye.StartDate, redEye.StartMinute, redEye.EndDate, redEye.EndMinute})
	require.True(t, redEye.Counts)
	require.Equal(t, "Room 4", byTitle["Standup"].Location, "imported titles and places are the owner's (D1)")
	require.Equal(t, "https://calendar.google.com/calendar/event?eid=standup", byTitle["Standup"].OpenURL, "an imported event opens at its provider")
	require.Empty(t, byTitle["Kids pickup"].OpenURL, "no provider page, nowhere to open")
	require.False(t, byTitle["Kids pickup"].Counts)
	require.Equal(t, ConnectedCalendarSourceID("conn", "family"), byTitle["Kids pickup"].SourceID)
	dentist := byTitle["Dentist"]
	require.Equal(t, FeedNativeEvent, dentist.Kind)
	require.Equal(t, "12 Main St", dentist.Location)
	require.True(t, dentist.Counts)
	for i := 1; i < len(feed.Items); i++ {
		a, b := feed.Items[i-1], feed.Items[i]
		require.True(t, a.StartDate < b.StartDate || a.StartDate == b.StartDate && a.StartMinute <= b.StartMinute, "feed is in time order")
	}

	_, err = svc.ListFeed(ctx, "2026-12-02", "2026-12-01")
	require.ErrorAs(t, err, new(ErrInvalidAllocation))
}

func TestFeedShowsMissedBlocksAsNonCountingHistory(t *testing.T) {
	db, svc, ctx := viewsFixture(t)
	_, err := db.Exec(`INSERT INTO calendar_allocations(id,work_item_id,local_date,start_minutes,duration_minutes,state,created_at)
		VALUES('missed-1','work-1','2026-11-28',600,90,'missed','2026-11-27T12:00:00Z')`)
	require.NoError(t, err)
	feed, err := svc.ListFeed(ctx, "2026-11-28", "2026-11-28")
	require.NoError(t, err)
	var found *FeedItem
	for i := range feed.Items {
		if feed.Items[i].RefID == "missed-1" {
			found = &feed.Items[i]
		}
	}
	require.NotNil(t, found, "the missed block stays in the feed on its original day")
	require.Equal(t, "missed", found.Status)
	require.False(t, found.Counts, "a miss never takes the owner's time")
	require.Equal(t, [2]any{600, 690}, [2]any{found.StartMinute, found.EndMinute})
}

func TestSuggestSlotsRanksExplainsAndPlacesABatchWithoutOverlap(t *testing.T) {
	_, svc, ctx := viewsFixture(t)
	result, err := svc.SuggestSlots(ctx, SuggestSlotsInput{FromDate: "2026-12-01", Items: []SlotRequest{
		{WorkItemID: "work-1", DurationMinutes: 60, NotAfterDate: "2026-12-01"},
		{DurationMinutes: 60},
	}})
	require.NoError(t, err)
	require.Positive(t, result.BaseRevision)
	require.Len(t, result.Suggestions, 2)

	first := result.Suggestions[0]
	require.Empty(t, first.BlockedReason)
	require.Len(t, first.Slots, 3, "the limit; one slot per day with hours")
	best := first.Slots[0]
	require.True(t, best.Best)
	require.Equal(t, [2]any{"2026-12-01", 540}, [2]any{best.LocalDate, best.StartMinutes})
	require.Equal(t, []string{SlotEarliestFit, SlotStartOfHours, SlotSnugFit, SlotRoomyDay, SlotBeforeDue}, best.Reasons)
	require.Equal(t, "The earliest time that fits, first thing in your hours, fills the gap; leaves 4 h free.", best.Reason)
	require.Equal(t, []string{"2026-12-02", "2026-12-08"}, []string{first.Slots[1].LocalDate, first.Slots[2].LocalDate})
	require.False(t, first.Slots[1].Best)

	// The second item sees the first as taken and lands after Standup.
	second := result.Suggestions[1].Slots[0]
	require.Equal(t, [2]any{"2026-12-01", 660}, [2]any{second.LocalDate, second.StartMinutes})
	require.Contains(t, second.Reasons, SlotAfterBlock)
	require.Equal(t, "Standup", second.AnchorTitle)

	_, err = svc.SuggestSlots(ctx, SuggestSlotsInput{FromDate: "2026-11-01", Items: []SlotRequest{{DurationMinutes: 30}}})
	require.ErrorAs(t, err, new(ErrInvalidAllocation), "the past is not offered")
	_, err = svc.SuggestSlots(ctx, SuggestSlotsInput{Items: []SlotRequest{{}}})
	require.ErrorAs(t, err, new(ErrInvalidAllocation))

	// 450 minutes exceeds every day's 420 minutes of room (hours less the reserve).
	tooLong, err := svc.SuggestSlots(ctx, SuggestSlotsInput{FromDate: "2026-12-01", HorizonDays: 2, Items: []SlotRequest{{DurationMinutes: 450}}})
	require.NoError(t, err)
	require.Empty(t, tooLong.Suggestions[0].Slots)
	require.NotEmpty(t, tooLong.Suggestions[0].BlockedReason)
}

func TestRoutineEditEndAndDeleteAreRevisionedAndStaleProposals(t *testing.T) {
	_, svc, ctx := viewsFixture(t)
	routine, err := svc.CreateRoutine(ctx, CreateRoutineInput{Title: "Run", Kind: "fixed", Timezone: "UTC", StartDate: "2026-12-01", Weekdays: []int{2}, StartMinute: 420, DurationMinutes: 30})
	require.NoError(t, err)
	proposal, err := svc.Preview(ctx, PreviewInput{WorkItemID: "work-1", LocalDate: "2026-12-01", StartMinutes: 540, DurationMinutes: 30})
	require.NoError(t, err)
	require.Equal(t, [2]any{"feasible", 540}, [2]any{proposal.State, proposal.StartMinutes})

	// Moving the routine onto the proposed time stales the proposal.
	edited, err := svc.UpdateRoutine(ctx, UpdateRoutineInput{RoutineID: routine.ID, ExpectedRevision: routine.Revision, CreateRoutineInput: CreateRoutineInput{
		Title: "Long run", Kind: "fixed", Timezone: "UTC", StartDate: "2026-12-01", Weekdays: []int{2, 4}, StartMinute: 540, DurationMinutes: 45,
	}})
	require.NoError(t, err)
	require.Equal(t, "Long run", edited.Title)
	require.Equal(t, []int{2, 4}, edited.Weekdays)
	require.EqualValues(t, 2, edited.Revision)
	_, err = svc.ApplyProposal(ctx, ApplyProposalInput{ProposalID: proposal.ID, ExpectedRevision: proposal.BaseRevision, IdempotencyKey: "after-routine-edit"})
	require.ErrorAs(t, err, new(ErrStaleProposalConstraints))

	_, err = svc.UpdateRoutine(ctx, UpdateRoutineInput{RoutineID: routine.ID, ExpectedRevision: 1, CreateRoutineInput: CreateRoutineInput{
		Title: "Stale", Kind: "fixed", Timezone: "UTC", StartDate: "2026-12-01", Weekdays: []int{2}, StartMinute: 420, DurationMinutes: 30,
	}})
	require.ErrorAs(t, err, new(ErrRoutineRevisionConflict))
	_, err = svc.EndRoutine(ctx, routine.ID, edited.Revision, "2026-11-01")
	require.ErrorAs(t, err, new(ErrInvalidAllocation), "a routine cannot end before it starts")

	ended, err := svc.EndRoutine(ctx, routine.ID, edited.Revision, "2026-12-03")
	require.NoError(t, err)
	require.Equal(t, "2026-12-03", ended.EndDate)
	occurrences, err := svc.ListRoutineOccurrences(ctx, "2026-12-01", "2026-12-10")
	require.NoError(t, err)
	require.Len(t, occurrences, 2, "Tuesday and Thursday before the end date")

	require.NoError(t, svc.SkipRoutineOccurrence(ctx, routine.ID, "2026-12-01", ended.Revision))
	routines, err := svc.ListRoutines(ctx)
	require.NoError(t, err)
	beforeDelete := routines[0]

	undo, err := svc.DeleteRoutine(ctx, routine.ID, beforeDelete.Revision)
	require.NoError(t, err)
	require.NotEmpty(t, undo)
	routines, err = svc.ListRoutines(ctx)
	require.NoError(t, err)
	require.Empty(t, routines)
	_, err = svc.DeleteRoutine(ctx, routine.ID, beforeDelete.Revision+1)
	require.ErrorAs(t, err, new(ErrRoutineNotFound))

	restored, err := svc.UndoDeleteRoutine(ctx, undo)
	require.NoError(t, err)
	require.Equal(t, routine.ID, restored.ID, "the same routine comes back")
	require.Equal(t, beforeDelete.Revision+2, restored.Revision, "delete and restore each advance the lineage")
	require.Equal(t, "2026-12-03", restored.EndDate)
	occurrences, err = svc.ListRoutineOccurrences(ctx, "2026-12-01", "2026-12-10")
	require.NoError(t, err)
	require.Len(t, occurrences, 1, "the skipped Tuesday stays skipped")
	require.Equal(t, "2026-12-03", occurrences[0].LocalDate)

	_, err = svc.UndoDeleteRoutine(ctx, undo)
	require.ErrorAs(t, err, new(ErrRoutineUndoUnavailable), "an undo token works once")
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(ToConnectError(err)))
	_, err = svc.UndoDeleteRoutine(ctx, "never-issued")
	require.ErrorAs(t, err, new(ErrRoutineUndoNotFound))

	// Each delete issues its own token; the restored routine edits normally.
	second, err := svc.DeleteRoutine(ctx, routine.ID, restored.Revision)
	require.NoError(t, err)
	require.NotEqual(t, undo, second)
	restoredAgain, err := svc.UndoDeleteRoutine(ctx, second)
	require.NoError(t, err)
	_, err = svc.EndRoutine(ctx, routine.ID, restoredAgain.Revision, "2026-12-02")
	require.NoError(t, err)
}

// Every feed item carries its real source, and that source is a listed row,
// so the UI can colour and filter each kind of item on its own.
func TestFeedItemsCarryTheirOwnListedSource(t *testing.T) {
	db, svc, ctx := viewsFixture(t)
	_, err := svc.CreateRoutine(ctx, CreateRoutineInput{Title: "Run", Kind: "fixed", Timezone: "UTC", StartDate: "2026-12-01", Weekdays: []int{2}, StartMinute: 420, DurationMinutes: 30})
	require.NoError(t, err)
	_, err = svc.Create(ctx, CreateInput{WorkItemID: "work-1", LocalDate: "2026-12-01", StartMinutes: 780, DurationMinutes: 30, IdempotencyKey: "block"})
	require.NoError(t, err)
	apps := WithAppRegistry(func(context.Context) ([]AppSource, error) {
		return []AppSource{{ID: NutritionPlannerApp, Name: "Nooch meal prep", Work: true}}, nil
	})
	withApps := NewService(NewSQLiteRepository(db, schedule.NewFake(time.Date(2026, 11, 30, 8, 0, 0, 0, time.UTC))), apps)

	feed, err := withApps.ListFeed(ctx, "2026-12-01", "2026-12-01")
	require.NoError(t, err)
	sources, err := withApps.ListSources(ctx)
	require.NoError(t, err)
	listed := map[string]CalendarSource{}
	for _, source := range sources {
		listed[source.ID] = source
	}
	bySource := map[string]string{}
	for _, item := range feed.Items {
		require.Contains(t, listed, item.SourceID, "%s %q has a listed source", item.Kind, item.Title)
		bySource[item.Title] = item.SourceID
	}
	require.Equal(t, map[string]string{
		"Dentist":     SourcePlannerTasks,
		"Run":         SourcePlannerRoutines,
		"Draft":       SourcePlannerTasks,
		"Standup":     ConnectedCalendarSourceID("conn", "work"),
		"Kids pickup": ConnectedCalendarSourceID("conn", "family"),
		"Red-eye":     ConnectedCalendarSourceID("conn", "work"),
	}, bySource)
	tasks := listed[SourcePlannerTasks]
	require.Equal(t, "Your tasks & blocks", tasks.Name, "one Planner row holds everything planned in Planner")
	require.Equal(t, "tasks", tasks.ColorToken)
	require.NotContains(t, listed, "planner.events")
}
