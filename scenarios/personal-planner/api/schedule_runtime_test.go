package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strconv"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	calv1 "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/calendar"
	calconnect "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/calendar/calendar_v1connect"
	forecastv1 "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/forecasts"
	forecastconnect "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/forecasts/forecasts_v1connect"
	workv1 "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/work"
	workconnect "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/work/work_v1connect"
	wsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/workspace"
	wsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/workspace/workspace_v1connect"
	"google.golang.org/protobuf/proto"

	sourceintakeH "personal-planner/handlers/sourceintake"
	"personal-planner/internal/sourceintake"
)

// [REQ:PLAN-P0-003] F02/T04 preserves accepted split state across production workspace restart.
func TestAcceptedScheduleCommandsOnProductionWorkspace(t *testing.T) {
	root := t.TempDir()
	key, config := workspaceJWTConfiguration(t)
	owner := workspaceJWT(t, key, "synthetic-schedule-owner", testAudience, time.Now().Add(time.Hour))
	other := workspaceJWT(t, key, "synthetic-schedule-other", testAudience, time.Now().Add(time.Hour))
	server, stop := openWorkspaceRuntime(t, root, config)
	t.Cleanup(stop)
	calendar := calconnect.NewCalendarServiceClient(server.Client(), server.URL)
	work := workconnect.NewWorkServiceClient(server.Client(), server.URL)
	ctx := t.Context()
	date := time.Now().UTC().AddDate(0, 0, 1).Format("2006-01-02")
	workEveryDay(t, server, owner)
	item, err := work.CreateWorkItem(ctx, workspaceRequest(&workv1.CreateWorkItemRequest{Title: "Practice report", RemainingMinutes: 90, IdempotencyKey: "work"}, owner))
	require.NoError(t, err)
	workID := item.Msg.WorkItem.Id
	runCLI := func(args ...string) {
		t.Helper()
		cli := os.Getenv("PLANNER_PRIVATE_TEST_CLI")
		if cli == "" {
			return
		}
		command := exec.CommandContext(ctx, cli, append([]string{"--api-base", server.URL, "calendar"}, args...)...)
		command.Env = []string{"PATH=" + os.Getenv("PATH"), "PERSONAL_PLANNER_CONFIG_DIR=" + t.TempDir(), "PERSONAL_PLANNER_API_TOKEN=" + owner}
		output, err := command.CombinedOutput()
		require.NoError(t, err, "%s", output)
		require.Contains(t, string(output), "Practice report")
	}
	runCLI("assign-day", "--work-item-id", workID, "--date", date, "--duration-minutes", "90", "--idempotency-key", "assign")
	assigned, err := calendar.CreateAllocation(ctx, workspaceRequest(&calv1.CreateAllocationRequest{WorkItemId: workID, LocalDate: date, DurationMinutes: 90, Dated: true, IdempotencyKey: "assign"}, owner))
	require.NoError(t, err)
	allocationID := assigned.Msg.Allocation.Id
	split := &calv1.ChangeAllocationRequest{
		AllocationId: allocationID, ExpectedRevision: assigned.Msg.Allocation.Revision, IdempotencyKey: "split",
		Change: &calv1.ChangeAllocationRequest_Split{Split: &calv1.SplitAllocation{LocalDate: date, StartMinutes: 600, DurationMinutes: 30, SetupMinutes: 5}},
	}
	_, err = calendar.ChangeAllocation(ctx, workspaceRequest(split, other))
	require.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
	runCLI("change-allocation", "--allocation-id", allocationID, "--revision", strconv.FormatInt(split.ExpectedRevision, 10), "--idempotency-key", "split", "--split-json", `{"localDate":`+strconv.Quote(date)+`,"startMinutes":600,"durationMinutes":30,"setupMinutes":5}`)
	changed, err := calendar.ChangeAllocation(ctx, workspaceRequest(split, owner))
	require.NoError(t, err)
	require.Len(t, changed.Msg.Allocations, 2)
	require.Equal(t, allocationID, changed.Msg.Allocations[1].ParentAllocationId)

	stop()
	reopened, cleanup := openWorkspaceRuntime(t, root, config)
	t.Cleanup(cleanup)
	calendar = calconnect.NewCalendarServiceClient(reopened.Client(), reopened.URL)
	day, err := calendar.ListTodayAllocations(ctx, workspaceRequest(&calv1.ListTodayAllocationsRequest{LocalDate: date}, owner))
	require.NoError(t, err)
	require.Len(t, day.Msg.Allocations, 2)
	require.EqualValues(t, 90, day.Msg.PlannedMinutes)
	require.EqualValues(t, 60, day.Msg.DatedDemandMinutes)
	require.EqualValues(t, 35, day.Msg.TimedOccupancyMinutes)
	require.Equal(t, allocationID, day.Msg.Allocations[0].Id)
	require.Equal(t, allocationID, day.Msg.Allocations[1].ParentAllocationId)
	replayed, err := calendar.ChangeAllocation(ctx, workspaceRequest(split, owner))
	require.NoError(t, err)
	require.Equal(t, changed.Msg.Allocations[1].Id, replayed.Msg.Allocations[1].Id)

	forecast := forecastconnect.NewForecastsServiceClient(reopened.Client(), reopened.URL)
	draft, err := forecast.PreviewWhatIf(ctx, workspaceRequest(&forecastv1.PreviewWhatIfRequest{
		LocalDate: date, Timezone: "UTC", HorizonDays: 1, Change: &forecastv1.PreviewWhatIfRequest_AddWork{
			AddWork: &forecastv1.WhatIfAddWork{EffortMinutes: 30},
		},
	}, owner))
	require.NoError(t, err)
	require.EqualValues(t, 90, draft.Msg.Baseline.CoveredWorkMinutes)
	require.EqualValues(t, 0, draft.Msg.Baseline.UnassignedWorkMinutes)
	require.EqualValues(t, 30, draft.Msg.Scenario.UnassignedWorkMinutes)
	require.Empty(t, draft.Msg.Scenario.SnapshotId)
	require.Len(t, draft.Msg.WorkImpacts, 1)
	require.Empty(t, draft.Msg.WorkImpacts[0].WorkItemId)
	require.EqualValues(t, 30, draft.Msg.WorkImpacts[0].ScenarioRemainingMinutes)
	if cli := os.Getenv("PLANNER_PRIVATE_TEST_CLI"); cli != "" {
		command := exec.CommandContext(ctx, cli, "--api-base", reopened.URL, "forecasts", "compare", "--local-date", date, "--timezone", "UTC", "--horizon-days", "1", "--add-work-json", `{"effortMinutes":30}`)
		command.Env = []string{"PATH=" + os.Getenv("PATH"), "PERSONAL_PLANNER_CONFIG_DIR=" + t.TempDir(), "PERSONAL_PLANNER_API_TOKEN=" + owner}
		output, err := command.CombinedOutput()
		require.NoError(t, err, "%s", output)
		require.Contains(t, string(output), "Hypothetical forecast")
		require.Contains(t, string(output), "Hypothetical work")
	}
	history, err := forecast.ListForecastSnapshots(ctx, workspaceRequest(&forecastv1.ListForecastSnapshotsRequest{}, owner))
	require.NoError(t, err)
	require.Empty(t, history.Msg.Snapshots)

}

// [REQ:PLAN-P0-004] T07 preserves fixed, protected, source-owned, and locked reservations in every preview mode.
// [REQ:PLAN-P0-007] Lock and unlock use the revisioned Calendar allocation command.
func TestSignedScheduleConstraintsAcrossProposalModes(t *testing.T) {
	key, config := workspaceJWTConfiguration(t)
	now := time.Now().UTC()
	owner := workspaceJWT(t, key, "schedule-constraint-matrix-owner", testAudience, now.Add(time.Hour))
	server, stop := openWorkspaceRuntime(t, t.TempDir(), config)
	t.Cleanup(stop)
	ctx := t.Context()
	calendar := calconnect.NewCalendarServiceClient(server.Client(), server.URL)
	work := workconnect.NewWorkServiceClient(server.Client(), server.URL)
	workspace := wsconnect.NewWorkspaceServiceClient(server.Client(), server.URL)
	tomorrow := now.AddDate(0, 0, 1)
	date := tomorrow.Format(time.DateOnly)
	at := func(hour, minute int) time.Time {
		return time.Date(tomorrow.Year(), tomorrow.Month(), tomorrow.Day(), hour, minute, 0, 0, time.UTC)
	}
	getAvailability, err := workspace.ListAvailability(ctx, workspaceRequest(&wsv1.ListAvailabilityRequest{}, owner))
	require.NoError(t, err)
	_, err = workspace.ReplaceAvailability(ctx, workspaceRequest(&wsv1.ReplaceAvailabilityRequest{
		ExpectedRevision: getAvailability.Msg.Revision,
		Windows:          []*wsv1.AvailabilityWindow{{Weekday: int32((int(tomorrow.Weekday())+6)%7 + 1), StartMinute: 540, EndMinute: 1020, Timezone: "UTC"}},
		Exceptions:       []*wsv1.AvailabilityException{{Date: date, StartMinute: 600, EndMinute: 660, Kind: "protected", Reason: "Synthetic protected work"}},
	}, owner))
	require.NoError(t, err)
	_, err = calendar.CreateEvent(ctx, workspaceRequest(&calv1.CreateEventRequest{IdempotencyKey: "fixed", Event: &calv1.CalendarEvent{
		Title: "Synthetic fixed appointment", Timezone: "UTC", Availability: "busy",
		StartAt: at(9, 0).Format(time.RFC3339), EndAt: at(10, 0).Format(time.RFC3339),
	}}, owner))
	require.NoError(t, err)
	newWork := func(title string, minutes int32) string {
		t.Helper()
		item, err := work.CreateWorkItem(ctx, workspaceRequest(&workv1.CreateWorkItemRequest{Title: title, RemainingMinutes: minutes}, owner))
		require.NoError(t, err)
		return item.Msg.WorkItem.Id
	}
	reserved := newWork("Keep the synthetic reservation", 60)
	initial, err := calendar.PreviewAllocation(ctx, workspaceRequest(&calv1.PreviewAllocationRequest{WorkItemId: reserved, LocalDate: date, StartMinutes: 660, DurationMinutes: 60}, owner))
	require.NoError(t, err)
	require.Equal(t, "feasible", initial.Msg.Proposal.State)
	accepted, err := calendar.ApplyAllocationProposal(ctx, workspaceRequest(&calv1.ApplyAllocationProposalRequest{
		ProposalId: initial.Msg.Proposal.Id, ExpectedRevision: initial.Msg.Proposal.BaseRevision, IdempotencyKey: "initial-accept",
	}, owner))
	require.NoError(t, err)
	a := accepted.Msg.Allocation
	require.EqualValues(t, 660, a.StartMinutes)
	lock := &calv1.ChangeAllocationRequest{AllocationId: a.Id, ExpectedRevision: a.Revision, IdempotencyKey: "lock",
		Change: &calv1.ChangeAllocationRequest_SetLock{SetLock: &calv1.SetAllocationLock{Locked: true}}}
	locked, err := calendar.ChangeAllocation(ctx, workspaceRequest(lock, owner))
	require.NoError(t, err)
	require.True(t, locked.Msg.Allocations[0].Locked)
	require.EqualValues(t, a.Revision+1, locked.Msg.Allocations[0].Revision)
	lockReplay, err := calendar.ChangeAllocation(ctx, workspaceRequest(lock, owner))
	require.NoError(t, err)
	require.Equal(t, locked.Msg.Allocations[0].Revision, lockReplay.Msg.Allocations[0].Revision)
	lockedRevision := locked.Msg.Allocations[0].Revision
	move := &calv1.ChangeAllocationRequest{AllocationId: a.Id, ExpectedRevision: lockedRevision, IdempotencyKey: "locked-move",
		Change: &calv1.ChangeAllocationRequest_Move{Move: &calv1.MoveAllocation{LocalDate: date, StartMinutes: 840}}}
	_, err = calendar.ChangeAllocation(ctx, workspaceRequest(move, owner))
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	_, err = calendar.ChangeAllocation(ctx, workspaceRequest(&calv1.ChangeAllocationRequest{AllocationId: a.Id, ExpectedRevision: lockedRevision, IdempotencyKey: "locked-cancel",
		Change: &calv1.ChangeAllocationRequest_Cancel{Cancel: &calv1.CancelAllocation{}}}, owner))
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	_, err = calendar.CarryForwardAllocation(ctx, workspaceRequest(&calv1.CarryForwardAllocationRequest{
		AllocationId: a.Id, TargetLocalDate: tomorrow.AddDate(0, 0, 1).Format(time.DateOnly), StartMinutes: proto.Int32(840),
	}, owner))
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	undo, err := calendar.UndoProposal(ctx, workspaceRequest(&calv1.UndoProposalRequest{ProposalId: initial.Msg.Proposal.Id, IdempotencyKey: "locked-undo"}, owner))
	require.NoError(t, err)
	require.Empty(t, undo.Msg.GetAllocations())
	require.True(t, undo.Msg.GetReversePreview()[0].GetLocked())

	minutes := 25
	sourceRoot := sourceintakeH.Root + "/intents"
	delivery := sourceintake.Delivery{CommandKey: "matrix-source", Intent: sourceintake.Intent{
		SchemaVersion: 1, Source: sourceintake.Reference{AppID: sourceintake.AgentWorkSource, ObjectType: "run_review", ObjectID: "constraint-matrix", SourceRevision: "fixture-one", Sequence: 1},
		Title: "Authoritative source review", Kind: "human_work", Attention: "exclusive",
		Effort:      &sourceintake.Effort{Basis: "source", Remaining: sourceintake.Remaining{Central: &minutes}},
		Timing:      &sourceintake.Timing{Zone: "UTC", PreferredDate: date, EligibleWindows: []sourceintake.Window{{Start: at(12, 0), End: at(12, 25)}}},
		Constraints: &sourceintake.Constraints{Version: "fixture-one", ValidatedAt: now, ValidUntil: now.Add(48 * time.Hour), AllowedActions: []string{"reserve_review"}},
	}}
	var source sourceintake.Entry
	sourceCall(t, server, http.MethodPost, sourceRoot, owner, delivery, http.StatusOK, &source)
	path := sourceRoot + "/" + source.ID
	var review sourceintake.Preview
	sourceCall(t, server, http.MethodPost, path+"/preview", owner, sourceintake.Placement{Date: date, Start: 721}, http.StatusBadRequest, nil)
	placement := sourceintake.Placement{Date: date, Start: 720}
	sourceCall(t, server, http.MethodPost, path+"/preview", owner, placement, http.StatusOK, &review)
	sourceCall(t, server, http.MethodPost, path+"/apply", owner, sourceintake.Apply{Placement: placement, CommandKey: "apply-source", Digest: review.Digest}, http.StatusOK, &source)
	require.Equal(t, "scheduled", source.State)

	candidate := newWork("Place this around all constraints", 30)
	one, err := calendar.PreviewAllocation(ctx, workspaceRequest(&calv1.PreviewAllocationRequest{WorkItemId: candidate, LocalDate: date, StartMinutes: 540, DurationMinutes: 30}, owner))
	require.NoError(t, err)
	require.Equal(t, "feasible", one.Msg.Proposal.State)
	require.GreaterOrEqual(t, one.Msg.Proposal.StartMinutes, int32(745))
	batchRequest := &calv1.PreviewScheduleRequest{LocalDate: date, StartMinutes: 540, WorkItemIds: []string{candidate},
		WorkPolicies: []*calv1.ScheduleWorkPolicy{{WorkItemId: candidate, MinimumChunkMinutes: 15, SetupMinutes: 5}}}
	batch, err := calendar.PreviewSchedule(ctx, workspaceRequest(batchRequest, owner))
	require.NoError(t, err)
	require.Equal(t, "feasible", batch.Msg.Proposal.State)
	require.GreaterOrEqual(t, batch.Msg.Proposal.Placements[0].StartMinutes, int32(745))
	jobStart, err := calendar.StartSchedulePreview(ctx, workspaceRequest(&calv1.StartSchedulePreviewRequest{
		RequestKey: uuid.NewString(), LocalDate: date, StartMinutes: 540, WorkItemIds: []string{candidate}, WorkPolicies: batchRequest.WorkPolicies,
	}, owner))
	require.NoError(t, err)
	var job *calv1.SchedulePreviewJob
	for deadline := time.Now().Add(8 * time.Second); time.Now().Before(deadline); time.Sleep(25 * time.Millisecond) {
		result, err := calendar.GetSchedulePreviewJob(ctx, workspaceRequest(&calv1.GetSchedulePreviewJobRequest{JobId: jobStart.Msg.Job.Id}, owner))
		require.NoError(t, err)
		job = result.Msg.Job
		if job.State == "ready" || job.State == "failed" {
			break
		}
	}
	require.Equal(t, "ready", job.GetState())
	require.EqualValues(t, batch.Msg.Proposal.Placements[0].StartMinutes, job.Proposal.Placements[0].StartMinutes)
	acceptedDay, err := calendar.ListTodayAllocations(ctx, workspaceRequest(&calv1.ListTodayAllocationsRequest{LocalDate: date}, owner))
	require.NoError(t, err)
	require.Len(t, acceptedDay.Msg.Allocations, 2)
	require.Equal(t, a.Id, acceptedDay.Msg.Allocations[0].Id)
	require.True(t, acceptedDay.Msg.Allocations[0].Locked)
	require.Equal(t, source.AllocationID, acceptedDay.Msg.Allocations[1].Id)
	_, err = calendar.PreviewSchedule(ctx, workspaceRequest(&calv1.PreviewScheduleRequest{LocalDate: date, StartMinutes: 540, WorkItemIds: []string{acceptedDay.Msg.Allocations[1].WorkItemId}}, owner))
	require.Equal(t, connect.CodeNotFound, connect.CodeOf(err), "native planner may not shift source work")
	_, err = calendar.ApplyScheduleProposal(ctx, workspaceRequest(&calv1.ApplyScheduleProposalRequest{
		ProposalId: batch.Msg.Proposal.Id, ExpectedRevision: batch.Msg.Proposal.BaseRevision, IdempotencyKey: "document-valid-preview",
		SelectedWorkItemIds: []string{reserved},
	}, owner))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err), "a lock is not a change that a native proposal may select")

	if cli := os.Getenv("PLANNER_PRIVATE_TEST_CLI"); cli != "" {
		command := exec.CommandContext(ctx, cli, "--api-base", server.URL, "calendar", "change-allocation", "--allocation-id", a.Id,
			"--revision", strconv.FormatInt(lockedRevision, 10), "--idempotency-key", "unlock", "--lock-json", `{"locked":false}`)
		command.Env = []string{"PATH=" + os.Getenv("PATH"), "PERSONAL_PLANNER_CONFIG_DIR=" + t.TempDir(), "PERSONAL_PLANNER_API_TOKEN=" + owner}
		output, err := command.CombinedOutput()
		require.NoError(t, err, "%s", output)
	}
	unlock := &calv1.ChangeAllocationRequest{AllocationId: a.Id, ExpectedRevision: lockedRevision, IdempotencyKey: "unlock",
		Change: &calv1.ChangeAllocationRequest_SetLock{SetLock: &calv1.SetAllocationLock{Locked: false}}}
	unlocked, err := calendar.ChangeAllocation(ctx, workspaceRequest(unlock, owner))
	require.NoError(t, err)
	require.False(t, unlocked.Msg.Allocations[0].Locked)
	_, err = calendar.ApplyScheduleProposal(ctx, workspaceRequest(&calv1.ApplyScheduleProposalRequest{
		ProposalId: batch.Msg.Proposal.Id, ExpectedRevision: batch.Msg.Proposal.BaseRevision, IdempotencyKey: "batch-after-lock-edit",
	}, owner))
	require.Equal(t, connect.CodeAborted, connect.CodeOf(err), "lock changes invalidate an older proposal before apply")
	move.ExpectedRevision, move.IdempotencyKey = unlocked.Msg.Allocations[0].Revision, "explicit-move-after-unlock"
	_, err = calendar.ChangeAllocation(ctx, workspaceRequest(move, owner))
	require.NoError(t, err)
	t.Logf("single=%d, interactive=%d, async=%d; fixed/protected/locked/source blocked 09:00–12:25; lock denied mutation and direct undo until owner unlocked", one.Msg.Proposal.StartMinutes, batch.Msg.Proposal.Placements[0].StartMinutes, job.Proposal.Placements[0].StartMinutes)
}

// workEveryDay saves 09:00-18:00 on all seven days. Runtime tests that place
// work "tomorrow" use it so they do not depend on today's weekday: a new
// workspace's default week has weekends off.
func workEveryDay(t *testing.T, server *httptest.Server, token string) {
	t.Helper()
	workspace := wsconnect.NewWorkspaceServiceClient(server.Client(), server.URL)
	current, err := workspace.ListAvailability(t.Context(), workspaceRequest(&wsv1.ListAvailabilityRequest{}, token))
	require.NoError(t, err)
	windows := make([]*wsv1.AvailabilityWindow, 0, 7)
	for weekday := int32(1); weekday <= 7; weekday++ {
		windows = append(windows, &wsv1.AvailabilityWindow{Weekday: weekday, StartMinute: 540, EndMinute: 1080, Timezone: "UTC"})
	}
	_, err = workspace.ReplaceAvailability(t.Context(), workspaceRequest(&wsv1.ReplaceAvailabilityRequest{ExpectedRevision: current.Msg.Revision, Windows: windows}, token))
	require.NoError(t, err)
}
