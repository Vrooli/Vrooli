package control

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/surfaceactivity"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/flows"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/fakes"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/registry"
)

func activityTurn(t *testing.T, svc *Service, binding DeviceTargetRunBinding) (Session, *surfaceactivity.Subscription) {
	t.Helper()
	ctx := t.Context()
	initial := svc.ListDeviceTargets(ctx, binding.Owner)[0]
	agent, err := svc.ShareDeviceTarget(ctx, binding, "", initial.ControlID)
	require.NoError(t, err)
	observed, lease, err := svc.DeviceTargetAgentSession(ctx, agent.ID)
	require.NoError(t, err)
	require.Equal(t, binding, observed)
	require.Empty(t, lease.LeaseToken)
	feed, err := svc.SubscribeDeviceTargetActivity(ctx, binding.TargetID, binding.Owner, func(_ context.Context, current DeviceTargetRunBinding) (bool, error) {
		return current == binding, nil
	})
	require.NoError(t, err)
	t.Cleanup(feed.Close)
	return lease, feed
}

func takeActivity(t *testing.T, sub *surfaceactivity.Subscription) surfaceactivity.Event {
	t.Helper()
	select {
	case event := <-sub.Events():
		require.True(t, event.Valid())
		return event
	default:
		t.Fatal("successful native input did not produce a live cue")
		return surfaceactivity.Event{}
	}
}

func TestDeviceTargetActivityReportsOnlySuccessfulContacts(t *testing.T) {
	svc, fake := newNativeWorkspaceFixture(t)
	binding := targetRun("alice")
	lease, feed := activityTurn(t, svc, binding)
	send := func(input DeviceTargetInput) error {
		return svc.InputDeviceTargetAgent(t.Context(), binding, lease.ID, input)
	}
	tap := workspaceTap(0, 1, 2, 2)
	require.NoError(t, send(tap))
	size := &surfaceactivity.Size{Width: 2, Height: 2}
	a, b := &surfaceactivity.Point{X: 0, Y: 1}, &surfaceactivity.Point{X: 1, Y: 0}
	require.Equal(t, surfaceactivity.Event{Kind: surfaceactivity.Tap, At: a, Size: size}, takeActivity(t, feed))
	swipe := tap
	swipe.Kind, swipe.EndX, swipe.EndY, swipe.DurationMS = "swipe", &b.X, &b.Y, 150
	require.NoError(t, send(swipe))
	require.Equal(t, surfaceactivity.Event{Kind: surfaceactivity.Swipe, At: a, To: b, Size: size}, takeActivity(t, feed))
	require.NoError(t, send(DeviceTargetInput{Kind: "home"}))
	require.Equal(t, surfaceactivity.Event{Kind: surfaceactivity.Key}, takeActivity(t, feed))
	require.Len(t, fake.Calls(), 3)
	require.ErrorIs(t, send(workspaceTap(0, 1, 3, 2)), ErrDeviceTargetFrame)
	require.ErrorIs(t, send(DeviceTargetInput{Kind: "text"}), ErrDeviceTargetInput)
	fake.ActuateErr = errors.New("delivery uncertain")
	require.Error(t, send(tap))
	require.Empty(t, feed.Events())

	fake.ActuateErr = nil
	fake.readScreen = func() strategy.DeviceState {
		return strategy.DeviceState{ScreenState: "on", LockState: "locked"}
	}
	require.ErrorIs(t, send(tap), ErrDeviceTargetUnavailable)
	requireClosedActivity(t, feed)
	ready := func(context.Context, DeviceTargetRunBinding) (bool, error) { return true, nil }
	_, err := svc.SubscribeDeviceTargetActivity(t.Context(), lease.DeviceID, binding.Owner, ready)
	require.ErrorIs(t, err, ErrDeviceTargetUnavailable)
	fake.readScreen = nil
	state, err := svc.GetDeviceTarget(t.Context(), lease.DeviceID, binding.Owner)
	require.NoError(t, err)
	require.True(t, state.CanObserve)
	live, err := svc.SubscribeDeviceTargetActivity(t.Context(), lease.DeviceID, binding.Owner, ready)
	require.NoError(t, err)
	defer live.Close()
	require.Empty(t, live.Events())
	fake.readScreen = func() strategy.DeviceState {
		return strategy.DeviceState{ScreenState: "off", LockState: "unlocked"}
	}
	_, err = svc.GetDeviceTarget(t.Context(), lease.DeviceID, binding.Owner)
	require.NoError(t, err)
	requireClosedActivity(t, live)
}

func requireClosedActivity(t *testing.T, feed *surfaceactivity.Subscription) {
	t.Helper()
	select {
	case <-feed.Done():
	case <-time.After(time.Second):
		t.Fatal("activity outlived its turn")
	}
	require.Empty(t, feed.Events())
}

func TestDeviceTargetActivityBoundToTurn(t *testing.T) {
	ctx := t.Context()
	svc, fake := newNativeWorkspaceFixture(t)
	binding := targetRun("alice")
	lease, feed := activityTurn(t, svc, binding)
	verify := func(context.Context, DeviceTargetRunBinding) (bool, error) {
		t.Fatal("unbound viewer reached run authority")
		return false, nil
	}
	for _, owner := range []string{"", "other"} {
		_, err := svc.SubscribeDeviceTargetActivity(ctx, lease.DeviceID, owner, verify)
		require.ErrorIs(t, err, ErrDeviceTargetLease)
	}
	_, err := svc.SubscribeDeviceTargetActivity(ctx, lease.DeviceID, binding.Owner, nil)
	require.ErrorIs(t, err, ErrDeviceTargetLease)
	fake.readScreen = func() strategy.DeviceState {
		t.Fatal("activity performed a separate screen observation")
		return strategy.DeviceState{}
	}
	unavailable := func(context.Context, DeviceTargetRunBinding) (bool, error) { return false, errors.New("denied") }
	_, err = svc.SubscribeDeviceTargetActivity(ctx, lease.DeviceID, binding.Owner, unavailable)
	require.ErrorIs(t, err, ErrDeviceTargetUnavailable)
	fake.readScreen = nil
	// Exercise a slow viewer. The queued contacts must also disappear on takeover.
	for range 15 {
		require.NoError(t, svc.InputDeviceTargetAgent(ctx, binding, lease.ID, DeviceTargetInput{Kind: "back"}))
	}
	require.Less(t, len(feed.Events()), 15)
	var returned DeviceTarget
	_, err = svc.SubscribeDeviceTargetActivity(ctx, lease.DeviceID, binding.Owner, func(ctx context.Context, granted DeviceTargetRunBinding) (bool, error) {
		claim, err := svc.TakeDeviceTarget(ctx, lease.DeviceID, binding.Owner, lease.ID)
		require.NoError(t, err)
		requireClosedActivity(t, feed)
		_, err = svc.SubscribeDeviceTargetActivity(ctx, lease.DeviceID, binding.Owner, verify)
		require.ErrorIs(t, err, ErrDeviceTargetLease)
		returned, err = svc.ReturnDeviceTarget(ctx, granted, claim.LeaseToken, claim.ControlID)
		require.NoError(t, err)
		return true, nil
	})
	require.ErrorIs(t, err, ErrDeviceTargetLease)
	fresh, err := svc.SubscribeDeviceTargetActivity(ctx, lease.DeviceID, binding.Owner, func(context.Context, DeviceTargetRunBinding) (bool, error) { return true, nil })
	require.NoError(t, err)
	defer fresh.Close()
	svc.presentDeviceActivity(ctx, lease, surfaceactivity.Event{Kind: surfaceactivity.Key})
	svc.setActivityDisplay(lease.DeviceID, lease.ID, false)
	require.Empty(t, fresh.Events())
	require.NoError(t, svc.InputDeviceTargetAgent(ctx, binding, returned.ControlID, DeviceTargetInput{Kind: "home"}))
	require.Equal(t, surfaceactivity.Key, takeActivity(t, fresh).Kind)
	require.NoError(t, svc.RevokeDeviceTargetAgent(ctx, binding, returned.ControlID))
	requireClosedActivity(t, fresh)
}

func TestDeviceTargetActivityExpiry(t *testing.T) {
	svc, _ := newNativeWorkspaceFixture(t)
	binding := targetRun("alice")
	binding.ExpiresAt = time.Now().Add(200 * time.Millisecond)
	_, sub := activityTurn(t, svc, binding)
	requireClosedActivity(t, sub)
}

func TestDeviceTargetActivityAgentEngineReusesOnlyExactTurn(t *testing.T) {
	ctx := t.Context()
	svc, fake := newNativeWorkspaceFixture(t)
	binding := targetRun("alice")
	lease, sub := activityTurn(t, svc, binding)
	run := func(ctx context.Context) (AgentRun, error) {
		return svc.StartAgentWithPlanningMode(ctx, "return_home", lease.DeviceID, "fixture", true, false,
			flows.DefaultAgentPolicy(), false, AgentOutcomeAssertions{}, AgentPlanningDirect)
	}
	allowed := WithAgentEffectAuthority(ctx, func(context.Context) error { return nil })
	_, err := run(WithAgentExecutionSession(ctx, lease))
	require.ErrorIs(t, err, ErrDeviceTargetLease)
	copy := lease
	copy.Verifier = "forged"
	_, err = run(WithAgentExecutionSession(allowed, copy))
	require.ErrorIs(t, err, ErrDeviceTargetLease)
	require.Empty(t, fake.Calls())
	require.Empty(t, sub.Events())

	agent := WithAgentExecutionSession(allowed, lease)
	result, err := run(agent)
	require.NoError(t, err)
	require.Len(t, fake.Calls(), 1, "%+v", result.Result.Chapters)
	require.Equal(t, "KEYCODE_HOME", fake.Calls()[0].Key.Key)
	require.Equal(t, surfaceactivity.Event{Kind: surfaceactivity.Key}, takeActivity(t, sub))
	_, held, err := svc.DeviceTargetAgentSession(ctx, lease.DeviceID)
	require.NoError(t, err)
	require.Equal(t, lease, held)
	// An attached context grants no public bearer or alternate operation.
	_, err = svc.ActuateDevice(agent, lease.DeviceID, "fixture", "", DirectActuation{Text: "forbidden"})
	require.Error(t, err)
	human, err := svc.TakeDeviceTarget(ctx, lease.DeviceID, binding.Owner, lease.ID)
	require.NoError(t, err)
	requireClosedActivity(t, sub)
	_, err = svc.ReturnDeviceTarget(ctx, binding, human.LeaseToken, human.ControlID)
	require.NoError(t, err)
	_, err = run(agent)
	require.ErrorIs(t, err, ErrDeviceTargetLease)
	require.Len(t, fake.Calls(), 1)
}

type activitySemanticAndroid struct{ *streamSemanticAgentFixture }

func (a activitySemanticAndroid) Enumerate(ctx context.Context) ([]strategy.Device, error) {
	return (&nativeWorkspaceFixture{Strategy: a.Strategy}).Enumerate(ctx)
}

func TestDeviceTargetActivitySemanticAgent(t *testing.T) {
	adapter := activitySemanticAndroid{&streamSemanticAgentFixture{semanticAgentFixture: &semanticAgentFixture{semanticSnapshotFixture: &semanticSnapshotFixture{Strategy: fakes.New("android-adb", strategy.StatusAvailable, strategy.CapSemanticTree, strategy.CapScreenshot, strategy.CapInput)}}}}
	svc := New(registry.New(adapter))
	t.Cleanup(func() { _ = svc.QuiesceObservers(context.Background()) })
	lease, sub := activityTurn(t, svc, targetRun("owner"))
	ctx := WithAgentExecutionSession(WithAgentEffectAuthority(t.Context(), func(context.Context) error { return nil }), lease)
	svc.SetAgentPlanner(&sequenceAgentPlanner{plans: []flows.AgentPlan{
		{StepKind: "semantic-target", Action: "Settings"}, {StepKind: "key", Value: "KEYCODE_A"},
		{StepKind: "key", Value: "KEYCODE_B"}, {StepKind: "scroll-to", Value: "down"}, {GoalMet: true},
	}})
	result, err := svc.StartAgent(ctx, "exercise the local fixture", lease.DeviceID, "test", true)
	require.NoError(t, err)
	require.Len(t, adapter.Calls(), 4, "%+v", result.Result.Chapters)
	require.Equal(t, surfaceactivity.Event{Kind: surfaceactivity.Tap, At: &surfaceactivity.Point{X: 50, Y: 45}}, takeActivity(t, sub))
	require.Equal(t, surfaceactivity.Event{Kind: surfaceactivity.Typing}, takeActivity(t, sub))
	require.Equal(t, surfaceactivity.Event{Kind: surfaceactivity.Scroll}, takeActivity(t, sub))
	require.Empty(t, sub.Events(), "a typing cue cannot disclose individual letters")
	require.Equal(t, 1, adapter.snapshotResolutions)
	require.Zero(t, adapter.frameObservations)
	require.Equal(t, 5, adapter.calls, "one initial observation plus each normal verification")
}
func TestDeviceTargetActivitySensitiveFields(t *testing.T) {
	for _, item := range []strategy.SemanticElement{
		{Text: "Password"}, {Description: "enter_pin"}, {Text: "Pay"}, {Text: "Grant access"}, {Text: "Buy"}, {Editable: true}, {TextRedacted: true},
	} {
		item.ResourceID, item.Enabled, item.Clickable = "neutral", true, true
		snapshot := &strategy.SemanticSnapshot{Elements: []strategy.SemanticElement{item}}
		require.False(t, safeActivityTarget(snapshot, item.ResourceID))
		snapshot.Elements[0].Focused = true
		require.False(t, safeActivityTarget(snapshot, ""))
	}
	require.False(t, safeActivityTarget(nil, "unknown"))
}

func TestDeviceTargetActivityRefusesChangedTrust(t *testing.T) {
	svc, remote, phone := pairedPhone(t)
	ctx := t.Context()
	svc.Devices(ctx)
	binding := targetRun("owner")
	binding.TargetID = localUSB
	session, sub := activityTurn(t, svc, binding)
	check := func(context.Context, DeviceTargetRunBinding) (bool, error) { return true, nil }
	remote.gets = nil
	_, err := svc.SubscribeDeviceTargetActivity(ctx, localUSB, "other", check)
	require.ErrorIs(t, err, ErrDeviceTargetLease)
	require.Empty(t, remote.gets, "wrong owner reached Bridge")
	remote.device.HostNodeID = "moved"
	_, err = svc.SubscribeDeviceTargetActivity(ctx, localUSB, binding.Owner, check)
	require.ErrorIs(t, err, ErrDeviceTargetUnavailable)
	require.Equal(t, []string{remote.device.ID}, remote.gets)
	requireClosedActivity(t, sub)
	require.Error(t, svc.InputDeviceTargetAgent(ctx, binding, session.ID, DeviceTargetInput{Kind: "home"}))
	require.Empty(t, phone.Calls())
}

func TestDeviceTargetActivityAuthorityAndClientCancellation(t *testing.T) {
	svc, _ := newNativeWorkspaceFixture(t)
	binding := targetRun("owner")
	lease, held := activityTurn(t, svc, binding)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	watcher, err := svc.SubscribeDeviceTargetActivity(ctx, lease.DeviceID, binding.Owner, func(context.Context, DeviceTargetRunBinding) (bool, error) { return true, nil })
	require.NoError(t, err)
	cancel()
	requireClosedActivity(t, watcher)
	require.NoError(t, svc.InputDeviceTargetAgent(t.Context(), binding, lease.ID, DeviceTargetInput{Kind: "home"}))
	require.Equal(t, surfaceactivity.Key, takeActivity(t, held).Kind)
	_, err = svc.SubscribeDeviceTargetActivity(t.Context(), lease.DeviceID, binding.Owner, func(context.Context, DeviceTargetRunBinding) (bool, error) { return false, nil })
	require.ErrorIs(t, err, ErrDeviceTargetLease)
	requireClosedActivity(t, held)
}
