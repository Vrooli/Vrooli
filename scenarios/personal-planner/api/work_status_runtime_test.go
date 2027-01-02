package main

import (
	"net/http"
	"os"
	"os/exec"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	calendarv1 "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/calendar"
	calendarconnect "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/calendar/calendar_v1connect"
	focusv1 "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/focus"
	focusconnect "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/focus/focus_v1connect"
	workv1 "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/work"
	workconnect "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/work/work_v1connect"
)

func TestWorkStatusScopesPreserveUnknownOpenAndCompletedActualLinkage(t *testing.T) {
	root := t.TempDir()
	key, config := workspaceJWTConfiguration(t)
	owner := workspaceJWT(t, key, "synthetic-work-status-owner", testAudience, time.Now().Add(time.Hour))
	server, stop := openWorkspaceRuntime(t, root, config)
	t.Cleanup(stop)
	ctx := t.Context()
	work := workconnect.NewWorkServiceClient(server.Client(), server.URL)
	open, err := work.CreateWorkItem(ctx, workspaceRequest(&workv1.CreateWorkItemRequest{Title: "Needs estimate"}, owner))
	require.NoError(t, err)
	require.Equal(t, workv1.WorkItemStatus_WORK_ITEM_STATUS_OPEN, open.Msg.WorkItem.Status)
	done, err := work.CreateWorkItem(ctx, workspaceRequest(&workv1.CreateWorkItemRequest{Title: "Reported finished", RemainingMinutes: 45}, owner))
	require.NoError(t, err)
	doneID := done.Msg.WorkItem.Id
	date := "2026-12-07"
	calendar := calendarconnect.NewCalendarServiceClient(server.Client(), server.URL)
	accepted, err := calendar.CreateAllocation(ctx, workspaceRequest(&calendarv1.CreateAllocationRequest{
		WorkItemId: doneID, LocalDate: date, StartMinutes: 9 * 60, DurationMinutes: 30,
	}, owner))
	require.NoError(t, err)
	require.False(t, accepted.Msg.Allocation.WorkCompleted)
	complete, err := http.NewRequestWithContext(ctx, http.MethodPost, server.URL+"/api/v1/work/"+doneID+"/complete", nil)
	require.NoError(t, err)
	complete.Header.Set("Authorization", "Bearer "+owner)
	response, err := server.Client().Do(complete)
	require.NoError(t, err)
	require.NoError(t, response.Body.Close())
	require.Equal(t, http.StatusNoContent, response.StatusCode)
	stop()

	reopened, cleanup := openWorkspaceRuntime(t, root, config)
	t.Cleanup(cleanup)
	work = workconnect.NewWorkServiceClient(reopened.Client(), reopened.URL)
	active, err := work.ListWorkItems(ctx, workspaceRequest(&workv1.ListWorkItemsRequest{Scope: workv1.WorkItemListScope_WORK_ITEM_LIST_SCOPE_ACTIVE}, owner))
	require.NoError(t, err)
	require.Len(t, active.Msg.WorkItems, 1)
	require.Equal(t, open.Msg.WorkItem.Id, active.Msg.WorkItems[0].Id)
	require.Zero(t, active.Msg.WorkItems[0].RemainingMinutes)
	require.Equal(t, workv1.WorkItemStatus_WORK_ITEM_STATUS_OPEN, active.Msg.WorkItems[0].Status)
	history, err := work.ListWorkItems(ctx, workspaceRequest(&workv1.ListWorkItemsRequest{Scope: workv1.WorkItemListScope_WORK_ITEM_LIST_SCOPE_COMPLETED}, owner))
	require.NoError(t, err)
	require.Len(t, history.Msg.WorkItems, 1)
	require.Equal(t, doneID, history.Msg.WorkItems[0].Id)
	require.Equal(t, workv1.WorkItemStatus_WORK_ITEM_STATUS_COMPLETE, history.Msg.WorkItems[0].Status)
	mixed, err := work.ListWorkItems(ctx, workspaceRequest(&workv1.ListWorkItemsRequest{}, owner))
	require.NoError(t, err)
	require.Len(t, mixed.Msg.WorkItems, 2)
	calendar = calendarconnect.NewCalendarServiceClient(reopened.Client(), reopened.URL)
	today, err := calendar.ListTodayAllocations(ctx, workspaceRequest(&calendarv1.ListTodayAllocationsRequest{LocalDate: date}, owner))
	require.NoError(t, err)
	require.Len(t, today.Msg.Allocations, 1)
	require.Equal(t, accepted.Msg.Allocation.Id, today.Msg.Allocations[0].Id)
	require.True(t, today.Msg.Allocations[0].WorkCompleted)
	require.EqualValues(t, 30, today.Msg.TimedOccupancyMinutes)
	rangeView, err := calendar.ListAllocations(ctx, workspaceRequest(&calendarv1.ListAllocationsRequest{StartLocalDate: date, EndLocalDate: date}, owner))
	require.NoError(t, err)
	require.Len(t, rangeView.Msg.Allocations, 1)
	require.True(t, rangeView.Msg.Allocations[0].WorkCompleted)
	if cli := os.Getenv("PLANNER_PRIVATE_TEST_CLI"); cli != "" {
		command := exec.CommandContext(ctx, cli, "--api-base", reopened.URL, "work", "list", "--scope", "active")
		command.Env = []string{"PATH=" + os.Getenv("PATH"), "PERSONAL_PLANNER_CONFIG_DIR=" + t.TempDir(), "PERSONAL_PLANNER_API_TOKEN=" + owner}
		out, err := command.CombinedOutput()
		require.NoError(t, err, "%s", out)
		require.Contains(t, string(out), "Needs estimate")
		require.NotContains(t, string(out), "Reported finished")
	}

	focus := focusconnect.NewFocusServiceClient(reopened.Client(), reopened.URL)
	_, err = focus.StartFocus(ctx, workspaceRequest(&focusv1.StartFocusRequest{WorkItemId: doneID, Title: "Already finished"}, owner))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	actual, err := focus.RecordManualActual(ctx, workspaceRequest(&focusv1.RecordManualActualRequest{WorkItemId: doneID,
		Title: "Reported effort", LocalDate: time.Now().UTC().Format("2006-01-02"), ReportedMinutes: 40}, owner))
	require.NoError(t, err)
	require.Equal(t, doneID, actual.Msg.Actual.WorkItemId)
}
