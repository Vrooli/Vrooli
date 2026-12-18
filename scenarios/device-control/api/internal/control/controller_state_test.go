package control

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	devicedomain "github.com/vrooli/vrooli/scenarios/device-control/api/internal/devices"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/androidtvremote"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/fakes"
	strategyregistry "github.com/vrooli/vrooli/scenarios/device-control/api/strategy/registry"
)

type controllerFixture struct {
	*fakes.Strategy
	mu         sync.Mutex
	states     []strategy.ControllerState
	disconnect chan error
}

type profiledControllerFixture struct {
	*controllerFixture
	profile strategy.ControllerProfile
}

func (f *profiledControllerFixture) ControllerProfile() strategy.ControllerProfile { return f.profile }

func (f *controllerFixture) SetControllerState(ctx context.Context, state strategy.ControllerState) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	copyState := strategy.ControllerState{Buttons: append([]string(nil), state.Buttons...), Axes: append([]strategy.ControllerAxis(nil), state.Axes...)}
	f.states = append(f.states, copyState)
	return nil
}
func (f *controllerFixture) WaitControllerDisconnect(ctx context.Context) error {
	select {
	case err := <-f.disconnect:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}
func (f *controllerFixture) snapshot() []strategy.ControllerState {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]strategy.ControllerState(nil), f.states...)
}

func controllerService(t *testing.T) (*Service, *controllerFixture, Session) {
	t.Helper()
	f := &controllerFixture{Strategy: fakes.New("fake-pad", strategy.StatusAvailable, strategy.CapControllerState), disconnect: make(chan error, 1)}
	svc := New(strategyregistry.New(f))
	now := time.Now().UTC()
	capability := strategy.Capability{Name: strategy.CapControllerState, Status: strategy.StatusAvailable}
	svc.devices.Upsert(devicedomain.Record{ID: "pad", StrategyID: "fake-pad", Transport: "fake-pad", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable, ObservedAt: now, Capabilities: []strategy.Capability{capability}, Transports: []strategy.DeviceTransport{{Name: "fake-pad", StrategyID: "fake-pad", Health: strategy.StatusAvailable, ObservedAt: strategy.TimePtr(now), Capabilities: map[string]strategy.Capability{strategy.CapControllerState: capability}}}})
	lease, err := svc.Acquire("pad", "owner", time.Minute)
	require.NoError(t, err)
	return svc, f, lease
}

func profiledControllerService(t *testing.T, profile strategy.ControllerProfile) (*Service, *controllerFixture, Session) {
	t.Helper()
	base := &controllerFixture{Strategy: fakes.New("fake-pad", strategy.StatusAvailable, strategy.CapControllerState), disconnect: make(chan error, 1)}
	adapter := &profiledControllerFixture{controllerFixture: base, profile: profile}
	svc := newCaptureService(t, adapter)
	now := time.Now().UTC()
	capability := strategy.Capability{Name: strategy.CapControllerState, Status: strategy.StatusAvailable, ControllerProfile: profilePointer(profile)}
	base.Declaration.Capabilities[strategy.CapControllerState] = capability
	svc.devices.Upsert(devicedomain.Record{ID: "pad", StrategyID: "fake-pad", Transport: "fake-pad", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable, ObservedAt: now, Capabilities: []strategy.Capability{capability}, Transports: []strategy.DeviceTransport{{Name: "fake-pad", StrategyID: "fake-pad", Health: strategy.StatusAvailable, ObservedAt: strategy.TimePtr(now), Capabilities: map[string]strategy.Capability{strategy.CapControllerState: capability}}}})
	lease, err := svc.Acquire("pad", "owner", time.Minute)
	require.NoError(t, err)
	return svc, base, lease
}

func TestHoldControllerStateReleasesSimultaneousButtonsAfterDuration(t *testing.T) {
	svc, f, lease := controllerService(t)
	result, err := svc.HoldControllerState(context.Background(), "pad", "owner", lease.LeaseToken, "fake-pad", strategy.ControllerState{Buttons: []string{"A", "B"}, Axes: []strategy.ControllerAxis{{Name: "left-x", Value: .5}}}, 10*time.Millisecond, 100*time.Millisecond)
	require.NoError(t, err)
	require.True(t, result.ReleaseOK)
	require.Equal(t, "completed", result.Termination)
	states := f.snapshot()
	require.Len(t, states, 2)
	require.Equal(t, []string{"A", "B"}, states[0].Buttons)
	require.Empty(t, states[1].Buttons)
	require.Empty(t, states[1].Axes)
	require.NotEmpty(t, result.AuditID)
	audits := auditRecords(t, svc)
	require.Len(t, audits, 1)
	require.Equal(t, "controller-hold", audits[0].Verb)
	require.False(t, audits[0].EvidenceBacked, "transport acknowledgement is not target-side verification")
	require.Equal(t, "2", audits[0].Details["button_count"])
	require.Equal(t, "1", audits[0].Details["axis_count"])
	require.NotContains(t, audits[0].Details, "buttons", "audit keeps counts, not raw input values")
}

func TestHoldControllerStateCancellationAndDisconnectRelease(t *testing.T) {
	t.Run("cancel", func(t *testing.T) {
		svc, f, lease := controllerService(t)
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan error, 1)
		go func() {
			_, err := svc.HoldControllerState(ctx, "pad", "owner", lease.LeaseToken, "fake-pad", strategy.ControllerState{Buttons: []string{"A"}}, time.Second, 2*time.Second)
			done <- err
		}()
		require.Eventually(t, func() bool { return len(f.snapshot()) == 1 }, time.Second, 5*time.Millisecond)
		cancel()
		require.Error(t, <-done)
		states := f.snapshot()
		require.Len(t, states, 2)
		require.Empty(t, states[1].Buttons)
	})
	t.Run("disconnect", func(t *testing.T) {
		svc, f, lease := controllerService(t)
		done := make(chan error, 1)
		go func() {
			_, err := svc.HoldControllerState(context.Background(), "pad", "owner", lease.LeaseToken, "fake-pad", strategy.ControllerState{Buttons: []string{"A"}}, time.Second, 2*time.Second)
			done <- err
		}()
		require.Eventually(t, func() bool { return len(f.snapshot()) == 1 }, time.Second, 5*time.Millisecond)
		f.disconnect <- context.Canceled
		require.Error(t, <-done)
		states := f.snapshot()
		require.Len(t, states, 2)
		require.Empty(t, states[1].Buttons)
	})
}

func TestHoldControllerStateDeadlineReleases(t *testing.T) {
	svc, f, lease := controllerService(t)
	_, err := svc.HoldControllerState(context.Background(), "pad", "owner", lease.LeaseToken, "fake-pad", strategy.ControllerState{Buttons: []string{"A"}}, 100*time.Millisecond, 10*time.Millisecond)
	require.Error(t, err)
	states := f.snapshot()
	require.Len(t, states, 2)
	require.Empty(t, states[1].Buttons)
}

func TestControllerClearIsIdempotentAndLeaseOwnerIsFenced(t *testing.T) {
	svc, f, lease := controllerService(t)
	_, err := svc.ClearControllerState(context.Background(), "pad", "intruder", lease.LeaseToken, "fake-pad", time.Second)
	require.ErrorContains(t, err, "another actor")
	require.Empty(t, f.snapshot())
	result, err := svc.ClearControllerState(context.Background(), "pad", "owner", lease.LeaseToken, "fake-pad", time.Second)
	require.NoError(t, err)
	require.True(t, result.ReleaseAcknowledged)
	require.False(t, result.Verified)
	require.NotEmpty(t, result.AuditID)
	_, err = svc.ClearControllerState(context.Background(), "pad", "owner", lease.LeaseToken, "fake-pad", time.Second)
	require.NoError(t, err)
	states := f.snapshot()
	require.Len(t, states, 2)
	require.Empty(t, states[0].Buttons)
	require.Empty(t, states[1].Buttons)
	require.Len(t, auditRecords(t, svc), 2)
	require.Equal(t, "controller-clear", auditRecords(t, svc)[0].Verb)
}

func TestControllerStateValidationRejectsDuplicatesBeforeAdapter(t *testing.T) {
	svc, f, lease := controllerService(t)
	_, err := svc.HoldControllerState(context.Background(), "pad", "owner", lease.LeaseToken, "fake-pad", strategy.ControllerState{Buttons: []string{"A", "A"}}, time.Millisecond, time.Second)
	require.ErrorContains(t, err, "duplicate controller button")
	require.Empty(t, f.snapshot())
}

func TestHoldControllerStateCanonicalizesProfileLabelsBeforeAdapter(t *testing.T) {
	profile := strategy.ControllerProfile{
		Buttons:                []strategy.ControllerButtonProfile{{Name: "NAV_UP", Aliases: []string{"UP"}}, {Name: "NAV_DOWN"}},
		Axes:                   []strategy.ControllerAxisProfile{{Name: "leftX", Minimum: -1, Maximum: 1}},
		SimultaneousButtons:    true,
		MaxSimultaneousButtons: 2,
	}
	svc, fixture, lease := profiledControllerService(t, profile)
	_, err := svc.HoldControllerState(context.Background(), "pad", "owner", lease.LeaseToken, "fake-pad", strategy.ControllerState{
		Buttons: []string{" up "}, Axes: []strategy.ControllerAxis{{Name: "LEFTX", Value: .5}},
	}, time.Millisecond, time.Second)
	require.NoError(t, err)
	states := fixture.snapshot()
	require.Len(t, states, 2)
	require.Equal(t, strategy.ControllerState{Buttons: []string{"NAV_UP"}, Axes: []strategy.ControllerAxis{{Name: "leftX", Value: .5}}}, states[0])
	require.Empty(t, states[1].Buttons)
	require.Empty(t, states[1].Axes)
}

func TestHoldControllerStateRejectsMalformedProfileBeforeAdapter(t *testing.T) {
	tests := []struct {
		name    string
		profile strategy.ControllerProfile
		wantErr string
	}{
		{
			name: "alias collides with canonical button",
			profile: strategy.ControllerProfile{
				Buttons:             []strategy.ControllerButtonProfile{{Name: "DPAD_UP", Aliases: []string{"UP"}}, {Name: "UP"}},
				SimultaneousButtons: true, MaxSimultaneousButtons: 2,
			},
			wantErr: "duplicate button mapping",
		},
		{
			name: "reversed axis range",
			profile: strategy.ControllerProfile{
				Buttons:             []strategy.ControllerButtonProfile{{Name: "A"}},
				Axes:                []strategy.ControllerAxisProfile{{Name: "left-x", Minimum: .8, Maximum: -.8}},
				SimultaneousButtons: true, MaxSimultaneousButtons: 1,
			},
			wantErr: "invalid axis range",
		},
		{
			name: "contradictory simultaneous limit",
			profile: strategy.ControllerProfile{
				Buttons:                []strategy.ControllerButtonProfile{{Name: "A"}, {Name: "B"}},
				MaxSimultaneousButtons: 2,
			},
			wantErr: "disables simultaneous buttons",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			svc, fixture, lease := profiledControllerService(t, test.profile)
			_, err := svc.HoldControllerState(context.Background(), "pad", "owner", lease.LeaseToken, "fake-pad", strategy.ControllerState{Buttons: []string{"A"}}, time.Millisecond, time.Second)
			require.ErrorContains(t, err, test.wantErr)
			require.Empty(t, fixture.snapshot(), "invalid adapter profile must fail before control dispatch")
		})
	}
}

type remoteControllerFixture struct {
	mu         sync.Mutex
	events     []string
	disconnect chan error
}

func (f *remoteControllerFixture) Key(context.Context, string) error                  { return nil }
func (f *remoteControllerFixture) Media(context.Context, strategy.MediaCommand) error { return nil }
func (f *remoteControllerFixture) KeyDirection(_ context.Context, key, direction string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.events = append(f.events, key+":"+direction)
	return nil
}
func (f *remoteControllerFixture) WaitDisconnect(ctx context.Context) error {
	select {
	case err := <-f.disconnect:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}
func (f *remoteControllerFixture) snapshot() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.events...)
}

func TestAndroidTVRemoteStateHoldReleasesThroughControlLeaseOnDisconnect(t *testing.T) {
	client := &remoteControllerFixture{disconnect: make(chan error, 1)}
	adapter := androidtvremote.New(androidtvremote.WithClient(client))
	svc := New(strategyregistry.New(adapter))
	now := time.Now().UTC()
	capability := strategy.Capability{Name: strategy.CapControllerState, Status: strategy.StatusAvailable}
	svc.devices.Upsert(devicedomain.Record{ID: "remote-tv", Kind: "google-tv", StrategyID: adapter.ID(), Transport: adapter.ID(), Status: strategy.StatusAvailable, Health: strategy.StatusAvailable, ObservedAt: now, Capabilities: []strategy.Capability{capability}, Transports: []strategy.DeviceTransport{{Name: adapter.ID(), StrategyID: adapter.ID(), Health: strategy.StatusAvailable, ObservedAt: strategy.TimePtr(now), Capabilities: map[string]strategy.Capability{strategy.CapControllerState: capability}}}})
	lease, err := svc.Acquire("remote-tv", "operator", time.Minute)
	require.NoError(t, err)
	_, err = svc.HoldControllerState(context.Background(), "remote-tv", "operator", lease.LeaseToken, adapter.ID(), strategy.ControllerState{Axes: []strategy.ControllerAxis{{Name: "left-x", Value: 0.5}}}, 10*time.Millisecond, time.Second)
	require.ErrorContains(t, err, "analog axis")
	require.Empty(t, client.snapshot(), "advertised profile must reject axes before any remote call or cleanup write")
	done := make(chan error, 1)
	go func() {
		_, err := svc.HoldControllerState(context.Background(), "remote-tv", "operator", lease.LeaseToken, adapter.ID(), strategy.ControllerState{Buttons: []string{"DPAD_UP"}}, time.Second, 2*time.Second)
		done <- err
	}()
	require.Eventually(t, func() bool { return len(client.snapshot()) == 1 }, time.Second, 5*time.Millisecond)
	client.disconnect <- context.Canceled
	require.Error(t, <-done)
	require.Equal(t, []string{"DPAD_UP:START_LONG", "DPAD_UP:END_LONG"}, client.snapshot())
}

func TestAndroidTVRemoteControllerProfileRejectsAliasDuplicatesBeforeDispatch(t *testing.T) {
	client := &remoteControllerFixture{disconnect: make(chan error, 1)}
	adapter := androidtvremote.New(androidtvremote.WithClient(client))
	svc := New(strategyregistry.New(adapter))
	now := time.Now().UTC()
	capability := strategy.Capability{Name: strategy.CapControllerState, Status: strategy.StatusAvailable, ControllerProfile: profilePointer(adapter.ControllerProfile())}
	svc.devices.Upsert(devicedomain.Record{ID: "remote-tv", Kind: "google-tv", StrategyID: adapter.ID(), Transport: adapter.ID(), Status: strategy.StatusAvailable, Health: strategy.StatusAvailable, ObservedAt: now, Capabilities: []strategy.Capability{capability}, Transports: []strategy.DeviceTransport{{Name: adapter.ID(), StrategyID: adapter.ID(), Health: strategy.StatusAvailable, ObservedAt: strategy.TimePtr(now), Capabilities: map[string]strategy.Capability{strategy.CapControllerState: capability}}}})
	lease, err := svc.Acquire("remote-tv", "operator", time.Minute)
	require.NoError(t, err)
	_, err = svc.HoldControllerState(context.Background(), "remote-tv", "operator", lease.LeaseToken, adapter.ID(), strategy.ControllerState{Buttons: []string{"UP", "DPAD_UP"}}, 10*time.Millisecond, time.Second)
	require.ErrorContains(t, err, "duplicate transport control")
	require.Empty(t, client.snapshot())
}

func profilePointer(profile strategy.ControllerProfile) *strategy.ControllerProfile { return &profile }

func TestStudioControllerUsesOnlyObservedProfileAndNeutralizesState(t *testing.T) {
	profile := strategy.ControllerProfile{Buttons: []strategy.ControllerButtonProfile{{Name: "A", Aliases: []string{"select"}}}}
	s, adapter, generic := profiledControllerService(t, profile)
	_, err := s.Release(generic.ID)
	require.NoError(t, err)
	ctx := t.Context()
	view, err := s.NativeSurface(t.Context(), "pad", "studio")
	require.NoError(t, err)
	require.Contains(t, view.Actions, "controller")
	require.Equal(t, &profile, view.ControllerProfile)
	claim, err := s.ClaimNativeSurface(ctx, "pad", "studio", "")
	require.NoError(t, err)
	token := claim.LeaseToken
	state := strategy.ControllerState{Buttons: []string{"select"}}
	_, err = s.SetNativeController(ctx, "pad", "other", token, state, time.Millisecond)
	require.ErrorIs(t, err, ErrDeviceTargetLease)
	_, err = s.SetNativeController(ctx, "pad", "studio", token, strategy.ControllerState{Buttons: []string{"B"}}, time.Millisecond)
	require.ErrorIs(t, err, ErrDeviceTargetInput)
	_, err = s.HoldControllerState(ctx, "pad", deviceTargetActorPrefix+"studio", token, "fake-pad", state, time.Millisecond, 0)
	require.Error(t, err)
	require.Empty(t, adapter.snapshot())
	_, err = s.SetNativeController(ctx, "pad", "studio", token, state, time.Millisecond)
	require.NoError(t, err)
	_, err = s.SetNativeController(ctx, "pad", "studio", token, strategy.ControllerState{}, 0)
	require.NoError(t, err)
	states := adapter.snapshot()
	require.Len(t, states, 3)
	require.Equal(t, []string{"A"}, states[0].Buttons)
	require.Empty(t, states[1].Buttons)
	require.Empty(t, states[2].Buttons)
	require.NoError(t, s.ReleaseDeviceTarget(ctx, "pad", "studio", token))
	_, err = s.SetNativeController(ctx, "pad", "studio", token, state, time.Millisecond)
	require.ErrorIs(t, err, ErrDeviceTargetLease)
}
