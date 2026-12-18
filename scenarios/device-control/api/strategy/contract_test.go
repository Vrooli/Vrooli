package strategy_test

import (
	"context"
	"encoding/json"
	"testing"

	strategy "github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/androidadb"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/iosmirror"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/iossimctl"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/iosxcuitest"

	"github.com/stretchr/testify/require"
)

type successfulProbeRunner struct{}

func TestLifecycleResultOmitsUnknownInstalledState(t *testing.T) {
	encoded, err := json.Marshal(strategy.AppLifecycleResult{Operation: "launch", Status: "available", Outcome: "accepted"})
	require.NoError(t, err)
	require.NotContains(t, string(encoded), `"installed"`)
	require.NotContains(t, string(encoded), `"observed_at"`)
	encoded, err = json.Marshal(strategy.AppLifecycleResult{Operation: "package-state", Status: "available"})
	require.NoError(t, err)
	require.Contains(t, string(encoded), `"installed":false`)
}

func TestPackageStateJSONIncludesReadBackVersionCodeAndOmitsUnknown(t *testing.T) {
	encoded, err := json.Marshal(strategy.AppLifecycleResult{
		Operation: "package-state", Status: "available", Installed: true,
		Version: "1.0.1", VersionCode: 2,
	})
	require.NoError(t, err)
	require.Contains(t, string(encoded), `"version_code":2`)

	encoded, err = json.Marshal(strategy.AppLifecycleResult{
		Operation: "package-state", Status: "available", Installed: true,
		Version: "1.0.1",
	})
	require.NoError(t, err)
	require.NotContains(t, string(encoded), `"version_code"`)
}

func TestDeviceStateOmitsUnknownMobileBooleans(t *testing.T) {
	encoded, err := json.Marshal(strategy.DeviceState{Properties: map[string]strategy.PropertyValue{"volume": {Value: 0.7, Status: strategy.StatusAvailable}}})
	require.NoError(t, err)
	require.NotContains(t, string(encoded), "auto_rotate")
	require.NotContains(t, string(encoded), "charging")
	require.NotContains(t, string(encoded), "battery_level")
}

// An observed false or zero is a real value and must survive; only an
// unobserved field is omitted. This is the pointer-field rule, not a
// Known-flag plus custom marshaller.
func TestDeviceStatePreservesKnownFalseAndZero(t *testing.T) {
	disabled, charging, zero := false, false, 0
	encoded, err := json.Marshal(strategy.DeviceState{AutoRotate: &disabled, Charging: &charging, BatteryLevel: &zero})
	require.NoError(t, err)
	require.Contains(t, string(encoded), `"auto_rotate":false`)
	require.Contains(t, string(encoded), `"charging":false`)
	require.Contains(t, string(encoded), `"battery_level":0`)
}

// A macOS-only adapter declares its execution substrate up front, before any
// prerequisite probe. A Linux or Windows control plane reaches it through a
// trusted macOS node rather than through a host-OS list, and the declaration is
// always typed: it names a substrate and a next action, never a silent gap.
// [REQ:DVC-P0-001]
func TestHostResolutionIsTerminalBeforePrerequisites(t *testing.T) {
	for _, adapter := range []strategy.Strategy{iossimctl.New(), iosxcuitest.New(), iosmirror.New()} {
		declaration, err := adapter.Describe(context.Background())
		require.NoError(t, err, adapter.ID())
		require.Contains(t, declaration.Substrates, "macos-host", adapter.ID())
		require.NotEqual(t, strategy.StatusAvailable, declaration.Status, adapter.ID())
		require.NotEmpty(t, declaration.NextActions, adapter.ID())
	}
}

// On the host that can supply the substrate, the adapter reports a typed
// unavailable disposition with the exact prerequisite to satisfy.
func TestSupportedHostUsesPrerequisiteDispositionOnForcedDarwin(t *testing.T) { // [REQ:DVC-P0-001]
	old := strategy.HostOS
	t.Cleanup(func() { strategy.HostOS = old })
	strategy.HostOS = "darwin"
	for _, adapter := range []strategy.Strategy{iossimctl.New(), iosxcuitest.New(), iosmirror.New()} {
		declaration, err := adapter.Describe(context.Background())
		require.NoError(t, err, adapter.ID())
		require.Equal(t, strategy.StatusUnavailable, declaration.Status, adapter.ID())
		require.NotEmpty(t, declaration.NextActions, adapter.ID())
	}
}

func TestEvidenceClassIsStructuralAndIosMirrorIsNotPromotable(t *testing.T) { // [REQ:DVC-P1-003]
	old := strategy.HostOS
	t.Cleanup(func() { strategy.HostOS = old })
	strategy.HostOS = "linux"
	for _, adapter := range []strategy.Strategy{iossimctl.New(), iosxcuitest.New(), iosmirror.New()} {
		declaration, err := adapter.Describe(context.Background())
		require.NoError(t, err, adapter.ID())
		require.NotEmpty(t, declaration.EvidenceClass, adapter.ID())
		if adapter.ID() == "ios-mirror" {
			require.False(t, declaration.Promotable)
			require.Equal(t, "advisory-ocr", declaration.EvidenceClass)
		}
	}

	android, err := androidadb.NewWithRunner(successfulProbeRunner{}, "").Describe(context.Background())
	require.NoError(t, err)
	require.Equal(t, "release-grade", android.EvidenceClass)
	require.True(t, android.Promotable)
}

func (successfulProbeRunner) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	if name == "adb" && len(args) == 1 && args[0] == "devices" {
		return []byte("List of devices attached\nserial-1 device\n"), nil
	}
	if name == "adb" && len(args) >= 4 && args[0] == "-s" && args[2] == "shell" && args[3] == "getprop" {
		return []byte("13\n"), nil
	}
	return []byte("probe ok"), nil
}

func TestDeclaredAndroidStepsHaveExecutorImplementations(t *testing.T) {
	declaration, err := androidadb.NewWithRunner(successfulProbeRunner{}, "").Describe(context.Background())
	require.NoError(t, err)
	require.Equal(t, strategy.StatusAvailable, declaration.Status)
	adapter := androidadb.NewWithRunner(successfulProbeRunner{}, "")
	steps := strategy.ExecutableStepKinds(adapter, declaration)
	require.NotEmpty(t, steps)
	for _, kind := range steps {
		op := strategy.Operation(kind)
		require.Equal(t, kind, op.Kind)
		require.Empty(t, op.Gap(adapter, declaration))
	}
	for _, kind := range []string{"pinch", "screenrecord", "bluetooth", "airplane-mode"} {
		require.NotContains(t, steps, kind)
	}
}

func TestVerifiedArtifactInstallIsAndroidADBOnly(t *testing.T) {
	android, err := androidadb.NewWithRunner(successfulProbeRunner{}, "").Describe(context.Background())
	require.NoError(t, err)
	require.Contains(t, strategy.StepKinds(android), "install-artifact")

	other := strategy.Declaration{StrategyID: "other", Status: strategy.StatusAvailable, Capabilities: map[string]strategy.Capability{
		strategy.CapAppLifecycle: {Name: strategy.CapAppLifecycle, Status: strategy.StatusAvailable},
	}}
	require.NotContains(t, strategy.StepKinds(other), "install-artifact")
}
