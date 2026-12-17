package control

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/androidartifact"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/conformance"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/devices"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/fakes"
)

// executableVerbFixture implements the actual interfaces consumed by direct
// Device Control handlers and flow execution. It records effects separately
// from state reads so a passing matrix row proves dispatch plus postcondition.
type executableVerbFixture struct {
	*fakes.Strategy
	state        strategy.DeviceState
	homeCalls    int
	screenCalls  []string
	unlockCalls  int
	installCalls int
	launchCalls  int
	observes     int
	installed    bool
}

func newExecutableVerbFixture() *executableVerbFixture {
	return &executableVerbFixture{
		Strategy: fakes.New("android-adb", strategy.StatusAvailable, strategy.CapScreenControl, strategy.CapInput, strategy.CapAppLifecycle, strategy.CapScreenshot),
		state:    strategy.DeviceState{ScreenState: "on", LockState: "unlocked", ForegroundPackage: "com.example.home"},
	}
}
func (f *executableVerbFixture) ReadState(context.Context) (strategy.DeviceState, error) {
	return f.state, nil
}
func (f *executableVerbFixture) SetScreenState(_ context.Context, state string) error {
	f.screenCalls = append(f.screenCalls, state)
	f.state.ScreenState = state
	return nil
}
func (f *executableVerbFixture) DismissKeyguard(context.Context) error {
	f.unlockCalls++
	f.state.LockState = "unlocked"
	return nil
}
func (f *executableVerbFixture) GoHome(context.Context) error {
	f.homeCalls++
	f.state.ForegroundPackage = "com.example.home"
	return nil
}
func (f *executableVerbFixture) Inspect(context.Context) (strategy.DeviceInspection, error) {
	return strategy.DeviceInspection{HomeComponent: "com.example.home/.Main"}, nil
}
func (f *executableVerbFixture) Observe(ctx context.Context) (strategy.Frame, error) {
	f.observes++
	return f.Strategy.Observe(ctx)
}
func (f *executableVerbFixture) Actuate(ctx context.Context, action strategy.Actuation) error {
	if action.Action == "install" {
		f.installCalls++
		f.installed = true
		return nil
	}
	if action.Key != nil && action.Key.Key == "KEYCODE_HOME" {
		f.homeCalls++
		f.state.ForegroundPackage = "com.example.home"
		return nil
	}
	return f.Strategy.Actuate(ctx, action)
}
func (f *executableVerbFixture) AppLifecycle(_ context.Context, request strategy.AppLifecycleRequest) (strategy.AppLifecycleResult, error) {
	result := strategy.AppLifecycleResult{Operation: request.Operation, Package: request.Package, Status: strategy.StatusAvailable}
	switch request.Operation {
	case "package-signing-state":
		result.Installed = f.installed
		result.SigningCertificateSHA256 = strings.Repeat("a", 64)
	case "package-state":
		result.Installed = f.installed
		if f.installed {
			result.Package = request.Package
			result.Version = "1"
			result.VersionCode = 1
		}
	case "launch":
		f.launchCalls++
		f.state.ForegroundPackage = request.Package
	case "foreground-state":
		result.ForegroundPackage = f.state.ForegroundPackage
	case "home-state":
		result.HomeComponent = "com.example.home/.Main"
	default:
		return strategy.AppLifecycleResult{}, os.ErrInvalid
	}
	return result, nil
}

func newVerbMatrixService(t *testing.T, fixture *executableVerbFixture) *Service {
	t.Helper()
	service := newCaptureService(t, fixture)
	service.devices.Upsert(devices.Record{ID: "target", Kind: "physical", StrategyID: fixture.ID(), Transport: "usb", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable})
	return service
}

func installFixtureFiles(t *testing.T) (apk string, resolver *verifiedArtifactResolverFixture) {
	t.Helper()
	apk = filepath.Join(t.TempDir(), "matrix.apk")
	data := []byte("fixture apk bytes")
	require.NoError(t, os.WriteFile(apk, data, 0o600))
	digest := sha256.Sum256(data)
	hash := "sha256:" + hex.EncodeToString(digest[:])
	descriptor := androidartifact.Descriptor{ImmutableRef: "android-debug:" + strings.Repeat("0", 64), Kind: "apk", Checksum: hash, APKChecksum: hash, SizeBytes: int64(len(data)), APKSizeBytes: int64(len(data)), PackageName: "com.example.app", VersionName: "1", VersionCode: 1}
	return apk, &verifiedArtifactResolverFixture{descriptor: descriptor, path: apk}
}

func TestDirectInstallDoesNotWakeOrUnlockDevice(t *testing.T) {
	fixture := newExecutableVerbFixture()
	fixture.state = strategy.DeviceState{ScreenState: "off", LockState: "locked"}
	service := newVerbMatrixService(t, fixture)
	service.apkInspector = fixedAPK{identity: androidartifact.APKIdentity{PackageName: "com.example.app", VersionName: "1", VersionCode: 1}}
	apk, _ := installFixtureFiles(t)

	result, err := service.InstallApp(context.Background(), InstallAppRequest{Device: "target", APK: apk})
	require.NoError(t, err)
	require.Equal(t, "installed_verified", result.Status)
	require.Equal(t, []string(nil), fixture.screenCalls, "install must not wake the screen unless the caller explicitly requests Open/Screenshot behavior that requires it")
	require.Zero(t, fixture.unlockCalls, "install must not unlock the device")
	require.Equal(t, "off", fixture.state.ScreenState)
	require.Equal(t, "locked", fixture.state.LockState)
}

func TestFlowHomeUsesTheSameLockedDeviceFenceAsDirectReadyHome(t *testing.T) {
	fixture := newExecutableVerbFixture()
	fixture.state = strategy.DeviceState{ScreenState: "on", LockState: "locked", ForegroundPackage: "com.example.other"}
	service := newVerbMatrixService(t, fixture)
	route := conformance.AndroidVerbRoutes()[3]

	result, err := service.Run(context.Background(), flowFromVerbRoute(route), "target", "matrix")
	require.NoError(t, err)
	require.Equal(t, "auth_failed", result.Disposition)
	require.Equal(t, "locked", fixture.state.LockState)
	require.Zero(t, fixture.homeCalls, "Home must not dispatch before the caller supplies required unlock authority")
	require.Empty(t, fixture.Strategy.Calls())
}
