package control

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/androidinput"
	devicedomain "github.com/vrooli/vrooli/scenarios/device-control/api/internal/devices"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/fakes"
	strategyregistry "github.com/vrooli/vrooli/scenarios/device-control/api/strategy/registry"

	"github.com/stretchr/testify/require"
)

const deviceTargetTestID = "android-5a9e"
const deviceTargetTestAVD = "emulator-avd-0123456789abcdef0123456789abcdef"

type nativeWorkspaceFixture struct {
	*fakes.Strategy
	tapEntered chan struct{}
	tapDrain   chan struct{}
	readScreen func() strategy.DeviceState
	rotation   func() (string, error)
}

func (f *nativeWorkspaceFixture) Enumerate(context.Context) ([]strategy.Device, error) {
	return []strategy.Device{{
		ID: deviceTargetTestID, Serial: deviceTargetTestAVD, Endpoint: "emulator-1234", Model: "Fixture phone",
		StrategyID: f.ID(), Transport: "emulator", Health: strategy.StatusAvailable, ObservedAt: time.Now().UTC(),
	}}, nil
}

func (f *nativeWorkspaceFixture) ReadState(context.Context) (strategy.DeviceState, error) {
	if f.readScreen != nil {
		return f.readScreen(), nil
	}
	return strategy.DeviceState{ScreenState: "on", LockState: "unlocked", ForegroundPackage: "com.private.app"}, nil
}

func (f *nativeWorkspaceFixture) ReadDisplayRotation(context.Context) (string, error) {
	if f.rotation != nil {
		return f.rotation()
	}
	return "0", nil
}

func (f *nativeWorkspaceFixture) Actuate(ctx context.Context, event strategy.Actuation) error {
	if f.tapEntered != nil {
		close(f.tapEntered)
		<-ctx.Done()
		<-f.tapDrain
		return ctx.Err()
	}
	return f.Strategy.Actuate(ctx, event)
}

func newNativeWorkspaceFixture(t *testing.T) (*Service, *nativeWorkspaceFixture) {
	t.Helper()
	fake := &nativeWorkspaceFixture{Strategy: fakes.New("android-adb", strategy.StatusAvailable, strategy.CapInput, strategy.CapScreenshot)}
	svc := New(strategyregistry.New(fake))
	t.Cleanup(func() { _ = svc.QuiesceObservers(context.Background()) })
	return svc, fake
}

func workspaceTap(x, y, width, height int) DeviceTargetInput {
	return DeviceTargetInput{Kind: "tap", X: &x, Y: &y, Width: width, Height: height}
}

func TestDeviceTargetFollowsInventoryAndObservesWithoutClaim(t *testing.T) {
	ctx := t.Context()
	svc, fake := newNativeWorkspaceFixture(t)
	targets := svc.ListDeviceTargets(ctx, "owner-a")
	require.Len(t, targets, 1)
	require.NotEmpty(t, targets[0].ControlID)
	require.Equal(t, &DeviceTargetController{
		ID: "android-touch", Name: "Touch controls", Kind: "virtual", Layout: "touch", Actions: touchControllerActions,
	}, targets[0].Controller)
	targets[0].Controller = nil
	targets[0].ControlID = ""
	require.Equal(t, DeviceTarget{ID: deviceTargetTestID, Name: "Fixture phone", Kind: "emulator", Availability: "ready", Driver: "idle", CanObserve: true, CanControl: true}, targets[0])

	agent, err := svc.AcquireContext(ctx, deviceTargetTestID, "run-one", time.Minute)
	require.NoError(t, err)
	state, err := svc.GetDeviceTarget(ctx, deviceTargetTestID, "owner-a")
	require.NoError(t, err)
	require.Equal(t, "human", state.Driver)
	require.Empty(t, state.ControlID)
	require.Equal(t, "on", state.ScreenState)
	require.Equal(t, "unlocked", state.LockState)

	frame, err := svc.ObserveDeviceTarget(ctx, deviceTargetTestID)
	require.NoError(t, err)
	require.Equal(t, "image/png", frame.MediaType)
	require.Equal(t, 2, frame.Width)
	require.Len(t, svc.ListLiveSessions(), 1)
	require.Empty(t, fake.Calls())
	require.Empty(t, auditRecords(t, svc))

	_, err = svc.ClaimDeviceTarget(ctx, deviceTargetTestID, "owner-a", "")
	require.ErrorIs(t, err, ErrDeviceTargetBusy)
	_, err = svc.ReleaseContext(ctx, agent.ID)
	require.NoError(t, err)

	record, found := svc.devices.Get(deviceTargetTestID)
	require.True(t, found)
	record.HostNodeID = "bridge-owned-host"
	svc.devices.Upsert(record)
	_, err = svc.ObserveDeviceTarget(ctx, deviceTargetTestID)
	require.ErrorIs(t, err, ErrDeviceTargetUnknown)
}

func TestDeviceTargetLeaseBindsTargetActorAndNativeTap(t *testing.T) {
	ctx := t.Context()
	svc, fake := newNativeWorkspaceFixture(t)
	svc.ListDeviceTargets(ctx, "owner-a")
	claim, err := svc.ClaimDeviceTarget(ctx, deviceTargetTestID, "owner-a", "")
	require.NoError(t, err)
	require.NotEmpty(t, claim.ControlID)
	require.NotEmpty(t, claim.LeaseToken)
	require.NotEqual(t, claim.ControlID, claim.LeaseToken)
	renewed, err := svc.ClaimDeviceTarget(ctx, deviceTargetTestID, "owner-a", claim.LeaseToken)
	require.NoError(t, err)
	require.Equal(t, claim.ControlID, renewed.ControlID)
	require.Equal(t, claim.LeaseToken, renewed.LeaseToken)
	require.True(t, renewed.LeaseExpires.After(*claim.LeaseExpires))

	state, err := svc.GetDeviceTarget(ctx, deviceTargetTestID, "owner-b")
	require.NoError(t, err)
	require.Empty(t, state.ControlID)
	require.Nil(t, state.LeaseExpires)
	require.ErrorIs(t, svc.ReleaseDeviceTarget(ctx, deviceTargetTestID, "owner-b", claim.LeaseToken), ErrDeviceTargetLease)
	require.ErrorIs(t, svc.InputDeviceTarget(ctx, "wrong-device", "owner-a", claim.LeaseToken, workspaceTap(1, 1, 2, 2)), ErrDeviceTargetLease)
	require.ErrorIs(t, svc.InputDeviceTarget(ctx, deviceTargetTestID, "owner-b", claim.LeaseToken, workspaceTap(1, 1, 2, 2)), ErrDeviceTargetLease)
	require.Error(t, svc.ValidateLease(ctx, deviceTargetTestID, claim.LeaseToken))
	require.Error(t, svc.ValidateObservationLease(ctx, deviceTargetTestID, claim.LeaseToken))
	require.ErrorIs(t, svc.InputDeviceTarget(ctx, deviceTargetTestID, "owner-a", claim.LeaseToken, workspaceTap(2, 1, 2, 2)), ErrDeviceTargetInput)
	require.ErrorIs(t, svc.InputDeviceTarget(ctx, deviceTargetTestID, "owner-a", claim.LeaseToken, workspaceTap(1, 1, 3, 2)), ErrDeviceTargetFrame)
	require.Empty(t, fake.Calls())

	require.NoError(t, svc.InputDeviceTarget(ctx, deviceTargetTestID, "owner-a", claim.LeaseToken, workspaceTap(1, 0, 2, 2)))
	require.Len(t, fake.Calls(), 1)
	require.Equal(t, &strategy.PointerEvent{Kind: "tap", X: 1, Y: 0}, fake.Calls()[0].Pointer)
	require.Equal(t, "device-target-tap", auditRecords(t, svc)[0].Verb)
	require.Empty(t, auditRecords(t, svc)[0].Details)
	require.NoError(t, svc.ReleaseDeviceTarget(ctx, deviceTargetTestID, "owner-a", claim.LeaseToken))

	next, err := svc.ClaimDeviceTarget(ctx, deviceTargetTestID, "owner-b", "")
	require.NoError(t, err)
	require.NotEqual(t, claim.ControlID, next.ControlID)
	require.ErrorIs(t, svc.ReleaseDeviceTarget(ctx, deviceTargetTestID, "owner-a", claim.LeaseToken), ErrDeviceTargetLease)
	require.ErrorIs(t, svc.InputDeviceTarget(ctx, deviceTargetTestID, "owner-a", claim.LeaseToken, workspaceTap(0, 0, 2, 2)), ErrDeviceTargetLease)
}

func TestDeviceTargetReportsUncertainInputWithoutRetry(t *testing.T) {
	ctx := t.Context()
	svc, fake := newNativeWorkspaceFixture(t)
	svc.ListDeviceTargets(ctx, "owner-a")
	claim, err := svc.ClaimDeviceTarget(ctx, deviceTargetTestID, "owner-a", "")
	require.NoError(t, err)
	fake.ActuateErr = androidinput.ErrUncertainDelivery
	err = svc.InputDeviceTarget(ctx, deviceTargetTestID, "owner-a", claim.LeaseToken, workspaceTap(1, 0, 2, 2))
	require.ErrorIs(t, err, ErrDeviceTargetInputUncertain)
	require.Len(t, fake.Calls(), 1)
	require.Equal(t, "failed_uncertain", auditRecords(t, svc)[0].Outcome)
}

func TestDeviceTargetWithholdsFramesAndInputWhenScreenLocks(t *testing.T) {
	ctx := t.Context()
	svc, fake := newNativeWorkspaceFixture(t)
	svc.ListDeviceTargets(ctx, "owner-a")
	claim, err := svc.ClaimDeviceTarget(ctx, deviceTargetTestID, "owner-a", "")
	require.NoError(t, err)
	fake.readScreen = func() strategy.DeviceState {
		return strategy.DeviceState{ScreenState: "off", LockState: "locked"}
	}
	state, err := svc.GetDeviceTarget(ctx, deviceTargetTestID, "owner-a")
	require.NoError(t, err)
	require.Equal(t, "ready", state.Availability)
	require.Equal(t, "locked", state.LockState)
	require.False(t, state.CanObserve)
	require.False(t, state.CanControl)
	require.Equal(t, claim.ControlID, state.ControlID)

	frame, err := svc.ObserveDeviceTarget(ctx, deviceTargetTestID)
	require.ErrorIs(t, err, ErrDeviceTargetUnavailable)
	require.Empty(t, frame.Bytes)
	require.ErrorIs(t, svc.InputDeviceTarget(ctx, deviceTargetTestID, "owner-a", claim.LeaseToken, workspaceTap(1, 1, 2, 2)), ErrDeviceTargetUnavailable)
	for _, kind := range []string{"back", "home", "up", "down", "left", "right", "select"} {
		require.ErrorIs(t, svc.InputDeviceTarget(ctx, deviceTargetTestID, "owner-a", claim.LeaseToken, DeviceTargetInput{Kind: kind}), ErrDeviceTargetUnavailable)
	}
	require.Empty(t, fake.Calls())
	require.NoError(t, svc.ReleaseDeviceTarget(ctx, deviceTargetTestID, "owner-a", claim.LeaseToken))
	_, err = svc.ClaimDeviceTarget(ctx, deviceTargetTestID, "owner-a", "")
	require.ErrorIs(t, err, ErrDeviceTargetUnavailable)
}

func TestDeviceTargetSendsDirectionalRemoteKeysThroughCurrentLease(t *testing.T) {
	ctx := t.Context()
	svc, fake := newNativeWorkspaceFixture(t)
	svc.ListDeviceTargets(ctx, "owner-a")
	claim, err := svc.ClaimDeviceTarget(ctx, deviceTargetTestID, "owner-a", "")
	require.NoError(t, err)
	require.ErrorIs(t, svc.InputDeviceTarget(ctx, deviceTargetTestID, "owner-b", claim.LeaseToken, DeviceTargetInput{Kind: "select"}), ErrDeviceTargetLease)
	for _, kind := range []string{"up", "down", "left", "right", "select"} {
		require.NoError(t, svc.InputDeviceTarget(ctx, deviceTargetTestID, "owner-a", claim.LeaseToken, DeviceTargetInput{Kind: kind}))
	}
	calls := fake.Calls()
	require.Len(t, calls, 5)
	for index, code := range []string{"KEYCODE_DPAD_UP", "KEYCODE_DPAD_DOWN", "KEYCODE_DPAD_LEFT", "KEYCODE_DPAD_RIGHT", "KEYCODE_DPAD_CENTER"} {
		require.NotNil(t, calls[index].Key)
		require.Equal(t, code, calls[index].Key.Key)
	}
}

func TestDeviceTargetSendsVolumeThroughCurrentRemoteRoute(t *testing.T) {
	ctx := t.Context()
	screen := &nativeWorkspaceFixture{Strategy: fakes.New("android-adb", strategy.StatusAvailable, strategy.CapInput, strategy.CapScreenshot)}
	remote := &volumeRemoteFixture{}
	svc := New(strategyregistry.New(screen, remote))
	t.Cleanup(func() { _ = svc.QuiesceObservers(context.Background()) })
	svc.ListDeviceTargets(ctx, "owner-a")
	claim, err := svc.ClaimDeviceTarget(ctx, deviceTargetTestID, "owner-a", "")
	require.NoError(t, err)

	record, found := svc.devices.Get(deviceTargetTestID)
	require.True(t, found)
	profile := strategy.DeviceTransport{
		StrategyID: remote.ID(), Name: "remote", Health: strategy.StatusAvailable, Role: "relative-key-actuation",
		Operations: []string{"volume-down", "volume-up", "mute"}, ObservedAt: strategy.TimePtr(time.Now().UTC()),
		Capabilities: map[string]strategy.Capability{strategy.CapMedia: {Status: strategy.StatusAvailable}},
	}
	record.Transports = append(record.Transports, profile)
	svc.devices.Upsert(record)
	controller := svc.deviceTargetView(t.Context(), record, "owner-a").Controller
	require.NotNil(t, controller)
	require.Equal(t, "tv-remote", controller.Layout)
	require.Contains(t, controller.Actions, DeviceTargetControllerAction{ID: "volume-down", Label: "Volume down"})
	screen.readScreen = func() strategy.DeviceState {
		return strategy.DeviceState{ScreenState: "off", LockState: "locked"}
	}
	input := func(owner, token, kind string) error {
		return svc.InputDeviceTarget(ctx, record.ID, owner, token, DeviceTargetInput{Kind: kind})
	}
	require.ErrorIs(t, input("owner-b", claim.LeaseToken, "volume-down"), ErrDeviceTargetLease)
	require.ErrorIs(t, input("owner-a", "", "mute"), ErrDeviceTargetLease)

	for _, action := range profile.Operations {
		require.NoError(t, input("owner-a", claim.LeaseToken, action))
	}
	require.Empty(t, remote.calls)
	calls := screen.Calls()
	require.Len(t, calls, len(profile.Operations))
	for i, key := range []string{"KEYCODE_VOLUME_DOWN", "KEYCODE_VOLUME_UP", "KEYCODE_VOLUME_MUTE"} {
		require.Equal(t, &strategy.KeyEvent{Kind: "press", Key: key}, calls[i].Key)
	}

	for _, transport := range record.Transports {
		if transport.StrategyID == "android-adb" {
			transport.Capabilities[strategy.CapInput] = strategy.Capability{Status: strategy.StatusUnavailable}
		}
	}
	svc.devices.Upsert(record)
	for _, action := range profile.Operations {
		require.NoError(t, input("owner-a", claim.LeaseToken, action))
	}
	require.Len(t, screen.Calls(), len(profile.Operations))
	require.Len(t, remote.calls, len(profile.Operations))
	audits := auditRecords(t, svc)
	require.Len(t, audits, 2*len(profile.Operations))
	for i, action := range profile.Operations {
		audit := audits[len(profile.Operations)-1-i]
		require.Equal(t, action, remote.calls[i].Action)
		require.NotEmpty(t, remote.calls[i].CausationID)
		require.Equal(t, remote.calls[i].CausationID, audit.CausationID)
		require.Equal(t, "device-target-"+action, audit.Verb)
		require.Equal(t, "remote", audit.Transport)
		require.Equal(t, claim.ControlID, audit.LeaseID)
	}

	index := len(record.Transports) - 1
	record.Transports[index].Operations = []string{"volume-down"}
	svc.devices.Upsert(record)
	controller = svc.deviceTargetView(t.Context(), record, "owner-a").Controller
	require.Contains(t, controller.Actions, DeviceTargetControllerAction{ID: "volume-down", Label: "Volume down"})
	require.NotContains(t, controller.Actions, DeviceTargetControllerAction{ID: "mute", Label: "Mute"})
	require.ErrorIs(t, input("owner-a", claim.LeaseToken, "mute"), ErrDeviceTargetUnavailable)
	record.Transports[index].ObservedAt = strategy.TimePtr(time.Now().Add(-time.Hour))
	svc.devices.Upsert(record)
	require.ErrorIs(t, input("owner-a", claim.LeaseToken, "volume-down"), ErrDeviceTargetUnavailable)
	require.Len(t, remote.calls, len(profile.Operations))

	require.NoError(t, svc.ReleaseDeviceTarget(ctx, record.ID, "owner-a", claim.LeaseToken))
	require.ErrorIs(t, input("owner-a", claim.LeaseToken, "volume-down"), ErrDeviceTargetLease)
}

func TestDeviceTargetSwipeRequiresStableFreshGeometry(t *testing.T) {
	ctx := t.Context()
	svc, fake := newNativeWorkspaceFixture(t)
	svc.ListDeviceTargets(ctx, "owner-a")
	claim, err := svc.ClaimDeviceTarget(ctx, deviceTargetTestID, "owner-a", "")
	require.NoError(t, err)
	zero, one := 0, 1
	swipe := DeviceTargetInput{Kind: "swipe", X: &zero, Y: &zero, EndX: &one, EndY: &one, Width: 2, Height: 2, DurationMS: 180}
	send := func() error {
		return svc.InputDeviceTarget(ctx, deviceTargetTestID, "owner-a", claim.LeaseToken, swipe)
	}
	rotations := []string{"0", "2"}
	fake.rotation = func() (string, error) {
		value := rotations[0]
		rotations = rotations[1:]
		return value, nil
	}
	require.ErrorIs(t, send(), ErrDeviceTargetFrame)
	require.Empty(t, rotations)
	fake.rotation = func() (string, error) { return "", errors.New("rotation unavailable") }
	require.ErrorIs(t, send(), ErrDeviceTargetUnavailable)
	fake.rotation = func() (string, error) { return "0", nil }
	swipe.Width = 3
	require.ErrorIs(t, send(), ErrDeviceTargetFrame)
	require.Empty(t, fake.Calls())
	require.Empty(t, auditRecords(t, svc))
}

func TestDeviceTargetDiscardsFrameWhenKeyguardChangesDuringCapture(t *testing.T) {
	ctx := t.Context()
	svc, fake := newNativeWorkspaceFixture(t)
	svc.ListDeviceTargets(ctx, "owner-a")
	screenReads := 0
	fake.readScreen = func() strategy.DeviceState {
		screenReads++
		if screenReads == 1 {
			return strategy.DeviceState{ScreenState: "on", LockState: "unlocked"}
		}
		return strategy.DeviceState{ScreenState: "on", LockState: "locked"}
	}
	frame, err := svc.ObserveDeviceTarget(ctx, deviceTargetTestID)
	require.ErrorIs(t, err, ErrDeviceTargetUnavailable)
	require.Empty(t, frame.Bytes)
	require.Equal(t, 2, screenReads)
}

func TestDeviceTargetReleaseCancelsInputAndFencesUntilDrain(t *testing.T) {
	ctx := t.Context()
	svc, fake := newNativeWorkspaceFixture(t)
	fake.tapEntered = make(chan struct{})
	fake.tapDrain = make(chan struct{})
	var releaseDrain sync.Once
	defer releaseDrain.Do(func() { close(fake.tapDrain) })
	svc.ListDeviceTargets(ctx, "owner-a")
	claim, err := svc.ClaimDeviceTarget(ctx, deviceTargetTestID, "owner-a", "")
	require.NoError(t, err)

	done := make(chan error, 1)
	go func() {
		done <- svc.InputDeviceTarget(ctx, deviceTargetTestID, "owner-a", claim.LeaseToken, workspaceTap(0, 0, 2, 2))
	}()
	select {
	case <-fake.tapEntered:
	case <-time.After(time.Second):
		t.Fatal("the native adapter did not receive the first input")
	}
	require.ErrorIs(t, svc.InputDeviceTarget(ctx, deviceTargetTestID, "owner-a", claim.LeaseToken, workspaceTap(0, 0, 2, 2)), ErrDeviceTargetLease)
	require.ErrorIs(t, svc.InputDeviceTarget(ctx, deviceTargetTestID, "owner-a", claim.LeaseToken, DeviceTargetInput{Kind: "home"}), ErrDeviceTargetLease)
	require.NoError(t, svc.ReleaseDeviceTarget(ctx, deviceTargetTestID, "owner-a", claim.LeaseToken))
	_, err = svc.AcquireContext(ctx, deviceTargetTestID, "agent", time.Minute)
	require.ErrorIs(t, err, ErrDeviceTargetBusy)
	_, err = svc.ClaimDeviceTarget(ctx, deviceTargetTestID, "owner-b", "")
	require.ErrorIs(t, err, ErrDeviceTargetBusy)
	releaseDrain.Do(func() { close(fake.tapDrain) })
	select {
	case err := <-done:
		require.ErrorIs(t, err, ErrDeviceTargetLease)
	case <-time.After(time.Second):
		t.Fatal("the adapter did not drain after release")
	}
	_, err = svc.ClaimDeviceTarget(ctx, deviceTargetTestID, "owner-b", "")
	require.NoError(t, err)
}

func TestDeviceTargetRejectsExpiredClaimAndCompetingInitialClaims(t *testing.T) {
	ctx := t.Context()
	svc, _ := newNativeWorkspaceFixture(t)
	svc.ListDeviceTargets(ctx, "owner-a")
	start := make(chan struct{})
	results := make(chan error, 2)
	claimed := make(chan string, 2)
	for _, owner := range []string{"owner-a", "owner-b"} {
		go func() {
			<-start
			grant, err := svc.ClaimDeviceTarget(ctx, deviceTargetTestID, owner, "")
			if err == nil {
				claimed <- grant.LeaseToken
			}
			results <- err
		}()
	}
	close(start)
	a, b := <-results, <-results
	require.True(t, (a == nil && errors.Is(b, ErrDeviceTargetBusy)) || (b == nil && errors.Is(a, ErrDeviceTargetBusy)), "claim outcomes: %v, %v", a, b)
	sessions := svc.ListLiveSessionsContext(ctx)
	require.Len(t, sessions, 1)
	old := sessions[0]
	token := <-claimed
	require.NotEmpty(t, token)
	require.Empty(t, old.LeaseToken)
	svc.sessionMu.Lock()
	expired := svc.sessions[old.ID]
	expired.ExpiresAt = time.Now().Add(-time.Second)
	svc.sessions[old.ID] = expired
	svc.sessionMu.Unlock()
	owner := old.Actor[len(deviceTargetActorPrefix):]
	_, err := svc.ClaimDeviceTarget(ctx, deviceTargetTestID, owner, token)
	require.ErrorIs(t, err, ErrDeviceTargetLease)
	require.ErrorIs(t, svc.InputDeviceTarget(ctx, deviceTargetTestID, owner, token, workspaceTap(0, 0, 2, 2)), ErrDeviceTargetLease)
	_, err = svc.ClaimDeviceTarget(ctx, deviceTargetTestID, owner, "")
	require.NoError(t, err)
}

func TestDeviceTargetRetainsOfflineInventoryIdentity(t *testing.T) {
	svc := New(strategyregistry.New())
	svc.devices.Upsert(devicedomain.Record{
		ID: deviceTargetTestID, Kind: "emulator", StrategyID: "android-adb", Serial: deviceTargetTestAVD,
		Model: deviceTargetTestAVD, Status: "unreachable", ObservedAt: time.Now().Add(-time.Hour),
	})
	targets := svc.ListDeviceTargets(t.Context(), "owner")
	require.Equal(t, []DeviceTarget{{
		ID: deviceTargetTestID, Kind: "emulator", Name: "Android emulator", Availability: "offline", Driver: "idle",
	}}, targets)
	_, err := svc.ObserveDeviceTarget(t.Context(), deviceTargetTestID)
	require.ErrorIs(t, err, ErrDeviceTargetUnavailable)
}

func TestDeviceTargetSendsKeyboardTextAndKeysThroughCurrentLease(t *testing.T) {
	ctx := t.Context()
	svc, fake := newNativeWorkspaceFixture(t)
	svc.ListDeviceTargets(ctx, "owner-a")
	claim, err := svc.ClaimDeviceTarget(ctx, deviceTargetTestID, "owner-a", "")
	require.NoError(t, err)
	require.NoError(t, svc.InputDeviceTarget(ctx, deviceTargetTestID, "owner-a", claim.LeaseToken, DeviceTargetInput{Kind: "text", Text: "hello world"}))
	require.NoError(t, svc.InputDeviceTarget(ctx, deviceTargetTestID, "owner-a", claim.LeaseToken, DeviceTargetInput{Kind: "key", Key: "KEYCODE_ENTER"}))
	calls := fake.Calls()
	require.Len(t, calls, 2)
	require.Equal(t, "hello world", calls[0].Text)
	require.NotNil(t, calls[1].Key)
	require.Equal(t, "KEYCODE_ENTER", calls[1].Key.Key)
	for _, invalid := range []DeviceTargetInput{
		{Kind: "text"},
		{Kind: "text", Text: strings.Repeat("a", maxDeviceTargetTextBytes+1)},
		{Kind: "text", Text: "hello", Key: "KEYCODE_ENTER"},
		{Kind: "key"},
		{Kind: "key", Key: "not-a-keycode"},
		{Kind: "key", Key: "KEYCODE_ENTER", Text: "hello"},
		{Kind: "tap", Text: "hello"},
	} {
		require.ErrorIs(t, svc.InputDeviceTarget(ctx, deviceTargetTestID, "owner-a", claim.LeaseToken, invalid), ErrDeviceTargetInput, invalid)
	}
}
