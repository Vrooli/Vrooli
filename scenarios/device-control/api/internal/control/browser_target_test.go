package control

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"image"
	"image/color"
	"image/jpeg"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	_ "modernc.org/sqlite"

	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/browsertargets"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/driver"
	internalflows "github.com/vrooli/vrooli/scenarios/device-control/api/internal/flows"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	strategyregistry "github.com/vrooli/vrooli/scenarios/device-control/api/strategy/registry"
)

type fakeBrowserTargetService struct {
	target    browsertargets.Target
	frame     *driver.GetFrameResponse
	openCalls int
	claims    int
	releases  int
	events    []browsertargets.InputEvent
	tree      *driver.AccessibilityTreeResponse
	refs      []string
}

func (f *fakeBrowserTargetService) Get(_ string, id uuid.UUID) (browsertargets.Target, error) {
	if id != f.target.ID {
		return browsertargets.Target{}, browsertargets.ErrNotFound
	}
	return f.target, nil
}
func (f *fakeBrowserTargetService) Open(context.Context, string, uuid.UUID) (browsertargets.Target, error) {
	f.openCalls++
	f.target.Availability = "ready"
	return f.target, nil
}
func (f *fakeBrowserTargetService) Frame(context.Context, string, uuid.UUID) (*driver.GetFrameResponse, error) {
	frame := *f.frame
	return &frame, nil
}
func (f *fakeBrowserTargetService) AccessibilityTree(context.Context, string, uuid.UUID) (*driver.AccessibilityTreeResponse, error) {
	if f.tree == nil {
		return nil, browsertargets.ErrUnavailable
	}
	return f.tree, nil
}
func (f *fakeBrowserTargetService) Claim(context.Context, string, uuid.UUID, string) (browsertargets.Target, error) {
	f.claims++
	claimed := f.target
	claimed.LeaseID = uuid.NewString()
	return claimed, nil
}
func (f *fakeBrowserTargetService) Release(context.Context, string, uuid.UUID, string) error {
	f.releases++
	return nil
}
func (f *fakeBrowserTargetService) Input(_ context.Context, _ string, _ uuid.UUID, _ string, event browsertargets.InputEvent) (*driver.ForwardInputResponse, error) {
	f.events = append(f.events, event)
	return &driver.ForwardInputResponse{Status: "applied"}, nil
}
func (f *fakeBrowserTargetService) ActivateSemanticRef(_ context.Context, _ string, _ uuid.UUID, _ string, ref string) error {
	f.refs = append(f.refs, ref)
	return nil
}

func browserTargetFixtureFrame(t *testing.T) *driver.GetFrameResponse {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 800, 600))
	for y := 0; y < 600; y++ {
		for x := 0; x < 800; x++ {
			img.SetRGBA(x, y, color.RGBA{R: 255, G: 255, B: 255, A: 255})
		}
	}
	var encoded bytes.Buffer
	require.NoError(t, jpeg.Encode(&encoded, img, &jpeg.Options{Quality: 80}))
	return &driver.GetFrameResponse{
		Image: "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(encoded.Bytes()),
		Mime:  "image/jpeg", Width: 800, Height: 600,
		CapturedAt: time.Date(2026, 12, 23, 15, 0, 0, 0, time.UTC).Format(time.RFC3339Nano),
	}
}

func TestBrowserTargetDeviceRegistersFromManagedTarget(t *testing.T) {
	targetID := uuid.New()
	targets := &fakeBrowserTargetService{
		target: browsertargets.Target{ID: targetID, Name: "Live browser", Availability: "offline", Provider: "managed"},
		frame:  browserTargetFixtureFrame(t),
	}
	db, err := sql.Open("sqlite", "file:browser-target-device?mode=memory&cache=shared")
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	svc, err := NewWithDB(strategyregistry.New(), db, evidenceRoots(t))
	require.NoError(t, err)
	svc.SetBrowserTargets(targets)

	deviceID := "browser:" + targetID.String()
	resolved, err := svc.resolveAgentSessionDevice(context.Background(), "operator", deviceID)
	require.NoError(t, err)
	require.Equal(t, deviceID, resolved)
	require.Equal(t, 1, targets.openCalls, "an offline retained target is opened before registration")
	record, found := svc.devices.Get(deviceID)
	require.True(t, found)
	require.Equal(t, "browser", record.Kind)
	require.Equal(t, "browser", record.Transport)
	require.Equal(t, strategy.StatusAvailable, record.Status)
	require.Equal(t, strategy.StatusAvailable, record.Health)
	require.Equal(t, targets.target.Name, record.Name)
	require.True(t, record.Capabilities[0].Name == strategy.CapInput || record.Capabilities[1].Name == strategy.CapInput)
	adapter, ok := svc.strategyForFlow(deviceID, "browser")
	require.True(t, ok)
	require.Equal(t, "browser-target", adapter.ID())

	_, err = svc.resolveAgentSessionDevice(context.Background(), "operator", "browser:not-a-uuid")
	require.ErrorContains(t, err, "browser:<target-uuid>")
	_, err = svc.resolveAgentSessionDevice(context.Background(), "operator", "browser:"+uuid.NewString())
	require.ErrorContains(t, err, "unavailable for this operator")
	_, err = svc.resolveAgentSessionDevice(context.Background(), "operator", deviceID)
	require.NoError(t, err)

	resolvedDevice, err := svc.ResolveSessionDevice(context.Background(), "operator", deviceID)
	require.NoError(t, err)
	require.Equal(t, deviceID, resolvedDevice.ID)
	require.Equal(t, "browser", resolvedDevice.Kind)
	require.Equal(t, strategy.StatusAvailable, resolvedDevice.Status)
}

func TestBrowserTargetDeviceRunsLiveGraphThroughAgentSession(t *testing.T) {
	targetID := uuid.New()
	targets := &fakeBrowserTargetService{
		target: browsertargets.Target{ID: targetID, Name: "Live browser", Availability: "ready", Provider: "managed"},
		frame:  browserTargetFixtureFrame(t),
	}
	db, err := sql.Open("sqlite", "file:browser-target-agent?mode=memory&cache=shared")
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	svc, err := NewWithDB(strategyregistry.New(), db, evidenceRoots(t))
	require.NoError(t, err)
	svc.SetBrowserTargets(targets)
	session, err := svc.CreateAgentSession(context.Background(), AgentSessionCreateInput{
		Owner: "operator", DeviceID: "browser:" + targetID.String(), Goal: "tap and type", Modalities: []string{"state"},
	})
	require.NoError(t, err)
	document := map[string]any{
		"output": "verify",
		"nodes": []any{
			map[string]any{"id": "world", "type": LiveGraphObserverWorld},
			map[string]any{"id": "plan", "type": LiveGraphPolicyRules, "inputs": []any{"world"}, "config": map[string]any{
				"rules": []any{
					map[string]any{"when": map[string]any{"field": "history_length", "op": "equals", "value": 0}, "plan": map[string]any{"step_kind": "tap", "point": map[string]any{"x": 0.5, "y": 0.5}}},
					map[string]any{"when": map[string]any{"field": "history_length", "op": "equals", "value": 1}, "plan": map[string]any{"step_kind": "text", "value": "hello"}},
					map[string]any{"when": map[string]any{"field": "history_length", "op": "gte", "value": 2}, "plan": map[string]any{"goal_met": true}},
				},
			}},
			map[string]any{"id": "verify", "type": LiveGraphVerifierAction, "inputs": []any{"plan"}},
		},
	}
	started, err := svc.StartAgentSessionRun(context.Background(), "operator", session.ID, AgentSessionRunInput{
		ExpectedRevision: sessionRevision(t, svc, "operator", session.ID), SkillAvailable: true,
		ObservationPreference: internalflows.ObservationImageOnly, MaxIterations: 5, Graph: document,
		ExpectScreenState: "on",
	})
	require.NoError(t, err)
	require.NotEmpty(t, started.ActiveRunID)
	require.Eventually(t, func() bool {
		current, getErr := svc.GetAgentSession("operator", session.ID)
		return getErr == nil && current.ActiveRunID == "" && len(current.Runs) == 1 && current.Runs[0].State != "running"
	}, 5*time.Second, 20*time.Millisecond)
	final, err := svc.GetAgentSession("operator", session.ID)
	require.NoError(t, err)
	require.Equal(t, "completed", final.Runs[0].State)
	require.Equal(t, "passed", final.Runs[0].Disposition)
	require.True(t, final.Runs[0].GoalVerified)
	require.Equal(t, 2, final.Runs[0].ActionAttempts)
	require.Equal(t, 2, final.Runs[0].ActionCompletions)
	require.Equal(t, 2, targets.claims)
	require.Equal(t, 2, targets.releases)
	require.Len(t, targets.events, 2)
	require.Equal(t, "pointer", targets.events[0].Type)
	require.Equal(t, 400.0, *targets.events[0].X)
	require.Equal(t, 300.0, *targets.events[0].Y)
	require.Equal(t, "keyboard", targets.events[1].Type)
	require.Equal(t, "hello", targets.events[1].Text)
}

func TestBrowserTargetDeviceRunsLiveGraphThroughAccessibilityReference(t *testing.T) {
	targetID := uuid.New()
	targets := &fakeBrowserTargetService{
		target: browsertargets.Target{ID: targetID, Name: "Semantic browser", Availability: "ready", Provider: "managed"},
		frame:  browserTargetFixtureFrame(t),
		tree: &driver.AccessibilityTreeResponse{Tree: &driver.AccessibilityTree{
			Contract: "bas-accessibility-tree-observation/v1", URL: "http://127.0.0.1:18081/semantic.html",
			Root: driver.AccessibilityTreeNode{Role: "RootWebArea", Children: []driver.AccessibilityTreeNode{
				{Role: "button", Ref: "e12", Name: "Continue"},
			}},
		}},
	}
	db, err := sql.Open("sqlite", "file:browser-target-semantics?mode=memory&cache=shared")
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	svc, err := NewWithDB(strategyregistry.New(), db, evidenceRoots(t))
	require.NoError(t, err)
	svc.SetBrowserTargets(targets)
	session, err := svc.CreateAgentSession(context.Background(), AgentSessionCreateInput{
		Owner: "operator", DeviceID: "browser:" + targetID.String(), Goal: "Activate the Continue button", Modalities: []string{"state", "semantics"},
	})
	require.NoError(t, err)
	world := map[string]any{"id": "world", "type": LiveGraphObserverWorld}
	nodes := []any{
		world,
		map[string]any{"id": "done", "type": LiveGraphPolicyRules, "inputs": []any{"world"}, "config": map[string]any{
			"rules": []any{map[string]any{"when": map[string]any{"field": "history_length", "op": "gte", "value": 1}, "plan": map[string]any{"goal_met": true}}},
		}},
		map[string]any{"id": "semantics", "type": LiveGraphObserverSemantics, "inputs": []any{"world"}, "when": map[string]any{"input": "world", "field": "history_length", "op": "lt", "value": 1}},
		map[string]any{"id": "plan", "type": LiveGraphPolicySemantic, "inputs": []any{"semantics"}, "when": map[string]any{"input": "world", "field": "history_length", "op": "lt", "value": 1}, "config": map[string]any{"target": "Continue"}},
		map[string]any{"id": "choose", "type": LiveGraphSelectFirst, "inputs": []any{"done", "plan"}, "config": map[string]any{"predicate": map[string]any{"field": "confident", "op": "equals", "value": true}}},
		map[string]any{"id": "verify", "type": LiveGraphVerifierAction, "inputs": []any{"choose"}},
	}
	started, err := svc.StartAgentSessionRun(context.Background(), "operator", session.ID, AgentSessionRunInput{
		ExpectedRevision: sessionRevision(t, svc, "operator", session.ID), SkillAvailable: true,
		ObservationPreference: internalflows.ObservationSemanticOnly, MaxIterations: 5,
		Graph: map[string]any{"output": "verify", "nodes": nodes}, ExpectScreenState: "on",
	})
	require.NoError(t, err)
	require.NotEmpty(t, started.ActiveRunID)
	require.Eventually(t, func() bool {
		current, getErr := svc.GetAgentSession("operator", session.ID)
		return getErr == nil && current.ActiveRunID == "" && len(current.Runs) == 1 && current.Runs[0].State != "running"
	}, 5*time.Second, 20*time.Millisecond)
	final, err := svc.GetAgentSession("operator", session.ID)
	require.NoError(t, err)
	require.Equal(t, "completed", final.Runs[0].State, final.Runs[0].Error)
	require.Equal(t, "passed", final.Runs[0].Disposition)
	require.True(t, final.Runs[0].GoalVerified)
	require.Equal(t, 1, final.Runs[0].ActionAttempts)
	require.Equal(t, 1, final.Runs[0].ActionCompletions)
	require.Equal(t, []string{"e12"}, targets.refs)
	require.Equal(t, 1, targets.claims)
	require.Equal(t, 1, targets.releases)
}
