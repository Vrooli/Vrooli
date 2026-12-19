package main

import (
	"encoding/json"
	"net/http"
	"slices"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/machineactivity"
	calv1 "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/calendar"
	calconnect "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/calendar/calendar_v1connect"
	wsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/workspace"
	wsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/workspace/workspace_v1connect"
	"google.golang.org/protobuf/proto"

	portabilityH "personal-planner/handlers/portability"
	sourceintakeH "personal-planner/handlers/sourceintake"
	"personal-planner/internal/portability"
	"personal-planner/internal/sourceintake"
)

// The calendar redesign's reads and writes on the production runtime:
// preferences, sources and their kinds, the feed, day capacity, slot
// suggestions and the routine lifecycle.
func TestCalendarViewsOnProductionWorkspace(t *testing.T) {
	key, config := workspaceJWTConfiguration(t)
	now := time.Now().UTC()
	token := workspaceJWT(t, key, "synthetic-calendar-views-owner", testAudience, now.Add(time.Hour))
	other := workspaceJWT(t, key, "synthetic-calendar-views-other", testAudience, now.Add(time.Hour))
	server, stop := openWorkspaceRuntime(t, t.TempDir(), config)
	t.Cleanup(stop)
	ctx := t.Context()
	calendar := calconnect.NewCalendarServiceClient(server.Client(), server.URL)
	workspace := wsconnect.NewWorkspaceServiceClient(server.Client(), server.URL)

	date := time.Date(2099, time.December, 8, 0, 0, 0, 0, time.UTC)
	localDate := date.Format(time.DateOnly)
	weekday := int32((int(date.Weekday())+6)%7 + 1) // ISO, Monday = 1 (D5)
	hours, err := workspace.ListAvailability(ctx, workspaceRequest(&wsv1.ListAvailabilityRequest{}, token))
	require.NoError(t, err)
	_, err = workspace.ReplaceAvailability(ctx, workspaceRequest(&wsv1.ReplaceAvailabilityRequest{
		ExpectedRevision: hours.Msg.Revision,
		Windows:          []*wsv1.AvailabilityWindow{{Weekday: weekday, StartMinute: 540, EndMinute: 1020, Timezone: "UTC"}},
	}, token))
	require.NoError(t, err)

	t.Run("preferences", func(t *testing.T) {
		got, err := workspace.GetPreferences(ctx, workspaceRequest(&wsv1.GetPreferencesRequest{}, token))
		require.NoError(t, err)
		prefs := got.Msg.Preferences
		require.EqualValues(t, 1, prefs.Revision)
		require.Equal(t, wsv1.CalendarLens_CALENDAR_LENS_EVERYTHING, prefs.Calendar.Lens)
		require.Equal(t, wsv1.SkyMode_SKY_MODE_AUTO, prefs.Appearance.SkyMode)
		require.Len(t, prefs.Calendar.SavedViews, 3)

		prefs.Calendar.Lens = wsv1.CalendarLens_CALENDAR_LENS_NEEDS_ME
		prefs.Calendar.HiddenSourceIds = []string{"app:portfolio"}
		prefs.Appearance.SkyMode = wsv1.SkyMode_SKY_MODE_NIGHT // outside the chosen section
		updated, err := workspace.UpdatePreferences(ctx, workspaceRequest(&wsv1.UpdatePreferencesRequest{
			Preferences: prefs, ExpectedRevision: 1, Sections: []string{"calendar"},
		}, token))
		require.NoError(t, err)
		require.EqualValues(t, 2, updated.Msg.Preferences.Revision)
		require.Equal(t, wsv1.CalendarLens_CALENDAR_LENS_NEEDS_ME, updated.Msg.Preferences.Calendar.Lens)
		require.Equal(t, wsv1.SkyMode_SKY_MODE_AUTO, updated.Msg.Preferences.Appearance.SkyMode)
		require.NotNil(t, updated.Msg.Preferences.UpdatedAt)

		_, err = workspace.UpdatePreferences(ctx, workspaceRequest(&wsv1.UpdatePreferencesRequest{Preferences: prefs, ExpectedRevision: 1}, token))
		require.Equal(t, connect.CodeAborted, connect.CodeOf(err))
		hidden := proto.Clone(updated.Msg.Preferences).(*wsv1.WorkspacePreferences)
		hidden.Calendar.HiddenSourceIds = []string{"planner.tasks"}
		_, err = workspace.UpdatePreferences(ctx, workspaceRequest(&wsv1.UpdatePreferencesRequest{Preferences: hidden, ExpectedRevision: 2}, token))
		require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
		unset := proto.Clone(updated.Msg.Preferences).(*wsv1.WorkspacePreferences)
		unset.Navigation.InboxTab = wsv1.InboxTab_INBOX_TAB_UNSPECIFIED
		_, err = workspace.UpdatePreferences(ctx, workspaceRequest(&wsv1.UpdatePreferencesRequest{Preferences: unset, ExpectedRevision: 2}, token))
		require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))

		separate, err := workspace.GetPreferences(ctx, workspaceRequest(&wsv1.GetPreferencesRequest{}, other))
		require.NoError(t, err)
		require.EqualValues(t, 1, separate.Msg.Preferences.Revision, "preferences belong to one workspace")
	})

	sources := func() map[string]*calv1.CalendarSource {
		t.Helper()
		listed, err := calendar.ListCalendarSources(ctx, workspaceRequest(&calv1.ListCalendarSourcesRequest{}, token))
		require.NoError(t, err)
		require.NotEmpty(t, listed.Msg.ColorTokens)
		out := map[string]*calv1.CalendarSource{}
		for _, source := range listed.Msg.Sources {
			out[source.Id] = source
		}
		return out
	}
	t.Run("sources come from Planner and the app registry", func(t *testing.T) {
		all := sources()
		require.True(t, all["planner.tasks"].Locked)
		require.Equal(t, calv1.CalendarSourceKind_CALENDAR_SOURCE_KIND_ME, all["planner.routines"].Kind)
		require.Equal(t, calv1.CalendarSourceGroup_CALENDAR_SOURCE_GROUP_APP, all["app:nutrition-planner"].Group)
		require.Equal(t, calv1.CalendarSourceGroup_CALENDAR_SOURCE_GROUP_MACHINE, all["machine:image-tools"].Group)
		require.Equal(t, calv1.CalendarSourceKind_CALENDAR_SOURCE_KIND_FYI, all["machine:storage-manager"].Kind)
		// Each registered capability decides its group: work makes an app
		// source, activity makes a machine source.
		for _, capability := range sourceintake.Capabilities() {
			if capability.ID == sourceintake.AgentWorkSource {
				continue
			}
			_, app := all["app:"+capability.ID]
			_, machine := all["machine:"+capability.ID]
			require.Equal(t, slices.Contains(capability.SupportedKinds, sourceintake.KindHumanWork), app, capability.ID)
			require.Equal(t, capability.Activity != nil, machine, capability.ID)
		}
		require.NotContains(t, all, "app:agent-work", "fixture sources are not calendars")
		portfolio := all["app:portfolio"]
		require.NotNil(t, portfolio, "Portfolio is listed before it has published a schedule")
		require.Equal(t, "portfolio", portfolio.ColorToken)
		require.Equal(t, calv1.CalendarSourceGroup_CALENDAR_SOURCE_GROUP_APP, portfolio.Group)
		require.Equal(t, "Content Desk", all["app:content-desk"].Name, "owner-facing names, not intake contract names")
	})

	// A native event with a place, and a routine that will be FYI.
	event, err := calendar.CreateEvent(ctx, workspaceRequest(&calv1.CreateEventRequest{IdempotencyKey: "dentist", Event: &calv1.CalendarEvent{
		Title: "Dentist", Location: "12 Main St", Timezone: "UTC", Availability: "busy",
		StartAt: date.Add(12 * time.Hour).Format(time.RFC3339), EndAt: date.Add(13 * time.Hour).Format(time.RFC3339),
	}}, token))
	require.NoError(t, err)
	require.Equal(t, "12 Main St", event.Msg.Event.Location)
	routine, err := calendar.CreateRoutine(ctx, workspaceRequest(&calv1.CreateRoutineRequest{
		Title: "Run", Kind: "fixed", Timezone: "UTC", StartDate: localDate, Weekdays: []int32{weekday}, StartMinute: 1020 - 30, DurationMinutes: 30,
	}, token))
	require.NoError(t, err)

	day := func() *calv1.DayCapacity {
		t.Helper()
		days, err := calendar.ListDayCapacity(ctx, workspaceRequest(&calv1.ListDayCapacityRequest{StartLocalDate: localDate, EndLocalDate: localDate}, token))
		require.NoError(t, err)
		require.Len(t, days.Msg.Days, 1)
		return days.Msg.Days[0]
	}
	t.Run("day capacity follows hours and source kind", func(t *testing.T) {
		counted := day()
		require.EqualValues(t, 480, counted.WholeDay.AvailabilityMinutes, "D2: the day is its hours")
		require.EqualValues(t, 90, counted.CountedBusyMinutes)
		require.Zero(t, counted.UncountedBusyMinutes)

		routines := sources()["planner.routines"]
		_, err := calendar.UpdateCalendarSource(ctx, workspaceRequest(&calv1.UpdateCalendarSourceRequest{
			Id: routines.Id, ExpectedRevision: routines.Revision, Kind: calv1.CalendarSourceKind_CALENDAR_SOURCE_KIND_FYI.Enum(),
		}, token))
		require.NoError(t, err)
		fyi := day()
		require.EqualValues(t, 60, fyi.CountedBusyMinutes, "a just-so-I-know source never counts (D4)")
		require.EqualValues(t, 30, fyi.UncountedBusyMinutes)
		require.Equal(t, []*calv1.MinuteInterval{{StartMinute: 540, EndMinute: 720}, {StartMinute: 780, EndMinute: 1020}}, fyi.FreeIntervals)

		_, err = calendar.UpdateCalendarSource(ctx, workspaceRequest(&calv1.UpdateCalendarSourceRequest{
			Id: routines.Id, ExpectedRevision: routines.Revision, Kind: calv1.CalendarSourceKind_CALENDAR_SOURCE_KIND_ME.Enum(),
		}, token))
		require.Equal(t, connect.CodeAborted, connect.CodeOf(err))
		_, err = calendar.UpdateCalendarSource(ctx, workspaceRequest(&calv1.UpdateCalendarSourceRequest{
			Id: "planner.tasks", Kind: calv1.CalendarSourceKind_CALENDAR_SOURCE_KIND_FYI.Enum(),
		}, token))
		require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
		_, err = calendar.UpdateCalendarSource(ctx, workspaceRequest(&calv1.UpdateCalendarSourceRequest{Id: "calendar:none:none", Muted: proto.Bool(true)}, token))
		require.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
	})

	t.Run("feed", func(t *testing.T) {
		feed, err := calendar.ListCalendarFeed(ctx, workspaceRequest(&calv1.ListCalendarFeedRequest{StartLocalDate: localDate, EndLocalDate: localDate}, token))
		require.NoError(t, err)
		require.Equal(t, "UTC", feed.Msg.Timezone)
		kinds := map[calv1.CalendarFeedItemKind]*calv1.CalendarFeedItem{}
		for _, item := range feed.Msg.Items {
			kinds[item.Kind] = item
		}
		native := kinds[calv1.CalendarFeedItemKind_CALENDAR_FEED_ITEM_KIND_NATIVE_EVENT]
		require.Equal(t, "Dentist", native.Title)
		require.Equal(t, "12 Main St", native.Location)
		require.True(t, native.Counts)
		run := kinds[calv1.CalendarFeedItemKind_CALENDAR_FEED_ITEM_KIND_ROUTINE]
		require.Equal(t, "Run", run.Title)
		require.False(t, run.Counts, "routines were set to just so I know")
		require.EqualValues(t, 990, run.StartMinute)
	})

	t.Run("suggest slots", func(t *testing.T) {
		suggested, err := calendar.SuggestSlots(ctx, workspaceRequest(&calv1.SuggestSlotsRequest{
			FromLocalDate: localDate, HorizonDays: 1, Items: []*calv1.SlotRequest{{DurationMinutes: 60}, {DurationMinutes: 60}},
		}, token))
		require.NoError(t, err)
		require.Positive(t, suggested.Msg.BaseRevision)
		first, second := suggested.Msg.Suggestions[0].Slots[0], suggested.Msg.Suggestions[1].Slots[0]
		require.True(t, first.Best)
		require.Equal(t, []int32{540, 600}, []int32{first.StartMinutes, second.StartMinutes}, "a batch never overlaps itself")
		require.Contains(t, first.Reasons, calv1.SlotReason_SLOT_REASON_START_OF_HOURS)
		require.NotEmpty(t, first.Reason)
		_, err = calendar.SuggestSlots(ctx, workspaceRequest(&calv1.SuggestSlotsRequest{Items: []*calv1.SlotRequest{{}}}, token))
		require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	})

	t.Run("routine lifecycle", func(t *testing.T) {
		edited, err := calendar.UpdateRoutine(ctx, workspaceRequest(&calv1.UpdateRoutineRequest{
			RoutineId: routine.Msg.Routine.Id, ExpectedRevision: routine.Msg.Routine.Revision,
			Title: "Long run", Kind: "fixed", Timezone: "UTC", StartDate: localDate, Weekdays: []int32{weekday}, StartMinute: 960, DurationMinutes: 60,
		}, token))
		require.NoError(t, err)
		require.Equal(t, "Long run", edited.Msg.Routine.Title)
		_, err = calendar.UpdateRoutine(ctx, workspaceRequest(&calv1.UpdateRoutineRequest{
			RoutineId: routine.Msg.Routine.Id, ExpectedRevision: routine.Msg.Routine.Revision,
			Title: "Stale", Kind: "fixed", Timezone: "UTC", StartDate: localDate, Weekdays: []int32{weekday}, StartMinute: 960, DurationMinutes: 60,
		}, token))
		require.Equal(t, connect.CodeAborted, connect.CodeOf(err))
		ended, err := calendar.EndRoutine(ctx, workspaceRequest(&calv1.EndRoutineRequest{
			RoutineId: routine.Msg.Routine.Id, ExpectedRevision: edited.Msg.Routine.Revision, LastDate: localDate,
		}, token))
		require.NoError(t, err)
		require.Equal(t, localDate, ended.Msg.Routine.EndDate)
		deleted, err := calendar.DeleteRoutine(ctx, workspaceRequest(&calv1.DeleteRoutineRequest{
			RoutineId: routine.Msg.Routine.Id, ExpectedRevision: ended.Msg.Routine.Revision,
		}, token))
		require.NoError(t, err)
		listed, err := calendar.ListRoutines(ctx, workspaceRequest(&calv1.ListRoutinesRequest{}, token))
		require.NoError(t, err)
		require.Empty(t, listed.Msg.Routines)

		undo := &calv1.UndoDeleteRoutineRequest{UndoToken: deleted.Msg.UndoToken}
		restored, err := calendar.UndoDeleteRoutine(ctx, workspaceRequest(undo, token))
		require.NoError(t, err)
		require.Equal(t, routine.Msg.Routine.Id, restored.Msg.Routine.Id)
		require.Equal(t, ended.Msg.Routine.Revision+2, restored.Msg.Routine.Revision)
		_, err = calendar.UndoDeleteRoutine(ctx, workspaceRequest(undo, token))
		require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err), "an undo token works once")
	})

	t.Run("machine activity joins the feed and never counts", func(t *testing.T) {
		today := now.Format(time.DateOnly)
		start := now.Add(-2 * time.Hour).Truncate(time.Second)
		end, observed := start.Add(25*time.Minute), now.Add(-time.Minute)
		backup := sourceintake.Delivery{CommandKey: "views-backup", Intent: sourceintake.Intent{SchemaVersion: 1,
			Source: sourceintake.Reference{AppID: sourceintake.StorageManagerSource, ObjectType: "storage_job", ObjectID: "nightly", SourceRevision: "r1", Sequence: 1},
			Title:  "Nightly backup", Kind: sourceintake.KindActivity, Attention: "none", ObservedAt: &observed,
			Activity: &machineactivity.Facts{Category: machineactivity.CategoryBackup, State: machineactivity.StateDone,
				PlannedStart: &start, ActualStart: &start, ActualEnd: &end}}}
		sourceCall(t, server, http.MethodPost, sourceintakeH.Root+"/intents", token, backup, http.StatusOK, nil)
		feed, err := calendar.ListCalendarFeed(ctx, workspaceRequest(&calv1.ListCalendarFeedRequest{
			StartLocalDate: now.AddDate(0, 0, -1).Format(time.DateOnly), EndLocalDate: today,
		}, token))
		require.NoError(t, err)
		i := slices.IndexFunc(feed.Msg.Items, func(item *calv1.CalendarFeedItem) bool {
			return item.Kind == calv1.CalendarFeedItemKind_CALENDAR_FEED_ITEM_KIND_ACTIVITY
		})
		require.GreaterOrEqual(t, i, 0)
		activity := feed.Msg.Items[i]
		require.Equal(t, "Nightly backup", activity.Title)
		require.Equal(t, "machine:storage-manager", activity.SourceId)
		require.False(t, activity.Counts)
		require.Equal(t, "done", activity.Status)
	})

	t.Run("preferences, source choices and places travel in a backup", func(t *testing.T) {
		resp, backup := portabilityRequest(t, server, http.MethodGet, portabilityH.ExportPath, token, nil, "")
		require.Equal(t, http.StatusOK, resp.StatusCode, string(backup))
		var bundle struct {
			Collections map[string][]map[string]any `json:"collections"`
		}
		require.NoError(t, json.Unmarshal(backup, &bundle))
		require.Len(t, bundle.Collections["workspace_preferences"], 1)
		require.Len(t, bundle.Collections["calendar_source_settings"], 1)
		require.Equal(t, "12 Main St", bundle.Collections["calendar_events"][0]["location"])

		restorer := workspaceJWT(t, key, "synthetic-calendar-views-restore", testAudience, now.Add(time.Hour))
		resp, previewBytes := portabilityRequest(t, server, http.MethodPost, portabilityH.PreviewPath, restorer, backup, "")
		require.Equal(t, http.StatusOK, resp.StatusCode, string(previewBytes))
		var preview portability.Preview
		require.NoError(t, json.Unmarshal(previewBytes, &preview))
		resp, body := portabilityRequest(t, server, http.MethodPost, portabilityH.RestorePath, restorer, backup, preview.Digest)
		require.Equal(t, http.StatusOK, resp.StatusCode, string(body))

		prefs, err := workspace.GetPreferences(ctx, workspaceRequest(&wsv1.GetPreferencesRequest{}, restorer))
		require.NoError(t, err)
		require.Equal(t, wsv1.CalendarLens_CALENDAR_LENS_NEEDS_ME, prefs.Msg.Preferences.Calendar.Lens)
		restoredSources, err := calendar.ListCalendarSources(ctx, workspaceRequest(&calv1.ListCalendarSourcesRequest{}, restorer))
		require.NoError(t, err)
		i := slices.IndexFunc(restoredSources.Msg.Sources, func(s *calv1.CalendarSource) bool { return s.Id == "planner.routines" })
		require.Equal(t, calv1.CalendarSourceKind_CALENDAR_SOURCE_KIND_FYI, restoredSources.Msg.Sources[i].Kind)
		restoredEvent, err := calendar.GetEvent(ctx, workspaceRequest(&calv1.GetEventRequest{EventId: event.Msg.Event.Id}, restorer))
		require.NoError(t, err)
		require.Equal(t, "12 Main St", restoredEvent.Msg.Event.Location)
	})

	t.Run("carry-forward is Connect only", func(t *testing.T) {
		response, _ := portabilityRequest(t, server, http.MethodPost, "/api/v1/calendar/carry-forward", token, []byte(`{}`), "")
		require.Contains(t, []int{http.StatusNotFound, http.StatusMethodNotAllowed}, response.StatusCode)
	})
}
