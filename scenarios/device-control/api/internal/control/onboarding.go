package control

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
	"time"

	authdomain "github.com/vrooli/vrooli/scenarios/device-control/api/internal/auth"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/hosttools"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

func (s *Service) Onboarding(kind string) []map[string]string {
	kind = strings.ToLower(strings.TrimSpace(kind))
	switch kind {
	case "android":
		// Resolve adb through the host-tool layer so a bundled binary, the SDK
		// resource root, or PATH all count — not only a PATH entry.
		sdkStatus := strategy.StatusUnavailable
		if hosttools.Available("adb") {
			sdkStatus = strategy.StatusAvailable
		}
		sdkNext := "Run `vrooli resource install android-sdk` and verify `adb version`."
		if sdkStatus == strategy.StatusAvailable {
			sdkNext = "No action required."
		}
		return []map[string]string{
			rung("android-sdk", "Android platform tools provide adb.", "scenario", sdkStatus, false, ActionInstallAndroidSDK, sdkNext),
			rung("usb-bus", "The host can see a phone on USB.", "owner", strategy.StatusUnavailable, true, ActionConnectUSB, "Connect a data-capable cable and set USB mode to File Transfer."),
			rung("usb-debugging", "The phone authorizes this host over USB.", "owner", strategy.StatusUnavailable, false, ActionEnableUSBDebugging, "Enable USB debugging and accept the host prompt, or authorize this host with Wireless debugging."),
			rung("wireless-adb", "A phone authorizes this host over wireless ADB.", "owner", strategy.StatusUnavailable, true, ActionEnableWirelessDebugging, "Enable Wireless debugging and authorize this host."),
			rung("unattended-unlock", "A phone has an active unlock profile and a provisioned PIN.", "owner", strategy.StatusUnavailable, true, ActionProvisionUnlock, "Unlock the phone by hand. For unattended access, use device-control auth create and device-control auth provision."),
		}
	case "google-tv", "googletv":
		return []map[string]string{
			rung("lan-multicast", "The host can discover the television over multicast.", "owner", strategy.StatusUnavailable, false, ActionJoinLANMulticast, "Connect the television and this host to the same network and allow multicast discovery."),
			rung("google-tv-discovery", "The television advertises Android TV Remote or Google Cast.", "owner", strategy.StatusUnavailable, false, ActionDiscoverTV, "Turn on the television and run device-control device discover."),
			rung("remote-pairing", "Android TV Remote is paired.", "owner", strategy.StatusUnavailable, false, ActionPairAndroidTVRemote, "In Devices, choose Pair TV and enter the six-character code shown on the television."),
			rung("paired-transport", "The Android TV Remote certificate is stored.", "scenario", strategy.StatusUnavailable, false, ActionSavePairingCertificate, "Complete pairing once to save the remote certificate."),
		}
	case "ios-simulator":
		return []map[string]string{rung("ios-simctl", "The selected iOS Simulator is booted and supports screenshots and URL navigation.", "owner", strategy.StatusUnavailable, false, ActionBootIOSSimulator, "Run scenario-to-ios ios targets, then select a booted simulator with IOS_SIMULATOR_UDID on the macOS Device Control host.")}
	case "ios":
		return []map[string]string{rung("ios-xcuitest", "A trusted physical iPhone has a signed WebDriverAgent and a semantic control adapter.", "owner", strategy.StatusUnavailable, false, ActionAttachIPhone, "Connect the iPhone to a trusted Mac and check the ios-xcuitest strategy. Physical control is unavailable until the adapter is connected.")}
	}

	return []map[string]string{rung("kind", "A supported device kind is selected.", "owner", strategy.StatusUnavailable, false, ActionChooseDeviceKind, "Select a supported onboarding kind.")}
}

// Action identifiers are the stable, machine-actionable handles for an
// onboarding rung. A UI renders a Fix control from the identifier instead of
// matching on prose, and the vocabulary is asserted by test so a new rung cannot
// ship without one.
const (
	ActionInstallAndroidSDK       = "install.android-sdk"
	ActionConnectUSB              = "connect.usb"
	ActionEnableUSBDebugging      = "enable.usb-debugging"
	ActionEnableWirelessDebugging = "enable.wireless-adb"
	ActionProvisionUnlock         = "provision.unlock"
	ActionJoinLANMulticast        = "join.lan-multicast"
	ActionDiscoverTV              = "discover.tv"
	ActionPairAndroidTVRemote     = "pair.android-tv-remote"
	ActionSavePairingCertificate  = "save.pairing-certificate"
	ActionBootIOSSimulator        = "boot.ios-simulator"
	ActionAttachIPhone            = "attach.iphone"
	ActionChooseDeviceKind        = "choose.device-kind"
)

// rung builds one onboarding row. Every row carries an action_id so the UI can
// offer a targeted fix; an optional row is incomplete by design and does not
// block the first next action.
func rung(id, prerequisite, owner, status string, optional bool, actionID, nextAction string) map[string]string {
	row := map[string]string{
		"id":           id,
		"prerequisite": prerequisite,
		"owner":        owner,
		"status":       status,
		"action_id":    actionID,
		"next_action":  nextAction,
	}
	if optional {
		row["optional"] = "true"
	}
	return row
}

func FirstOnboardingAction(rungs []map[string]string) string {
	for _, rung := range rungs {
		if rung["status"] != strategy.StatusAvailable && rung["optional"] != "true" {
			return rung["next_action"]
		}
	}
	return ""
}

func (s *Service) OnboardingLive(ctx context.Context, kind string) []map[string]string {
	rungs := s.Onboarding(kind)
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "ios-simulator":
		s.probeAppleTarget(ctx, rungs[0], strategy.CapScreenshot, strategy.CapInput)
	case "ios":
		s.probeAppleTarget(ctx, rungs[0], strategy.CapSemanticTree)
	case "google-tv", "googletv":
		services, err := s.DiscoverLAN(ctx)
		return applyGoogleTVOnboardingProbe(rungs, services, err)
	case "android":
		s.recoverStaleADBServer(ctx)
		if adapter, ok := s.registry.Get("android-adb"); ok {
			if _, allowed := adapter.(strategy.Enumerator); allowed {
				devices, _ := s.DiscoverDevices(ctx, "android", "")
				applyAndroidOnboardingProbe(rungs, devices, sampleUSBLink())
			}
			// A phone with wireless debugging on advertises over mDNS before it
			// is paired. Report that so the connect ladder guides to pairing
			// rather than claiming no phone is present.
			if advertiser, ok := adapter.(interface {
				WirelessPairingAdvertised(context.Context) bool
			}); ok && advertiser.WirelessPairingAdvertised(ctx) {
				for _, rung := range rungs {
					if rung["id"] == "wireless-adb" {
						rung["advertised"] = "true"
						if rung["status"] != strategy.StatusAvailable {
							rung["next_action"] = "Pair this phone with its six-digit code to connect wirelessly."
						}
					}
				}
			}
		}
		if s.canUnlockPhone(ctx) {
			for _, rung := range rungs {
				if rung["id"] == "unattended-unlock" {
					rung["status"] = strategy.StatusAvailable
					rung["next_action"] = "At least one phone has a usable unlock profile. Check device-control auth list."
				}
			}
		}
	}
	return rungs
}

func (s *Service) canUnlockPhone(ctx context.Context) bool {
	if s.auth == nil {
		return false
	}
	for _, profile := range s.auth.List(ctx) {
		if _, reason := authdomain.UnlockCandidate([]authdomain.Profile{profile}, profile.DeviceID); reason == "" && s.auth.ProviderStatus(ctx, profile).Configured {
			return true
		}
	}
	return false
}

// recoverStaleADBServer restarts the local adb server when the USB bus shows an
// Android device that adb is not listing. A reboot can leave the server unable
// to see a freshly attached phone; the restart is the standard fix and lets the
// phone appear over USB so it can be unlocked. Rate-limited so a plugged-in
// phone with debugging off is restarted at most once per cooldown.
func (s *Service) recoverStaleADBServer(ctx context.Context) {
	if s == nil || s.registry == nil {
		return
	}
	base, ok := s.registry.Get("android-adb")
	if !ok {
		return
	}
	restarter, ok := base.(interface {
		ADBServerSeesUSBDevice(context.Context) bool
		RestartADBServer(context.Context) error
	})
	if !ok {
		return
	}
	if selectedUSBInspector().Inspect().Status != usbBusPresent {
		return
	}
	if restarter.ADBServerSeesUSBDevice(ctx) {
		return
	}
	if !s.adbServer.allow(time.Now(), 90*time.Second) {
		return
	}
	_ = restarter.RestartADBServer(ctx)
}

// androidRouteAvailable reports whether one route of a composed Android device
// is currently reachable. A device can read "degraded" because a stale USB
// profile drags the aggregate down while its wireless link is fresh and live;
// the route's own profile (and observation age) is the honest signal.
func androidRouteAvailable(device Device, name string, now time.Time) bool {
	if len(device.Transports) == 0 {
		return device.Transport == name && device.Health == strategy.StatusAvailable
	}
	for _, transport := range device.Transports {
		if !strings.EqualFold(strings.TrimSpace(transport.Name), name) {
			continue
		}
		if transport.Health != strategy.StatusAvailable {
			continue
		}
		if transport.ObservedAt != nil && !recentRouteObservation(*transport.ObservedAt, now) {
			continue
		}
		return true
	}
	return false
}

// USB and wireless are alternative phone transports. A running emulator proves
// neither, even though adb reports an emulator alongside wired devices.
func applyAndroidOnboardingProbe(rungs []map[string]string, devices []Device, bus usbBusInspection) {
	var wired, wireless map[string]string
	for _, rung := range rungs {
		switch rung["id"] {
		case "usb-bus":
			rung["status"], rung["next_action"] = bus.Status, bus.Reason
			rung["flap_count"] = fmt.Sprintf("%d", bus.FlapCount)
		case "usb-debugging":
			wired = rung
		case "wireless-adb":
			wireless = rung
		}
	}
	now := time.Now().UTC()
	for _, device := range devices {
		if device.Kind == "emulator" || strings.HasPrefix(device.Endpoint, "emulator-") {
			continue
		}
		// Judge each route on its own profile so a live wireless link is never
		// hidden by a stale USB one, and vice versa.
		if androidRouteAvailable(device, "usb", now) && wired["status"] != strategy.StatusAvailable {
			wired["status"] = strategy.StatusAvailable
			wired["next_action"] = "An authorized phone is reachable."
		}
		if androidRouteAvailable(device, "wireless", now) && wireless["status"] != strategy.StatusAvailable {
			wireless["status"] = strategy.StatusAvailable
			wireless["next_action"] = "An authorized phone is reachable."
		}
	}
	// Keep a truthful reason on whichever route stayed unavailable.
	for _, device := range devices {
		if device.Kind == "emulator" || strings.HasPrefix(device.Endpoint, "emulator-") {
			continue
		}
		var target map[string]string
		switch device.Transport {
		case "usb":
			target = wired
		case "wireless":
			target = wireless
		default:
			continue
		}
		if target["status"] != strategy.StatusAvailable && device.HealthReason != "" {
			target["next_action"] = device.HealthReason
		}
	}
	if wireless["status"] == strategy.StatusAvailable {
		wired["optional"] = "true"
	}
}

// NearbyChecks projects a completed browse without initiating another one.
func (s *Service) NearbyChecks(services []DiscoveredService, err error) []map[string]string {
	return applyGoogleTVOnboardingProbe(s.Onboarding("google-tv"), services, err)
}

func applyGoogleTVOnboardingProbe(rungs []map[string]string, services []DiscoveredService, discoverErr error) []map[string]string {
	// A browse can return useful instances from one transport while another
	// transport reports a timeout. Preserve the successful discovery in the
	// ladder and make the degraded condition explicit instead of hiding the TV.
	found := len(services) > 0
	remoteFound := false
	remotePaired := false
	instances := make([]string, 0, len(services))
	seenInstances := map[string]struct{}{}
	for _, service := range services {
		instance := strings.TrimSpace(service.Name)
		if instance == "" {
			instance = service.StrategyID
		}
		if instance != "" {
			if _, alreadySeen := seenInstances[instance]; !alreadySeen {
				instances = append(instances, instance)
				seenInstances[instance] = struct{}{}
			}
		}
		if service.StrategyID == "android-tv-remote" {
			remoteFound = true
			remotePaired = remotePaired || service.Paired
		}
	}
	for i := range rungs {
		if !remoteFound && (rungs[i]["id"] == "remote-pairing" || rungs[i]["id"] == "paired-transport") {
			rungs[i]["optional"] = "true"
			rungs[i]["next_action"] = "Only Android TV Remote needs a pairing code. Select a Cast receiver to verify it and use volume or mute."
		}
		switch rungs[i]["id"] {
		case "lan-multicast":
			if discoverErr == nil && !found {
				continue
			}
			if discoverErr == nil {
				rungs[i]["status"] = "available"
				rungs[i]["next_action"] = "No action required."
			} else if found {
				rungs[i]["status"] = "degraded"
				rungs[i]["next_action"] = "Multicast browse partially succeeded: " + discoverErr.Error()
			} else {
				rungs[i]["status"] = "unreachable"
				rungs[i]["next_action"] = "Multicast browse failed: " + discoverErr.Error()
			}
		case "google-tv-discovery":
			if found {
				rungs[i]["status"] = "available"
				rungs[i]["next_action"] = "Discovered: " + strings.Join(instances, ", ")
				if discoverErr != nil {
					rungs[i]["next_action"] += " (degraded: " + discoverErr.Error() + ")"
				}
			}
		case "remote-pairing":
			if remotePaired {
				rungs[i]["status"] = "available"
				rungs[i]["next_action"] = "The Android TV Remote certificate is stored."
			}
		case "paired-transport":
			if remotePaired {
				rungs[i]["status"] = "available"
				rungs[i]["next_action"] = "Open Live to check whether the stored certificate connects without another code."
			}
		}
	}
	return rungs
}

var execLookPath = func(name string) (string, error) { return exec.LookPath(name) }

var usbBusCommand = func() ([]byte, error) { return exec.Command("lsusb").Output() }

var systemProfilerCommand = func() ([]byte, error) { return exec.Command("system_profiler", "SPUSBDataType").Output() }

var windowsUSBCommand = func() ([]byte, error) {
	return exec.Command("powershell", "-NoProfile", "-NonInteractive", "-Command", "Get-PnpDevice -Class USB | Format-List -Property InstanceId,Status,Class").Output()
}

const (
	usbBusPresent       = "available"
	usbBusAbsent        = "unavailable"
	usbBusCannotInspect = "cannot-inspect"
)

type usbBusInspection struct {
	Status    string
	Reason    string
	FlapCount int
}

type usbBusInspector interface {
	Inspect() usbBusInspection
}

type linuxUSBInspector struct{}

func (linuxUSBInspector) Inspect() usbBusInspection {
	if _, err := execLookPath("lsusb"); err != nil {
		return usbBusInspection{Status: usbBusCannotInspect, Reason: "USB bus inspection is unavailable on Linux; install usbutils so the host can inspect Android hardware."}
	}
	out, err := usbBusCommand()
	if err != nil {
		return usbBusInspection{Status: usbBusCannotInspect, Reason: "USB bus inspection failed on Linux; verify host permissions and install usbutils."}
	}
	for _, line := range strings.Split(string(out), "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 6 {
			vendor := strings.ToLower(strings.SplitN(fields[5], ":", 2)[0]) + ":"
			if androidUSBVendorIDs[vendor] {
				return usbBusInspection{Status: usbBusPresent, Reason: "Android hardware is visible on the Linux USB bus; waiting for adb authorization."}
			}
		}
	}
	return usbBusInspection{Status: usbBusAbsent, Reason: "No Android device is visible on the Linux USB bus; check for a data-capable cable and File Transfer USB mode."}
}

type darwinUSBInspector struct{}

func (darwinUSBInspector) Inspect() usbBusInspection {
	if _, err := execLookPath("system_profiler"); err != nil {
		return usbBusInspection{Status: usbBusCannotInspect, Reason: "USB bus inspection is unavailable on macOS; use the built-in system_profiler command."}
	}
	out, err := systemProfilerCommand()
	if err != nil {
		return usbBusInspection{Status: usbBusCannotInspect, Reason: "macOS system_profiler could not inspect the USB bus; check host permissions."}
	}
	if containsAndroidUSBVendor(string(out)) {
		return usbBusInspection{Status: usbBusPresent, Reason: "Android hardware is visible through macOS system_profiler; waiting for adb authorization."}
	}
	return usbBusInspection{Status: usbBusAbsent, Reason: "No Android device is visible in macOS system_profiler; check the data cable and USB mode."}
}

type windowsUSBInspector struct{}

func (windowsUSBInspector) Inspect() usbBusInspection {
	if _, err := execLookPath("powershell"); err != nil {
		return usbBusCannotInspectResult("USB bus inspection is unavailable on Windows; use PowerShell PnP device enumeration.")
	}
	out, err := windowsUSBCommand()
	if err != nil {
		return usbBusCannotInspectResult("Windows PnP USB enumeration failed; check device-manager permissions.")
	}
	if containsAndroidUSBVendor(string(out)) || strings.Contains(strings.ToLower(string(out)), "android") {
		return usbBusInspection{Status: usbBusPresent, Reason: "Android hardware is visible through Windows PnP enumeration; waiting for adb authorization."}
	}
	return usbBusInspection{Status: usbBusAbsent, Reason: "No Android device is visible in Windows PnP enumeration; check the data cable and USB mode."}
}

func usbBusCannotInspectResult(reason string) usbBusInspection {
	return usbBusInspection{Status: usbBusCannotInspect, Reason: reason}
}

func containsAndroidUSBVendor(output string) bool {
	lower := strings.ToLower(output)
	for vendor := range androidUSBVendorIDs {
		if strings.Contains(lower, strings.TrimSuffix(vendor, ":")) {
			return true
		}
	}
	return false
}

func selectedUSBInspector() usbBusInspector {
	switch strategy.HostOS {
	case "darwin":
		return darwinUSBInspector{}
	case "windows":
		return windowsUSBInspector{}
	case "linux":
		return linuxUSBInspector{}
	default:
		return unknownUSBInspector{}
	}
}

type unknownUSBInspector struct{}

func (unknownUSBInspector) Inspect() usbBusInspection {
	return usbBusCannotInspectResult(fmt.Sprintf("USB bus inspection is not implemented for host OS %q.", strategy.HostOS))
}

func sampleUSBLink() usbBusInspection {
	const sampleCount = 3
	first := selectedUSBInspector().Inspect()
	if first.Status == usbBusCannotInspect {
		return first
	}
	previousPresent := first.Status == usbBusPresent
	flaps := 0
	for i := 1; i < sampleCount; i++ {
		current := selectedUSBInspector().Inspect()
		if current.Status == usbBusCannotInspect {
			return current
		}
		present := current.Status == usbBusPresent
		if present != previousPresent {
			flaps++
		}
		previousPresent = present
		first = current
	}
	first.FlapCount = flaps
	if flaps > 0 {
		first.Reason = fmt.Sprintf("Android USB link is intermittent (%d flap(s) observed); replace the cable before running a flow.", flaps)
	} else if first.Status == usbBusPresent {
		first.Reason += " Link stability sample passed; flap_count=0."
	}
	return first
}

// usbBusProbe distinguishes a disconnected/charge-only cable from an adb
// authorization problem. Vendor ids cover the common Android manufacturers;
// adb remains the authority for serial, authorization, and device state.
func usbBusProbe() (string, string) {
	result := selectedUSBInspector().Inspect()
	return result.Status, result.Reason
}

var androidUSBVendorIDs = map[string]bool{
	"04e8:": true, // Samsung
	"05c6:": true, // Qualcomm
	"0bb4:": true, // HTC
	"0e8d:": true, // MediaTek
	"12d1:": true, // Huawei
	"1782:": true, // Spreadtrum
	"18d1:": true, // Google
	"19d2:": true, // ZTE
	"22b8:": true, // Motorola
	"2717:": true, // Xiaomi
	"2a45:": true, // Meizu
	"2a70:": true, // OnePlus
	"2d95:": true, // Vivo
}

// A registered host or installed runtime alone does not prove that this
// Device Control instance can operate the selected Apple target.
func (s *Service) probeAppleTarget(ctx context.Context, rung map[string]string, required ...string) {
	if s.registry == nil {
		return
	}
	adapter, ok := s.registry.Get(rung["id"])
	if !ok {
		return
	}
	d, err := adapter.Describe(ctx)
	if err != nil || d.StrategyID != rung["id"] {
		return
	}
	if d.Status == strategy.StatusUnsupported {
		rung["status"] = strategy.StatusUnsupported
		return
	}
	if d.Status != strategy.StatusAvailable {
		if len(d.NextActions) > 0 {
			rung["next_action"] = strings.Join(d.NextActions, " ")
		}
		return
	}
	for _, name := range required {
		cap := d.Capabilities[name]
		if cap.Status != strategy.StatusAvailable {
			if cap.NextAction != "" {
				rung["next_action"] = cap.NextAction
			}
			return
		}
	}
	rung["status"] = strategy.StatusAvailable
	rung["next_action"] = "No action required."
}
