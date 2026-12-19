package main

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	calv1 "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/calendar"
	calconnect "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/calendar/calendar_v1connect"
	workv1 "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/work"
	workconnect "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/work/work_v1connect"
	"google.golang.org/protobuf/proto"
)

// The v4 work verbs end to end through the private workspace: capture with
// a reservation, edit, estimate, steps, snooze, drop, complete and every undo.
func TestPrivateWorkspaceWorkCommands(t *testing.T) {
	key, config := workspaceJWTConfiguration(t)
	owner := workspaceJWT(t, key, "work-commands-owner", testAudience, time.Now().Add(time.Hour))
	other := workspaceJWT(t, key, "work-commands-other", testAudience, time.Now().Add(time.Hour))
	server, stop := openWorkspaceRuntime(t, t.TempDir(), config)
	t.Cleanup(stop)
	ctx := t.Context()
	tasks := workconnect.NewWorkServiceClient(server.Client(), server.URL)
	calendar := calconnect.NewCalendarServiceClient(server.Client(), server.URL)
	day := time.Now().UTC().AddDate(0, 0, 3).Format(time.DateOnly)
	later := time.Now().UTC().AddDate(0, 0, 5).Format(time.DateOnly)
	allocations := func(date string) []*calv1.Allocation {
		t.Helper()
		listed, err := calendar.ListAllocations(ctx, workspaceRequest(&calv1.ListAllocationsRequest{StartLocalDate: date, EndLocalDate: date}, owner))
		require.NoError(t, err)
		return listed.Msg.GetAllocations()
	}

	// Capture with a timed reservation, then undo removes both.
	timed, err := tasks.CaptureWork(ctx, workspaceRequest(&workv1.CaptureWorkRequest{
		Title: "Write the brief", RemainingMinutes: 45, Kind: workv1.WorkKind_WORK_KIND_DEEP, DueDate: later,
		Placement: &workv1.CapturePlacement{LocalDate: day, StartMinutes: proto.Int32(600)}, IdempotencyKey: "capture-timed",
	}, owner))
	require.NoError(t, err)
	require.Equal(t, int32(600), timed.Msg.GetReservation().GetStartMinutes())
	require.Equal(t, workv1.WorkTriageState_WORK_TRIAGE_STATE_PLANNED, timed.Msg.GetWorkItem().GetTriageState())
	require.Len(t, allocations(day), 1)
	_, err = tasks.UndoWorkCommand(ctx, workspaceRequest(&workv1.UndoWorkCommandRequest{UndoToken: timed.Msg.GetUndoToken()}, other))
	require.Error(t, err, "another workspace cannot use the token")
	_, err = tasks.UndoWorkCommand(ctx, workspaceRequest(&workv1.UndoWorkCommandRequest{UndoToken: timed.Msg.GetUndoToken()}, owner))
	require.NoError(t, err)
	require.Empty(t, allocations(day))
	_, err = tasks.GetWorkItem(ctx, workspaceRequest(&workv1.GetWorkItemRequest{Id: timed.Msg.GetWorkItem().GetId()}, owner))
	require.Equal(t, connect.CodeNotFound, connect.CodeOf(err))

	// A date-only capture holds the day without a start.
	dated, err := tasks.CaptureWork(ctx, workspaceRequest(&workv1.CaptureWorkRequest{
		Title: "Renew passport", RemainingMinutes: 30, Kind: workv1.WorkKind_WORK_KIND_ERRAND,
		Placement: &workv1.CapturePlacement{LocalDate: day}, IdempotencyKey: "capture-dated",
	}, owner))
	require.NoError(t, err)
	require.Nil(t, dated.Msg.GetReservation().StartMinutes)
	item := dated.Msg.GetWorkItem()
	require.Equal(t, day, item.GetLatestReservedDate())
	_, err = tasks.CaptureWork(ctx, workspaceRequest(&workv1.CaptureWorkRequest{
		Title: "Too big", RemainingMinutes: 1440, Placement: &workv1.CapturePlacement{LocalDate: day}, IdempotencyKey: "capture-full",
	}, owner))
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err), "%v", err)
	listed, err := tasks.ListWorkItems(ctx, workspaceRequest(&workv1.ListWorkItemsRequest{}, owner))
	require.NoError(t, err)
	require.Len(t, listed.Msg.GetWorkItems(), 1, "a refused reservation captures nothing")

	// Edit and estimate are revision checked and leave history.
	updated, err := tasks.UpdateWorkItem(ctx, workspaceRequest(&workv1.UpdateWorkItemRequest{Id: item.GetId(), ExpectedRevision: item.GetRevision(), Title: proto.String("Renew both passports")}, owner))
	require.NoError(t, err)
	_, err = tasks.UpdateWorkItem(ctx, workspaceRequest(&workv1.UpdateWorkItemRequest{Id: item.GetId(), ExpectedRevision: item.GetRevision(), Title: proto.String("Stale")}, owner))
	require.Equal(t, connect.CodeAborted, connect.CodeOf(err))
	estimated, err := tasks.SetWorkEstimate(ctx, workspaceRequest(&workv1.SetWorkEstimateRequest{Id: item.GetId(), RemainingMinutes: 50, Reason: "two forms", ExpectedRevision: updated.Msg.GetWorkItem().GetRevision()}, owner))
	require.NoError(t, err)
	require.Equal(t, int32(30), estimated.Msg.GetWorkItem().GetOriginalEstimateMinutes())
	steps, err := tasks.ReplaceWorkSteps(ctx, workspaceRequest(&workv1.ReplaceWorkStepsRequest{WorkItemId: item.GetId(), ExpectedRevision: estimated.Msg.GetWorkItem().GetRevision(),
		Steps: []*workv1.WorkStep{{Title: "Find photos"}, {Title: "Book appointment"}}}, owner))
	require.NoError(t, err)
	checked, err := tasks.SetWorkStepDone(ctx, workspaceRequest(&workv1.SetWorkStepDoneRequest{WorkItemId: item.GetId(), StepId: steps.Msg.GetSteps()[0].GetId(), Done: true}, owner))
	require.NoError(t, err)
	require.Equal(t, int32(1), checked.Msg.GetWorkItem().GetStepsDone())
	require.Equal(t, int32(2), checked.Msg.GetWorkItem().GetStepsTotal())

	// Snooze releases the held day and holds the later one; undo restores it.
	snoozed, err := tasks.SnoozeWork(ctx, workspaceRequest(&workv1.SnoozeWorkRequest{Id: item.GetId(), Target: &workv1.SnoozeWorkRequest_UntilDate{UntilDate: later}, Reason: "waiting on photos"}, owner))
	require.NoError(t, err)
	require.Empty(t, allocations(day))
	require.Len(t, snoozed.Msg.GetReservations(), 1)
	require.Equal(t, later, snoozed.Msg.GetReservations()[0].GetLocalDate())
	require.Equal(t, later, snoozed.Msg.GetWorkItem().GetLatestReservedDate())
	_, err = tasks.UndoWorkCommand(ctx, workspaceRequest(&workv1.UndoWorkCommandRequest{UndoToken: snoozed.Msg.GetUndoToken()}, owner))
	require.NoError(t, err)
	require.Len(t, allocations(day), 1)
	require.Empty(t, allocations(later))

	// Drop releases the reservation; undo brings back the work and its day.
	dropped, err := tasks.DropWork(ctx, workspaceRequest(&workv1.DropWorkRequest{Id: item.GetId()}, owner))
	require.NoError(t, err)
	require.Equal(t, workv1.WorkTriageState_WORK_TRIAGE_STATE_DROPPED, dropped.Msg.GetWorkItem().GetTriageState())
	require.Empty(t, dropped.Msg.GetWorkItem().GetLatestReservedDate(), "dropping releases the reservation")
	require.Empty(t, allocations(day))
	restored, err := tasks.UndoWorkCommand(ctx, workspaceRequest(&workv1.UndoWorkCommandRequest{UndoToken: dropped.Msg.GetUndoToken()}, owner))
	require.NoError(t, err)
	require.Equal(t, workv1.WorkItemStatus_WORK_ITEM_STATUS_OPEN, restored.Msg.GetWorkItem().GetStatus())
	require.Len(t, allocations(day), 1)

	// Complete, undo, complete again and reopen.
	completed, err := tasks.CompleteWork(ctx, workspaceRequest(&workv1.CompleteWorkRequest{Id: item.GetId()}, owner))
	require.NoError(t, err)
	require.NotNil(t, completed.Msg.GetWorkItem().GetCompletedAt())
	reopened, err := tasks.UndoWorkCommand(ctx, workspaceRequest(&workv1.UndoWorkCommandRequest{UndoToken: completed.Msg.GetUndoToken()}, owner))
	require.NoError(t, err)
	require.Equal(t, int32(50), reopened.Msg.GetWorkItem().GetRemainingMinutes())
	_, err = tasks.CompleteWork(ctx, workspaceRequest(&workv1.CompleteWorkRequest{Id: item.GetId()}, owner))
	require.NoError(t, err)
	again, err := tasks.ReopenWork(ctx, workspaceRequest(&workv1.ReopenWorkRequest{Id: item.GetId()}, owner))
	require.NoError(t, err)
	require.Nil(t, again.Msg.GetWorkItem().GetCompletedAt())

	history, err := tasks.ListWorkHistory(ctx, workspaceRequest(&workv1.ListWorkHistoryRequest{WorkItemId: item.GetId()}, owner))
	require.NoError(t, err)
	kinds := map[workv1.WorkHistoryKind]bool{}
	for _, entry := range history.Msg.GetEntries() {
		kinds[entry.GetKind()] = true
	}
	for _, want := range []workv1.WorkHistoryKind{
		workv1.WorkHistoryKind_WORK_HISTORY_KIND_CREATED, workv1.WorkHistoryKind_WORK_HISTORY_KIND_EDITED,
		workv1.WorkHistoryKind_WORK_HISTORY_KIND_ESTIMATE_CHANGED, workv1.WorkHistoryKind_WORK_HISTORY_KIND_DROPPED,
		workv1.WorkHistoryKind_WORK_HISTORY_KIND_RESTORED, workv1.WorkHistoryKind_WORK_HISTORY_KIND_COMPLETED,
		workv1.WorkHistoryKind_WORK_HISTORY_KIND_REOPENED,
	} {
		require.True(t, kinds[want], "history is missing %s", want)
	}
	_, err = tasks.ListWorkHistory(ctx, workspaceRequest(&workv1.ListWorkHistoryRequest{WorkItemId: item.GetId()}, other))
	require.Equal(t, connect.CodeNotFound, connect.CodeOf(err), "history is private to the workspace")
}

// The REST snooze, complete and estimate routes are thin aliases over the
// same commands and report the same refusals.
func TestPrivateWorkspaceWorkRESTAliases(t *testing.T) {
	key, config := workspaceJWTConfiguration(t)
	owner := workspaceJWT(t, key, "work-alias-owner", testAudience, time.Now().Add(time.Hour))
	server, stop := openWorkspaceRuntime(t, t.TempDir(), config)
	t.Cleanup(stop)
	tasks := workconnect.NewWorkServiceClient(server.Client(), server.URL)
	captured, err := tasks.CaptureWork(t.Context(), workspaceRequest(&workv1.CaptureWorkRequest{Title: "Alias task", RemainingMinutes: 20, IdempotencyKey: "alias"}, owner))
	require.NoError(t, err)
	id := captured.Msg.GetWorkItem().GetId()
	call := func(method, path, body string) (int, map[string]any) {
		t.Helper()
		request, err := http.NewRequestWithContext(t.Context(), method, server.URL+path, strings.NewReader(body))
		require.NoError(t, err)
		request.Header.Set("Authorization", "Bearer "+owner)
		request.Header.Set("Content-Type", "application/json")
		response, err := server.Client().Do(request)
		require.NoError(t, err)
		defer response.Body.Close()
		raw, err := io.ReadAll(response.Body)
		require.NoError(t, err)
		var decoded map[string]any
		_ = json.Unmarshal(raw, &decoded)
		return response.StatusCode, decoded
	}
	tomorrow := time.Now().UTC().AddDate(0, 0, 1).Format(time.DateOnly)
	status, _ := call(http.MethodPut, "/api/v1/work/"+id+"/estimate", `{"remaining_minutes":35,"reason":"more"}`)
	require.Equal(t, http.StatusNoContent, status)
	status, _ = call(http.MethodPost, "/api/v1/work/"+id+"/snooze", `{"until":"`+tomorrow+`","reason":"later"}`)
	require.Equal(t, http.StatusNoContent, status)
	status, _ = call(http.MethodPost, "/api/v1/work/"+id+"/snooze", `{"until":"2001-01-01"}`)
	require.Equal(t, http.StatusBadRequest, status)
	status, _ = call(http.MethodPost, "/api/v1/work/"+id+"/complete", ``)
	require.Equal(t, http.StatusNoContent, status)
	status, _ = call(http.MethodPut, "/api/v1/work/"+id+"/estimate", `{"remaining_minutes":10}`)
	require.Equal(t, http.StatusBadRequest, status, "finished work has no estimate to change")
	got, err := tasks.GetWorkItem(t.Context(), workspaceRequest(&workv1.GetWorkItemRequest{Id: id}, owner))
	require.NoError(t, err)
	require.Equal(t, workv1.WorkItemStatus_WORK_ITEM_STATUS_COMPLETE, got.Msg.GetWorkItem().GetStatus())
	require.Equal(t, int32(20), got.Msg.GetWorkItem().GetOriginalEstimateMinutes())
}
