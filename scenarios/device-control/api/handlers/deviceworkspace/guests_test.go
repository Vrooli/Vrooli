package deviceworkspace

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/provenance"
	"github.com/vrooli/api-core/surfaceactivity"
	"github.com/vrooli/cli-core/cliutil"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/control"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/fakes"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/registry"
)

func TestStudioGuestCapacityCancellationAndReceiptRecovery(t *testing.T) {
	a := AgentManagerAuthority(nil)
	p := a.Guests()
	var started, stopped atomic.Int32
	p.open = func(ctx context.Context, owner, _ string, _ bool) (*control.IsolatedAndroid, emulatorProvider, error) {
		started.Add(1)
		<-ctx.Done()
		stopped.Add(1)
		return nil, nil, ctx.Err()
	}
	defer a.Close()
	one, err := p.Begin("alice", "same key")
	require.NoError(t, err)
	same, err := p.Begin("alice", "same key")
	require.NoError(t, err)
	require.Equal(t, one, same)
	other, err := p.Begin("bob", "same key")
	require.NoError(t, err)
	require.NotEqual(t, one.ID, other.ID)
	_, ok := p.Boot("bob", one.ID)
	require.False(t, ok)
	_, err = p.Begin("alice", "new key")
	require.ErrorIs(t, err, control.ErrAndroidEmulatorBusy)
	list, host := p.Inventory(t.Context(), "alice")
	require.Empty(t, list)
	require.Equal(t, "guest_capacity", host.Reason)
	require.Equal(t, 1800, host.MaxDurationSeconds)
	require.Equal(t, 300, host.IdleTimeoutSeconds)
	a.Close()
	receipt, err := p.Begin("alice", "same key")
	require.NoError(t, err)
	require.Equal(t, one.ID, receipt.ID)
	require.Equal(t, "failed", receipt.State)
	require.Equal(t, int32(2), started.Load())
	require.Equal(t, started.Load(), stopped.Load())
}

type guestAndroidFixture struct{ handoffAndroid }

func (g guestAndroidFixture) Enumerate(context.Context) ([]strategy.Device, error) {
	const id = "emulator-avd-0123456789abcdef0123456789abcdef"
	return []strategy.Device{{ID: id, Serial: id, Model: "temporary-fixture", Endpoint: "emulator-5600", Transport: "usb", StrategyID: g.ID(), Health: strategy.StatusAvailable, ObservedAt: time.Now().UTC()}}, nil
}

func TestStudioGuestOwnerApprovalAndRetirementFence(t *testing.T) {
	run, other := uuid.NewString(), uuid.NewString()
	var revoked atomic.Bool
	am := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Token string `json:"token"`
			Bound bool   `json:"verify_session_binding"`
		}
		if r.URL.Path != provenance.VerifyPath || json.NewDecoder(r.Body).Decode(&req) != nil || !req.Bound || revoked.Load() || req.Token != run && req.Token != other {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		_ = json.NewEncoder(w).Encode(cliutil.VerifyResult{Valid: true, RunStatus: "running", Claims: &cliutil.VerifiedClaims{RunID: req.Token, Subject: "process-owner", ExpiresAt: time.Now().Add(time.Hour).Unix()}})
	}))
	defer am.Close()
	a := AgentManagerAuthority(func(context.Context) (string, error) { return am.URL, nil })
	p := a.Guests()
	defer a.Close()
	svc := control.New(registry.New(guestAndroidFixture{handoffAndroid{fakes.New("android-adb", strategy.StatusAvailable, strategy.CapInput, strategy.CapScreenshot)}}))
	const owner = "alice"
	initial := svc.ListDeviceTargets(t.Context(), owner)[0]
	require.Equal(t, "emulator", initial.Kind)
	id := initial.ID
	p.open = func(ctx context.Context, o, _ string, _ bool) (*control.IsolatedAndroid, emulatorProvider, error) {
		return &control.IsolatedAndroid{Target: initial, Service: svc, Done: make(chan struct{}), Close: func() error { return svc.QuiesceObservers(context.Background()) }}, svc, nil
	}
	boot, err := p.Begin(owner, "fixture")
	require.NoError(t, err)
	require.Eventually(t, func() bool { return p.Resolve(owner, id) != nil }, time.Second, time.Millisecond)
	require.Nil(t, p.Resolve("bob", id))
	require.ErrorIs(t, p.CloseGuest("bob", id), control.ErrDeviceTargetUnknown)
	deny, err := a.requestGuestTurn(t.Context(), "arbitrary-personal-device", run)
	require.NoError(t, err)
	require.Nil(t, deny)
	_, err = a.requestGuestTurn(t.Context(), id, "forged")
	require.ErrorIs(t, err, ErrAgentRunRefused)
	require.Nil(t, p.Resolve(owner, id).Pending)
	yes, err := a.requestGuestTurn(t.Context(), id, run)
	require.NoError(t, err)
	require.NotNil(t, yes)
	request := p.Resolve(owner, id).Pending
	require.NotNil(t, request)
	require.Equal(t, run, request.RunID)
	raw, err := json.Marshal(request)
	require.NoError(t, err)
	require.NotContains(t, string(raw), request.RequestedBinding().Owner)
	yes, err = a.requestGuestTurn(t.Context(), id, other)
	require.NoError(t, err)
	require.Nil(t, yes)
	require.Equal(t, request.ID, p.Resolve(owner, id).Pending.ID)
	require.ErrorIs(t, p.Share(t.Context(), owner, id, request.ID, "", initial.ControlID), control.ErrDeviceTargetLease)
	claim, err := svc.ClaimNativeSurface(t.Context(), id, owner, "")
	require.NoError(t, err)
	require.ErrorIs(t, p.CloseGuest(owner, id), control.ErrDeviceTargetBusy)
	require.ErrorIs(t, p.Share(t.Context(), "bob", id, request.ID, claim.LeaseToken, claim.ControlID), control.ErrDeviceTargetUnknown)
	require.ErrorIs(t, p.Share(t.Context(), owner, id, request.ID, claim.LeaseToken, uuid.NewString()), control.ErrDeviceTargetLease)
	require.NoError(t, p.Share(t.Context(), owner, id, request.ID, claim.LeaseToken, claim.ControlID))
	require.Nil(t, p.Resolve(owner, id).Pending)
	binding, epoch, err := svc.DeviceTargetAgentTurn(t.Context(), id)
	require.NoError(t, err)
	require.Equal(t, owner, binding.Owner)
	require.Equal(t, run, binding.RunID.String())
	require.NoError(t, a.VerifyDeviceTargetGrant(t.Context(), run, binding))
	require.ErrorIs(t, a.VerifyDeviceTargetGrant(t.Context(), other, binding), ErrAgentRunRefused)
	// The isolated provider, not the primary inventory, owns this turn.
	guest := p.Resolve(owner, id)
	activity, err := guest.Controller.SubscribeDeviceTargetActivity(t.Context(), id, owner, a.DeviceTargetGrantActive)
	require.NoError(t, err)
	defer activity.Close()
	router := mux.NewRouter()
	AgentModule(svc, a).Mount(router)
	send := func(identity string) int {
		r := httptest.NewRequest(http.MethodPost, Path+"/"+id+"/agent/input", strings.NewReader(`{"kind":"tap","x":1,"y":0,"width":2,"height":2}`))
		r.Header.Set(cliutil.HeaderAgentIdentityToken, identity)
		r.Header.Set(ControlHeader, epoch)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		return w.Code
	}
	require.Equal(t, http.StatusForbidden, send(other))
	require.Empty(t, activity.Events())
	require.Equal(t, http.StatusNoContent, send(run))
	require.Len(t, activity.Events(), 1)
	require.Equal(t, surfaceactivity.Event{
		Kind: surfaceactivity.Tap, At: &surfaceactivity.Point{X: 1}, Size: &surfaceactivity.Size{Width: 2, Height: 2},
	}, <-activity.Events())
	revoked.Store(true)
	require.Equal(t, http.StatusForbidden, send(run))
	require.Empty(t, activity.Events())
	require.ErrorIs(t, a.VerifyDeviceTargetGrant(t.Context(), run, binding), ErrAgentRunRefused)
	require.ErrorIs(t, p.CloseGuest(owner, id), control.ErrDeviceTargetBusy)
	require.NoError(t, svc.ReleaseDeviceTargetAgent(t.Context(), binding, epoch))
	select {
	case <-activity.Done():
	default:
		t.Fatal("guest activity stream survived release")
	}
	require.NoError(t, a.StopIsolated(binding))
	require.NotNil(t, p.Resolve(owner, id))
	require.NoError(t, p.CloseGuest(owner, id))
	require.Nil(t, p.Resolve(owner, id))
	_, err = svc.ClaimNativeSurface(t.Context(), id, owner, "")
	require.ErrorIs(t, err, control.ErrDeviceTargetBusy)
	receipt, err := p.Begin(owner, "fixture")
	require.NoError(t, err)
	require.Equal(t, boot.ID, receipt.ID)
	require.Equal(t, "guest_closed", receipt.Code)
}

func TestUseControlServiceInstallsPlacedGuestOpenAndReadiness(t *testing.T) {
	a := AgentManagerAuthority(nil)
	defer a.Close()
	service := control.New(registry.New(fakes.New("android-adb", strategy.StatusAvailable, strategy.CapScreenshot, strategy.CapInput)))
	a.UseControlService(service)
	if a.emulators.open == nil {
		t.Fatal("placed guest opener was not installed")
	}
	if a.emulators.available == nil {
		t.Fatal("placed guest readiness was not installed")
	}
	if a.emulators.restore == nil {
		t.Fatal("placed guest restore was not installed")
	}
}

func TestGuestPoolRestoresDurableStudioGuestEntry(t *testing.T) {
	a := AgentManagerAuthority(nil)
	defer a.Close()
	p := a.Guests()
	svc := control.New(registry.New(guestAndroidFixture{handoffAndroid{fakes.New("android-adb", strategy.StatusAvailable, strategy.CapInput, strategy.CapScreenshot)}}))
	const owner = "alice"
	initial := svc.ListDeviceTargets(t.Context(), owner)[0]
	key := uuid.NewString()
	p.available = func(context.Context) (bool, string) { return true, "" }
	var closes atomic.Int32
	var closeOnce sync.Once
	session := &control.IsolatedAndroid{
		Target: initial, Service: svc, Done: make(chan struct{}),
		Close: func() error {
			closeOnce.Do(func() { closes.Add(1) })
			return nil
		},
	}
	p.restore = func(context.Context) ([]control.RestoredRoutedGuest, error) {
		return []control.RestoredRoutedGuest{{
			Guest: session, ReachID: initial.ID, NodeID: "mac-mini", Owner: owner,
			PoolKey: key, Studio: true, ExpiresAt: time.Now().Add(20 * time.Minute),
		}}, nil
	}
	require.NoError(t, p.RestoreRoutedGuests(t.Context()))
	boot, ok := p.Boot(owner, key)
	require.True(t, ok)
	require.Equal(t, "ready", boot.State)
	require.NotNil(t, boot.Target)
	require.Equal(t, initial.ID, boot.Target.ID)
	require.NotNil(t, p.Resolve(owner, initial.ID))
	require.Nil(t, p.Resolve("bob", initial.ID))
	listed, availability := p.Inventory(t.Context(), owner)
	require.Len(t, listed, 1)
	require.True(t, availability.Available)
	require.NoError(t, p.CloseGuest(owner, initial.ID))
	require.Nil(t, p.Resolve(owner, initial.ID))
	require.Equal(t, int32(1), closes.Load())
}
