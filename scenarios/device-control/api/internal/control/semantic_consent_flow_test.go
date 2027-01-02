package control

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/androidartifact"
	devicedomain "github.com/vrooli/vrooli/scenarios/device-control/api/internal/devices"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/fakes"
	strategyregistry "github.com/vrooli/vrooli/scenarios/device-control/api/strategy/registry"
)

type semanticConsentFlowFixture struct {
	*verifiedArtifactStrategyFixture
	foreground string
	calls      []string
}

func (f *semanticConsentFlowFixture) Actuate(ctx context.Context, event strategy.Actuation) error {
	f.calls = append(f.calls, event.Action)
	switch event.Action {
	case "package-state":
		installed := f.existingInstall || len(f.installedBytes) > 0
		switch event.Value {
		case "absent":
			if installed {
				return fmt.Errorf("package %s is still installed", event.Package)
			}
		case "present":
			if !installed {
				return fmt.Errorf("package %s is not installed", event.Package)
			}
		default:
			return fmt.Errorf("unsupported package-state expectation %q", event.Value)
		}
		return nil
	case "settings-open":
		if event.Value != "accessibility" {
			return fmt.Errorf("unexpected settings route %q", event.Value)
		}
		f.foreground = "com.android.settings"
		return nil
	default:
		return f.verifiedArtifactStrategyFixture.Actuate(ctx, event)
	}
}

func (f *semanticConsentFlowFixture) ReadState(context.Context) (strategy.DeviceState, error) {
	return strategy.DeviceState{ScreenState: "on", LockState: "unlocked", ForegroundPackage: f.foreground}, nil
}

func (f *semanticConsentFlowFixture) AppLifecycle(ctx context.Context, request strategy.AppLifecycleRequest) (strategy.AppLifecycleResult, error) {
	f.calls = append(f.calls, request.Operation)
	if request.Operation != "package-state" {
		return f.verifiedArtifactStrategyFixture.AppLifecycle(ctx, request)
	}
	installed := f.existingInstall || len(f.installedBytes) > 0
	if request.Value == "absent" && installed {
		return strategy.AppLifecycleResult{Operation: request.Operation, Package: request.Package, Status: strategy.StatusAvailable, Installed: true}, fmt.Errorf("package %s is still installed", request.Package)
	}
	if request.Value == "present" && !installed {
		return strategy.AppLifecycleResult{Operation: request.Operation, Package: request.Package, Status: strategy.StatusAvailable, Installed: false}, fmt.Errorf("package %s is not installed", request.Package)
	}
	return strategy.AppLifecycleResult{Operation: request.Operation, Package: request.Package, Status: strategy.StatusAvailable, Installed: installed, Version: "1.0.0", VersionCode: 1}, nil
}

func TestConsentPreparationFlowInstallsReadsBackAndOnlyOpensAccessibilitySettings(t *testing.T) {
	apkPath := filepath.Join(t.TempDir(), "capture.apk")
	apkBytes := []byte("immutable capture APK fixture")
	require.NoError(t, os.WriteFile(apkPath, apkBytes, 0o600))

	base := fakes.New("android-adb", strategy.StatusAvailable, strategy.CapInput, strategy.CapAppLifecycle)
	adapter := &semanticConsentFlowFixture{verifiedArtifactStrategyFixture: &verifiedArtifactStrategyFixture{Strategy: base, version: "1.0.0", versionCode: 1}}
	svc := New(strategyregistry.New(adapter))
	deviceID := "moto-g7-fixture"
	svc.devices.Upsert(devicedomain.Record{ID: deviceID, StrategyID: "android-adb", Transport: "usb", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable, Capabilities: []strategy.Capability{{Name: strategy.CapInput, Status: strategy.StatusAvailable}, {Name: strategy.CapAppLifecycle, Status: strategy.StatusAvailable}}})

	descriptor := androidartifact.Descriptor{
		ImmutableRef: "android-debug:" + strings.Repeat("f", 64),
		Checksum:     "sha256:" + strings.Repeat("f", 64),
		APKChecksum:  "sha256:" + strings.Repeat("e", 64),
		PackageName:  "com.vrooli.devicecontrol.capture",
		VersionName:  "1.0.0",
		VersionCode:  1,
	}
	svc.SetAndroidArtifactResolver(&verifiedArtifactResolverFixture{descriptor: descriptor, path: apkPath})
	lease, err := svc.Acquire(deviceID, "operator", time.Minute)
	require.NoError(t, err)

	flow := Flow{Steps: []Step{
		{ID: "require-absent", Kind: "package-state", Arguments: map[string]any{"package": descriptor.PackageName, "expected": "absent"}, RequiredCapabilities: []string{strategy.CapAppLifecycle}},
		{ID: "install", Kind: "install-artifact", RequiredCapabilities: []string{strategy.CapAppLifecycle}, Arguments: map[string]any{"artifact_ref": descriptor.ImmutableRef, "package": descriptor.PackageName, "version_name": descriptor.VersionName}},
		{ID: "require-installed", Kind: "package-state", Arguments: map[string]any{"package": descriptor.PackageName, "expected": "present"}, RequiredCapabilities: []string{strategy.CapAppLifecycle}},
		{ID: "open-settings", Kind: "settings-open", Target: "accessibility", RequiredCapabilities: []string{strategy.CapAppLifecycle}},
		{ID: "verify-settings", Kind: "assert-foreground", Target: "com.android.settings"},
	}}
	result, err := svc.RunWithLeaseConfirmed(context.Background(), flow, deviceID, "operator", lease.LeaseToken, true)
	require.NoError(t, err)
	require.Equal(t, "passed", result.Disposition, "%+v calls=%v", result.Chapters, adapter.calls)
	require.NotNil(t, result.Chapters[1].ArtifactInstall)
	require.True(t, result.Chapters[1].ArtifactInstall.PostInstallVerified)
	require.Equal(t, "com.android.settings", adapter.foreground)
	require.Equal(t, []string{"package-state", "package-signing-state", "install", "package-state", "package-signing-state", "package-state", "settings-open"}, adapter.calls)
	require.Equal(t, apkBytes, adapter.installedBytes)
	for _, call := range adapter.calls {
		require.NotContains(t, call, "grant-permission")
		require.NotContains(t, call, "permission")
	}
}

func TestConsentPreparationFlowStopsBeforeInstallWhenPackageAlreadyExists(t *testing.T) {
	base := fakes.New("android-adb", strategy.StatusAvailable, strategy.CapInput, strategy.CapAppLifecycle)
	adapter := &semanticConsentFlowFixture{verifiedArtifactStrategyFixture: &verifiedArtifactStrategyFixture{Strategy: base, existingInstall: true}}
	svc := New(strategyregistry.New(adapter))
	deviceID := "moto-g7-fixture"
	svc.devices.Upsert(devicedomain.Record{ID: deviceID, StrategyID: "android-adb", Transport: "usb", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable, Capabilities: []strategy.Capability{{Name: strategy.CapInput, Status: strategy.StatusAvailable}, {Name: strategy.CapAppLifecycle, Status: strategy.StatusAvailable}}})
	lease, err := svc.Acquire(deviceID, "operator", time.Minute)
	require.NoError(t, err)
	flow := Flow{Steps: []Step{
		{ID: "require-absent", Kind: "package-state", Arguments: map[string]any{"package": "com.vrooli.devicecontrol.capture", "expected": "absent"}, RequiredCapabilities: []string{strategy.CapAppLifecycle}},
		{ID: "open-settings", Kind: "settings-open", Target: "accessibility", RequiredCapabilities: []string{strategy.CapAppLifecycle}},
	}}
	result, err := svc.RunWithLeaseConfirmed(context.Background(), flow, deviceID, "operator", lease.LeaseToken, true)
	require.NoError(t, err)
	require.Equal(t, "failed", result.Disposition, "%+v calls=%v", result.Chapters, adapter.calls)
	require.Equal(t, []string{"package-state"}, adapter.calls)
	require.Empty(t, adapter.installedBytes)
}
