package control

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	internalflows "github.com/vrooli/vrooli/scenarios/device-control/api/internal/flows"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/operator"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/hostdesktop"
)

func localOperatorContext(t *testing.T) context.Context {
	t.Helper()
	var ctx context.Context
	handler := operator.Open(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		ctx = r.Context()
	}))
	req := httptest.NewRequest(http.MethodGet, "/api/v1/surfaces", nil)
	handler.ServeHTTP(httptest.NewRecorder(), req)
	require.NotNil(t, ctx)
	require.True(t, operator.Local(ctx))
	return ctx
}

func TestLocalDesktopLiveGraphRequiresNoAgentManagerApproval(t *testing.T) {
	svc, _ := testService(t)
	desktopAgentFixture(t, svc, nil)
	ctx := localOperatorContext(t)
	require.Nil(t, svc.CurrentDesktopAgent(ctx), "no Agent Manager turn is needed for the local operator")
	session, err := svc.CreateAgentSession(ctx, AgentSessionCreateInput{
		Owner: "operator", DeviceID: hostdesktop.ID, Goal: "Tap the center of the local desktop", Modalities: []string{"state"},
	})
	require.NoError(t, err)
	require.Equal(t, hostdesktop.ID, session.DeviceID)
	graph := map[string]any{
		"output": "verify",
		"nodes": []any{
			map[string]any{"id": "world", "type": LiveGraphObserverWorld},
			map[string]any{"id": "done", "type": LiveGraphPolicyRules, "inputs": []any{"world"}, "config": map[string]any{
				"rules": []any{map[string]any{"when": map[string]any{"field": "history_length", "op": "gte", "value": 1}, "plan": map[string]any{"goal_met": true}}},
			}},
			map[string]any{"id": "frame", "type": LiveGraphObserverFrame, "when": map[string]any{"input": "world", "field": "history_length", "op": "lt", "value": 1}},
			map[string]any{"id": "plan", "type": LiveGraphPolicyRules, "inputs": []any{"frame"}, "when": map[string]any{"input": "world", "field": "history_length", "op": "lt", "value": 1}, "config": map[string]any{
				"rules": []any{map[string]any{"when": map[string]any{"field": "width", "op": "gte", "value": 1}, "plan": map[string]any{"step_kind": "tap", "point": map[string]any{"x": 0.5, "y": 0.5}}}},
			}},
			map[string]any{"id": "choose", "type": LiveGraphSelectFirst, "inputs": []any{"done", "plan"}, "config": map[string]any{"predicate": map[string]any{"field": "confident", "op": "equals", "value": true}}},
			map[string]any{"id": "verify", "type": LiveGraphVerifierAction, "inputs": []any{"choose"}},
		},
	}
	started, err := svc.StartAgentSessionRun(ctx, "operator", session.ID, AgentSessionRunInput{
		ExpectedRevision: sessionRevision(t, svc, "operator", session.ID), SkillAvailable: true,
		ObservationPreference: internalflows.ObservationImageOnly, MaxIterations: 5,
		Graph: graph, ExpectScreenState: "on",
	})
	require.NoError(t, err)
	require.NotEmpty(t, started.ActiveRunID)
	require.Eventually(t, func() bool {
		current, getErr := svc.GetAgentSession("operator", session.ID)
		return getErr == nil && current.ActiveRunID == "" && len(current.Runs) == 1 && current.Runs[0].State != "running"
	}, 8*time.Second, 25*time.Millisecond)
	final, err := svc.GetAgentSession("operator", session.ID)
	require.NoError(t, err)
	require.Equal(t, "completed", final.Runs[0].State, final.Runs[0].Error)
	require.Equal(t, "passed", final.Runs[0].Disposition)
	require.True(t, final.Runs[0].GoalVerified)
	require.Equal(t, 1, final.Runs[0].ActionAttempts)
	require.Equal(t, 1, final.Runs[0].ActionCompletions)
	require.Empty(t, svc.ListLiveSessions(), "the local desktop control claim must be released after the run")
	if _, err := os.Stat("/usr/bin/xdotool"); err == nil {
		cmd := exec.CommandContext(ctx, "/usr/bin/xdotool", "getmouselocation", "--shell")
		cmd.Env = []string{"DISPLAY=" + os.Getenv("DISPLAY"), "XAUTHORITY=" + os.Getenv("XAUTHORITY"), "HOME=" + os.Getenv("HOME")}
		coords, err := cmd.Output()
		require.NoError(t, err)
		require.Contains(t, string(coords), "X=320\nY=240\n")
	}
}
