package control

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	coredb "github.com/vrooli/api-core/database"
	devicedomain "github.com/vrooli/vrooli/scenarios/device-control/api/internal/devices"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/fakes"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/registry"
)

const localUSB = "local-usb-phone"

type attachedFixture struct {
	device AttachedDevice
	lists  int
	gets   []string
	get    func(context.Context) (AttachedDevice, error)
}

func (f *attachedFixture) List(context.Context) ([]AttachedDevice, error) {
	f.lists++
	return []AttachedDevice{f.device}, nil
}

func (f *attachedFixture) Get(ctx context.Context, id string) (AttachedDevice, error) {
	f.gets = append(f.gets, id)
	if f.get != nil {
		return f.get(ctx)
	}
	return f.device, nil
}

type attachedPhone struct {
	*nativeWorkspaceFixture
	afterRead func()
	reads     int
}

func (p *attachedPhone) Enumerate(context.Context) ([]strategy.Device, error) {
	return []strategy.Device{{ID: localUSB, Serial: "SERIAL1234", Endpoint: "usb:1-2", Model: "Fixture", StrategyID: p.ID(), Transport: "usb", Health: strategy.StatusAvailable, ObservedAt: time.Now()}}, nil
}

func (p *attachedPhone) ObserveSemantics(context.Context) (strategy.SemanticSnapshot, error) {
	p.reads++
	if p.afterRead != nil {
		p.afterRead()
	}
	return strategy.SemanticSnapshot{Source: "secret"}, nil
}

func pairedPhone(t *testing.T) (*Service, *attachedFixture, *attachedPhone) {
	t.Helper()
	remote := &attachedFixture{device: AttachedDevice{ID: "bridge-phone", Name: "Paired phone", Kind: "android", HostNodeID: "bridge-node", Transport: "remote", Serial: "SERIAL1234", TrustState: "trusted", Reachability: "reachable"}}
	phone := &attachedPhone{nativeWorkspaceFixture: &nativeWorkspaceFixture{Strategy: fakes.New("android-adb", strategy.StatusAvailable, strategy.CapScreenshot, strategy.CapInput, strategy.CapSemanticTree)}}
	svc := NewWithAttached(registry.New(phone), remote)
	t.Cleanup(func() { require.NoError(t, svc.QuiesceObservers(context.Background())) })
	return svc, remote, phone
}

// A dispatched actuation carries a lease the control plane holds. The node
// accepts it only when Bridge confirms it is held (D-034), and then applies the
// input under its own bounded session (D-008 — this scenario owns operation).
func TestActuateDeviceAcceptsBridgeConfirmedLease(t *testing.T) {
	svc, _, phone := pairedPhone(t)
	ctx := t.Context()
	require.NotEmpty(t, svc.Devices(ctx), "the node discovers its own device")
	leases := &stubLeases{}
	require.NoError(t, leases.Hold(ctx, svc.deviceReachID(localUSB), "bridge-token", "control-plane", time.Minute))
	svc.SetBridgeDeviceLeases(leases)

	// The token is not a local lease; only Bridge confirms it is held.
	_, err := svc.ActuateDevice(ctx, localUSB, "control-plane", "bridge-token", DirectActuation{Key: "HOME"})
	require.NoError(t, err)
	require.Len(t, phone.Calls(), 1, "the input reached the device under the node's own session")
}

// A dispatched node resolves the cross-node serial its control plane sent
// before checking the Bridge reach record and acting locally.
func TestActuateDeviceAcceptsBridgeConfirmedLeaseByCrossNodeSerial(t *testing.T) {
	svc, _, phone := pairedPhone(t)
	ctx := t.Context()
	require.NotEmpty(t, svc.Devices(ctx))
	leases := &stubLeases{}
	require.NoError(t, leases.Hold(ctx, svc.deviceReachID(localUSB), "bridge-token", "control-plane", time.Minute))
	svc.SetBridgeDeviceLeases(leases)

	_, err := svc.ActuateDevice(ctx, "SERIAL1234", "control-plane", "bridge-token", DirectActuation{Key: "HOME"})
	require.NoError(t, err)
	require.Len(t, phone.Calls(), 1)
}

// A token Bridge does not confirm is still refused, so the node never acts on an
// unverifiable assertion.
func TestActuateDeviceRefusesUnconfirmedToken(t *testing.T) {
	svc, _, phone := pairedPhone(t)
	ctx := t.Context()
	require.NotEmpty(t, svc.Devices(ctx))
	svc.SetBridgeDeviceLeases(&stubLeases{})

	_, err := svc.ActuateDevice(ctx, localUSB, "control-plane", "not-held", DirectActuation{Key: "HOME"})
	require.Error(t, err)
	require.Empty(t, phone.Calls(), "no input is applied for an unconfirmed token")
}

func TestBridgeAliasPreservesLocalUSBAndUsesExactLookup(t *testing.T) {
	svc, remote, phone := pairedPhone(t)
	ctx := t.Context()
	rows := svc.Devices(ctx)
	require.Len(t, rows, 1)
	require.Equal(t, localUSB, rows[0].ID)
	require.Equal(t, "usb", rows[0].Transport)
	require.Equal(t, "usb:1-2", rows[0].Endpoint)
	require.Equal(t, remote.device.HostNodeID, rows[0].HostNodeID)
	require.Len(t, rows[0].Transports, 1)
	require.Equal(t, strategy.StatusAvailable, rows[0].Transports[0].Capabilities[strategy.CapInput].Status)
	require.Empty(t, remote.gets)
	lease, err := svc.Acquire(localUSB, "owner", time.Minute)
	require.NoError(t, err)
	_, err = svc.ActuateDevice(ctx, localUSB, "owner", lease.LeaseToken, DirectActuation{Key: "HOME"})
	require.NoError(t, err)
	require.Equal(t, []string{remote.device.ID}, remote.gets, "one exact Get per direct operation")
	require.Equal(t, 1, remote.lists, "Get cannot fall back to inventory")
	require.Len(t, phone.Calls(), 1)
	rows, err = svc.DiscoverDevices(ctx, "android", "")
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.Equal(t, remote.device.HostNodeID, rows[0].HostNodeID)
	remote.device.TrustState = "revoked"
	require.Error(t, svc.ValidateLease(ctx, localUSB, lease.LeaseToken))
	require.Equal(t, 1, remote.lists)
}

func TestBridgeLeaseRejectsInvalidBeforeIO(t *testing.T) {
	svc, remote, phone := pairedPhone(t)
	ctx := t.Context()
	svc.Devices(ctx)
	lease, err := svc.AcquireObservationContext(ctx, localUSB, "watcher", time.Minute)
	require.NoError(t, err)
	require.Error(t, svc.ValidateObservationLease(ctx, localUSB, "invalid"))
	require.Error(t, svc.ValidateObservationLease(ctx, "different", lease.LeaseToken))
	_, err = svc.ActuateDevice(ctx, localUSB, "watcher", lease.LeaseToken, DirectActuation{Key: "HOME"})
	require.ErrorContains(t, err, "observation")
	_, err = svc.ReleaseContext(ctx, lease.ID)
	require.NoError(t, err)
	require.Error(t, svc.ValidateObservationLease(ctx, localUSB, lease.LeaseToken))
	require.Empty(t, remote.gets)
	require.Equal(t, 1, remote.lists)
	require.Empty(t, phone.Calls())
}

func TestBridgeLeaseRequiresExactCurrentTrustForInputAndObservation(t *testing.T) {
	for name, change := range map[string]func(*AttachedDevice){
		"moved host":         func(d *AttachedDevice) { d.HostNodeID = "other" },
		"different device":   func(d *AttachedDevice) { d.ID = "other" },
		"different serial":   func(d *AttachedDevice) { d.Serial = "other" },
		"different platform": func(d *AttachedDevice) { d.Kind = "other" },
		"blank trust":        func(d *AttachedDevice) { d.TrustState = "" },
		"pending":            func(d *AttachedDevice) { d.TrustState = "pending" },
		"revoked":            func(d *AttachedDevice) { d.TrustState = "revoked" },
		"revoked timestamp":  func(d *AttachedDevice) { d.Revoked = true },
		"host offline":       func(d *AttachedDevice) { d.Reachability = "unreachable" },
	} {
		t.Run(name, func(t *testing.T) {
			svc, remote, phone := pairedPhone(t)
			ctx := t.Context()
			svc.Devices(ctx)
			lease, err := svc.Acquire(localUSB, "owner", time.Minute)
			require.NoError(t, err)
			watch, err := svc.AcquireObservationContext(ctx, localUSB, "watcher", time.Minute)
			require.NoError(t, err)
			change(&remote.device)
			require.Error(t, svc.ValidateObservationLease(ctx, localUSB, watch.LeaseToken))
			_, err = svc.ObserveSemantics(ctx, localUSB, "watcher", watch.LeaseToken, "usb")
			require.Error(t, err)
			require.Zero(t, phone.reads)
			_, err = svc.ActuateDevice(ctx, localUSB, "owner", lease.LeaseToken, DirectActuation{Key: "HOME"})
			require.Error(t, err)
			require.Empty(t, phone.Calls())
			require.Equal(t, 1, remote.lists)
		})
	}
}

func TestBridgeObservationWithheldAfterRevocation(t *testing.T) {
	svc, remote, phone := pairedPhone(t)
	ctx := t.Context()
	svc.Devices(ctx)
	lease, err := svc.AcquireObservationContext(ctx, localUSB, "watcher", time.Minute)
	require.NoError(t, err)
	phone.afterRead = func() { remote.device.TrustState = "revoked" }
	snap, err := svc.ObserveSemantics(ctx, localUSB, "watcher", lease.LeaseToken, "usb")
	require.Error(t, err)
	require.Empty(t, snap)
	require.Equal(t, 1, phone.reads)
}

func TestBridgeLookupRevalidatesAfterConcurrentRelease(t *testing.T) {
	svc, remote, _ := pairedPhone(t)
	ctx := t.Context()
	svc.Devices(ctx)
	lease, err := svc.Acquire(localUSB, "owner", time.Minute)
	require.NoError(t, err)
	entered, done := make(chan struct{}), make(chan struct{})
	remote.get = func(ctx context.Context) (AttachedDevice, error) {
		close(entered)
		select {
		case <-ctx.Done():
			return AttachedDevice{}, ctx.Err()
		case <-done:
			return remote.device, nil
		}
	}
	result := make(chan error, 1)
	go func() { result <- svc.ValidateLease(ctx, localUSB, lease.LeaseToken) }()
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("lookup never entered")
	}
	released := make(chan error, 1)
	go func() { _, err := svc.ReleaseContext(ctx, lease.ID); released <- err }()
	select {
	case err := <-released:
		require.NoError(t, err)
	case <-time.After(time.Second):
		close(done)
		t.Fatal("release blocked on Bridge")
	}
	replacement, err := svc.Acquire(localUSB, "operator", time.Minute)
	require.NoError(t, err)
	close(done)
	require.Error(t, <-result)
	remote.get = func(context.Context) (AttachedDevice, error) { return AttachedDevice{}, errors.New("unavailable") }
	require.Error(t, svc.ValidateLease(ctx, localUSB, replacement.LeaseToken))
	require.Equal(t, 1, remote.lists)
}

func TestBridgeLocalRouteSurvivesScopedDiscoveryAndRestart(t *testing.T) {
	ctx := t.Context()
	_, db := testService(t)
	_, remote, phone := pairedPhone(t)
	open := func() *Service {
		s, err := NewWithDBAndAttached(registry.New(phone), db, remote)
		require.NoError(t, err)
		t.Cleanup(func() { require.NoError(t, s.QuiesceObservers(context.Background())) })
		return s
	}
	svc := open()
	local, err := svc.DiscoverDevices(ctx, "android", "")
	require.NoError(t, err)
	require.Len(t, local, 1)
	require.Empty(t, local[0].HostNodeID)
	rows, err := svc.refreshInventory(ctx, inventoryScan{scope: "bridge", id: remote.device.ID})
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.Equal(t, localUSB, rows[0].ID)
	require.Equal(t, local[0].ObservedAt, rows[0].ObservedAt)
	require.Equal(t, local[0].Transports, rows[0].Transports)
	require.Equal(t, remote.device.HostNodeID, rows[0].HostNodeID)
	lease, err := svc.Acquire(localUSB, "owner", time.Minute)
	require.NoError(t, err)
	remote.gets = nil
	restarted := open()
	require.Empty(t, remote.gets, "restoring inventory must be passive")
	rows, err = restarted.DiscoverDevices(ctx, "android", "")
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.Equal(t, remote.device.HostNodeID, rows[0].HostNodeID)
	require.NoError(t, restarted.ValidateLease(ctx, localUSB, lease.LeaseToken))
	require.Equal(t, []string{remote.device.ID}, remote.gets)
	remote.device.HostNodeID = "moved"
	_, err = restarted.refreshInventory(ctx, inventoryScan{scope: "bridge", id: remote.device.ID})
	require.NoError(t, err)
	require.Error(t, restarted.ValidateLease(ctx, localUSB, lease.LeaseToken))
}

func TestBridgeStudioUSBVerifiedAtReadAndDispatch(t *testing.T) {
	svc, remote, phone := pairedPhone(t)
	ctx := t.Context()
	svc.Devices(ctx)
	view, err := svc.NativeSurface(ctx, localUSB, "operator")
	require.NoError(t, err)
	require.True(t, view.CanObserve)
	require.True(t, view.CanControl)
	require.Empty(t, remote.gets, "reading inventory must be passive")
	claim, err := svc.ClaimNativeSurface(ctx, localUSB, "operator", "")
	require.NoError(t, err)
	frame, err := svc.ObserveDeviceTarget(ctx, localUSB)
	require.NoError(t, err)
	require.NotEmpty(t, frame.Bytes)
	remote.gets = nil
	require.NoError(t, svc.InputDeviceTarget(ctx, localUSB, "operator", claim.LeaseToken, workspaceTap(1, 1, 2, 2)))
	require.Len(t, phone.Calls(), 1)
	require.Equal(t, []string{remote.device.ID}, remote.gets)
	remote.device.TrustState = "revoked"
	phone.readScreen = func() strategy.DeviceState {
		t.Fatal("revoked device must not be queried")
		return strategy.DeviceState{}
	}
	frame, err = svc.ObserveDeviceTarget(ctx, localUSB)
	require.Error(t, err)
	require.Empty(t, frame.Bytes)
	_, err = svc.ReadDeviceState(ctx, localUSB)
	require.Error(t, err)
	_, err = svc.ReadDeviceStateOnTransport(ctx, localUSB, "usb")
	require.Error(t, err)
	_, err = svc.GetDeviceTarget(ctx, localUSB, "operator")
	require.Error(t, err)
	require.Error(t, svc.InputDeviceTarget(ctx, localUSB, "operator", claim.LeaseToken, workspaceTap(1, 1, 2, 2)))
	_, err = svc.ActuateNativeSurface(ctx, localUSB, "operator", claim.LeaseToken, DirectActuation{Key: "HOME"})
	require.Error(t, err)
	require.Len(t, phone.Calls(), 1)
	require.NoError(t, svc.ReleaseDeviceTarget(ctx, localUSB, "operator", claim.LeaseToken))
}

func TestBridgeRepeatAndAutomaticFlowRespectRevocation(t *testing.T) {
	svc, remote, phone := pairedPhone(t)
	ctx := t.Context()
	svc.Devices(ctx)
	lease, err := svc.Acquire(localUSB, "owner", time.Minute)
	require.NoError(t, err)
	remote.get = func(context.Context) (AttachedDevice, error) {
		if len(phone.Calls()) > 0 {
			remote.device.TrustState = "revoked"
		}
		return remote.device, nil
	}
	_, err = svc.ActuateDevice(ctx, localUSB, "owner", lease.LeaseToken, DirectActuation{Key: "HOME", Repeat: 3})
	require.Error(t, err)
	require.Len(t, phone.Calls(), 1)
	_, err = svc.ReleaseContext(ctx, lease.ID)
	require.NoError(t, err)
	_, err = svc.Run(ctx, Flow{Steps: []Step{{ID: "home", Kind: "key", Target: "HOME"}}}, localUSB, "operator")
	require.Error(t, err)
	require.Len(t, phone.Calls(), 1)
}

func TestBridgeHandoffRequiresHeldClaimBeforeLookup(t *testing.T) {
	svc, remote, phone := pairedPhone(t)
	ctx := t.Context()
	svc.Devices(ctx)
	owner := targetRun("human")
	owner.TargetID = localUSB
	human, err := svc.ClaimNativeSurface(ctx, localUSB, owner.Owner, "")
	require.NoError(t, err)
	remote.gets = nil
	_, err = svc.ShareDeviceTarget(ctx, owner, "wrong", human.ControlID)
	require.ErrorIs(t, err, ErrDeviceTargetLease)
	require.Empty(t, remote.gets)
	agent, err := svc.ShareDeviceTarget(ctx, owner, human.LeaseToken, human.ControlID)
	require.NoError(t, err)
	require.NoError(t, svc.InputDeviceTargetAgent(ctx, owner, agent.ControlID, workspaceTap(1, 1, 2, 2)))
	require.Len(t, phone.Calls(), 1)
	remote.device.HostNodeID = "other"
	require.Error(t, svc.InputDeviceTargetAgent(ctx, owner, agent.ControlID, workspaceTap(1, 1, 2, 2)))
	require.Len(t, phone.Calls(), 1)
	_, err = svc.TakeDeviceTarget(ctx, localUSB, owner.Owner, agent.ControlID)
	require.Error(t, err)
	remote.device.HostNodeID = "bridge-node"
	human, err = svc.TakeDeviceTarget(ctx, localUSB, owner.Owner, agent.ControlID)
	require.NoError(t, err)
	remote.device.TrustState = "revoked"
	_, err = svc.ClaimNativeSurface(ctx, localUSB, owner.Owner, human.LeaseToken)
	require.Error(t, err)
	require.NoError(t, svc.ReleaseDeviceTarget(ctx, localUSB, owner.Owner, human.LeaseToken))
}

func TestBridgeInputDrainsCancelledLookup(t *testing.T) {
	svc, remote, phone := pairedPhone(t)
	ctx := t.Context()
	svc.Devices(ctx)
	lease, err := svc.Acquire(localUSB, "owner", time.Minute)
	require.NoError(t, err)
	entered, blocked := make(chan struct{}), make(chan struct{})
	remote.get = func(ctx context.Context) (AttachedDevice, error) {
		close(entered)
		<-ctx.Done()
		<-blocked
		return remote.device, nil
	}
	result := make(chan error, 1)
	go func() {
		_, err := svc.ActuateDevice(ctx, localUSB, "owner", lease.LeaseToken, DirectActuation{Key: "HOME"})
		result <- err
	}()
	select {
	case <-entered:
	case <-time.After(time.Second):
		close(blocked)
		t.Fatal("lookup never entered")
	}
	_, err = svc.ReleaseContext(ctx, lease.ID)
	require.NoError(t, err)
	_, err = svc.Acquire(localUSB, "new", time.Minute)
	close(blocked)
	require.ErrorIs(t, err, ErrDeviceTargetBusy)
	select {
	case err := <-result:
		require.ErrorIs(t, err, context.Canceled)
	case <-time.After(time.Second):
		t.Fatal("lookup ignored cancellation")
	}
	require.Empty(t, phone.Calls())
	_, err = svc.Acquire(localUSB, "new", time.Minute)
	require.NoError(t, err)
}

func TestBridgeAttachmentChangedDuringLookupIsDenied(t *testing.T) {
	svc, remote, phone := pairedPhone(t)
	ctx := t.Context()
	svc.Devices(ctx)
	lease, err := svc.Acquire(localUSB, "owner", time.Minute)
	require.NoError(t, err)
	remote.get = func(context.Context) (AttachedDevice, error) {
		row, ok := svc.devices.Get(localUSB)
		require.True(t, ok)
		row.HostNodeID = "replaced"
		svc.devices.Upsert(row)
		return remote.device, nil
	}
	_, err = svc.ActuateDevice(ctx, localUSB, "owner", lease.LeaseToken, DirectActuation{Key: "HOME"})
	require.Error(t, err)
	require.Empty(t, phone.Calls())
	remote.device.HostNodeID = "replaced"
	require.Error(t, svc.ValidateLease(ctx, localUSB, lease.LeaseToken))
	require.Len(t, remote.gets, 1)
}

func TestBridgeUnavailableDoesNotGateIsolatedAgent(t *testing.T) {
	svc, phone := newNativeWorkspaceFixture(t)
	remote := &attachedFixture{get: func(context.Context) (AttachedDevice, error) { return AttachedDevice{}, errors.New("unavailable") }}
	svc.attached = remote
	ctx := t.Context()
	run := targetRun("owner")
	initial := svc.ListDeviceTargets(ctx, run.Owner)
	require.Len(t, initial, 1)
	agent, err := svc.ShareDeviceTarget(ctx, run, "", initial[0].ControlID)
	require.NoError(t, err)
	require.NoError(t, svc.InputDeviceTargetAgent(ctx, run, agent.ControlID, workspaceTap(1, 1, 2, 2)))
	require.Len(t, phone.Calls(), 1)
	require.Empty(t, remote.gets)
	require.Zero(t, remote.lists)
}

func TestBridgePairingCannotUpgradeOutstandingLeaseAfterRestart(t *testing.T) {
	ctx := t.Context()
	_, db := testService(t)
	_, remote, phone := pairedPhone(t)
	open := func() *Service {
		s, err := NewWithDBAndAttached(registry.New(phone), db, remote)
		require.NoError(t, err)
		t.Cleanup(func() { require.NoError(t, s.QuiesceObservers(context.Background())) })
		return s
	}
	svc := open()
	_, err := svc.DiscoverDevices(ctx, "android", "")
	require.NoError(t, err)
	lease, err := svc.Acquire(localUSB, "owner", time.Minute)
	require.NoError(t, err)
	require.NoError(t, svc.ValidateLease(ctx, localUSB, lease.LeaseToken))
	svc.Devices(ctx)
	require.Error(t, svc.ValidateLease(ctx, localUSB, lease.LeaseToken))
	restarted := open()
	_, err = restarted.DiscoverDevices(ctx, "android", "")
	require.NoError(t, err)
	require.Error(t, restarted.ValidateLease(ctx, localUSB, lease.LeaseToken), "reopening storage must preserve the scope of the original lease")
	require.Empty(t, remote.gets, "a stale local lease cannot authorize Bridge I/O")
	_, err = restarted.ReleaseContext(ctx, lease.ID)
	require.NoError(t, err)
	fresh, err := restarted.Acquire(localUSB, "owner", time.Minute)
	require.NoError(t, err)
	require.NoError(t, restarted.ValidateLease(ctx, localUSB, fresh.LeaseToken))
	_, err = restarted.ReleaseContext(ctx, fresh.ID)
	require.NoError(t, err)
	require.Zero(t, countRows(t, db, "SELECT COUNT(1) FROM device_control_sessions WHERE bridge_device_id!='' OR bridge_host_id!='' OR bridge_kind!='' OR bridge_serial!=''"), "ended leases must not keep hardware identifiers")
}

func TestBridgeLookupCannotCrossReplacedDatabaseRoute(t *testing.T) {
	ctx := t.Context()
	const route = "bridge-route"
	nextFile := func() string { return filepath.Join(t.TempDir(), "route.db") }
	database, err := coredb.Open(ctx, coredb.Config{Driver: coredb.DriverSQLite, DSN: nextFile(), MaxOpenConns: 1, MaxIdleConns: 1})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, database.Close()) })
	_, remote, phone := pairedPhone(t)
	svc, err := NewWithDBAndAttached(registry.New(phone), database, remote)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, svc.QuiesceObservers(context.Background())) })
	svc.Devices(ctx)
	database.SetTestPoolInitializer(func(ctx context.Context, pool *sql.DB) error { return PrepareDatabase(ctx, pool) })
	install := func() context.Context {
		require.NoError(t, database.InstallTestPool(ctx, nextFile(), route, time.Minute))
		pinned, err := database.PinTestPool(ctx, route)
		require.NoError(t, err)
		return pinned
	}
	pinned := install()
	lease, err := svc.AcquireContext(pinned, localUSB, "operator", time.Minute)
	require.NoError(t, err)
	require.Error(t, svc.ValidateLease(ctx, localUSB, lease.LeaseToken))
	require.Empty(t, remote.gets)
	var replacement context.Context
	remote.get = func(context.Context) (AttachedDevice, error) {
		require.NoError(t, database.ClearTestPool(route))
		replacement = install()
		return remote.device, nil
	}
	_, err = svc.ActuateDevice(pinned, localUSB, "operator", lease.LeaseToken, DirectActuation{Key: "HOME"})
	require.Error(t, err)
	require.Empty(t, phone.Calls())
	require.NotNil(t, replacement)
	require.Error(t, svc.ValidateLease(replacement, localUSB, lease.LeaseToken))
	require.Len(t, remote.gets, 1)
}

func TestBridgeRejectsInvalidPreflightBeforeIO(t *testing.T) {
	svc, remote, phone := pairedPhone(t)
	ctx := t.Context()
	_, err := svc.RunAndroidCapabilitySelfTest(ctx, "unknown", "operator", "forged")
	require.Error(t, err)
	require.Empty(t, remote.gets)
	require.Zero(t, remote.lists)
	svc.Devices(ctx)
	session := Session{ID: "forged", DeviceID: localUSB, LeaseToken: "forged"}
	_, err = svc.StartAgentWithOptions(WithAgentExecutionSession(ctx, session), "press home", localUSB, "operator", true, true)
	require.Error(t, err)
	require.Empty(t, remote.gets)
	remote.device.TrustState = "revoked"
	_, err = svc.StartAgentWithOptions(ctx, "press home", localUSB, "operator", true, true)
	require.Error(t, err)
	require.Len(t, remote.gets, 1)
	require.Empty(t, phone.Calls())
}

func TestBridgeBindingFollowsOnlyThePairedRouteThroughMergeAndSplit(t *testing.T) {
	for _, before := range []bool{true, false} {
		t.Run(map[bool]string{true: "pair first", false: "merge first"}[before], func(t *testing.T) {
			svc, remote, _ := pairedPhone(t)
			ctx := t.Context()
			_, err := svc.DiscoverDevices(ctx, "android", "")
			require.NoError(t, err)
			pair := func() {
				rows, err := svc.refreshInventory(ctx, inventoryScan{scope: "bridge", id: remote.device.ID})
				require.NoError(t, err)
				require.Len(t, rows, 1)
			}
			if before {
				pair()
			}
			svc.devices.UpsertIdentity(devicedomain.Record{
				ID: "cast", Kind: "physical", IdentityKey: "receiver", IdentityKind: "cast-id", StrategyID: "google-cast",
				Transport: "cast", Serial: "receiver", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable,
			})
			_, err = svc.MergeDevices(ctx, "cast", localUSB, "cast-id=receiver")
			require.NoError(t, err)
			if !before {
				pair()
			}
			require.Equal(t, remote.device.ID, svc.attachmentFor("cast").ID)
			require.Equal(t, remote.device.Serial, svc.attachmentFor("cast").Serial)
			_, err = svc.SplitDevice(ctx, "cast")
			require.NoError(t, err)
			require.Equal(t, remote.device.ID, svc.attachmentFor(localUSB).ID)
			require.Empty(t, svc.attachmentFor("cast"))
		})
	}
}

func TestBridgeMergeCannotTransferAuthorityBetweenPhysicalDevices(t *testing.T) {
	svc, _, _ := pairedPhone(t)
	ctx := t.Context()
	svc.Devices(ctx)
	row, ok := svc.devices.Get(localUSB)
	require.True(t, ok)
	row.ID, row.BridgeID, row.HostNodeID = "other", "bridge-other", "different-node"
	svc.devices.Upsert(row)
	_, err := svc.MergeDevices(ctx, localUSB, row.ID, "adb-serial=SERIAL1234")
	require.Error(t, err)
	require.Equal(t, row.BridgeID, svc.attachmentFor(row.ID).ID)
}
