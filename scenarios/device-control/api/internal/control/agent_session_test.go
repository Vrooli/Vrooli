package control

import (
	"context"
	"database/sql"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	devicedomain "github.com/vrooli/vrooli/scenarios/device-control/api/internal/devices"
	internalflows "github.com/vrooli/vrooli/scenarios/device-control/api/internal/flows"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/fakes"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/registry"
)

type sessionFixture struct {
	*fakes.Strategy
	mu           sync.Mutex
	states       int
	snaps        int
	batchClaims  int
	batchRelease int
	block        chan struct{}
	logs         string
	properties   map[string]any
}

func (f *sessionFixture) BeginControlBatch(ctx context.Context) (context.Context, func(), error) {
	f.mu.Lock()
	f.batchClaims++
	f.mu.Unlock()
	return ctx, func() {
		f.mu.Lock()
		f.batchRelease++
		f.mu.Unlock()
	}, nil
}

func (f *sessionFixture) ReadState(context.Context) (strategy.DeviceState, error) {
	f.mu.Lock()
	f.states++
	f.mu.Unlock()
	return strategy.DeviceState{ForegroundPackage: "com.example.app", ScreenState: "on", LockState: "unlocked", DisplayWidth: 1080, DisplayHeight: 2400}, nil
}

func (f *sessionFixture) ObserveSemantics(ctx context.Context) (strategy.SemanticSnapshot, error) {
	if f.block != nil {
		select {
		case <-f.block:
		case <-ctx.Done():
			return strategy.SemanticSnapshot{}, ctx.Err()
		}
	}
	f.mu.Lock()
	f.snaps++
	f.mu.Unlock()
	return strategy.SemanticSnapshot{
		Source: "fixture_semantic", ObservedAt: time.Now().UTC(),
		Elements: []strategy.SemanticElement{
			{ResourceID: "settings", Text: "Settings", Clickable: true, Enabled: true},
			{ResourceID: "disabled", Text: "Disabled", Clickable: true, Enabled: false},
			{ResourceID: "field", Editable: true, Enabled: true, TextRedacted: true},
		},
	}, nil
}

func sessionTestService(t *testing.T) (*Service, *sessionFixture) {
	t.Helper()
	fixture := &sessionFixture{Strategy: fakes.New("session-fixture", strategy.StatusAvailable, strategy.CapInput, strategy.CapScreenshot, strategy.CapSemanticTree)}
	capInput := fixture.Declaration.Capabilities[strategy.CapInput]
	capInput.InputSteps = []string{"key", "text", "semantic-target", "semantic-assert", "scroll-to"}
	fixture.Declaration.Capabilities[strategy.CapInput] = capInput
	db, err := sql.Open("sqlite", "file:session-test-"+t.Name()+"?mode=memory&cache=shared")
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	svc, err := NewWithDB(registry.New(fixture), db, evidenceRoots(t))
	require.NoError(t, err)
	svc.devices.Upsert(devicedomain.Record{
		ID: "session-device", StrategyID: fixture.ID(), Transport: "usb",
		Status: strategy.StatusAvailable, Health: strategy.StatusAvailable,
	})
	return svc, fixture
}

func sessionRevision(t *testing.T, svc *Service, owner, id string) int64 {
	t.Helper()
	session, err := svc.GetAgentSession(owner, id)
	require.NoError(t, err)
	return session.Revision
}

func TestAgentSessionCreateObserveConfigureAndValidate(t *testing.T) {
	svc, _ := sessionTestService(t)
	ctx := context.Background()

	_, err := svc.CreateAgentSession(ctx, AgentSessionCreateInput{Owner: "operator", DeviceID: "missing"})
	require.Error(t, err)
	_, err = svc.CreateAgentSession(ctx, AgentSessionCreateInput{Owner: "operator", DeviceID: "session-device", Modalities: []string{"unknown"}})
	require.ErrorContains(t, err, "unknown observation modality")
	_, err = svc.CreateAgentSession(ctx, AgentSessionCreateInput{Owner: "operator", DeviceID: "session-device", Context: map[string]string{"": "x"}})
	require.ErrorContains(t, err, "non-empty")

	session, err := svc.CreateAgentSession(ctx, AgentSessionCreateInput{
		Owner: "operator", DeviceID: "session-device", Goal: "Open settings",
		Context: map[string]string{"platform": "android"}, Modalities: []string{"state", "semantics"},
	})
	require.NoError(t, err)
	require.Equal(t, AgentSessionActive, session.State)
	require.True(t, session.Automation)
	require.Equal(t, []string{"state", "semantics"}, session.Modalities)
	require.Len(t, session.Events, 1)
	require.Equal(t, "created", session.Events[0].Type)
	require.NotEmpty(t, svc.ListAgentSessions("operator"))
	require.Empty(t, svc.ListAgentSessions("someone-else"))
	_, err = svc.GetAgentSession("someone-else", session.ID)
	require.ErrorIs(t, err, ErrAgentSessionNotFound)

	observation, err := svc.ObserveAgentSession(ctx, "operator", session.ID, nil)
	require.NoError(t, err)
	require.Len(t, observation.Modalities, 2)
	stateItem := observation.Modalities[0]
	require.Equal(t, "state", stateItem.Modality)
	require.Equal(t, "available", stateItem.Status)
	require.Equal(t, "com.example.app", stateItem.Data["foreground_package"])
	require.Equal(t, 1080, stateItem.Data["display_width"])
	semanticsItem := observation.Modalities[1]
	require.Equal(t, "semantics", semanticsItem.Modality)
	require.Equal(t, "available", semanticsItem.Status)
	require.Equal(t, 3, semanticsItem.Data["element_count"])
	require.Equal(t, 2, semanticsItem.Data["actionable_count"])
	controls := semanticsItem.Data["controls"].([]map[string]any)
	require.Len(t, controls, 2)
	require.Equal(t, "settings", controls[0]["resource_id"])

	// Supplying modalities updates the live selection and persists it.
	observation, err = svc.ObserveAgentSession(ctx, "operator", session.ID, []string{"state"})
	require.NoError(t, err)
	require.Len(t, observation.Modalities, 1)
	updated, err := svc.GetAgentSession("operator", session.ID)
	require.NoError(t, err)
	require.Equal(t, []string{"state"}, updated.Modalities)

	// A declared-live modality without a compact projection reports honestly.
	observation, err = svc.ObserveAgentSession(ctx, "operator", session.ID, []string{"logs"})
	require.NoError(t, err)
	require.Equal(t, "needs_argument", observation.Modalities[0].Status)
	require.NotEmpty(t, observation.Modalities[0].NextAction)

	newGoal := "Check network settings"
	configured, err := svc.ConfigureAgentSession("operator", session.ID, AgentSessionConfigureInput{
		Goal: &newGoal, Context: map[string]string{"platform": "android", "task": "settings"}, Modalities: []string{"state", "semantics"},
	})
	require.NoError(t, err)
	require.Equal(t, newGoal, configured.Goal)
	require.Equal(t, "settings", configured.Context["task"])
	require.Equal(t, []string{"state", "semantics"}, configured.Modalities)
}

func TestAgentSessionBatchUsesOneControlTurnForBatchStrategy(t *testing.T) {
	svc, fixture := sessionTestService(t)
	ctx := context.Background()
	session, err := svc.CreateAgentSession(ctx, AgentSessionCreateInput{
		Owner: "operator", DeviceID: "session-device", Goal: "Run batched actions", Modalities: []string{"state"},
	})
	require.NoError(t, err)
	result, err := svc.ActOnAgentSession(ctx, "operator", session.ID, []AgentSessionAction{
		{Kind: "wait"}, {Kind: "wait"}, {Kind: "wait"},
	}, session.Revision)
	require.NoError(t, err)
	require.Len(t, result.Outcomes, 3)
	for _, outcome := range result.Outcomes {
		require.Equal(t, "passed", outcome.Status, outcome.Message)
	}
	fixture.mu.Lock()
	defer fixture.mu.Unlock()
	require.Equal(t, 1, fixture.batchClaims)
	require.Equal(t, 1, fixture.batchRelease)
}

func TestAgentSessionActionsAreCoordinateFreeBatchedAndAudited(t *testing.T) {
	svc, fixture := sessionTestService(t)
	ctx := context.Background()
	session, err := svc.CreateAgentSession(ctx, AgentSessionCreateInput{
		Owner: "operator", DeviceID: "session-device", Goal: "Type a note", Modalities: []string{"state"},
	})
	require.NoError(t, err)

	result, err := svc.ActOnAgentSession(ctx, "operator", session.ID, []AgentSessionAction{
		{Kind: "key", Target: "KEYCODE_DPAD_DOWN"},
		{Kind: "text", Target: "hello"},
	}, sessionRevision(t, svc, "operator", session.ID))
	require.NoError(t, err)
	require.Len(t, result.Outcomes, 2)
	require.Equal(t, "passed", result.Outcomes[0].Status, result.Outcomes[0].Message)
	require.Equal(t, "passed", result.Outcomes[1].Status, result.Outcomes[1].Message)
	require.NotEmpty(t, result.Outcomes[0].RunID)
	require.Equal(t, result.Outcomes[0].RunID, result.Outcomes[1].RunID, "one session batch runs as one flow")
	require.Len(t, result.Session.ActionHistory, 2)
	require.Empty(t, svc.ListLiveSessions(), "batch lease must be released")
	calls := fixture.Calls()
	require.Len(t, calls, 2)
	require.Equal(t, "KEYCODE_DPAD_DOWN", calls[0].Key.Key)
	require.Equal(t, "hello", calls[1].Text)

	rejected, err := svc.ActOnAgentSession(ctx, "operator", session.ID, []AgentSessionAction{
		{Kind: "tap", Target: "100,200"},
		{Kind: "key", Target: "KEYCODE_BACK"},
	}, sessionRevision(t, svc, "operator", session.ID))
	require.NoError(t, err)
	require.Len(t, rejected.Outcomes, 1)
	require.Equal(t, "invalid", rejected.Outcomes[0].Status)
	require.Contains(t, rejected.Outcomes[0].Message, "coordinate action")
	require.Len(t, fixture.Calls(), 2, "invalid batch must not actuate")

	_, err = svc.ActOnAgentSession(ctx, "operator", session.ID, []AgentSessionAction{{Kind: "unknown"}}, sessionRevision(t, svc, "operator", session.ID))
	require.NoError(t, err)
	_, err = svc.ActOnAgentSession(ctx, "operator", "missing", []AgentSessionAction{{Kind: "key", Target: "x"}}, 1)
	require.ErrorIs(t, err, ErrAgentSessionNotFound)
	_, err = svc.ActOnAgentSession(ctx, "other", session.ID, []AgentSessionAction{{Kind: "key", Target: "x"}}, sessionRevision(t, svc, "operator", session.ID))
	require.ErrorIs(t, err, ErrAgentSessionNotFound)
}

func TestAgentSessionPauseStopsAtActionBoundaryAndResumeContinues(t *testing.T) {
	svc, _ := sessionTestService(t)
	ctx := context.Background()
	session, err := svc.CreateAgentSession(ctx, AgentSessionCreateInput{
		Owner: "operator", DeviceID: "session-device", Goal: "Wait twice", Modalities: []string{"state"},
	})
	require.NoError(t, err)
	_, events, unsubscribe, err := svc.SubscribeAgentSession("operator", session.ID, 0)
	require.NoError(t, err)
	defer unsubscribe()

	done := make(chan AgentSessionBatchResult, 1)
	go func() {
		result, _ := svc.ActOnAgentSession(context.Background(), "operator", session.ID, []AgentSessionAction{
			{Kind: "wait", Arguments: map[string]any{"settle_ms": float64(150)}},
			{Kind: "wait", Arguments: map[string]any{"settle_ms": float64(150)}},
		}, sessionRevision(t, svc, "operator", session.ID))
		done <- result
	}()
	// Wait until the first action has started, then pause while it is in flight.
	for {
		select {
		case event := <-events:
			if event.Type == "action_started" && event.Detail["index"] == 0 {
				goto started
			}
		case <-time.After(2 * time.Second):
			t.Fatal("first action did not start")
		}
	}
started:
	paused, err := svc.ControlAgentSession("operator", session.ID, "pause")
	require.NoError(t, err)
	require.Equal(t, AgentSessionPaused, paused.State)
	result := <-done
	require.Equal(t, "passed", result.Outcomes[0].Status)
	require.Len(t, result.Outcomes, 2)
	require.Equal(t, "not_executed", result.Outcomes[1].Status)
	require.Equal(t, AgentSessionPaused, result.Session.State)

	_, err = svc.ActOnAgentSession(ctx, "operator", session.ID, []AgentSessionAction{{Kind: "wait"}}, sessionRevision(t, svc, "operator", session.ID))
	require.ErrorIs(t, err, ErrAgentSessionState)
	resumed, err := svc.ControlAgentSession("operator", session.ID, "resume")
	require.NoError(t, err)
	require.Equal(t, AgentSessionActive, resumed.State)
	require.True(t, resumed.Automation)
	after, err := svc.ActOnAgentSession(ctx, "operator", session.ID, []AgentSessionAction{{Kind: "wait"}}, sessionRevision(t, svc, "operator", session.ID))
	require.NoError(t, err)
	require.Equal(t, "passed", after.Outcomes[0].Status)
}

func TestAgentSessionTakeOverCancelsInFlightAndReleaseReturnsControl(t *testing.T) {
	svc, _ := sessionTestService(t)
	session, err := svc.CreateAgentSession(context.Background(), AgentSessionCreateInput{
		Owner: "operator", DeviceID: "session-device", Goal: "Hold control", Modalities: []string{"state"},
	})
	require.NoError(t, err)
	_, events, unsubscribe, err := svc.SubscribeAgentSession("operator", session.ID, 0)
	require.NoError(t, err)
	defer unsubscribe()

	done := make(chan AgentSessionBatchResult, 1)
	go func() {
		result, _ := svc.ActOnAgentSession(context.Background(), "operator", session.ID, []AgentSessionAction{
			{Kind: "wait", Arguments: map[string]any{"settle_ms": float64(3000)}},
			{Kind: "wait", Arguments: map[string]any{"settle_ms": float64(50)}},
		}, sessionRevision(t, svc, "operator", session.ID))
		done <- result
	}()
	for {
		select {
		case event := <-events:
			if event.Type == "action_started" {
				goto started
			}
		case <-time.After(2 * time.Second):
			t.Fatal("action did not start")
		}
	}
started:
	taken, err := svc.ControlAgentSession("operator", session.ID, "take_over")
	require.NoError(t, err)
	require.Equal(t, AgentSessionTakenOver, taken.State)
	require.False(t, taken.Automation)
	select {
	case result := <-done:
		require.NotEqual(t, "passed", result.Outcomes[0].Status)
	case <-time.After(2 * time.Second):
		t.Fatal("takeover did not interrupt the in-flight action")
	}
	require.Eventually(t, func() bool { return len(svc.ListLiveSessions()) == 0 }, 2*time.Second, 10*time.Millisecond, "interrupted batch must release its lease")

	_, err = svc.ActOnAgentSession(context.Background(), "operator", session.ID, []AgentSessionAction{{Kind: "wait"}}, sessionRevision(t, svc, "operator", session.ID))
	require.ErrorIs(t, err, ErrAgentSessionState)
	// Observation remains allowed while a person holds control.
	observation, err := svc.ObserveAgentSession(context.Background(), "operator", session.ID, nil)
	require.NoError(t, err)
	require.Equal(t, "available", observation.Modalities[0].Status)

	released, err := svc.ControlAgentSession("operator", session.ID, "release")
	require.NoError(t, err)
	require.Equal(t, AgentSessionActive, released.State)
	require.True(t, released.Automation)
	_, err = svc.ControlAgentSession("operator", session.ID, "release")
	require.ErrorIs(t, err, ErrAgentSessionState)

	cancelled, err := svc.ControlAgentSession("operator", session.ID, "cancel")
	require.NoError(t, err)
	require.Equal(t, AgentSessionCancelled, cancelled.State)
	require.False(t, cancelled.Automation)
	_, err = svc.ControlAgentSession("operator", session.ID, "resume")
	require.ErrorIs(t, err, ErrAgentSessionState)
	_, err = svc.SteerAgentSession("operator", session.ID, AgentSessionSteerInput{Instruction: "too late"})
	require.ErrorIs(t, err, ErrAgentSessionState)
}

func TestAgentSessionSteeringEventsReplayAndOwnerScope(t *testing.T) {
	svc, _ := sessionTestService(t)
	session, err := svc.CreateAgentSession(context.Background(), AgentSessionCreateInput{
		Owner: "operator", DeviceID: "session-device", Goal: "Open settings", Modalities: []string{"state"},
	})
	require.NoError(t, err)
	backlog, events, unsubscribe, err := svc.SubscribeAgentSession("operator", session.ID, 0)
	require.NoError(t, err)
	defer unsubscribe()
	require.Len(t, backlog, 1)
	require.Equal(t, "created", backlog[0].Type)

	steered, err := svc.SteerAgentSession("operator", session.ID, AgentSessionSteerInput{Instruction: "Use the search bar"})
	require.NoError(t, err)
	require.Len(t, steered.Steering, 1)
	require.Equal(t, "Use the search bar", steered.Steering[0].Instruction)
	replaced, err := svc.SteerAgentSession("operator", session.ID, AgentSessionSteerInput{Instruction: "Enable dark mode", ReplaceGoal: true})
	require.NoError(t, err)
	require.Equal(t, "Enable dark mode", replaced.Goal)
	require.Len(t, replaced.Steering, 1, "goal replacement does not duplicate a correction")
	_, err = svc.SteerAgentSession("operator", session.ID, AgentSessionSteerInput{Instruction: "  "})
	require.ErrorContains(t, err, "steering instruction is required")

	select {
	case event := <-events:
		require.Equal(t, "steered", event.Type)
		next := <-events
		require.Equal(t, "goal_replaced", next.Type)
		require.Greater(t, next.Sequence, event.Sequence)
	case <-time.After(time.Second):
		t.Fatal("steering event was not published")
	}
	replay, _, replayUnsubscribe, err := svc.SubscribeAgentSession("operator", session.ID, replaced.Events[len(replaced.Events)-2].Sequence)
	require.NoError(t, err)
	defer replayUnsubscribe()
	require.Len(t, replay, 1)
	require.Equal(t, "goal_replaced", replay[0].Type)
	_, _, _, err = svc.SubscribeAgentSession("operator", session.ID+"/missing", 0)
	require.True(t, errors.Is(err, ErrAgentSessionNotFound))
}

func (f *sessionFixture) ReadApplicationLogs(_ context.Context, pkg string) ([]byte, error) {
	if len(f.logs) > 0 {
		return []byte(f.logs), nil
	}
	return []byte("line one for " + pkg + "\nline two\n"), nil
}

func (f *sessionFixture) GetProperty(_ context.Context, name string) (any, error) {
	if f.properties != nil {
		if value, ok := f.properties[name]; ok {
			return value, nil
		}
	}
	return nil, errors.New("property unavailable")
}

func TestAgentSessionPersistsAcrossRestartWithStaleProtocol(t *testing.T) {
	fixture := &sessionFixture{Strategy: fakes.New("session-durable", strategy.StatusAvailable, strategy.CapInput, strategy.CapScreenshot, strategy.CapSemanticTree)}
	capInput := fixture.Declaration.Capabilities[strategy.CapInput]
	capInput.InputSteps = []string{"key", "text", "semantic-target", "semantic-assert", "scroll-to"}
	fixture.Declaration.Capabilities[strategy.CapInput] = capInput
	db, err := sql.Open("sqlite", "file:session-durable-"+t.Name()+"?mode=memory&cache=shared")
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	roots := evidenceRoots(t)
	svc, err := NewWithDB(registry.New(fixture), db, roots)
	require.NoError(t, err)
	upsert := func(s *Service) {
		s.devices.Upsert(devicedomain.Record{ID: "session-device", StrategyID: fixture.ID(), Transport: "usb", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable})
	}
	upsert(svc)
	ctx := context.Background()
	session, err := svc.CreateAgentSession(ctx, AgentSessionCreateInput{
		Owner: "operator", DeviceID: "session-device", Goal: "Open settings",
		Context: map[string]string{"platform": "android"}, Modalities: []string{"state"},
	})
	require.NoError(t, err)
	staleRevision := sessionRevision(t, svc, "operator", session.ID)
	_, err = svc.SteerAgentSession("operator", session.ID, AgentSessionSteerInput{Instruction: "Use the search bar"})
	require.NoError(t, err)

	// An action planned against an older revision must fail closed and not actuate.
	before := len(fixture.Calls())
	_, err = svc.ActOnAgentSession(ctx, "operator", session.ID, []AgentSessionAction{{Kind: "key", Target: "KEYCODE_BACK"}}, staleRevision)
	require.ErrorIs(t, err, ErrAgentSessionStale)
	require.Len(t, fixture.Calls(), before, "a stale batch must not actuate")

	// A second service on the same database simulates an API restart.
	oldRevision := sessionRevision(t, svc, "operator", session.ID)
	restarted, err := NewWithDB(registry.New(fixture), db, roots)
	require.NoError(t, err)
	upsert(restarted)
	restored, err := restarted.GetAgentSession("operator", session.ID)
	require.NoError(t, err)
	require.Equal(t, AgentSessionSuspended, restored.State)
	require.False(t, restored.Automation)
	require.Equal(t, "Open settings", restored.Goal)
	require.Equal(t, "android", restored.Context["platform"])
	require.Len(t, restored.Steering, 1)
	require.Contains(t, restored.Events[len(restored.Events)-1].Type, "restored")
	require.Greater(t, restored.Revision, oldRevision)
	_, err = restarted.ActOnAgentSession(ctx, "operator", session.ID, []AgentSessionAction{{Kind: "wait"}}, restored.Revision)
	require.ErrorIs(t, err, ErrAgentSessionState)

	resumed, err := restarted.ControlAgentSession("operator", session.ID, "resume")
	require.NoError(t, err)
	require.Equal(t, AgentSessionActive, resumed.State)
	require.True(t, resumed.Automation)
	_, err = restarted.ActOnAgentSession(ctx, "operator", session.ID, []AgentSessionAction{{Kind: "wait"}}, restored.Revision)
	require.ErrorIs(t, err, ErrAgentSessionStale)
	result, err := restarted.ActOnAgentSession(ctx, "operator", session.ID, []AgentSessionAction{{Kind: "wait"}}, resumed.Revision)
	require.NoError(t, err)
	require.Equal(t, "passed", result.Outcomes[0].Status)
}

func TestAgentSessionSteeringStopsBatchAtActionBoundary(t *testing.T) {
	svc, _ := sessionTestService(t)
	session, err := svc.CreateAgentSession(context.Background(), AgentSessionCreateInput{
		Owner: "operator", DeviceID: "session-device", Goal: "Wait twice", Modalities: []string{"state"},
	})
	require.NoError(t, err)
	_, events, unsubscribe, err := svc.SubscribeAgentSession("operator", session.ID, 0)
	require.NoError(t, err)
	defer unsubscribe()
	revision := sessionRevision(t, svc, "operator", session.ID)
	done := make(chan AgentSessionBatchResult, 1)
	go func() {
		result, _ := svc.ActOnAgentSession(context.Background(), "operator", session.ID, []AgentSessionAction{
			{Kind: "wait", Arguments: map[string]any{"settle_ms": float64(200)}},
			{Kind: "wait", Arguments: map[string]any{"settle_ms": float64(50)}},
		}, revision)
		done <- result
	}()
	for {
		select {
		case event := <-events:
			if event.Type == "action_started" && event.Detail["index"] == 0 {
				goto started
			}
		case <-time.After(2 * time.Second):
			t.Fatal("action did not start")
		}
	}
started:
	_, err = svc.SteerAgentSession("operator", session.ID, AgentSessionSteerInput{Instruction: "Actually use dark mode"})
	require.NoError(t, err)
	result := <-done
	require.Len(t, result.Outcomes, 2)
	require.Equal(t, "passed", result.Outcomes[0].Status)
	require.Equal(t, "not_executed", result.Outcomes[1].Status)
	require.Contains(t, result.Outcomes[1].Message, "steering")
	lastEvent := result.Session.Events[len(result.Session.Events)-1]
	require.Equal(t, "action_batch_stopped", lastEvent.Type)
	require.Equal(t, "steered", lastEvent.Detail["reason"])
	// Read the new revision; the next batch acknowledges the steering.
	nextRevision := sessionRevision(t, svc, "operator", session.ID)
	after, err := svc.ActOnAgentSession(context.Background(), "operator", session.ID, []AgentSessionAction{{Kind: "wait"}}, nextRevision)
	require.NoError(t, err)
	require.Equal(t, "passed", after.Outcomes[0].Status)
	require.NotNil(t, after.Session.Steering[0].ConsumedAt)
}

type steeringRunPlanner struct {
	mu           sync.Mutex
	worlds       []internalflows.AgentWorld
	firstStarted chan struct{}
	releaseFirst chan struct{}
	once         sync.Once
}

func (p *steeringRunPlanner) Plan(ctx context.Context, world internalflows.AgentWorld) (internalflows.AgentPlan, error) {
	p.mu.Lock()
	p.worlds = append(p.worlds, world)
	index := len(p.worlds) - 1
	p.mu.Unlock()
	if index == 0 {
		p.once.Do(func() { close(p.firstStarted) })
		select {
		case <-p.releaseFirst:
		case <-ctx.Done():
			return internalflows.AgentPlan{}, ctx.Err()
		}
		return internalflows.AgentPlan{StepKind: "key", Value: "KEYCODE_HOME"}, nil
	}
	return internalflows.AgentPlan{GoalMet: true}, nil
}

func (p *steeringRunPlanner) snapshot() []internalflows.AgentWorld {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]internalflows.AgentWorld(nil), p.worlds...)
}

func TestAgentSessionDelegatedRunConsumesSteeringAndHonorsPause(t *testing.T) {
	svc, _ := sessionTestService(t)
	ctx := context.Background()
	planner := &steeringRunPlanner{firstStarted: make(chan struct{}), releaseFirst: make(chan struct{})}
	svc.SetAgentPlanner(planner)
	session, err := svc.CreateAgentSession(ctx, AgentSessionCreateInput{
		Owner: "operator", DeviceID: "session-device", Goal: "Return home", Modalities: []string{"state", "semantics"},
	})
	require.NoError(t, err)
	_, events, unsubscribe, err := svc.SubscribeAgentSession("operator", session.ID, 0)
	require.NoError(t, err)
	defer unsubscribe()
	started, err := svc.StartAgentSessionRun(ctx, "operator", session.ID, AgentSessionRunInput{
		ExpectedRevision: sessionRevision(t, svc, "operator", session.ID), SkillAvailable: true,
	})
	require.NoError(t, err)
	require.NotEmpty(t, started.ActiveRunID)
	require.Len(t, started.Runs, 1)
	runID := started.ActiveRunID

	select {
	case <-planner.firstStarted:
	case <-time.After(3 * time.Second):
		t.Fatal("delegated run did not reach the planner")
	}
	_, err = svc.SteerAgentSession("operator", session.ID, AgentSessionSteerInput{Instruction: "Use the search bar"})
	require.NoError(t, err)
	paused, err := svc.ControlAgentSession("operator", session.ID, "pause")
	require.NoError(t, err)
	require.Equal(t, AgentSessionPaused, paused.State)
	close(planner.releaseFirst)

	// The first action completes, then the next iteration blocks on the pause
	// before consuming steering or calling the planner again.
	deadline := time.After(4 * time.Second)
	for {
		select {
		case event := <-events:
			if event.Type == "run_iteration" {
				goto iterationDone
			}
		case <-deadline:
			t.Fatal("delegated run did not finish its first iteration")
		}
	}
iterationDone:
	time.Sleep(150 * time.Millisecond)
	current, err := svc.GetAgentSession("operator", session.ID)
	require.NoError(t, err)
	require.Equal(t, AgentSessionPaused, current.State)
	require.NotEmpty(t, current.ActiveRunID, "run must stay suspended while paused")
	require.Len(t, planner.snapshot(), 1, "no second planner call while paused")
	require.Nil(t, current.Steering[0].ConsumedAt, "steering is not consumed while paused")

	resumed, err := svc.ControlAgentSession("operator", session.ID, "resume")
	require.NoError(t, err)
	require.Equal(t, AgentSessionActive, resumed.State)
	require.Eventually(t, func() bool {
		snapshot, getErr := svc.GetAgentSession("operator", session.ID)
		return getErr == nil && snapshot.ActiveRunID == "" && len(snapshot.Runs) == 1 && snapshot.Runs[0].State != "running"
	}, 5*time.Second, 20*time.Millisecond)
	final, err := svc.GetAgentSession("operator", session.ID)
	require.NoError(t, err)
	require.Equal(t, "unverified", final.Runs[0].Disposition)
	require.NotNil(t, final.Steering[0].ConsumedAt)
	worlds := planner.snapshot()
	require.Len(t, worlds, 2)
	require.Empty(t, worlds[0].Steering)
	require.Equal(t, []string{"Use the search bar"}, worlds[1].Steering)
	eventTypes := map[string]bool{}
	for _, event := range final.Events {
		eventTypes[event.Type] = true
	}
	require.True(t, eventTypes["run_started"])
	require.True(t, eventTypes["steering_consumed"])
	require.True(t, eventTypes["run_finished"])
	foundSummary := false
	for _, run := range final.Runs {
		if run.ID == runID {
			foundSummary = true
			require.Empty(t, run.Error)
		}
	}
	require.True(t, foundSummary)
}

type failingAgentPlanner struct{}

func (failingAgentPlanner) Plan(context.Context, internalflows.AgentWorld) (internalflows.AgentPlan, error) {
	return internalflows.AgentPlan{}, errors.New("planner fixture failure")
}

func TestAgentSessionRunSummarySurfacesFailedPlanningChapter(t *testing.T) {
	svc, _ := sessionTestService(t)
	svc.SetAgentPlanner(failingAgentPlanner{})
	ctx := context.Background()
	session, err := svc.CreateAgentSession(ctx, AgentSessionCreateInput{
		Owner: "operator", DeviceID: "session-device", Goal: "Inspect the app", Modalities: []string{"state", "semantics"},
	})
	require.NoError(t, err)
	_, err = svc.StartAgentSessionRun(ctx, "operator", session.ID, AgentSessionRunInput{
		ExpectedRevision: sessionRevision(t, svc, "operator", session.ID), SkillAvailable: true,
	})
	require.NoError(t, err)
	var final AgentSession
	require.Eventually(t, func() bool {
		snapshot, getErr := svc.GetAgentSession("operator", session.ID)
		if getErr != nil || len(snapshot.Runs) != 1 || snapshot.Runs[0].State == "running" {
			return false
		}
		final = snapshot
		return true
	}, 5*time.Second, 20*time.Millisecond)
	require.Equal(t, "failed", final.Runs[0].State)
	require.Contains(t, final.Runs[0].Error, "planner fixture failure")
	for _, event := range final.Events {
		if event.Type == "run_finished" {
			require.Contains(t, event.Detail["error"], "planner fixture failure")
		}
	}
}

func TestAgentSessionCompactProjectorsForLogsPropertyScreenshotAndCDP(t *testing.T) {
	fixture := &sessionFixture{Strategy: fakes.New("session-projection", strategy.StatusAvailable,
		strategy.CapInput, strategy.CapScreenshot, strategy.CapSemanticTree, strategy.CapDeviceLogs, strategy.CapProperty),
		logs:       "first\nalpha\nbeta\n",
		properties: map[string]any{"volume": float64(3), "power": "on"},
	}
	fixture.Declaration.Properties = []strategy.PropertyDescriptor{{Name: "volume", ValueType: "number"}, {Name: "power", ValueType: "string"}}
	fixture.Declaration.Capabilities[strategy.CapProperty] = strategy.Capability{Name: strategy.CapProperty, Status: strategy.StatusAvailable, StateClass: strategy.StateBearing}
	db, err := sql.Open("sqlite", "file:session-projection-"+t.Name()+"?mode=memory&cache=shared")
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	svc, err := NewWithDB(registry.New(fixture), db, evidenceRoots(t))
	require.NoError(t, err)
	svc.devices.Upsert(devicedomain.Record{ID: "session-device", StrategyID: fixture.ID(), Transport: "usb", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable})
	session, err := svc.CreateAgentSession(context.Background(), AgentSessionCreateInput{
		Owner: "operator", DeviceID: "session-device", Goal: "Inspect", Modalities: []string{"logs", "property", "screenshot"},
		Context: map[string]string{"package": "com.example.app"},
	})
	require.NoError(t, err)

	observation, err := svc.ObserveAgentSessionInput(context.Background(), "operator", session.ID, AgentSessionObserveInput{InlineImage: true})
	require.NoError(t, err)
	items := map[string]AgentSessionObservationItem{}
	for _, item := range observation.Modalities {
		items[item.Modality] = item
	}
	logsItem := items[strategy.ModalityLogs]
	require.Equal(t, "available", logsItem.Status, logsItem.Reason)
	require.Equal(t, "com.example.app", logsItem.Data["package"])
	require.Equal(t, 3, logsItem.Data["line_count"])
	require.Len(t, logsItem.Data["lines"].([]string), 3)

	propertyItem := items[strategy.ModalityProperty]
	require.Equal(t, "available", propertyItem.Status, propertyItem.Reason)
	props := propertyItem.Data["properties"].(map[string]any)
	require.Equal(t, float64(3), props["volume"])
	require.Equal(t, "on", props["power"])

	screenshotItem := items[strategy.ModalityScreenshot]
	require.Equal(t, "available", screenshotItem.Status, screenshotItem.Reason)
	require.NotEmpty(t, screenshotItem.Data["evidence_id"])
	require.Equal(t, 2, screenshotItem.Data["width"])
	require.Contains(t, screenshotItem.Data["inline_image"], "data:image/png;base64,")

	wsURL := newFakeCDPServer(t,
		`{"method":"Runtime.consoleAPICalled","params":{"type":"log","args":[{"type":"string","value":"hello from page"}]}}`,
	)
	consoleObservation, err := svc.ObserveAgentSessionInput(context.Background(), "operator", session.ID, AgentSessionObserveInput{
		Modalities: []string{"console"}, CDPEndpoint: wsURL,
	})
	require.NoError(t, err)
	consoleItem := consoleObservation.Modalities[0]
	require.Equal(t, "available", consoleItem.Status, consoleItem.Reason)
	require.Equal(t, 1, consoleItem.Data["event_count"])
	events := consoleItem.Data["events"].([]map[string]any)
	require.Equal(t, "console", events[0]["event"])

	// A live modality without its declared argument reports needs_argument.
	needs, err := svc.ObserveAgentSessionInput(context.Background(), "operator", session.ID, AgentSessionObserveInput{Modalities: []string{"logs"}})
	require.NoError(t, err)
	require.Equal(t, "available", needs.Modalities[0].Status, "session context supplies the exact package")

	noPackageSession, err := svc.CreateAgentSession(context.Background(), AgentSessionCreateInput{
		Owner: "operator", DeviceID: "session-device", Goal: "Inspect", Modalities: []string{"logs"},
	})
	require.NoError(t, err)
	needs, err = svc.ObserveAgentSessionInput(context.Background(), "operator", noPackageSession.ID, AgentSessionObserveInput{Modalities: []string{"logs"}})
	require.NoError(t, err)
	require.Equal(t, "needs_argument", needs.Modalities[0].Status)
}

func TestAgentSessionSkillAndWaitGraphDelegatedRun(t *testing.T) {
	svc, _ := sessionTestService(t)
	ctx := context.Background()
	session, err := svc.CreateAgentSession(ctx, AgentSessionCreateInput{
		Owner: "operator", DeviceID: "session-device", Goal: "complete the delegated wait workflow", Modalities: []string{"state"},
	})
	require.NoError(t, err)

	skill, err := svc.RunAgentSessionSkill(ctx, "operator", session.ID, "await-workflow", []AgentSessionAction{
		{Kind: "wait"}, {Kind: "wait"},
	}, session.Revision)
	require.NoError(t, err)
	require.Len(t, skill.Outcomes, 2)
	for _, outcome := range skill.Outcomes {
		require.Equal(t, "passed", outcome.Status, outcome.Message)
	}
	require.Greater(t, skill.Session.Revision, session.Revision)
	foundSkill := false
	for _, event := range skill.Session.Events {
		if event.Type == "skill_executed" {
			foundSkill = true
			require.Equal(t, "await-workflow", event.Detail["skill"])
		}
	}
	require.True(t, foundSkill, "skill execution must be recorded on the session")

	const steps = 3
	graph := map[string]any{
		"output": "verify",
		"nodes": []any{
			map[string]any{"id": "world", "type": LiveGraphObserverWorld},
			map[string]any{"id": "plan", "type": LiveGraphPolicyRules, "inputs": []any{"world"}, "config": map[string]any{
				"rules": []any{
					map[string]any{"when": map[string]any{"field": "history_length", "op": "gte", "value": steps}, "plan": map[string]any{"goal_met": true}},
					map[string]any{"when": map[string]any{"field": "history_length", "op": "lt", "value": steps}, "plan": map[string]any{"step_kind": "wait"}},
				},
			}},
			map[string]any{"id": "verify", "type": LiveGraphVerifierAction, "inputs": []any{"plan"}},
		},
	}
	started, err := svc.StartAgentSessionRun(ctx, "operator", session.ID, AgentSessionRunInput{
		ExpectedRevision: skill.Session.Revision, SkillAvailable: true,
		ObservationPreference: internalflows.ObservationSemanticFirst, MaxIterations: steps + 2,
		Graph: graph, ExpectScreenState: "on",
	})
	require.NoError(t, err)
	require.NotEmpty(t, started.ActiveRunID)
	require.Eventually(t, func() bool {
		current, getErr := svc.GetAgentSession("operator", session.ID)
		return getErr == nil && current.ActiveRunID == "" && len(current.Runs) == 1 && current.Runs[0].State != "running"
	}, 8*time.Second, 20*time.Millisecond)
	final, err := svc.GetAgentSession("operator", session.ID)
	require.NoError(t, err)
	require.Equal(t, "completed", final.Runs[0].State, final.Runs[0].Error)
	require.Equal(t, "passed", final.Runs[0].Disposition)
	require.True(t, final.Runs[0].GoalVerified)
	require.Equal(t, steps, final.Runs[0].ActionAttempts)
	require.Equal(t, steps, final.Runs[0].ActionCompletions)
}
