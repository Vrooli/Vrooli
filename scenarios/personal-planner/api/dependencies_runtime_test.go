package main

import (
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	calv1 "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/calendar"
	calconnect "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/calendar/calendar_v1connect"
	forecastv1 "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/forecasts"
	forecastconnect "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/forecasts/forecasts_v1connect"
	workv1 "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/work"
	workconnect "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/work/work_v1connect"
)

func TestPrerequisiteCommandsOnProductionWorkspace(t *testing.T) {
	key, config := workspaceJWTConfiguration(t)
	owner := workspaceJWT(t, key, "synthetic-dependency-owner", testAudience, time.Now().Add(time.Hour))
	other := workspaceJWT(t, key, "synthetic-dependency-other", testAudience, time.Now().Add(time.Hour))
	root := t.TempDir()
	server, stop := openWorkspaceRuntime(t, root, config)
	t.Cleanup(stop)
	ctx := t.Context()
	work := workconnect.NewWorkServiceClient(server.Client(), server.URL)
	first, err := work.CreateWorkItem(ctx, workspaceRequest(&workv1.CreateWorkItemRequest{Title: "Draft", RemainingMinutes: 45}, owner))
	require.NoError(t, err)
	second, err := work.CreateWorkItem(ctx, workspaceRequest(&workv1.CreateWorkItemRequest{Title: "Review", RemainingMinutes: 30}, owner))
	require.NoError(t, err)
	firstID, secondID := first.Msg.WorkItem.Id, second.Msg.WorkItem.Id
	edit := &workv1.SetWorkPrerequisitesRequest{WorkItemId: secondID, ExpectedRevision: 1, IdempotencyKey: "link-review",
		Prerequisites: []*workv1.WorkPrerequisite{{Prerequisite: &workv1.WorkPrerequisite_WorkItemId{WorkItemId: firstID}, LagMinutes: 60}},
	}
	if cli := os.Getenv("PLANNER_PRIVATE_TEST_CLI"); cli != "" {
		payload, err := json.Marshal([]map[string]any{{"workItemId": firstID, "lagMinutes": 60}})
		require.NoError(t, err)
		cmd := exec.CommandContext(ctx, cli, "--api-base", server.URL, "work", "set-prerequisites", secondID, "--revision", "1", "--idempotency-key", "link-review", "--prerequisites-json", string(payload))
		cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "PERSONAL_PLANNER_CONFIG_DIR=" + t.TempDir(), "PERSONAL_PLANNER_API_TOKEN=" + owner}
		out, err := cmd.CombinedOutput()
		require.NoError(t, err, "%s", out)
		require.Contains(t, string(out), "revision 2")
	}
	saved, err := work.SetWorkPrerequisites(ctx, workspaceRequest(edit, owner))
	require.NoError(t, err)
	require.EqualValues(t, 2, saved.Msg.Revision)
	require.Equal(t, "pending", saved.Msg.Prerequisites[0].State)
	_, err = work.GetWorkPrerequisites(ctx, workspaceRequest(&workv1.GetWorkPrerequisitesRequest{WorkItemId: secondID}, other))
	require.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
	_, err = work.SetWorkPrerequisites(ctx, workspaceRequest(&workv1.SetWorkPrerequisitesRequest{WorkItemId: firstID, ExpectedRevision: 1, IdempotencyKey: "cycle",
		Prerequisites: []*workv1.WorkPrerequisite{{Prerequisite: &workv1.WorkPrerequisite_WorkItemId{WorkItemId: secondID}}},
	}, owner))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	require.ErrorContains(t, err, "cycle")
	_, err = work.SetWorkPrerequisites(ctx, workspaceRequest(&workv1.SetWorkPrerequisitesRequest{WorkItemId: firstID, ExpectedRevision: 1, IdempotencyKey: "external",
		Prerequisites: []*workv1.WorkPrerequisite{{Prerequisite: &workv1.WorkPrerequisite_PassiveWait{PassiveWait: &workv1.PassivePrerequisite{Label: "Answer"}}}},
	}, owner))
	require.NoError(t, err)

	stop()
	reopened, cleanup := openWorkspaceRuntime(t, root, config)
	t.Cleanup(cleanup)
	cal := calconnect.NewCalendarServiceClient(reopened.Client(), reopened.URL)
	date := time.Now().UTC().AddDate(0, 0, 1).Format("2006-01-02")
	placement, err := cal.PreviewAllocation(ctx, workspaceRequest(&calv1.PreviewAllocationRequest{WorkItemId: firstID, LocalDate: date, StartMinutes: 540, DurationMinutes: 45}, owner))
	require.NoError(t, err)
	require.Equal(t, "blocked", placement.Msg.Proposal.State)
	forecast := forecastconnect.NewForecastsServiceClient(reopened.Client(), reopened.URL)
	view, err := forecast.GetForecast(ctx, workspaceRequest(&forecastv1.GetForecastRequest{LocalDate: date, Timezone: "UTC", HorizonDays: 4}, owner))
	require.NoError(t, err)
	require.Equal(t, "blocked_unknown_release", view.Msg.Forecast.ResultState)
	require.EqualValues(t, 2, view.Msg.Forecast.BlockedWorkCount)
	require.EqualValues(t, 75, view.Msg.Forecast.KnownWorkMinutes)
	require.Empty(t, view.Msg.Forecast.CentralFinish)
}

// [REQ:PLAN-P0-004]
func TestMixedPrerequisitesOnProductionWorkspace(t *testing.T) {
	key, config := workspaceJWTConfiguration(t)
	now := time.Now().UTC()
	owner := workspaceJWT(t, key, "mixed-release-fixture-owner", testAudience, now.Add(time.Hour))
	server, stop := openWorkspaceRuntime(t, t.TempDir(), config)
	t.Cleanup(stop)
	ctx := t.Context()
	work := workconnect.NewWorkServiceClient(server.Client(), server.URL)
	cal := calconnect.NewCalendarServiceClient(server.Client(), server.URL)
	forecasts := forecastconnect.NewForecastsServiceClient(server.Client(), server.URL)
	monday := now.AddDate(0, 0, 1)
	for monday.Weekday() != time.Monday {
		monday = monday.AddDate(0, 0, 1)
	}
	date := monday.Format(time.DateOnly)
	at := func(hour int) time.Time {
		return time.Date(monday.Year(), monday.Month(), monday.Day(), hour, 0, 0, 0, time.UTC)
	}
	createWork := func(title string, minutes int32) string {
		t.Helper()
		result, err := work.CreateWorkItem(ctx, workspaceRequest(&workv1.CreateWorkItemRequest{
			Title: title, RemainingMinutes: minutes,
		}, owner))
		require.NoError(t, err)
		return result.Msg.WorkItem.Id
	}
	edge := func(id string) *workv1.WorkPrerequisite {
		return &workv1.WorkPrerequisite{Prerequisite: &workv1.WorkPrerequisite_WorkItemId{WorkItemId: id}}
	}
	wait := func(label, earliest, latest string) *workv1.WorkPrerequisite {
		return &workv1.WorkPrerequisite{Prerequisite: &workv1.WorkPrerequisite_PassiveWait{PassiveWait: &workv1.PassivePrerequisite{
			Label: label, ReleaseEarliest: earliest, ReleaseLatest: latest,
		}}}
	}
	edit := func(id, command string, revision int64, edges ...*workv1.WorkPrerequisite) *workv1.WorkPrerequisitesView {
		t.Helper()
		result, err := work.SetWorkPrerequisites(ctx, workspaceRequest(&workv1.SetWorkPrerequisitesRequest{
			WorkItemId: id, ExpectedRevision: revision, IdempotencyKey: command, Prerequisites: edges,
		}, owner))
		require.NoError(t, err)
		return result.Msg
	}
	preview := func(id string, minutes int32) *calv1.PlacementProposal {
		t.Helper()
		result, err := cal.PreviewAllocation(ctx, workspaceRequest(&calv1.PreviewAllocationRequest{
			WorkItemId: id, LocalDate: date, StartMinutes: 540, DurationMinutes: minutes,
		}, owner))
		require.NoError(t, err)
		return result.Msg.Proposal
	}
	forecast := func(id string) *forecastv1.Forecast {
		t.Helper()
		result, err := forecasts.GetForecast(ctx, workspaceRequest(&forecastv1.GetForecastRequest{
			LocalDate: date, Timezone: "UTC", HorizonDays: 4,
		}, owner))
		require.NoError(t, err, id)
		return result.Msg.Forecast
	}

	draft := createWork("Fixture draft", 40)
	report := createWork("Fixture report", 60)
	rangedWait := wait("Automated build", at(9).Format(time.RFC3339), at(11).Format(time.RFC3339))
	first := edit(report, "unknown-answer", 1, edge(draft), wait("External answer", "", ""), rangedWait)
	require.Equal(t, "pending", first.Prerequisites[0].State)
	require.Equal(t, "unknown", first.Prerequisites[1].State)
	require.Equal(t, at(11).Format(time.RFC3339), first.Prerequisites[2].ReleasedAt)
	require.Equal(t, "blocked", preview(report, 60).State)
	blocked := forecast("unknown answer")
	require.Equal(t, "blocked_unknown_release", blocked.ResultState)
	require.EqualValues(t, 100, blocked.KnownWorkMinutes)
	require.Empty(t, blocked.CentralFinish)
	require.Empty(t, blocked.CautiousFinish)

	restCall(t, server, http.MethodPost, "/api/v1/work/"+draft+"/complete", owner, nil, http.StatusNoContent, nil)
	require.Equal(t, "blocked", preview(report, 60).State, "completing native work does not supply an external answer")
	_, err := cal.CreateAllocation(ctx, workspaceRequest(&calv1.CreateAllocationRequest{
		WorkItemId: report, LocalDate: date, StartMinutes: 720, DurationMinutes: 60, IdempotencyKey: "bypass-unknown-answer",
	}, owner))
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	require.ErrorContains(t, err, "External answer")
	edit(report, "answer-observed", first.Revision, edge(draft), wait("External answer", at(10).Format(time.RFC3339), ""), rangedWait)
	released := preview(report, 60)
	require.Equal(t, "feasible", released.State)
	require.EqualValues(t, 660, released.StartMinutes)
	native := forecast("both native boundaries satisfied")
	require.EqualValues(t, 60, native.KnownWorkMinutes)
	require.NotEmpty(t, native.CentralFinish)
	require.EqualValues(t, blocked.AvailableMinutes, native.AvailableMinutes, "two-hour machine wait consumes no personal capacity")
}
