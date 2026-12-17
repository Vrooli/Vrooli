package control

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	authdomain "github.com/vrooli/vrooli/scenarios/device-control/api/internal/auth"
	devicedomain "github.com/vrooli/vrooli/scenarios/device-control/api/internal/devices"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/fakes"
	strategyregistry "github.com/vrooli/vrooli/scenarios/device-control/api/strategy/registry"

	"github.com/stretchr/testify/require"
)

const preparePhoneID = "android-prepare-phone"
const otherPreparePhoneID = "android-prepare-other"

type preparePhoneFixture struct {
	*semanticScreenFixture
	wrongCredential bool
	unlockAttempts  int
	swipeOpens      bool
	dismissals      int
	entered         []string
	wakeStarted     chan struct{}
	wakeCancelled   chan struct{}
	wakeDrain       chan struct{}
}

func (f *preparePhoneFixture) SetScreenState(ctx context.Context, state string) error {
	if f.wakeStarted != nil {
		close(f.wakeStarted)
		<-ctx.Done()
		if f.wakeDrain != nil {
			close(f.wakeCancelled)
			<-f.wakeDrain
		}
		return ctx.Err()
	}
	return f.semanticScreenFixture.SetScreenState(ctx, state)
}

func (f *preparePhoneFixture) DismissKeyguard(context.Context) error {
	f.dismissals++
	if f.swipeOpens {
		f.state.LockState = "unlocked"
	}
	return nil
}

func (f *preparePhoneFixture) Unlock(ctx context.Context, request strategy.UnlockRequest) (strategy.UnlockResult, error) {
	f.unlockAttempts++
	f.entered = append(f.entered, request.Method+":"+string(request.Secret))
	if f.wrongCredential {
		return strategy.UnlockResult{Outcome: authdomain.OutcomeWrongCredential, Attempts: 1}, nil
	}
	return f.semanticScreenFixture.Unlock(ctx, request)
}

type prepareADBFixture struct {
	*fakes.Strategy
	phones map[string]*preparePhoneFixture
}

func (f *prepareADBFixture) ForDevice(serial string) strategy.Strategy {
	if phone := f.phones[serial]; phone != nil {
		return phone
	}
	return f
}

func newDeviceTargetPrepareFixture(t *testing.T) (*Service, *preparePhoneFixture, *preparePhoneFixture, string) {
	t.Helper()
	base := fakes.New("android-adb", strategy.StatusAvailable, strategy.CapScreenControl, strategy.CapScreenshot, strategy.CapInput)
	newPhone := func() *preparePhoneFixture {
		return &preparePhoneFixture{semanticScreenFixture: &semanticScreenFixture{
			Strategy: base, state: strategy.DeviceState{ScreenState: "off", LockState: "locked", ForegroundPackage: "com.fixture.open"},
		}}
	}
	phone, other := newPhone(), newPhone()
	svc := New(strategyregistry.New(&prepareADBFixture{Strategy: base, phones: map[string]*preparePhoneFixture{"serial-one": phone, "serial-two": other}}))
	t.Cleanup(func() { _ = svc.QuiesceObservers(context.Background()) })
	for id, serial := range map[string]string{preparePhoneID: "serial-one", otherPreparePhoneID: "serial-two"} {
		svc.devices.Upsert(devicedomain.Record{ID: id, Kind: "physical", Serial: serial,
			StrategyID: base.ID(), Transport: "usb", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable,
			Transports: []strategy.DeviceTransport{{Name: "usb", StrategyID: base.ID(), Capabilities: base.Declaration.Capabilities}}})
	}
	var err error
	svc.auth, err = authdomain.NewStore(nil, &flowAuthResolver{value: "1478"})
	require.NoError(t, err)
	_, err = svc.auth.Create(t.Context(), authdomain.Profile{ID: "saved-workspace-profile", DeviceID: preparePhoneID,
		Method: authdomain.MethodPIN, CredentialIdentity: authdomain.CredentialNamespace + "fixture/profile", CredentialField: "unlock",
		Verification: "fresh_lock_state_unlocked"})
	require.NoError(t, err)
	owner := strings.Repeat("a", 64)
	return svc, phone, other, owner
}

func TestDeviceTargetPrepareBindsExactOwnerAndReleasesControl(t *testing.T) {
	svc, phone, other, owner := newDeviceTargetPrepareFixture(t)
	ctx := t.Context()
	read := func(id, owner string) DeviceTarget {
		target, err := svc.GetDeviceTarget(ctx, id, owner)
		require.NoError(t, err)
		return target
	}
	require.False(t, read(preparePhoneID, owner).CanPrepare)
	require.NoError(t, svc.ConfigureWorkspacePrepareOwners(fmt.Sprintf(`{"%s":"%s"}`, preparePhoneID, owner)))
	wrongOwner := strings.Repeat("b", 64)
	require.False(t, read(preparePhoneID, wrongOwner).CanPrepare)
	require.False(t, read(otherPreparePhoneID, owner).CanPrepare)
	for _, attempt := range []struct{ id, owner string }{{preparePhoneID, wrongOwner}, {otherPreparePhoneID, owner}} {
		_, err := svc.PrepareDeviceTarget(ctx, attempt.id, attempt.owner)
		require.ErrorIs(t, err, ErrDeviceTargetPrepareForbidden)
	}
	_, err := svc.PrepareDeviceTarget(ctx, "Fixture phone", owner)
	require.ErrorIs(t, err, ErrDeviceTargetUnknown)
	require.Empty(t, svc.ListLiveSessions())
	require.Empty(t, phone.calls)
	require.Zero(t, phone.unlockAttempts)

	before := read(preparePhoneID, owner)
	require.True(t, before.CanPrepare)
	require.False(t, before.CanObserve)
	_, err = svc.ObserveDeviceTarget(ctx, preparePhoneID)
	require.ErrorIs(t, err, ErrDeviceTargetUnavailable)
	require.Empty(t, phone.calls)
	require.Zero(t, phone.unlockAttempts)

	held, err := svc.AcquireContext(ctx, preparePhoneID, "another-driver", time.Minute)
	require.NoError(t, err)
	require.False(t, read(preparePhoneID, owner).CanPrepare)
	_, err = svc.PrepareDeviceTarget(ctx, preparePhoneID, owner)
	require.ErrorIs(t, err, ErrDeviceTargetBusy)
	require.Empty(t, phone.calls)
	_, err = svc.ReleaseContext(ctx, held.ID)
	require.NoError(t, err)

	target, err := svc.PrepareDeviceTarget(ctx, preparePhoneID, owner)
	require.NoError(t, err)
	require.Equal(t, read(preparePhoneID, owner), target)
	require.Equal(t, preparePhoneID, target.ID)
	require.Equal(t, "on", target.ScreenState)
	require.Equal(t, "unlocked", target.LockState)
	require.Equal(t, "idle", target.Driver)
	require.True(t, target.CanControl)
	require.False(t, target.CanPrepare)
	require.NotContains(t, string(mustJSON(t, target)), "can_prepare")
	require.NotContains(t, string(mustJSON(t, target)), "saved-workspace-profile")
	require.NotContains(t, string(mustJSON(t, target)), "1478")
	require.Equal(t, []string{"on"}, phone.calls)
	require.Equal(t, 1, phone.unlockAttempts)
	require.Equal(t, "com.fixture.open", phone.state.ForegroundPackage)
	require.Empty(t, other.calls)
	require.Zero(t, other.unlockAttempts)
	require.Empty(t, svc.ListLiveSessions())
	_, err = svc.ClaimDeviceTarget(ctx, preparePhoneID, owner, "")
	require.NoError(t, err)
}

func TestDeviceTargetPrepareUsesExistingVerifiedWorkspaceWriterAndSavedProfile(t *testing.T) {
	svc, phone, other, owner := newDeviceTargetPrepareFixture(t)
	ctx := t.Context()
	writer := WithWorkspacePrepareOwner(ctx, owner)
	reader := WithWorkspacePrepareOwner(ctx, "")
	wrongOwner := strings.Repeat("b", 64)
	for _, request := range []struct {
		ctx   context.Context
		owner string
	}{{ctx, owner}, {reader, owner}, {writer, wrongOwner}} {
		target, err := svc.GetDeviceTarget(request.ctx, preparePhoneID, request.owner)
		require.NoError(t, err)
		require.False(t, target.CanPrepare)
		_, err = svc.PrepareDeviceTarget(request.ctx, preparePhoneID, request.owner)
		require.ErrorIs(t, err, ErrDeviceTargetPrepareForbidden)
	}
	// A phone with nothing saved is tried with a swipe. A lock that needs a
	// code stays locked and says so; a swipe lock opens.
	unprofiled, err := svc.GetDeviceTarget(writer, otherPreparePhoneID, owner)
	require.NoError(t, err)
	require.True(t, unprofiled.CanPrepare)
	_, err = svc.PrepareDeviceTarget(writer, otherPreparePhoneID, owner)
	require.ErrorIs(t, err, ErrDeviceTargetLocked)
	require.ErrorIs(t, err, ErrDeviceTargetUnavailable)
	require.Equal(t, []string{"on"}, other.calls)
	require.Equal(t, 1, other.dismissals)
	require.Zero(t, other.unlockAttempts)
	other.swipeOpens = true
	swiped, err := svc.PrepareDeviceTarget(writer, otherPreparePhoneID, owner)
	require.NoError(t, err)
	require.Equal(t, "unlocked", swiped.LockState)
	require.Zero(t, other.unlockAttempts)

	before, err := svc.GetDeviceTarget(writer, preparePhoneID, owner)
	require.NoError(t, err)
	require.True(t, before.CanPrepare)
	after, err := svc.PrepareDeviceTarget(writer, preparePhoneID, owner)
	require.NoError(t, err)
	require.Equal(t, "unlocked", after.LockState)
	require.True(t, after.CanControl)
	require.Equal(t, 1, phone.unlockAttempts)
	require.Zero(t, phone.dismissals)
	require.Empty(t, svc.ListLiveSessions())
}

func TestDeviceTargetPrepareWakesUnlockedStandbyWithoutCredential(t *testing.T) {
	svc, _, device, owner := newDeviceTargetPrepareFixture(t)
	device.state.LockState = "unlocked"
	ctx := WithWorkspacePrepareOwner(t.Context(), owner)
	before, err := svc.GetDeviceTarget(ctx, otherPreparePhoneID, owner)
	require.NoError(t, err)
	require.Equal(t, "off", before.ScreenState)
	require.True(t, before.CanPrepare)
	after, err := svc.PrepareDeviceTarget(ctx, otherPreparePhoneID, owner)
	require.NoError(t, err)
	require.Equal(t, "on", after.ScreenState)
	require.True(t, after.CanControl)
	require.Equal(t, []string{"on"}, device.calls)
	require.Zero(t, device.unlockAttempts)
	require.Empty(t, svc.ListLiveSessions())
}

func TestDeviceTargetPrepareRefusesUnknownScreenAndDoesNotRetryWrongCredential(t *testing.T) {
	svc, phone, _, owner := newDeviceTargetPrepareFixture(t)
	require.NoError(t, svc.ConfigureWorkspacePrepareOwners(fmt.Sprintf(`{"%s":"%s"}`, preparePhoneID, owner)))
	phone.state.LockState = "unknown"
	state, err := svc.GetDeviceTarget(t.Context(), preparePhoneID, owner)
	require.NoError(t, err)
	require.False(t, state.CanPrepare)
	_, err = svc.PrepareDeviceTarget(t.Context(), preparePhoneID, owner)
	require.ErrorIs(t, err, ErrDeviceTargetUnavailable)
	require.Empty(t, phone.calls)

	phone.state.LockState, phone.wrongCredential = "locked", true
	_, err = svc.PrepareDeviceTarget(t.Context(), preparePhoneID, owner)
	require.ErrorIs(t, err, ErrDeviceTargetUnlockRejected)
	require.ErrorIs(t, err, ErrDeviceTargetUnavailable)
	require.Equal(t, []string{"on"}, phone.calls)
	require.Equal(t, 1, phone.unlockAttempts)
	state, err = svc.GetDeviceTarget(t.Context(), preparePhoneID, owner)
	require.NoError(t, err)
	require.False(t, state.CanObserve)
	require.False(t, state.CanControl)
	// The refused code is never entered again. The next attempt can only
	// swipe, and reports that the device needs its method saved.
	_, err = svc.PrepareDeviceTarget(t.Context(), preparePhoneID, owner)
	require.ErrorIs(t, err, ErrDeviceTargetLocked)
	require.Equal(t, 1, phone.unlockAttempts)
	unlock, err := svc.DeviceUnlock(t.Context(), preparePhoneID, owner)
	require.NoError(t, err)
	require.Equal(t, DeviceUnlock{Method: authdomain.MethodPIN, Attention: UnlockRejected, Methods: authdomain.UnlockMethods()}, unlock)
	require.Empty(t, svc.ListLiveSessions())
}

func TestDeviceTargetPrepareExcludesConcurrentInputAndReleasesOnCancellation(t *testing.T) {
	svc, phone, _, owner := newDeviceTargetPrepareFixture(t)
	require.NoError(t, svc.ConfigureWorkspacePrepareOwners(fmt.Sprintf(`{"%s":"%s"}`, preparePhoneID, owner)))
	phone.wakeStarted = make(chan struct{})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	result := make(chan error, 1)
	go func() {
		_, err := svc.PrepareDeviceTarget(ctx, preparePhoneID, owner)
		result <- err
	}()
	select {
	case <-phone.wakeStarted:
	case <-time.After(3 * time.Second):
		t.Fatal("Prepare did not reach the bounded wake operation")
	}
	_, err := svc.PrepareDeviceTarget(t.Context(), preparePhoneID, owner)
	require.ErrorIs(t, err, ErrDeviceTargetBusy)
	_, err = svc.AcquireContext(t.Context(), preparePhoneID, "another-driver", time.Minute)
	require.ErrorIs(t, err, ErrDeviceTargetBusy)
	target, err := svc.GetDeviceTarget(t.Context(), preparePhoneID, owner)
	require.NoError(t, err)
	require.Equal(t, "releasing", target.Driver)
	require.False(t, target.CanPrepare)
	require.Empty(t, target.ControlID)
	cancel()
	select {
	case err := <-result:
		require.ErrorIs(t, err, ErrDeviceTargetUnavailable)
	case <-time.After(3 * time.Second):
		t.Fatal("Prepare did not release after cancellation")
	}
	require.Empty(t, svc.ListLiveSessions())
	_, err = svc.AcquireContext(t.Context(), preparePhoneID, "another-driver", time.Minute)
	require.NoError(t, err)
}

func TestDeviceTargetPrepareOwnerConfigurationFailsClosed(t *testing.T) {
	svc, phone, _, owner := newDeviceTargetPrepareFixture(t)
	good := fmt.Sprintf(`{"%s":"%s"}`, preparePhoneID, owner)
	for _, raw := range []string{
		"null",
		good + "{}",
		fmt.Sprintf(`{"%s":"%s","%s":"%s"}`, preparePhoneID, owner, preparePhoneID, strings.Repeat("b", 64)),
		fmt.Sprintf(`{"%s":"%s","*":"%s"}`, preparePhoneID, owner, owner),
		fmt.Sprintf(`{"%s":"%s","%s":"%s"}`, preparePhoneID, owner, otherPreparePhoneID, strings.ToUpper(owner)),
	} {
		require.NoError(t, svc.ConfigureWorkspacePrepareOwners(good))
		require.Error(t, svc.ConfigureWorkspacePrepareOwners(raw))
		_, err := svc.PrepareDeviceTarget(WithWorkspacePrepareOwner(t.Context(), owner), preparePhoneID, owner)
		require.ErrorIs(t, err, ErrDeviceTargetPrepareForbidden)
	}
	require.Empty(t, phone.calls)
	require.Empty(t, svc.ListLiveSessions())
}

func TestSemanticScreenHoldsDeviceFenceUntilCancelledAdapterDrains(t *testing.T) {
	svc, phone, _, _ := newDeviceTargetPrepareFixture(t)
	phone.wakeStarted, phone.wakeCancelled, phone.wakeDrain = make(chan struct{}), make(chan struct{}), make(chan struct{})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	defer func() {
		select {
		case <-phone.wakeDrain:
		default:
			close(phone.wakeDrain)
		}
	}()
	result := make(chan error, 1)
	go func() {
		_, err := svc.Screen(ctx, ScreenRequest{Device: preparePhoneID, Operation: "ready", Actor: "fixture"})
		result <- err
	}()
	select {
	case <-phone.wakeStarted:
	case <-time.After(3 * time.Second):
		t.Fatal("Screen did not reach the adapter")
	}
	current := svc.ListLiveSessions()
	require.Len(t, current, 1)
	_, err := svc.KillContext(t.Context(), current[0].ID, "fixture kill")
	require.NoError(t, err)
	select {
	case <-phone.wakeCancelled:
	case <-time.After(3 * time.Second):
		t.Fatal("Killing the lease did not cancel the adapter")
	}
	_, err = svc.AcquireContext(t.Context(), preparePhoneID, "another-driver", time.Minute)
	require.ErrorIs(t, err, ErrDeviceTargetBusy)
	close(phone.wakeDrain)
	select {
	case err := <-result:
		require.ErrorIs(t, err, context.Canceled)
	case <-time.After(3 * time.Second):
		t.Fatal("Screen did not complete after adapter drain")
	}
	_, err = svc.AcquireContext(t.Context(), preparePhoneID, "another-driver", time.Minute)
	require.NoError(t, err)
}
