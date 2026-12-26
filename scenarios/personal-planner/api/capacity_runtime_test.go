package main

import (
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	calv1 "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/calendar"
	calconnect "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/calendar/calendar_v1connect"
	workv1 "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/work"
	workconnect "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/work/work_v1connect"
	wsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/workspace"
	wsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/workspace/workspace_v1connect"
	"google.golang.org/protobuf/encoding/protojson"
)

// [REQ:PLAN-P0-004] F01/T03 reconciles capacity through the production Calendar route.
func TestF01CapacityOnProductionWorkspace(t *testing.T) {
	key, config := workspaceJWTConfiguration(t)
	token := workspaceJWT(t, key, "synthetic-f01-owner", testAudience, time.Now().Add(time.Hour))
	server, stop := openWorkspaceRuntime(t, t.TempDir(), config)
	t.Cleanup(stop)
	calendar := calconnect.NewCalendarServiceClient(server.Client(), server.URL)
	work := workconnect.NewWorkServiceClient(server.Client(), server.URL)
	workspace := wsconnect.NewWorkspaceServiceClient(server.Client(), server.URL)
	ctx := t.Context()

	date := time.Date(2099, time.December, 7, 0, 0, 0, 0, time.UTC)
	localDate := date.Format("2006-01-02")
	revision, err := workspace.ListAvailability(ctx, workspaceRequest(&wsv1.ListAvailabilityRequest{}, token))
	require.NoError(t, err)
	_, err = workspace.ReplaceAvailability(ctx, workspaceRequest(&wsv1.ReplaceAvailabilityRequest{
		ExpectedRevision: revision.Msg.Revision,
		Windows: []*wsv1.AvailabilityWindow{{
			Weekday: int32((int(date.Weekday())+6)%7 + 1), StartMinute: 540, EndMinute: 1020, Timezone: "UTC",
		}},
		Exceptions: []*wsv1.AvailabilityException{{
			Date: localDate, StartMinute: 720, EndMinute: 780, Kind: "protected", Reason: "Lunch",
		}},
	}, token))
	require.NoError(t, err)
	at := func(minutes int) string { return date.Add(time.Duration(minutes) * time.Minute).Format(time.RFC3339) }
	busy := func(title string, start, end int) *calv1.CalendarEvent {
		t.Helper()
		event, err := calendar.CreateEvent(ctx, workspaceRequest(&calv1.CreateEventRequest{IdempotencyKey: title, Event: &calv1.CalendarEvent{
			Title: title, Timezone: "UTC", Availability: "busy", StartAt: at(start), EndAt: at(end),
		}}, token))
		require.NoError(t, err)
		return event.Msg.Event
	}
	busy("Meeting A", 600, 660)
	busy("Meeting B", 630, 690)
	transition := busy("Transition before lunch", 690, 705)
	busy("Transition after lunch", 780, 795)
	allocate := func(title string, start, minutes int32, dated bool) {
		t.Helper()
		item, err := work.CreateWorkItem(ctx, workspaceRequest(&workv1.CreateWorkItemRequest{Title: title, RemainingMinutes: minutes, IdempotencyKey: title}, token))
		require.NoError(t, err)
		_, err = calendar.CreateAllocation(ctx, workspaceRequest(&calv1.CreateAllocationRequest{
			WorkItemId: item.Msg.WorkItem.Id, LocalDate: localDate, StartMinutes: start, DurationMinutes: minutes, Dated: dated, IdempotencyKey: title,
		}, token))
		require.NoError(t, err)
	}
	allocate("Timed work", 810, 120, false)
	allocate("Date-assigned work", 0, 90, true)

	read := func(label string) *calv1.CapacityTotals {
		t.Helper()
		day, err := calendar.ListTodayAllocations(ctx, workspaceRequest(&calv1.ListTodayAllocationsRequest{LocalDate: localDate}, token))
		require.NoError(t, err)
		require.Nil(t, day.Msg.RemainingToday)
		require.Len(t, day.Msg.Allocations, 2)
		require.NotNil(t, day.Msg.WholeDay)
		body, err := (protojson.MarshalOptions{EmitUnpopulated: true}).Marshal(day.Msg.WholeDay)
		require.NoError(t, err)
		t.Logf("%s %s", label, body)
		return day.Msg.WholeDay
	}
	whole := read("F01")
	if cli := os.Getenv("PLANNER_PRIVATE_TEST_CLI"); cli != "" {
		cmd := exec.CommandContext(ctx, cli, "--api-base", server.URL, "calendar", "today", "--date", localDate)
		cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "PERSONAL_PLANNER_CONFIG_DIR=" + t.TempDir(), "PERSONAL_PLANNER_API_TOKEN=" + token}
		report, err := cmd.CombinedOutput()
		require.NoError(t, err, "%s", report)
		require.Contains(t, string(report), "10:00–11:00 · Meeting A")
		require.Contains(t, string(report), "12:00–13:00 · Protected time")
		require.Contains(t, string(report), "210 min occupied · 30 min safe spare")

		cmd = exec.CommandContext(ctx, cli, "--api-base", server.URL, "calendar", "today", "--date", localDate)
		cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "PERSONAL_PLANNER_CONFIG_DIR=" + t.TempDir()}
		report, err = cmd.CombinedOutput()
		require.Error(t, err)
		require.NotContains(t, string(report), "Meeting A")
	}
	require.EqualValues(t, 480, whole.AvailabilityMinutes)
	require.EqualValues(t, 60, whole.ProtectedMinutes)
	require.EqualValues(t, 120, whole.FixedBusyMinutes)
	require.EqualValues(t, 300, whole.PotentialCapacityMinutes)
	require.EqualValues(t, 60, whole.ReserveMinutes)
	require.EqualValues(t, 240, whole.AllocatableBudgetMinutes)
	require.EqualValues(t, 120, whole.TimedOccupancyMinutes)
	require.EqualValues(t, 90, whole.DatedDemandMinutes)
	require.EqualValues(t, 210, whole.PlannedOccupancyMinutes)
	require.EqualValues(t, 30, whole.SafeSpareMinutes)
	require.EqualValues(t, 90, whole.UnallocatedRoomMinutes)

	// The same transition now overlaps Meeting B and deducts no additional minutes.
	transition.StartAt, transition.EndAt = at(675), at(690)
	_, err = calendar.UpdateEvent(ctx, workspaceRequest(&calv1.UpdateEventRequest{Event: transition, ExpectedRevision: transition.Revision}, token))
	require.NoError(t, err)
	overlap := read("F01 overlap")
	require.EqualValues(t, 105, overlap.FixedBusyMinutes)
	require.EqualValues(t, 315, overlap.PotentialCapacityMinutes)
	require.EqualValues(t, 255, overlap.AllocatableBudgetMinutes)
	require.EqualValues(t, 45, overlap.SafeSpareMinutes)
	require.EqualValues(t, 105, overlap.UnallocatedRoomMinutes)

	// D2: capacity follows the day's hours. The profile reports the longest
	// day, and a capacity sent by an older client changes nothing.
	profile, err := workspace.GetProfile(ctx, workspaceRequest(&wsv1.GetProfileRequest{}, token))
	require.NoError(t, err)
	require.EqualValues(t, 480, profile.Msg.Profile.DailyCapacityMinutes)
	_, err = workspace.UpdateProfile(ctx, workspaceRequest(&wsv1.UpdateProfileRequest{
		Timezone: profile.Msg.Profile.Timezone, WeekStart: profile.Msg.Profile.WeekStart, DailyCapacityMinutes: 280,
		ReserveMinutes: profile.Msg.Profile.ReserveMinutes, FocusSessionMinutes: profile.Msg.Profile.FocusSessionMinutes,
		ExpectedRevision: profile.Msg.Profile.Revision,
	}, token))
	require.NoError(t, err)
	unchanged := read("F01 after a legacy capacity write")
	require.EqualValues(t, 315, unchanged.PotentialCapacityMinutes)
	require.EqualValues(t, 255, unchanged.AllocatableBudgetMinutes)
	require.EqualValues(t, 45, unchanged.SafeSpareMinutes)
}
