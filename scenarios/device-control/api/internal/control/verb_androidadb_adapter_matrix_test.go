package control

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/androidartifact"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/conformance"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/devices"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/androidadb"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/androidtvremote"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/googlecast"
)

// androidADBRouteRunner is a stateful, command-level fixture for the concrete
// production AndroidADB adapter. It never shells out to adb or touches a
// device; commands are parsed into a deterministic local device model.
type androidADBRouteRunner struct {
	mu         sync.Mutex
	screen     string
	locked     bool
	foreground string
	installed  bool
	calls      []string
	failAfter  map[string]bool
}

func newAndroidADBRouteRunner() *androidADBRouteRunner {
	return &androidADBRouteRunner{screen: "on", foreground: "com.example.home/.Main", failAfter: map[string]bool{}}
}

func (r *androidADBRouteRunner) Run(_ context.Context, _ string, args ...string) ([]byte, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	command := strings.Join(args, " ")
	r.calls = append(r.calls, command)
	switch {
	case command == "devices -l":
		return []byte("List of devices attached\nserial-1 device model:fixture\n"), nil
	case strings.Contains(command, "exec-out screencap -p"):
		if r.failAfter["screencap -p"] {
			delete(r.failAfter, "screencap -p")
			return nil, errors.New("transport closed during capture")
		}
		return androidADBFixturePNG(), nil
	case strings.Contains(command, "shell input --help"):
		return []byte("Android input help"), nil
	case strings.Contains(command, "shell dumpsys power"):
		if r.screen == "on" {
			return []byte("Display Power: state=ON\nmWakefulness=Awake\n"), nil
		}
		return []byte("Display Power: state=OFF\nmWakefulness=Asleep\n"), nil
	case strings.Contains(command, "shell dumpsys window") || strings.Contains(command, "shell dumpsys keyguard") || strings.Contains(command, "shell cmd statusbar is-keyguard-showing"):
		lock := "mShowingLockscreen=false isStatusBarKeyguard=false"
		if r.locked {
			lock = "mShowingLockscreen=true isStatusBarKeyguard=true"
		}
		return []byte(lock + "\nmCurrentFocus=Window{u0 " + r.foreground + "}"), nil
	case strings.Contains(command, "shell dumpsys activity activities"):
		return []byte("mResumedActivity: ActivityRecord{u0 " + r.foreground + " t42}\n"), nil
	case strings.Contains(command, "shell input keyevent KEYCODE_WAKEUP") || strings.Contains(command, "shell input keyevent KEYCODE_POWER"):
		r.screen = "on"
		if r.failAfter["KEYCODE_WAKEUP"] {
			delete(r.failAfter, "KEYCODE_WAKEUP")
			return nil, errors.New("transport closed after wake dispatch")
		}
		return []byte(""), nil
	case strings.Contains(command, "shell input keyevent KEYCODE_SLEEP"):
		r.screen = "off"
		if r.failAfter["KEYCODE_SLEEP"] {
			delete(r.failAfter, "KEYCODE_SLEEP")
			return nil, errors.New("transport closed after sleep dispatch")
		}
		return []byte(""), nil
	case strings.Contains(command, "shell input keyevent KEYCODE_HOME"):
		r.foreground = "com.example.home/.Main"
		if r.failAfter["KEYCODE_HOME"] {
			delete(r.failAfter, "KEYCODE_HOME")
			return nil, errors.New("transport closed after Home dispatch")
		}
		return []byte(""), nil
	case strings.Contains(command, "shell wm dismiss-keyguard"):
		r.locked = false
		return []byte(""), nil
	case strings.Contains(command, "shell pm list packages"):
		if r.installed && strings.Contains(command, "com.example.app") {
			return []byte("package:com.example.app\n"), nil
		}
		return []byte(""), nil
	case strings.Contains(command, "shell dumpsys package com.example.app"):
		return []byte("versionCode=1 versionName=1\n"), nil
	case strings.Contains(command, "shell pm path com.example.app"):
		if r.installed {
			return []byte("package:/data/app/com.example.app/base.apk\n"), nil
		}
		return []byte(""), nil
	case strings.Contains(command, "shell cmd package resolve-activity"):
		if strings.Contains(command, "com.example.app") {
			return []byte("com.example.app/.MainActivity\n"), nil
		}
		return []byte("com.example.home/.Main\n"), nil
	case strings.Contains(command, "shell am start -W -n"):
		for _, field := range strings.Fields(command) {
			if strings.Contains(field, "/") {
				r.foreground = field
				break
			}
		}
		if r.failAfter["am start -W"] {
			delete(r.failAfter, "am start -W")
			return []byte(""), errors.New("transport closed after launch dispatch")
		}
		return []byte("Status: ok\n"), nil
	case strings.Contains(command, "install -r "):
		r.installed = true
		if r.failAfter["install -r"] {
			delete(r.failAfter, "install -r")
			return []byte(""), errors.New("transport closed after install dispatch")
		}
		return []byte("Success\n"), nil
	case strings.Contains(command, "shell getprop ro.build.version.sdk"):
		return []byte("35\n"), nil
	case strings.Contains(command, "shell am get-current-user"):
		return []byte("0\n"), nil
	case strings.Contains(command, "shell screenrecord --help"):
		return []byte("screenrecord help"), nil
	case strings.Contains(command, "shell resolve-activity"):
		return []byte("com.example.home/.Main\n"), nil
	default:
		return []byte(""), nil
	}
}

func (r *androidADBRouteRunner) commandCount(fragment string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	count := 0
	for _, call := range r.calls {
		if strings.Contains(call, fragment) {
			count++
		}
	}
	return count
}

func (r *androidADBRouteRunner) setScreen(screen string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.screen = screen
}

func (r *androidADBRouteRunner) setForeground(foreground string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.foreground = foreground
}

func androidADBFixturePNG() []byte {
	var out bytes.Buffer
	_ = png.Encode(&out, image.NewRGBA(image.Rect(0, 0, 4, 3)))
	return out.Bytes()
}

func androidADBRouteService(t *testing.T, runner *androidADBRouteRunner) (*Service, *androidadb.Adapter) {
	t.Helper()
	adapter := androidadb.NewWithRunner(runner, "serial-1")
	service := newCaptureService(t, adapter)
	capabilities := []strategy.Capability{
		{Name: strategy.CapScreenControl, Status: strategy.StatusAvailable},
		{Name: strategy.CapInput, Status: strategy.StatusAvailable},
		{Name: strategy.CapScreenshot, Status: strategy.StatusAvailable},
		{Name: strategy.CapAppLifecycle, Status: strategy.StatusAvailable},
	}
	service.devices.Upsert(devices.Record{ID: "target", Kind: "physical", Serial: "serial-1", StrategyID: adapter.ID(), Transport: "usb", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable, Capabilities: capabilities})
	return service, adapter
}

// The Android verb contract applies to Android ADB. This executes the same
// seven-row route table against the concrete adapter using a stateful command
// fixture, rather than claiming other transport families can provide Android
// screen, package, or foreground semantics they do not expose.
func TestAndroidADBConcreteAdapterExecutesAllSevenDirectAndFlowRoutes(t *testing.T) {
	for _, route := range conformance.AndroidVerbRoutes() {
		route := route
		t.Run(route.Verb, func(t *testing.T) {
			for _, mode := range []string{"direct", "flow"} {
				mode := mode
				t.Run(mode, func(t *testing.T) {
					runner := newAndroidADBRouteRunner()
					if route.Verb == "wake" || route.Verb == "ready" {
						runner.setScreen("off")
					}
					if route.Verb == "home" {
						runner.setForeground("com.example.app/.MainActivity")
					}
					if route.Verb == "launch" {
						runner.mu.Lock()
						runner.installed = true
						runner.mu.Unlock()
					}
					service, _ := androidADBRouteService(t, runner)
					service.apkInspector = fixedAPK{identity: androidartifact.APKIdentity{PackageName: "com.example.app", VersionName: "1", VersionCode: 1}}
					if mode == "direct" {
						assertAndroidADBDirectRoute(t, service, route.Verb, runner)
						return
					}
					flow := flowFromVerbRoute(route)
					if route.Verb == "install" {
						apk, resolver := installFixtureFiles(t)
						_ = apk
						service.SetAndroidArtifactResolver(resolver)
						installAndroidADBSignerTool(t)
					}
					var result RunResult
					var err error
					if route.Verb == "install" {
						result, err = service.RunWithLeaseConfirmed(context.Background(), flow, "target", "androidadb-matrix", "", true)
					} else {
						result, err = service.Run(context.Background(), flow, "target", "androidadb-matrix")
					}
					require.NoError(t, err)
					if route.Verb == "install" {
						// The real adapter resolves the installed APK from a device path
						// and verifies its signer. A command fixture cannot make a local
						// file truthfully be `/data/app/.../base.apk`; assert this fails
						// closed after one install instead of faking signer evidence.
						require.Equal(t, "failed", result.Disposition)
						require.Equal(t, 1, runner.commandCount("install -r"))
						require.NotNil(t, result.Chapters[0].ArtifactInstall)
						require.Contains(t, result.Chapters[0].Message, "post-install package signer readback failed")
						return
					}
					require.Equal(t, "passed", result.Disposition, "concrete AndroidADB flow failed its declared postcondition: %+v", result.Chapters)
					switch route.Verb {
					case "wake", "ready":
						require.Greater(t, runner.commandCount("KEYCODE_WAKEUP"), 0)
					case "sleep":
						require.Greater(t, runner.commandCount("KEYCODE_SLEEP"), 0)
					case "home":
						require.Greater(t, runner.commandCount("KEYCODE_HOME"), 0)
					case "launch":
						require.Greater(t, runner.commandCount("am start -W"), 0)
					case "install":
						require.Greater(t, runner.commandCount("install -r"), 0)
					case "capture":
						require.Greater(t, runner.commandCount("screencap -p"), 0)
					}
				})
			}
		})
	}
}

func assertAndroidADBDirectRoute(t *testing.T, service *Service, verb string, runner *androidADBRouteRunner) {
	t.Helper()
	switch verb {
	case "wake", "sleep", "ready":
		result, err := service.Screen(context.Background(), ScreenRequest{Device: "target", Operation: verb})
		require.NoError(t, err)
		require.Equal(t, "verified", result.Status)
	case "home":
		result, err := service.Screen(context.Background(), ScreenRequest{Device: "target", Operation: "ready", Home: true})
		require.NoError(t, err)
		require.Equal(t, "verified", result.Status)
	case "launch":
		result, err := service.LaunchApp(context.Background(), LaunchAppRequest{Device: "target", App: "com.example.app"})
		require.NoError(t, err)
		require.Equal(t, "foreground_verified", result.Status)
	case "install":
		apk, _ := installFixtureFiles(t)
		result, err := service.InstallApp(context.Background(), InstallAppRequest{Device: "target", APK: apk})
		require.NoError(t, err)
		require.Equal(t, "installed_verified", result.Status)
		require.Equal(t, "verified", result.Outcome.PostconditionStatus)
	case "capture":
		result, err := service.Capture(context.Background(), CaptureRequest{Device: "target", Kind: "screenshot"})
		require.NoError(t, err)
		require.Equal(t, "passed", result.Disposition)
	}
}

func installAndroidADBSignerTool(t *testing.T) {
	t.Helper()
	root := t.TempDir()
	bin := filepath.Join(root, "bin")
	buildTools := filepath.Join(root, "build-tools", "35.0.0")
	require.NoError(t, os.MkdirAll(bin, 0o700))
	require.NoError(t, os.MkdirAll(buildTools, 0o700))
	adb := filepath.Join(bin, "adb")
	require.NoError(t, os.WriteFile(adb, []byte("#!/bin/sh\nexit 0\n"), 0o700))
	digest := strings.Repeat("a", 64)
	signer := filepath.Join(buildTools, "apksigner")
	require.NoError(t, os.WriteFile(signer, []byte(fmt.Sprintf("#!/bin/sh\nprintf 'Signer #1 certificate SHA-256 digest: %s\\n'\n", digest)), 0o700))
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func TestAndroidADBConcreteTransportErrorsAreOneShotAndKeepTypedReadback(t *testing.T) {
	for _, verb := range []string{"wake", "sleep", "ready", "home", "launch", "install", "capture"} {
		verb := verb
		t.Run(verb, func(t *testing.T) {
			runner := newAndroidADBRouteRunner()
			faultCommand := map[string]string{"wake": "KEYCODE_WAKEUP", "sleep": "KEYCODE_SLEEP", "ready": "KEYCODE_WAKEUP", "home": "KEYCODE_HOME", "launch": "am start -W", "install": "install -r", "capture": "screencap -p"}[verb]
			runner.failAfter[faultCommand] = true
			if verb == "wake" || verb == "ready" {
				runner.setScreen("off")
			}
			if verb == "home" {
				runner.setForeground("com.example.app/.MainActivity")
			}
			if verb == "launch" {
				runner.mu.Lock()
				runner.installed = true
				runner.mu.Unlock()
			}
			service, _ := androidADBRouteService(t, runner)
			service.apkInspector = fixedAPK{identity: androidartifact.APKIdentity{PackageName: "com.example.app", VersionName: "1", VersionCode: 1}}
			switch verb {
			case "wake", "sleep", "ready":
				result, err := service.Screen(context.Background(), ScreenRequest{Device: "target", Operation: verb})
				require.NoError(t, err)
				require.Equal(t, "verified", result.Status, "fresh readback may verify present state after a transport error")
				screen := outcomeFor(t, result, "screen-"+verb)
				require.Equal(t, "adapter_error", screen.DispatchStatus)
				require.Equal(t, "matching", screen.ObservationStatus)
				require.Equal(t, "verified", screen.PostconditionStatus)
				require.Equal(t, "unproven", screen.CausalityStatus)
				require.Equal(t, 1, runner.commandCount(faultCommand))
			case "home":
				result, err := service.Screen(context.Background(), ScreenRequest{Device: "target", Operation: "ready", Home: true})
				require.NoError(t, err)
				outcome := outcomeFor(t, result, "home")
				require.Equal(t, "adapter_error", outcome.DispatchStatus)
				require.Equal(t, "matching", outcome.ObservationStatus)
				require.Equal(t, "verified", outcome.PostconditionStatus)
				require.Equal(t, "unproven", outcome.CausalityStatus)
				require.Equal(t, 1, runner.commandCount(faultCommand))
			case "launch":
				result, err := service.LaunchApp(context.Background(), LaunchAppRequest{Device: "target", App: "com.example.app"})
				require.NoError(t, err)
				require.Equal(t, "foreground_verified", result.Status)
				require.Equal(t, "adapter_error", result.Outcome.DispatchStatus)
				require.Equal(t, "matching", result.Outcome.ObservationStatus)
				require.Equal(t, "verified", result.Outcome.PostconditionStatus)
				require.Equal(t, "unproven", result.Outcome.CausalityStatus)
				require.Equal(t, 1, runner.commandCount(faultCommand))
			case "install":
				apk, _ := installFixtureFiles(t)
				result, err := service.InstallApp(context.Background(), InstallAppRequest{Device: "target", APK: apk})
				require.NoError(t, err)
				require.Equal(t, "failed", result.Status)
				require.Equal(t, "adapter_error", result.Outcome.DispatchStatus)
				require.Equal(t, "matching", result.Outcome.ObservationStatus)
				require.Equal(t, "verified", result.Outcome.PostconditionStatus)
				require.Equal(t, "unproven", result.Outcome.CausalityStatus)
				require.Equal(t, 1, runner.commandCount(faultCommand))
			case "capture":
				result, err := service.Capture(context.Background(), CaptureRequest{Device: "target", Kind: "screenshot"})
				require.NoError(t, err)
				require.NotEqual(t, "passed", result.Disposition)
				require.Equal(t, 1, runner.commandCount(faultCommand))
			}
			require.Empty(t, service.ListLiveSessionsContext(context.Background()), "the route must release its device lease after success or readback")
		})
	}
}

func TestAndroidADBFlowTransportErrorsAreOneShotAndPreserveTypedOutcome(t *testing.T) {
	for _, route := range conformance.AndroidVerbRoutes() {
		route := route
		t.Run(route.Verb, func(t *testing.T) {
			runner := newAndroidADBRouteRunner()
			faultCommand := map[string]string{"wake": "KEYCODE_WAKEUP", "sleep": "KEYCODE_SLEEP", "ready": "KEYCODE_WAKEUP", "home": "KEYCODE_HOME", "launch": "am start -W", "install": "install -r", "capture": "screencap -p"}[route.Verb]
			runner.failAfter[faultCommand] = true
			if route.Verb == "wake" || route.Verb == "ready" {
				runner.setScreen("off")
			}
			if route.Verb == "home" {
				runner.setForeground("com.example.app/.MainActivity")
			}
			if route.Verb == "launch" {
				runner.mu.Lock()
				runner.installed = true
				runner.mu.Unlock()
			}
			service, _ := androidADBRouteService(t, runner)
			service.apkInspector = fixedAPK{identity: androidartifact.APKIdentity{PackageName: "com.example.app", VersionName: "1", VersionCode: 1}}
			flow := flowFromVerbRoute(route)
			if route.Verb == "install" {
				_, resolver := installFixtureFiles(t)
				service.SetAndroidArtifactResolver(resolver)
				installAndroidADBSignerTool(t)
			}
			var result RunResult
			var err error
			if route.Verb == "install" {
				result, err = service.RunWithLeaseConfirmed(context.Background(), flow, "target", "androidadb-flow-error", "", true)
			} else {
				result, err = service.Run(context.Background(), flow, "target", "androidadb-flow-error")
			}
			require.NoError(t, err)
			wantDisposition := "failed"
			if route.Verb == "capture" {
				// ADB's screenshot capability probe uses the same command as capture.
				// A failed probe must prevent the flow before it claims a usable route.
				wantDisposition = "capability_gap"
			}
			require.Equal(t, wantDisposition, result.Disposition, "a command transport error does not become flow acceptance")
			require.Equal(t, 1, runner.commandCount(faultCommand), "flow dispatch must not be replayed after an adapter error")
			if route.Verb == "install" {
				require.NotNil(t, result.Chapters[0].ArtifactInstall)
				require.NotNil(t, result.Chapters[0].ArtifactInstall.Outcome)
				require.Equal(t, "adapter_error", result.Chapters[0].ArtifactInstall.Outcome.DispatchStatus)
				require.Equal(t, "unproven", result.Chapters[0].ArtifactInstall.Outcome.CausalityStatus)
			} else if route.Verb != "capture" {
				require.NotNil(t, result.Chapters[0].Outcome, "flow must preserve dispatch/readback outcome for %s", route.Verb)
				require.Equal(t, "adapter_error", result.Chapters[0].Outcome.DispatchStatus)
				require.Equal(t, "unproven", result.Chapters[0].Outcome.CausalityStatus)
			}
			require.Empty(t, service.ListLiveSessionsContext(context.Background()), "failed flow must release its device lease")
		})
	}
}

// TV control adapters are complementary transports. Their declarations must
// not advertise the Android seven-verb contract where the adapter cannot
// provide screen power, app lifecycle, or an actual screenshot.
func TestComplementaryTVAdapterDeclarationsDoNotClaimAndroidVerbCapabilities(t *testing.T) {
	for _, adapter := range []strategy.Strategy{androidtvremote.New(), googlecast.New()} {
		adapter := adapter
		t.Run(adapter.ID(), func(t *testing.T) {
			declaration, err := adapter.Describe(context.Background())
			require.NoError(t, err)
			for _, capability := range []string{strategy.CapScreenControl, strategy.CapAppLifecycle, strategy.CapScreenshot} {
				declared, exists := declaration.Capabilities[capability]
				if exists {
					require.NotEqual(t, strategy.StatusAvailable, declared.Status, "%s must not advertise Android capability %s", adapter.ID(), capability)
				}
			}
			if screenshot, exists := declaration.Capabilities[strategy.CapScreenshot]; exists {
				require.NotEmpty(t, screenshot.Reason, "an explicit unavailable screenshot claim must explain the transport boundary")
			}
		})
	}
}

func TestAndroidADBDeclarationAdvertisesEveryCapabilityUsedBySevenVerbRoutes(t *testing.T) {
	runner := newAndroidADBRouteRunner()
	adapter := androidadb.NewWithRunner(runner, "serial-1")
	declaration, err := adapter.Describe(context.Background())
	require.NoError(t, err)
	for _, route := range conformance.AndroidVerbRoutes() {
		required := map[string]bool{}
		for _, capability := range route.DirectCapabilities {
			required[capability] = true
		}
		for _, step := range route.FlowSteps {
			for _, capability := range step.RequiredCapabilities {
				required[capability] = true
			}
		}
		for capability := range required {
			got, exists := declaration.Capabilities[capability]
			require.True(t, exists, "%s route %s declares capability without an ADB declaration", route.Verb, capability)
			require.Equal(t, strategy.StatusAvailable, got.Status, "%s route capability %s is not usable in this deterministic adapter fixture", route.Verb, capability)
		}
	}
}
