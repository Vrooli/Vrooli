package androidadb

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/vrooli/platform-go/substrate"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/identity"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

// ForInventoryEndpoint limits even the property reads in Enumerate to the
// selected transport. A caller must still verify the returned device ID.
// ScopeInventoryEndpoint implements strategy.InventoryEndpointScoper.
func (a *Adapter) ScopeInventoryEndpoint(endpoint, expectedSerial string) strategy.Strategy {
	return a.ForInventoryEndpoint(endpoint, expectedSerial)
}

func (a *Adapter) ForInventoryEndpoint(endpoint, expectedSerial string) *Adapter {
	adapter := a.newScope()
	adapter.identitySerial, adapter.endpoint = expectedSerial, endpoint
	adapter.transport = transportForSerial(endpoint)
	return adapter
}

func (a *Adapter) Enumerate(ctx context.Context) ([]strategy.Device, error) {
	runner := a.runner
	selected, scoped := runner.(avdRunner)
	if scoped {
		runner = selected.Runner
	}
	out, err := runner.Run(ctx, "adb", "devices", "-l")
	if err != nil {
		return nil, fmt.Errorf("adb device enumeration: %w", err)
	}
	now := time.Now().UTC()
	devices := make([]strategy.Device, 0)
	guest := runnerGuest(runner)
	avdCounts := make(map[string]int)
	for _, line := range strings.Split(string(out), "\n") {
		fields := strings.Fields(strings.TrimSpace(line))
		if len(fields) < 2 || fields[0] == "List" {
			continue
		}
		serial, state := fields[0], fields[1]
		if guest != nil && serial != guest.serial {
			continue
		}
		if a.endpoint != "" && serial != a.endpoint {
			continue
		}
		if strings.HasPrefix(serial, "emulator-") {
			avd, _, ok := observeAVD(ctx, runner, fields)
			if ok && (!scoped || avd.identity == selected.identity) {
				avdCounts[avd.identity]++
				devices = append(devices, strategy.Device{
					ID: avd.identity, Serial: avd.identity, IdentityKey: avd.identity, IdentityKind: string(identity.AndroidAVD),
					DeviceClass: strategy.ClassPhone, Endpoint: serial, Model: avd.name, OSVersion: avd.version, StrategyID: a.ID(), Transport: "usb",
					Health: strategy.StatusAvailable, ObservedAt: now,
				})
			}
			continue
		}
		if scoped {
			continue
		}
		identitySerial := serial
		if a.transport == "wireless" && a.endpoint != "" && serial == a.endpoint && a.identitySerial != "" {
			identitySerial = a.identitySerial
		}
		model := ""
		for _, field := range fields[2:] {
			if strings.HasPrefix(field, "model:") {
				model = strings.TrimPrefix(field, "model:")
			}
		}
		health, reason := strategy.StatusAvailable, ""
		switch state {
		case "unauthorized":
			health, reason = "unauthorized", "device is present but unauthorized; accept the Allow USB debugging prompt on the device screen (choose Always allow)"
		case "offline":
			health, reason = strategy.HealthUnreachable, "device is present but offline; verify Android wireless debugging and network reachability"
			if a.transport != "wireless" {
				reason = "device is present but offline; set USB mode to File Transfer and replug"
			}
		case "no permissions":
			health, reason = strategy.HealthUnreachable, "insufficient permissions; verify the host authorization and Android debugging state"
			if a.transport != "wireless" {
				reason = "insufficient permissions; install the udev rule and replug"
			}
		case "device":
		default:
			health, reason = strategy.HealthUnreachable, "device state is "+state
		}
		endpoint := serial
		if state == "device" && isWirelessSelector(serial) {
			selector := serial
			if a.endpoint != "" && serial == a.endpoint {
				selector = a.endpoint
			}
			resolved, resolveErr := a.runner.Run(ctx, "adb", "-s", selector, "shell", "getprop", "ro.serialno")
			identitySerial = strings.TrimSpace(string(resolved))
			if resolveErr != nil || identitySerial == "" {
				// Do not infer durable hardware identity from a connected endpoint.
				continue
			}
			if a.endpoint == selector && a.identitySerial != "" && identitySerial != a.identitySerial {
				// Reused addresses can point to another device after a reconnect.
				continue
			}
		}
		digest := sha256.Sum256([]byte(identitySerial))
		osVersion := ""
		if state == "device" {
			selector := serial
			if a.endpoint != "" && serial == a.endpoint {
				selector = a.endpoint
			}
			if version, versionErr := a.runner.Run(ctx, "adb", "-s", selector, "shell", "getprop", "ro.build.version.release"); versionErr == nil {
				osVersion = strings.TrimSpace(string(version))
			}
		}
		devices = append(devices, strategy.Device{ID: "android-" + hex.EncodeToString(digest[:8]), Serial: identitySerial, IdentityKey: identitySerial, IdentityKind: "adb-serial", DeviceClass: androidDeviceClass(model), Endpoint: endpoint, Model: model, OSVersion: osVersion, StrategyID: a.ID(), Transport: transportForSerial(serial), Health: health, HealthReason: reason, ObservedAt: now})
	}
	// Read-only copies of the same AVD can share an installation ID. Expose
	// the target only when exactly one observed transport owns the identity.
	unambiguous := devices[:0]
	for _, device := range devices {
		if avdCounts[device.ID] <= 1 {
			unambiguous = append(unambiguous, device)
		}
	}
	return unambiguous, nil
}

// ADBServerSeesUSBDevice reports whether the adb server currently lists a
// directly attached (non-wireless) device. When the USB bus shows an Android
// device but this is false, the local server is stale and must be restarted
// before the phone can be reached over USB.
// androidTVModelHint classifies an Android TV model label as a TV for display
// presentation. Capability and routing decisions still come from probed
// declarations; the control plane persists this hint as the device class.
var androidTVModelHint = regexp.MustCompile(`(?i)(^|[^a-z0-9])((smart|android|google|fire|bravia|shield)[ _-]*)?tv([0-9]|[^a-z0-9]|$)|^(bravia|chromecast|nvidia[ _-]shield)([^a-z0-9]|$)`)

func androidDeviceClass(model string) string {
	if androidTVModelHint.MatchString(model) {
		return strategy.ClassTV
	}
	return ""
}

// ShutdownADBServer stops an app-owned private ADB daemon. It is a no-op for
// shared or isolated-guest runners; the owning lifecycle calls it on exit.
func (a *Adapter) ShutdownADBServer(ctx context.Context) error {
	runner, ok := a.runner.(commandRunner)
	if !ok || runner.privatePort == "" || runner.guest != nil {
		return nil
	}
	_, err := runner.Run(ctx, "adb", "kill-server")
	return err
}

func (a *Adapter) ADBServerSeesUSBDevice(ctx context.Context) bool {
	out, err := a.runner.Run(ctx, "adb", "devices", "-l")
	if err != nil {
		return false
	}
	for _, line := range strings.Split(string(out), "\n") {
		fields := strings.Fields(strings.TrimSpace(line))
		if len(fields) < 2 || fields[0] == "List" {
			continue
		}
		if fields[1] == "device" && !isWirelessSelector(fields[0]) {
			return true
		}
	}
	return false
}

// RestartADBServer stops and starts the local adb server. It is the standard
// recovery when the server cannot see a freshly attached phone: the daemon
// re-enumerates USB devices on start, so a phone that just rebooted and
// reconnected over USB is picked up and can then be unlocked.
func (a *Adapter) RestartADBServer(ctx context.Context) error {
	if _, err := a.runner.Run(ctx, "adb", "kill-server"); err != nil {
		return fmt.Errorf("stop adb server: %w", err)
	}
	if _, err := a.runner.Run(ctx, "adb", "start-server"); err != nil {
		return fmt.Errorf("start adb server: %w", err)
	}
	return nil
}

func (a *Adapter) DescribePerformance(ctx context.Context) (strategy.Declaration, error) {
	return a.DescribeCapture(ctx, "performance")
}

func (a *Adapter) DescribeCapture(ctx context.Context, kind string) (strategy.Declaration, error) {
	if ok, next := a.connected(ctx); !ok {
		return strategy.WithSubstrates(unavailable(next), string(substrate.Native)), nil
	}
	caps := map[string]strategy.Capability{}
	switch kind {
	case "performance":
		_, err := a.runner.Run(ctx, "adb", a.args("shell", "dumpsys", "SurfaceFlinger", "--list")...)
		caps[strategy.CapAppLifecycle] = strategy.ProbeCapability(strategy.CapAppLifecycle, err == nil, "Android performance diagnostics are unavailable", "Check device diagnostics access", "adb shell dumpsys SurfaceFlinger --list")
	case "screenshot":
		available, next := a.probeScreenshot(ctx)
		caps[strategy.CapScreenshot] = strategy.ProbeCapability(strategy.CapScreenshot, available, next, next, "adb exec-out screencap -p")
	case "recording":
		_, err := a.runner.Run(ctx, "adb", a.args("shell", "screenrecord", "--help")...)
		caps[strategy.CapNativeRecording] = strategy.ProbeCapability(strategy.CapNativeRecording, err == nil, "adb screenrecord is unavailable", "Install a device image with screenrecord support", "adb shell screenrecord --help")
		caps[strategy.CapScreenRecording] = caps[strategy.CapNativeRecording]
		caps[strategy.CapRecordingAudio] = a.probeAudioCapture(ctx)
	case "logs":
		_, err := a.runner.Run(ctx, "adb", a.args("logcat", "-d", "-t", "1")...)
		caps[strategy.CapDeviceLogs] = strategy.ProbeCapability(strategy.CapDeviceLogs, err == nil, "logcat is unavailable", "Check device log access", "adb logcat -d -t 1")
	default:
		return strategy.Declaration{}, fmt.Errorf("unsupported capture modality %q", kind)
	}
	return strategy.WithSubstrates(strategy.Declaration{StrategyID: a.ID(), Status: strategy.StatusAvailable, Capabilities: caps}, string(substrate.Native)), nil
}

func (a *Adapter) Describe(ctx context.Context) (strategy.Declaration, error) {
	return a.describe(ctx, true)
}

func (a *Adapter) DescribeInventory(ctx context.Context) (strategy.Declaration, error) {
	// Enumeration resolves the serial first. An unbound adb shell can silently
	// target the only attached phone before its identity has been checked.
	if a.serial == "" {
		return strategy.Declaration{StrategyID: a.ID(), Description: "Android phones and emulators through ADB", Status: strategy.StatusUnverified, NextActions: []string{"Choose an Android device to check its capabilities."}, Substrates: []string{string(substrate.Native)}}, nil
	}
	return a.describe(ctx, false)
}

// An inventory poll may reuse evidence that a viewer decoded a real frame.
// It must never call screencap to obtain that evidence on the user's behalf.
func (a *Adapter) inventoryScreenshot(ctx context.Context) strategy.Capability {
	if a.probes.fresh(a.screenshotSelector(), time.Now()) {
		return strategy.ProbeCapability(strategy.CapScreenshot, true, "", "", "recently decoded ADB frame")
	}
	next := "Request a frame to verify screenshot access."
	_, err := a.runner.Run(ctx, "adb", a.args("shell", "test", "-x", "/system/bin/screencap")...)
	if err != nil {
		return strategy.ProbeCapability(strategy.CapScreenshot, false, "screencap is unavailable", next, "adb shell test -x /system/bin/screencap")
	}
	return strategy.Capability{Name: strategy.CapScreenshot, Status: strategy.StatusUnverified, NextAction: next, ProbeEvidence: "screencap installed, no frame requested"}
}

func (a *Adapter) describe(ctx context.Context, capture bool) (strategy.Declaration, error) {
	ok, next := a.connected(ctx)
	if !ok {
		return strategy.WithSubstrates(unavailable(next), string(substrate.Native)), nil
	}
	caps := map[string]strategy.Capability{}
	// Capture probes can be slow on Android TV. Run the independent screenshot
	// and recorder checks alongside the other capability probes so a slow PNG
	// does not consume the entire inventory deadline before recorder detection.
	screenshot := make(chan strategy.Capability, 1)
	recorder := make(chan error, 1)
	go func() {
		if !capture {
			screenshot <- a.inventoryScreenshot(ctx)
			return
		}
		available, next := a.probeScreenshot(ctx)
		screenshot <- strategy.ProbeCapability(strategy.CapScreenshot, available, next, next, "adb exec-out screencap -p")
	}()
	go func() {
		_, err := a.runner.Run(ctx, "adb", a.args("shell", "screenrecord", "--help")...)
		recorder <- err
	}()
	caps[strategy.CapControllerState] = a.controllerCapability(ctx)
	probes := []struct {
		name string
		args []string
		next string
	}{
		{strategy.CapDeviceRestart, []string{"shell", "getprop", "sys.boot_completed"}, "restart requires an authorized, boot-complete Android device"},
		{strategy.CapInput, []string{"shell", "input", "--help"}, "adb shell input is unavailable; verify the device is authorized"},
		{strategy.CapSemanticTree, []string{"shell", "uiautomator", "help"}, "uiautomator is unavailable on this device image"},
		{strategy.CapAppLifecycle, []string{"shell", "pm", "list", "packages"}, "package manager access is unavailable on this device image"},
		{strategy.CapPermissions, []string{"shell", "pm", "list", "packages"}, "package permission access is unavailable on this device image"},
		{strategy.CapOrientation, []string{"shell", "wm", "size"}, "window manager access is unavailable on this device image"},
		{strategy.CapNetworkControl, []string{"shell", "svc", "wifi"}, "network control is unavailable on this device image"},
		{strategy.CapClipboard, []string{"shell", "cmd", "clipboard", "help"}, "clipboard service is unavailable on this device image"},
		{strategy.CapDeviceLogs, []string{"logcat", "-d", "-t", "1"}, "logcat is unavailable; grant device log access"},
		{strategy.CapReverseTCP, []string{"reverse", "--list"}, "ADB reverse TCP forwarding is unavailable on this selected transport"},
	}
	for _, probe := range probes {
		if probe.name == strategy.CapDeviceRestart {
			out, err := a.runner.Run(ctx, "adb", a.args(probe.args...)...)
			caps[probe.name] = strategy.ProbeCapability(probe.name, err == nil && strings.TrimSpace(string(out)) == "1", probe.next, probe.next, "adb shell getprop sys.boot_completed; restart acceptance still requires execution")
			continue
		}
		if probe.name == strategy.CapNetworkControl {
			available, evidence := a.probeNetworkControl(ctx)
			caps[probe.name] = strategy.ProbeCapability(probe.name, available, probe.next, probe.next, evidence)
			continue
		}
		if !capture && probe.name == strategy.CapDeviceLogs {
			probe.args = []string{"logcat", "--help"}
		}
		_, err := a.runner.Run(ctx, "adb", a.args(probe.args...)...)
		caps[probe.name] = strategy.ProbeCapability(probe.name, err == nil, probe.next, probe.next, "adb "+strings.Join(probe.args, " "))
	}
	screenCap := caps[strategy.CapInput]
	screenCap.Name = strategy.CapScreenControl
	caps[strategy.CapScreenControl] = screenCap
	if input := caps[strategy.CapInput]; input.Status == strategy.StatusAvailable {
		input.InputSteps = strategy.TouchInputSteps()
		input.KeySupport = &strategy.KeySupport{Mode: "any", Note: "adb shell input keyevent accepts Android key codes"}
		caps[strategy.CapInput] = input
	}
	debugState := a.readWirelessDebuggingState(ctx)
	nativeAvailable := a.transport == "usb" && debugState != nil && debugState.NativeSupported != nil && *debugState.NativeSupported
	caps[strategy.CapWirelessDebugging] = strategy.ProbeCapability(strategy.CapWirelessDebugging, nativeAvailable, "native wireless debugging requires a supported Android version and an authorized USB connection", "Connect the device over USB and authorize debugging; use legacy wireless promotion on older Android versions", "Android SDK level and device class; execution must verify the setting")
	select {
	case caps[strategy.CapScreenshot] = <-screenshot:
	case <-ctx.Done():
		caps[strategy.CapScreenshot] = strategy.ProbeCapability(strategy.CapScreenshot, false, "screenshot probe timed out", "Check the selected device.", "")
	}
	var recordingErr error
	select {
	case recordingErr = <-recorder:
	default:
		select {
		case recordingErr = <-recorder:
		case <-ctx.Done():
			recordingErr = ctx.Err()
		}
	}
	caps[strategy.CapNativeRecording] = strategy.ProbeCapability(strategy.CapNativeRecording, recordingErr == nil, "adb screenrecord is unavailable on this device image", "Install a device image with screenrecord support", "adb shell screenrecord --help")
	caps[strategy.CapScreenRecording] = caps[strategy.CapNativeRecording]
	caps[strategy.CapRecordingAudio] = a.probeAudioCapture(ctx)
	sockets, socketErr := a.runner.Run(ctx, "adb", a.args("shell", "cat", "/proc/net/unix")...)
	hasWebViewSocket := socketErr == nil && strings.Contains(string(sockets), "webview_devtools_remote")
	caps[strategy.CapWebViewAttach] = strategy.ProbeCapability(strategy.CapWebViewAttach, hasWebViewSocket, "No running Android WebView exposes a debuggable socket", "Launch the target WebView with debugging enabled, then probe again", "adb shell cat /proc/net/unix")
	d := strategy.Declaration{StrategyID: a.ID(), Description: "Android phones and emulators through ADB", Status: strategy.StatusAvailable, Capabilities: caps, Properties: androidWindowPropertyDescriptors(), Promotable: true, EvidenceClass: "release-grade", MinimumUsefulFPS: 5}
	d = strategy.WithSubstrates(d, string(substrate.Native))
	d.Tiers = strategy.Tiers(d)
	return d, nil
}

// probeNetworkControl mirrors the fallback used by Actuate. Some Android
// images return a non-zero usage status for `svc wifi` without an action even
// though the connectivity service exposes the supported airplane-mode
// control. The fallback is a read-only capability probe; it does not change
// network state.
func (a *Adapter) probeNetworkControl(ctx context.Context) (bool, string) {
	if _, err := a.runner.Run(ctx, "adb", a.args("shell", "svc", "wifi")...); err == nil {
		return true, "adb shell svc wifi"
	}
	if _, err := a.runner.Run(ctx, "adb", a.args("shell", "cmd", "connectivity", "airplane-mode")...); err == nil {
		return true, "adb shell cmd connectivity airplane-mode"
	}
	return false, "adb shell svc wifi; adb shell cmd connectivity airplane-mode"
}

func unavailable(next string) strategy.Declaration {
	declaration := strategy.UnavailableDeclaration("android-adb", "Android ADB strategy", []strategy.Capability{{Name: strategy.CapInput, Prerequisite: next, NextAction: next}, {Name: strategy.CapScreenshot, Prerequisite: next, NextAction: next}, unsupportedControllerStateCapability()}, next)
	return declaration
}

func unsupportedControllerStateCapability() strategy.Capability {
	return strategy.Capability{
		Name:          strategy.CapControllerState,
		Status:        strategy.StatusUnsupported,
		Reason:        "ADB input keyevent provides discrete key presses; this adapter cannot hold/release simultaneous buttons or inject analog axes",
		NextAction:    "Use an authorized controller bridge that exposes persistent button state, neutral release, and axes",
		ProbeEvidence: "Android shell input keyevent contract; no persistent key-down/up or axis operation is implemented by this adapter",
	}
}

func (a *Adapter) RestartDevice(ctx context.Context) error {
	if strings.TrimSpace(a.serial) == "" && strings.TrimSpace(a.endpoint) == "" {
		return fmt.Errorf("restart requires one exact bound Android device")
	}
	_, err := a.runner.Run(ctx, "adb", a.args("reboot")...)
	return err
}
