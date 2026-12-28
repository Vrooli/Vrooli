package control

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	devicedomain "github.com/vrooli/vrooli/scenarios/device-control/api/internal/devices"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/fakes"
	strategyregistry "github.com/vrooli/vrooli/scenarios/device-control/api/strategy/registry"
	"github.com/vrooli/vrooli/scenarios/device-control/flowbundle"
)

type remoteHookBatchDispatch struct {
	t           *testing.T
	svc         *Service
	sessionID   string
	steerAtStep int
	steered     bool
	calls       int
	args        [][]string
	artifacts   *stubArtifacts
}

func (d *remoteHookBatchDispatch) Dispatch(ctx context.Context, job FleetJob) (FleetRun, error) {
	d.t.Helper()
	d.calls++
	d.args = append(d.args, append([]string(nil), job.Args...))
	encoded := hookFlagValue(job.Args, "--encoded-flow")
	hookURL := hookFlagValue(job.Args, "--step-hook-url")
	hookToken := hookFlagValue(job.Args, "--step-hook-token")
	raw, err := base64.RawURLEncoding.DecodeString(encoded)
	require.NoError(d.t, err)
	var flow Flow
	require.NoError(d.t, json.Unmarshal(raw, &flow))
	chapters := make([]Chapter, 0, len(flow.Steps))
	for index, step := range flow.Steps {
		if d.steerAtStep == index && !d.steered {
			d.steered = true
			_, err := d.svc.SteerAgentSession("operator", d.sessionID, AgentSessionSteerInput{Instruction: "change course"})
			require.NoError(d.t, err)
		}
		if hookURL == "" || hookToken == "" {
			chapters = append(chapters, Chapter{ID: step.ID, Title: step.Kind, Disposition: "passed", Message: "completed"})
			continue
		}
		decision, stepErr := d.svc.AgentSessionBatchStep(ctx, d.sessionID, hookToken, RemoteBatchStepRequest{StepID: step.ID, Kind: step.Kind})
		require.NoError(d.t, stepErr)
		if decision.Halt {
			chapters = append(chapters, Chapter{ID: step.ID, Title: step.Kind, Disposition: decision.Disposition, Message: decision.Message})
			break
		}
		chapters = append(chapters, Chapter{ID: step.ID, Title: step.Kind, Disposition: "passed", Message: "completed"})
	}
	result := RunResult{
		RunID: "node-run-1", Disposition: "passed",
		Binding:  RunBinding{DeviceID: "node-device", Transport: "remote", LeaseID: "node-lease"},
		Chapters: chapters, Resolutions: []Resolution{},
	}
	if len(chapters) > 0 && chapters[len(chapters)-1].Disposition != "passed" {
		result.Disposition = "stopped"
	}
	encodedResult, err := json.Marshal(result)
	require.NoError(d.t, err)
	var bundle bytes.Buffer
	require.NoError(d.t, flowbundle.WriteFiles(&bundle, encodedResult, nil))
	d.artifacts.art = FleetArtifact{RunID: "run-1", Name: "flow-bundle.tar.gz", MediaType: "application/gzip", Data: bundle.Bytes()}
	return FleetRun{ID: "run-1", NodeID: job.NodeID, ExitCode: 0, ArtifactRefs: []string{"bridge://run/run-1/flow-bundle.tar.gz"}}, nil
}

func remoteTestWaitActions(count int, settleMS float64) []AgentSessionAction {
	actions := make([]AgentSessionAction, 0, count)
	for range count {
		actions = append(actions, AgentSessionAction{Kind: "wait", Arguments: map[string]any{"settle_ms": settleMS}})
	}
	return actions
}

func hookFlagValue(args []string, flag string) string {
	for index := 0; index+1 < len(args); index++ {
		if args[index] == flag {
			return args[index+1]
		}
	}
	return ""
}

func remoteHookSessionService(t *testing.T) (*Service, *remoteHookBatchDispatch) {
	t.Helper()
	fixture := fakes.New("remote-hook-fixture", strategy.StatusAvailable, strategy.CapInput)
	svc, err := NewWithDB(strategyregistry.New(fixture), nil, evidenceRoots(t))
	require.NoError(t, err)
	svc.devices.UpsertIdentity(devicedomain.Record{
		ID: "remote-phone", Kind: "phone", HostNodeID: "mac-mini", Serial: "serial-1",
		StrategyID: fixture.ID(), Transport: "usb", Status: strategy.StatusAvailable,
		Health: strategy.StatusAvailable, ObservedAt: time.Now().UTC(),
	})
	artifacts := &stubArtifacts{}
	dispatch := &remoteHookBatchDispatch{t: t, svc: svc, steerAtStep: -1, artifacts: artifacts}
	svc.SetFleetDispatch(dispatch)
	svc.SetBridgeDeviceLeases(&stubLeases{})
	svc.SetBridgeArtifacts(artifacts)
	return svc, dispatch
}

func TestRemoteSessionBatchUsesStepHookAndHaltsOnSteering(t *testing.T) {
	svc, dispatch := remoteHookSessionService(t)
	ctx := context.Background()
	session, err := svc.CreateAgentSession(ctx, AgentSessionCreateInput{
		Owner: "operator", DeviceID: "remote-phone", Goal: "Remote batch", Modalities: []string{"state"},
	})
	require.NoError(t, err)
	dispatch.sessionID = session.ID
	dispatch.steerAtStep = 1
	svc.SetRemoteStepHookBaseURL(func(context.Context) (string, error) { return "http://control-plane.test/", nil })

	_, err = svc.AgentSessionBatchStep(ctx, session.ID, "wrong-token", RemoteBatchStepRequest{StepID: "session-1", Kind: "wait"})
	require.ErrorIs(t, err, ErrAgentSessionBatchHook)

	result, err := svc.ActOnAgentSession(ctx, "operator", session.ID, remoteTestWaitActions(4, 1), session.Revision)
	require.NoError(t, err)
	require.Equal(t, 1, dispatch.calls, "hook-backed remote batch must dispatch once")
	require.Equal(t, "http://control-plane.test/api/v1/agent-sessions/"+session.ID+"/batch-hooks", hookFlagValue(dispatch.args[0], "--step-hook-url"))
	require.NotEmpty(t, hookFlagValue(dispatch.args[0], "--step-hook-token"))

	require.Len(t, result.Outcomes, 2)
	require.Equal(t, "passed", result.Outcomes[0].Status)
	require.Equal(t, "not_executed", result.Outcomes[1].Status)
	require.Contains(t, result.Outcomes[1].Message, "new steering arrived")
	require.Equal(t, "node-run-1", result.Outcomes[0].RunID)
	require.Equal(t, result.Outcomes[0].RunID, result.Outcomes[1].RunID)
	require.Len(t, result.Session.Steering, 1)
	require.Nil(t, result.Session.Steering[0].ConsumedAt)

	started, finished, stopped := 0, 0, false
	for _, event := range result.Session.Events {
		switch event.Type {
		case "action_started":
			started++
		case "action_finished":
			finished++
		case "action_batch_stopped":
			stopped = true
			require.Equal(t, "steered", event.Detail["reason"])
		}
	}
	require.Equal(t, 1, started)
	require.Equal(t, 1, finished)
	require.True(t, stopped)

	_, err = svc.AgentSessionBatchStep(ctx, session.ID, hookFlagValue(dispatch.args[0], "--step-hook-token"), RemoteBatchStepRequest{StepID: "session-2", Kind: "wait"})
	require.ErrorIs(t, err, ErrAgentSessionBatchHook, "the batch hook token must expire with the batch")
}

func TestRemoteSessionBatchPassesAllStepsUnderOneHookBackedDispatch(t *testing.T) {
	svc, dispatch := remoteHookSessionService(t)
	ctx := context.Background()
	session, err := svc.CreateAgentSession(ctx, AgentSessionCreateInput{
		Owner: "operator", DeviceID: "remote-phone", Goal: "Remote batch success", Modalities: []string{"state"},
	})
	require.NoError(t, err)
	dispatch.sessionID = session.ID
	svc.SetRemoteStepHookBaseURL(func(context.Context) (string, error) { return "http://control-plane.test", nil })

	result, err := svc.ActOnAgentSession(ctx, "operator", session.ID, remoteTestWaitActions(4, 1), session.Revision)
	require.NoError(t, err)
	require.Equal(t, 1, dispatch.calls)
	require.Len(t, result.Outcomes, 4)
	for _, outcome := range result.Outcomes {
		require.Equal(t, "passed", outcome.Status, outcome.Message)
		require.Equal(t, "node-run-1", outcome.RunID)
	}
}

func TestRemoteSessionBatchWithoutHookRetainsPerActionDispatch(t *testing.T) {
	svc, dispatch := remoteHookSessionService(t)
	ctx := context.Background()
	session, err := svc.CreateAgentSession(ctx, AgentSessionCreateInput{
		Owner: "operator", DeviceID: "remote-phone", Goal: "Remote fallback", Modalities: []string{"state"},
	})
	require.NoError(t, err)
	dispatch.sessionID = session.ID

	result, err := svc.ActOnAgentSession(ctx, "operator", session.ID, remoteTestWaitActions(2, 1), session.Revision)
	require.NoError(t, err)
	require.Equal(t, 2, dispatch.calls)
	for _, args := range dispatch.args {
		require.Empty(t, hookFlagValue(args, "--step-hook-url"))
		require.Empty(t, hookFlagValue(args, "--step-hook-token"))
	}
	require.Len(t, result.Outcomes, 2)
	for _, outcome := range result.Outcomes {
		require.Equal(t, "passed", outcome.Status, outcome.Message)
	}
}

func TestRemoteStepHookTargetRejectsUnsafeBaseURLs(t *testing.T) {
	svc := &Service{}
	for _, base := range []string{"", "ftp://control.example", "http://user:pass@control.example", "http://control.example/?x=1", "http://control.example/#frag", "http://control.example/\nbad"} {
		svc.SetRemoteStepHookBaseURL(func(context.Context) (string, error) { return base, nil })
		_, ok := svc.remoteStepHookTargetFor(context.Background(), "session-1")
		require.False(t, ok, base)
	}
	svc.SetRemoteStepHookBaseURL(func(context.Context) (string, error) { return "https://control.example/api", nil })
	target, ok := svc.remoteStepHookTargetFor(context.Background(), "session-1")
	require.True(t, ok)
	require.Equal(t, "https://control.example/api/api/v1/agent-sessions/session-1/batch-hooks", target.URL)
	require.NotEmpty(t, target.Token)
}
