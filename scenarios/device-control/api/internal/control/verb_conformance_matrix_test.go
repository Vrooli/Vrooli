package control

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/androidartifact"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/conformance"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/devices"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/fakes"
	strategyregistry "github.com/vrooli/vrooli/scenarios/device-control/api/strategy/registry"
)

func flowFromVerbRoute(route conformance.VerbRoute) Flow {
	flow := route.Flow()
	return Flow{ID: flow.ID, Name: flow.Name, Steps: flow.Steps, RequireUnlocked: flow.RequireUnlocked, AuthProfileID: flow.AuthProfileID}
}

func TestAndroidVerbFlowMatrixMatchesAvailableCapabilitiesAndFailsClosed(t *testing.T) {
	for _, route := range conformance.AndroidVerbRoutes() {
		route := route
		t.Run(route.Verb, func(t *testing.T) {
			flow := flowFromVerbRoute(route)
			caps := map[string]bool{}
			for _, step := range route.FlowSteps {
				for _, capability := range step.RequiredCapabilities {
					caps[capability] = true
				}
			}
			capNames := make([]string, 0, len(caps))
			for capability := range caps {
				capNames = append(capNames, capability)
			}
			strategyID := "matrix-" + route.Verb
			if route.Verb == "install" {
				strategyID = "android-adb"
			}
			supported := &unsupportedVerbMatrixStrategy{Strategy: fakes.New(strategyID, strategy.StatusAvailable, capNames...)}
			service := New(strategyregistry.New(supported))
			if route.Verb == "install" {
				service.SetAndroidArtifactResolver(&verifiedArtifactResolverFixture{})
			}
			if report := service.Validate(context.Background(), flow, supported.ID()); !report.Runnable {
				t.Fatalf("declared executable route rejected: %+v", report)
			}
			if route.Verb == "install" {
				missingResolver := New(strategyregistry.New(supported)).Validate(context.Background(), flow, supported.ID())
				require.False(t, missingResolver.Runnable, "install flow must fail closed without its artifact producer")
				wrongStrategy := fakes.New("matrix-install-wrong-strategy", strategy.StatusAvailable, capNames...)
				wrongService := New(strategyregistry.New(wrongStrategy))
				wrongService.SetAndroidArtifactResolver(&verifiedArtifactResolverFixture{})
				require.False(t, wrongService.Validate(context.Background(), flow, wrongStrategy.ID()).Runnable, "verified Android install must reject a non-android-adb route")
			}

			for capability := range caps {
				unsupported := fakes.New("matrix-unsupported-"+route.Verb, strategy.StatusAvailable, capNames...)
				declaration := unsupported.Declaration
				entry := declaration.Capabilities[capability]
				entry.Status = strategy.StatusUnavailable
				entry.Reason = "fixture has no executable route"
				declaration.Capabilities[capability] = entry
				unsupported.Declaration = declaration
				service := New(strategyregistry.New(unsupported))
				report := service.Validate(context.Background(), flow, unsupported.ID())
				if report.Runnable {
					t.Fatalf("flow advertised unsupported %s capability as runnable: %+v", capability, report)
				}
			}
		})
	}
}

type unsupportedVerbMatrixStrategy struct {
	*fakes.Strategy
	stateReads  int
	screenCalls int
	homeCalls   int
	observes    int
}

func (f *unsupportedVerbMatrixStrategy) ReadState(context.Context) (strategy.DeviceState, error) {
	f.stateReads++
	return strategy.DeviceState{ScreenState: "on", LockState: "unlocked", ForegroundPackage: "com.example.home"}, nil
}
func (f *unsupportedVerbMatrixStrategy) SetScreenState(context.Context, string) error {
	f.screenCalls++
	return nil
}
func (f *unsupportedVerbMatrixStrategy) GoHome(context.Context) error {
	f.homeCalls++
	return nil
}
func (f *unsupportedVerbMatrixStrategy) Inspect(context.Context) (strategy.DeviceInspection, error) {
	return strategy.DeviceInspection{HomeComponent: "com.example.home/.Main"}, nil
}
func (f *unsupportedVerbMatrixStrategy) Observe(ctx context.Context) (strategy.Frame, error) {
	f.observes++
	return f.Strategy.Observe(ctx)
}

func TestAndroidDirectVerbMatrixWithUnavailableCapabilityDoesNotDispatch(t *testing.T) {
	for _, route := range conformance.AndroidVerbRoutes() {
		route := route
		t.Run(route.Verb, func(t *testing.T) {
			capability := route.DirectCapabilities[0]
			base := fakes.New("direct-matrix-"+route.Verb, strategy.StatusAvailable, capability)
			declaration := base.Declaration
			entry := declaration.Capabilities[capability]
			entry.Status = strategy.StatusUnavailable
			entry.Reason = "fixture has no executable route"
			declaration.Capabilities[capability] = entry
			base.Declaration = declaration
			adapter := &unsupportedVerbMatrixStrategy{Strategy: base}
			service := New(strategyregistry.New(adapter))
			service.devices.Upsert(devices.Record{ID: "target", Kind: "physical", StrategyID: adapter.ID(), Transport: "usb", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable})

			switch route.Verb {
			case "wake", "sleep", "ready":
				_, err := service.Screen(context.Background(), ScreenRequest{Device: "target", Operation: route.Verb})
				require.Error(t, err)
			case "home":
				_, err := service.Screen(context.Background(), ScreenRequest{Device: "target", Operation: "ready", Home: true})
				require.Error(t, err)
			case "launch":
				result, err := service.LaunchApp(context.Background(), LaunchAppRequest{Device: "target", App: "com.example.app"})
				require.NoError(t, err)
				require.NotEqual(t, "foreground_verified", result.Status)
			case "install":
				apk := filepath.Join(t.TempDir(), "sample.apk")
				require.NoError(t, os.WriteFile(apk, []byte("fixture"), 0o600))
				service.apkInspector = fixedAPK{identity: androidartifact.APKIdentity{PackageName: "com.example.app", VersionName: "1", VersionCode: 1}}
				_, err := service.InstallApp(context.Background(), InstallAppRequest{Device: "target", APK: apk})
				require.NoError(t, err)
			case "capture":
				result, err := service.Capture(context.Background(), CaptureRequest{Device: "target", Kind: "screenshot"})
				require.NoError(t, err)
				require.NotEqual(t, "passed", result.Disposition)
			}
			require.Empty(t, adapter.Calls(), "unavailable direct route must not actuate")
			require.Empty(t, adapter.LifecycleCalls(), "unavailable direct route must not issue lifecycle commands")
			require.Zero(t, adapter.screenCalls)
			require.Zero(t, adapter.homeCalls)
			require.Zero(t, adapter.observes)
		})
	}
}

type screenControllerWithoutState struct {
	*fakes.Strategy
	calls int
}

func (f *screenControllerWithoutState) SetScreenState(context.Context, string) error {
	f.calls++
	return nil
}

func TestVerbMatrixNeverReportsVerifiedScreenWithoutTypedReadback(t *testing.T) {
	for _, mode := range []string{"direct", "flow"} {
		t.Run(mode, func(t *testing.T) {
			adapter := &screenControllerWithoutState{Strategy: fakes.New("no-readback", strategy.StatusAvailable, strategy.CapScreenControl)}
			service := New(strategyregistry.New(adapter))
			service.devices.Upsert(devices.Record{ID: "target", StrategyID: adapter.ID(), Transport: "usb", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable})
			if mode == "direct" {
				result, err := service.Screen(context.Background(), ScreenRequest{Device: "target", Operation: "wake"})
				require.Error(t, err)
				require.NotEqual(t, "verified", result.Status)
				require.Zero(t, adapter.calls, "direct route must fail before an unverifiable effect")
				return
			}
			result, err := service.Run(context.Background(), Flow{Steps: []Step{{ID: "wake", Kind: "screen", Target: "wake", Postconditions: []Condition{{Kind: "screen-on"}}}}}, "target", "fixture")
			require.NoError(t, err)
			require.Equal(t, "capability_gap", result.Disposition)
			require.Zero(t, adapter.calls, "flow must refuse before effect if typed state cannot be read")
		})
	}
}

func TestEffectfulFlowVerbsWithRetryBudgetsDispatchAtMostOnce(t *testing.T) {
	for _, tc := range []struct {
		name       string
		capability string
		step       Step
	}{
		{name: "input key", capability: strategy.CapInput, step: Step{ID: "home", Kind: "key", Target: "KEYCODE_HOME"}},
		{name: "app launch", capability: strategy.CapAppLifecycle, step: Step{ID: "launch", Kind: "launch", Target: "com.example.app"}},
		{name: "app install", capability: strategy.CapAppLifecycle, step: Step{ID: "install", Kind: "install", Target: "com.example.app"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			adapter := fakes.New("no-replay", strategy.StatusAvailable, tc.capability)
			adapter.ActuateErr = errors.New("transport closed after dispatch")
			adapter.LifecycleErr = errors.New("transport closed after dispatch")
			service := New(strategyregistry.New(adapter))
			service.devices.Upsert(devices.Record{ID: "target", StrategyID: adapter.ID(), Transport: "usb", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable})
			tc.step.RequiredCapabilities = []string{tc.capability}
			tc.step.RetryBudget = 3
			result, err := service.Run(context.Background(), Flow{RetryBudget: 3, Steps: []Step{tc.step}}, "target", "fixture")
			require.NoError(t, err)
			require.Equal(t, "failed", result.Disposition)
			if tc.step.Kind == "launch" {
				var launchCalls, verificationReads int
				for _, call := range adapter.LifecycleCalls() {
					switch call.Operation {
					case "launch":
						launchCalls++
					case "foreground-state":
						verificationReads++
					}
				}
				require.Equal(t, 1, launchCalls, "uncertain lifecycle effect must not be replayed")
				require.Equal(t, 1, verificationReads, "uncertain launch gets one readback, not another launch")
			} else {
				require.Len(t, adapter.Calls(), 1, "uncertain input/install dispatch must not be replayed")
			}
		})
	}
}

type declaredOnlyVerbStrategy struct {
	declaration strategy.Declaration
}

func (s declaredOnlyVerbStrategy) ID() string { return s.declaration.StrategyID }
func (s declaredOnlyVerbStrategy) Describe(context.Context) (strategy.Declaration, error) {
	return s.declaration, nil
}

func TestAndroidFlowVerbCapabilityCannotSubstituteForMissingInterface(t *testing.T) {
	for _, route := range conformance.AndroidVerbRoutes() {
		route := route
		t.Run(route.Verb, func(t *testing.T) {
			base := fakes.New("declaration-only-"+route.Verb, strategy.StatusAvailable)
			caps := map[string]bool{}
			for _, step := range route.FlowSteps {
				for _, capability := range step.RequiredCapabilities {
					caps[capability] = true
				}
			}
			for capability := range caps {
				base.Declaration.Capabilities[capability] = strategy.Capability{Name: capability, Status: strategy.StatusAvailable}
			}
			service := New(strategyregistry.New(declaredOnlyVerbStrategy{declaration: base.Declaration}))
			report := service.Validate(context.Background(), flowFromVerbRoute(route), base.ID())
			if report.Runnable {
				t.Fatalf("declared capabilities without the required adapter interfaces qualified %s: %+v", route.Verb, report)
			}
		})
	}
}

func TestAndroidDirectVerbCapabilityCannotSubstituteForMissingInterface(t *testing.T) {
	for _, route := range conformance.AndroidVerbRoutes() {
		route := route
		t.Run(route.Verb, func(t *testing.T) {
			base := fakes.New("declaration-only-direct-"+route.Verb, strategy.StatusAvailable)
			for _, capability := range route.DirectCapabilities {
				base.Declaration.Capabilities[capability] = strategy.Capability{Name: capability, Status: strategy.StatusAvailable}
			}
			service := New(strategyregistry.New(declaredOnlyVerbStrategy{declaration: base.Declaration}))
			service.devices.Upsert(devices.Record{ID: "target", Kind: "physical", StrategyID: base.ID(), Transport: "usb", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable})
			switch route.Verb {
			case "wake", "sleep", "ready":
				_, err := service.Screen(context.Background(), ScreenRequest{Device: "target", Operation: route.Verb})
				require.Error(t, err)
			case "home":
				_, err := service.Screen(context.Background(), ScreenRequest{Device: "target", Operation: "ready", Home: true})
				require.Error(t, err)
			case "launch":
				result, err := service.LaunchApp(context.Background(), LaunchAppRequest{Device: "target", App: "com.example.app"})
				require.NoError(t, err)
				require.NotEqual(t, "foreground_verified", result.Status)
			case "install":
				apk := filepath.Join(t.TempDir(), "sample.apk")
				require.NoError(t, os.WriteFile(apk, []byte("fixture"), 0o600))
				service.apkInspector = fixedAPK{identity: androidartifact.APKIdentity{PackageName: "com.example.app", VersionName: "1", VersionCode: 1}}
				result, err := service.InstallApp(context.Background(), InstallAppRequest{Device: "target", APK: apk})
				require.NoError(t, err)
				require.NotEqual(t, "installed_verified", result.Status)
			case "capture":
				result, err := service.Capture(context.Background(), CaptureRequest{Device: "target", Kind: "screenshot"})
				require.NoError(t, err)
				require.NotEqual(t, "passed", result.Disposition)
			}
		})
	}
}
