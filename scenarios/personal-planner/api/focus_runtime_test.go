package main

import (
	"os"
	"os/exec"
	"strconv"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	focusv1 "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/focus"
	focusconnect "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/focus/focus_v1connect"
	workv1 "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/work"
	workconnect "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/work/work_v1connect"
)

// [REQ:PLAN-P1-005]
func TestFocusCommandsOnProductionWorkspace(t *testing.T) {
	root := t.TempDir()
	key, config := workspaceJWTConfiguration(t)
	owner := workspaceJWT(t, key, "synthetic-focus-owner", testAudience, time.Now().Add(time.Hour))
	other := workspaceJWT(t, key, "synthetic-focus-other", testAudience, time.Now().Add(time.Hour))
	server, stop := openWorkspaceRuntime(t, root, config)
	t.Cleanup(stop)
	client := focusconnect.NewFocusServiceClient(server.Client(), server.URL)
	ctx := t.Context()
	workClient := workconnect.NewWorkServiceClient(server.Client(), server.URL)
	work, err := workClient.CreateWorkItem(ctx, workspaceRequest(&workv1.CreateWorkItemRequest{Title: "Night shift", RemainingMinutes: 180, IdempotencyKey: "work"}, owner))
	require.NoError(t, err)
	workID := work.Msg.WorkItem.Id
	runCLI := func(args ...string) string {
		t.Helper()
		cli := os.Getenv("PLANNER_PRIVATE_TEST_CLI")
		if cli == "" {
			return ""
		}
		command := exec.CommandContext(ctx, cli, append([]string{"--api-base", server.URL, "focus"}, args...)...)
		command.Env = []string{"PATH=" + os.Getenv("PATH"), "PERSONAL_PLANNER_CONFIG_DIR=" + t.TempDir(), "PERSONAL_PLANNER_API_TOKEN=" + owner}
		output, err := command.CombinedOutput()
		require.NoError(t, err, "%s", output)
		return string(output)
	}
	if text := runCLI("start", "--title", "Night shift", "--work-item-id", workID, "--mode", "pomodoro", "--work-seconds", "142", "--break-seconds", "300", "--cycle-count", "3", "--idempotency-key", "start"); text != "" {
		require.Contains(t, text, "work interval=142s")
	}
	start, err := client.StartFocus(ctx, workspaceRequest(&focusv1.StartFocusRequest{Title: "Night shift", WorkItemId: workID, Mode: "pomodoro", WorkSeconds: 142, BreakSeconds: 300, CycleCount: 3, IdempotencyKey: "start"}, owner))
	require.NoError(t, err)
	session := start.Msg.Session
	_, err = client.PauseFocus(ctx, workspaceRequest(&focusv1.TransitionFocusRequest{SessionId: session.Id, ExpectedRevision: session.Revision}, other))
	require.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
	paused, err := client.PauseFocus(ctx, workspaceRequest(&focusv1.TransitionFocusRequest{SessionId: session.Id, ExpectedRevision: session.Revision, PauseReason: "rest", IdempotencyKey: "pause"}, owner))
	require.NoError(t, err)
	require.Equal(t, "paused", paused.Msg.Session.State)
	resumed, err := client.ResumeFocus(ctx, workspaceRequest(&focusv1.TransitionFocusRequest{SessionId: session.Id, ExpectedRevision: paused.Msg.Session.Revision, IdempotencyKey: "resume"}, owner))
	require.NoError(t, err)
	if text := runCLI("start-break", session.Id, "--revision", strconv.FormatInt(resumed.Msg.Session.Revision, 10), "--idempotency-key", "break"); text != "" {
		require.Contains(t, text, "running/break")
	}
	breaking, err := client.StartBreak(ctx, workspaceRequest(&focusv1.TransitionFocusRequest{SessionId: session.Id, ExpectedRevision: resumed.Msg.Session.Revision, IdempotencyKey: "break"}, owner))
	require.NoError(t, err)
	require.Equal(t, "break", breaking.Msg.Session.Phase)

	stop()
	reopened, cleanup := openWorkspaceRuntime(t, root, config)
	t.Cleanup(cleanup)
	client = focusconnect.NewFocusServiceClient(reopened.Client(), reopened.URL)
	current, err := client.GetCurrentSession(ctx, workspaceRequest(&focusv1.GetCurrentSessionRequest{}, owner))
	require.NoError(t, err)
	currentSession := current.Msg.Session
	require.Equal(t, session.Id, currentSession.Id)
	require.Equal(t, "break", currentSession.Phase)
	require.EqualValues(t, 142, currentSession.WorkSeconds)
	require.EqualValues(t, 300, currentSession.BreakSeconds)
	require.EqualValues(t, 3, currentSession.CycleCount)
	require.EqualValues(t, 1, currentSession.CycleIndex)
	require.Zero(t, currentSession.ActiveStartedAtUnixSeconds)
	require.Positive(t, currentSession.ServerNowUnixSeconds)
	end, err := client.EndFocus(ctx, workspaceRequest(&focusv1.EndFocusRequest{SessionId: session.Id, ExpectedRevision: currentSession.Revision, IdempotencyKey: "end"}, owner))
	require.NoError(t, err)
	require.Equal(t, "ended", end.Msg.Session.State)
	workClient = workconnect.NewWorkServiceClient(reopened.Client(), reopened.URL)
	remaining, err := workClient.GetWorkItem(ctx, workspaceRequest(&workv1.GetWorkItemRequest{Id: workID}, owner))
	require.NoError(t, err)
	require.EqualValues(t, 180, remaining.Msg.WorkItem.RemainingMinutes)
}
