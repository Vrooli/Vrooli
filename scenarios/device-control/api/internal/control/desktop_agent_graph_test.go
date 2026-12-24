package control

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	internalflows "github.com/vrooli/vrooli/scenarios/device-control/api/internal/flows"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/hostdesktop"
)

func TestDesktopAgentSessionFailsClosedWithoutLocalHelperOrApprovedTurn(t *testing.T) {
	svc, _ := testService(t)
	_, err := svc.CreateAgentSession(t.Context(), AgentSessionCreateInput{
		Owner: "operator", DeviceID: hostdesktop.ID, Goal: "Tap the center", Modalities: []string{"state"},
	})
	require.ErrorContains(t, err, "local signed desktop helper is unavailable")
}

func TestDesktopAgentLiveGraphRunsThroughApprovedSignedTurn(t *testing.T) {
	svc, _ := testService(t)
	ctx := t.Context()
	binding := DeviceTargetRunBinding{RunID: uuid.New(), TargetID: hostdesktop.ID, Owner: "workspace", GrantReceipt: "fixture", ExpiresAt: time.Now().Add(2 * time.Minute)}
	status := func(_ context.Context, request DeviceTargetRunBinding) (bool, error) {
		return request.RunID == binding.RunID && request.GrantReceipt == binding.GrantReceipt, nil
	}
	viewer, _ := desktopAgentFixture(t, svc, func(_ context.Context, run uuid.UUID) error {
		if run == binding.RunID {
			return nil
		}
		return ErrDesktopSharingDeclined
	})
	var authorized atomic.Int32
	svc.SetDesktopAgentAuthorizer(func(_ context.Context, got DeviceTargetRunBinding) error {
		authorized.Add(1)
		if got.RunID != binding.RunID || got.GrantReceipt != binding.GrantReceipt {
			return errors.New("wrong desktop grant")
		}
		return nil
	})
	candidate := binding
	candidate.ExpiresAt = time.Now().Add(time.Minute)
	pending, err := svc.RequestDesktopTurn(ctx, candidate)
	require.NoError(t, err)
	human, err := viewer.Claim(ctx, "")
	require.NoError(t, err)
	tab := uuid.NewString()
	live, leaveHuman, err := viewer.Subscribe(ctx, tab)
	require.NoError(t, err)
	_, err = live.observe(ctx)
	require.NoError(t, err)
	require.NoError(t, viewer.ShareDesktop(ctx, pending.ID, human.LeaseToken, human.ControlID, tab, status))
	leaveHuman()
	agent := svc.CurrentDesktopAgent(ctx)
	require.NotNil(t, agent)
	current, leave, err := viewer.Subscribe(ctx, tab)
	require.NoError(t, err)
	_, err = current.observe(ctx)
	require.NoError(t, err)
	watchCtx, stopWatch := context.WithCancel(ctx)
	watchDone := make(chan error, 1)
	go func() { watchDone <- current.Watch(watchCtx, func(strategy.Frame) {}) }()
	defer func() {
		stopWatch()
		select {
		case <-watchDone:
		case <-time.After(3 * time.Second):
			t.Error("desktop viewer watch did not stop")
		}
		leave()
	}()

	svc.SetDesktopAgentAuthorizer(func(context.Context, DeviceTargetRunBinding) error {
		return errors.New("another run owns this turn")
	})
	_, err = svc.CreateAgentSession(ctx, AgentSessionCreateInput{
		Owner: "operator", DeviceID: hostdesktop.ID, Goal: "Tap the center of the desktop", Modalities: []string{"state"},
	})
	require.ErrorContains(t, err, "not authorized for this caller")
	svc.SetDesktopAgentAuthorizer(func(_ context.Context, got DeviceTargetRunBinding) error {
		authorized.Add(1)
		if got.RunID != binding.RunID || got.GrantReceipt != binding.GrantReceipt {
			return errors.New("wrong desktop grant")
		}
		return nil
	})
	session, err := svc.CreateAgentSession(ctx, AgentSessionCreateInput{
		Owner: "operator", DeviceID: hostdesktop.ID, Goal: "Tap the center of the desktop", Modalities: []string{"state"},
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
	require.GreaterOrEqual(t, authorized.Load(), int32(1))
	if _, err := os.Stat("/usr/bin/xdotool"); err == nil {
		cmd := exec.CommandContext(ctx, "/usr/bin/xdotool", "getmouselocation", "--shell")
		cmd.Env = []string{"DISPLAY=" + os.Getenv("DISPLAY"), "XAUTHORITY=" + os.Getenv("XAUTHORITY"), "HOME=" + os.Getenv("HOME")}
		coords, err := cmd.Output()
		require.NoError(t, err)
		require.Contains(t, string(coords), "X=320\nY=240\n")
	}
}
