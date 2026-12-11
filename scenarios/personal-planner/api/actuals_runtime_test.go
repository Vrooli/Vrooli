package main

import (
	"errors"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	focusv1 "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/focus"
	focusconnect "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/focus/focus_v1connect"
	portabilityH "personal-planner/handlers/portability"
)

// [REQ:PLAN-P1-005]
func TestFocusActualRecoveryOnProductionWorkspace(t *testing.T) {
	root := t.TempDir()
	key, config := workspaceJWTConfiguration(t)
	owner := workspaceJWT(t, key, "synthetic-actual-owner", testAudience, time.Now().Add(time.Hour))
	other := workspaceJWT(t, key, "synthetic-actual-other", testAudience, time.Now().Add(time.Hour))
	server, stop := openWorkspaceRuntime(t, root, config)
	t.Cleanup(stop)
	client := focusconnect.NewFocusServiceClient(server.Client(), server.URL)
	ctx := t.Context()

	begin, err := client.StartFocus(ctx, workspaceRequest(&focusv1.StartFocusRequest{Title: "Unconfirmed work", Mode: "open", ReviewAfterSeconds: 1}, owner))
	require.NoError(t, err)
	// The real writer stores whole seconds. Wait two seconds to move
	// unambiguously beyond the deliberately short fixture threshold.
	select {
	case <-time.After(2 * time.Second):
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	started := begin.Msg.Session
	ended, err := client.EndFocus(ctx, workspaceRequest(&focusv1.EndFocusRequest{SessionId: started.Id, ExpectedRevision: started.Revision}, owner))
	require.NoError(t, err)
	session := ended.Msg.Session
	require.True(t, session.NeedsActualReview)
	pending, err := client.ListActuals(ctx, workspaceRequest(&focusv1.ListActualsRequest{}, owner))
	require.NoError(t, err)
	require.Len(t, pending.Msg.UnconfirmedSessions, 1)
	foreign, err := client.ListActuals(ctx, workspaceRequest(&focusv1.ListActualsRequest{}, other))
	require.NoError(t, err)
	require.Empty(t, foreign.Msg.UnconfirmedSessions)
	date := time.Unix(session.StartedAtUnixSeconds, 0).UTC().Format("2006-01-02")
	_, err = client.RecordManualActual(ctx, workspaceRequest(&focusv1.RecordManualActualRequest{
		Title: "Overlapping", LocalDate: date, ReportedMinutes: 1, IntervalStartUnixSeconds: session.StartedAtUnixSeconds, IntervalEndUnixSeconds: session.StartedAtUnixSeconds + 60,
	}, owner))
	var collision *connect.Error
	require.True(t, errors.As(err, &collision), "%v", err)
	require.Equal(t, connect.CodeFailedPrecondition, collision.Code())
	require.Len(t, collision.Details(), 1)
	detail, err := collision.Details()[0].Value()
	require.NoError(t, err)
	require.Equal(t, session.Id, detail.(*focusv1.FocusActualOverlap).Sessions[0].SessionId)

	correction := &focusv1.RecordManualActualRequest{LocalDate: date, ReportedMinutes: 1, SessionId: session.Id,
		ExpectedSessionRevision: session.Revision, OverlapResolution: "replace_session", Note: "Kept only the reported work", IdempotencyKey: "recover"}
	if cli := os.Getenv("PLANNER_PRIVATE_TEST_CLI"); cli != "" {
		cmd := exec.CommandContext(ctx, cli, "--api-base", server.URL, "focus", "record-actual", "--date", date, "--minutes", "1", "--session-id", session.Id,
			"--expected-session-revision", strconv.FormatInt(session.Revision, 10), "--overlap-resolution", "replace_session", "--note", correction.Note, "--idempotency-key", correction.IdempotencyKey)
		cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "PERSONAL_PLANNER_CONFIG_DIR=" + t.TempDir(), "PERSONAL_PLANNER_API_TOKEN=" + owner}
		out, err := cmd.CombinedOutput()
		require.NoError(t, err, "%s", out)
		require.Contains(t, string(out), "replace_session")
	}
	corrected, err := client.RecordManualActual(ctx, workspaceRequest(correction, owner))
	require.NoError(t, err)
	require.Equal(t, session.Id, corrected.Msg.Actual.SessionId)
	require.Zero(t, corrected.Msg.Actual.IntervalStartUnixSeconds)
	require.Zero(t, corrected.Msg.Actual.IntervalEndUnixSeconds)
	active, err := client.ListActuals(ctx, workspaceRequest(&focusv1.ListActualsRequest{}, owner))
	require.NoError(t, err)
	require.Empty(t, active.Msg.UnconfirmedSessions)
	require.Len(t, active.Msg.Actuals, 1)
	require.Equal(t, corrected.Msg.Actual.Id, active.Msg.Actuals[0].Id)

	resp, backup := portabilityRequest(t, server, http.MethodGet, portabilityH.ExportPath, owner, nil, "")
	require.Equal(t, http.StatusOK, resp.StatusCode, string(backup))
	require.Contains(t, string(backup), "replace_session")
	require.NotContains(t, string(backup), "focus_actual_command_receipts")
	resp, preview := portabilityRequest(t, server, http.MethodPost, portabilityH.PreviewPath, other, backup, "")
	require.Equal(t, http.StatusOK, resp.StatusCode, string(preview))
}
