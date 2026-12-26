package control

import (
	"context"
	"strconv"
	"strings"
	"time"

	authdomain "github.com/vrooli/vrooli/scenarios/device-control/api/internal/auth"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/hosttools"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/usbonboarding"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

// Rung is one onboarding checklist row. Every row carries a machine-actionable
// action_id from the fixed vocabulary, so a UI renders a targeted fix from the
// identifier instead of matching prose. An optional row is incomplete by design
// and does not block the first next action.
type Rung struct {
	ID           string `json:"id"`
	Prerequisite string `json:"prerequisite"`
	Owner        string `json:"owner"`
	Status       string `json:"status"`
	ActionID     string `json:"action_id"`
	NextAction   string `json:"next_action"`
	Optional     bool   `json:"optional,omitempty"`
	Advertised   bool   `json:"advertised,omitempty"`
	// ActionSpec is the shared declaration for ActionID: owner, inputs, human
	// instructions and verification probe. A UI renders from this data.
	ActionSpec *strategy.ActionSpec `json:"action_spec,omitempty"`
	// FlapCount is present only on the usb-bus row: the number of link
	// transitions observed while sampling, as a decimal string.
	FlapCount string `json:"flap_count,omitempty"`
}

func (s *Service) Onboarding(kind string) []Rung {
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
		return []Rung{
			rung("android-sdk", "Android platform tools provide adb.", "scenario", sdkStatus, false, ActionInstallAndroidSDK, sdkNext),
			rung("usb-bus", "The host can see a phone on USB.", "owner", strategy.StatusUnavailable, true, ActionConnectUSB, "Connect a data-capable cable and set USB mode to File Transfer."),
			rung("usb-debugging", "The phone authorizes this host over USB.", "owner", strategy.StatusUnavailable, false, ActionEnableUSBDebugging, "Enable USB debugging and accept the host prompt, or authorize this host with Wireless debugging."),
			rung("wireless-adb", "A phone authorizes this host over wireless ADB.", "owner", strategy.StatusUnavailable, true, ActionEnableWirelessDebugging, "Enable Wireless debugging and authorize this host."),
			rung("unattended-unlock", "A phone has an active unlock profile and a provisioned PIN.", "owner", strategy.StatusUnavailable, true, ActionProvisionUnlock, "Unlock the phone by hand. For unattended access, use device-control auth create and device-control auth provision."),
		}
	case "google-tv", "googletv":
		return []Rung{
			rung("lan-multicast", "The host can discover the television over multicast.", "owner", strategy.StatusUnavailable, false, ActionJoinLANMulticast, "Connect the television and this host to the same network and allow multicast discovery."),
			rung("google-tv-discovery", "The television advertises Android TV Remote or Google Cast.", "owner", strategy.StatusUnavailable, false, ActionDiscoverTV, "Turn on the television and run device-control device discover."),
			rung("remote-pairing", "Android TV Remote is paired.", "owner", strategy.StatusUnavailable, false, ActionPairAndroidTVRemote, "In Devices, choose Pair TV and enter the six-character code shown on the television."),
			rung("paired-transport", "The Android TV Remote certificate is stored.", "scenario", strategy.StatusUnavailable, false, ActionSavePairingCertificate, "Complete pairing once to save the remote certificate."),
		}
	case "ios-simulator":
		return []Rung{rung("ios-simctl", "The selected iOS Simulator is booted and supports screenshots and URL navigation.", "owner", strategy.StatusUnavailable, false, ActionBootIOSSimulator, "Run scenario-to-ios ios targets, then select a booted simulator with IOS_SIMULATOR_UDID on the macOS Device Control host.")}
	case "ios":
		return []Rung{rung("ios-xcuitest", "A trusted physical iPhone has a signed WebDriverAgent and a semantic control adapter.", "owner", strategy.StatusUnavailable, false, ActionAttachIPhone, "Connect the iPhone to a trusted Mac and check the ios-xcuitest strategy. Physical control is unavailable until the adapter is connected.")}
	}

	return []Rung{rung("kind", "A supported device kind is selected.", "owner", strategy.StatusUnavailable, false, ActionChooseDeviceKind, "Select a supported onboarding kind.")}
}

// Action identifiers are the stable, machine-actionable handles for an
// onboarding rung. A UI renders a Fix control from the identifier instead of
// matching on prose, and the vocabulary is asserted by test so a new rung cannot
// ship without one.
// Action identifiers are owned by the shared strategy action catalog. These
// aliases keep the control package's existing vocabulary call sites readable
// while the single declaration lives in strategy.Actions.
const (
	ActionInstallAndroidSDK       = strategy.ActionInstallAndroidSDK
	ActionConnectUSB              = strategy.ActionConnectUSB
	ActionEnableUSBDebugging      = strategy.ActionEnableUSBDebugging
	ActionEnableWirelessDebugging = strategy.ActionEnableWirelessDebugging
	ActionProvisionUnlock         = strategy.ActionProvisionUnlock
	ActionJoinLANMulticast        = strategy.ActionJoinLANMulticast
	ActionDiscoverTV              = strategy.ActionDiscoverTV
	ActionPairAndroidTVRemote     = strategy.ActionPairAndroidTVRemote
	ActionSavePairingCertificate  = strategy.ActionSavePairingCertificate
	ActionBootIOSSimulator        = strategy.ActionBootIOSSimulator
	ActionAttachIPhone            = strategy.ActionAttachIPhone
	ActionChooseDeviceKind        = strategy.ActionChooseDeviceKind
)

// rung builds one onboarding row. Every row carries an action_id so the UI can
// offer a targeted fix; an optional row is incomplete by design and does not
// block the first next action.
func rung(id, prerequisite, owner, status string, optional bool, actionID, nextAction string) Rung {
	row := Rung{ID: id, Prerequisite: prerequisite, Owner: owner, Status: status, ActionID: actionID, NextAction: nextAction, Optional: optional}
	if spec, ok := strategy.Action(actionID); ok {
		copyOf := spec
		row.ActionSpec = &copyOf
	}
	return row
}

func FirstOnboardingAction(rungs []Rung) string {
	for _, rung := range rungs {
		if rung.Status != strategy.StatusAvailable && !rung.Optional {
			return rung.NextAction
		}
	}
	return ""
}

func (s *Service) OnboardingLive(ctx context.Context, kind string) []Rung {
	rungs := s.Onboarding(kind)
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "ios-simulator":
		s.probeAppleTarget(ctx, &rungs[0], strategy.CapScreenshot, strategy.CapInput)
	case "ios":
		s.probeAppleTarget(ctx, &rungs[0], strategy.CapSemanticTree)
	case "google-tv", "googletv":
		services, err := s.DiscoverLAN(ctx)
		return applyGoogleTVOnboardingProbe(rungs, services, err)
	case "android":
		s.recoverStaleADBServer(ctx)
		if adapter, ok := s.registry.Get("android-adb"); ok {
			if _, allowed := adapter.(strategy.Enumerator); allowed {
				devices, _ := s.DiscoverDevices(ctx, "android", "")
				applyAndroidOnboardingProbe(rungs, devices, usbonboarding.Sample(s.localHostOS()))
			}
			// A phone with wireless debugging on advertises over mDNS before it
			// is paired. Report that so the connect ladder guides to pairing
			// rather than claiming no phone is present.
			if advertiser, ok := adapter.(interface {
				WirelessPairingAdvertised(context.Context) bool
			}); ok && advertiser.WirelessPairingAdvertised(ctx) {
				for i := range rungs {
					if rungs[i].ID == "wireless-adb" {
						rungs[i].Advertised = true
						if rungs[i].Status != strategy.StatusAvailable {
							rungs[i].NextAction = "Pair this phone with its six-digit code to connect wirelessly."
						}
					}
				}
			}
		}
		if s.canUnlockPhone(ctx) {
			for i := range rungs {
				if rungs[i].ID == "unattended-unlock" {
					rungs[i].Status = strategy.StatusAvailable
					rungs[i].NextAction = "At least one phone has a usable unlock profile. Check device-control auth list."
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
	if s.usbInspection().Status != usbonboarding.Present {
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
func applyAndroidOnboardingProbe(rungs []Rung, devices []Device, bus usbonboarding.Inspection) {
	var wired, wireless *Rung
	for i := range rungs {
		switch rungs[i].ID {
		case "usb-bus":
			rungs[i].Status, rungs[i].NextAction = bus.Status, bus.Reason
			rungs[i].FlapCount = strconv.Itoa(bus.FlapCount)
		case "usb-debugging":
			wired = &rungs[i]
		case "wireless-adb":
			wireless = &rungs[i]
		}
	}
	now := time.Now().UTC()
	for _, device := range devices {
		if device.Kind == "emulator" || strings.HasPrefix(device.Endpoint, "emulator-") {
			continue
		}
		// Judge each route on its own profile so a live wireless link is never
		// hidden by a stale USB one, and vice versa.
		if androidRouteAvailable(device, "usb", now) && wired != nil && wired.Status != strategy.StatusAvailable {
			wired.Status = strategy.StatusAvailable
			wired.NextAction = "An authorized phone is reachable."
		}
		if androidRouteAvailable(device, "wireless", now) && wireless != nil && wireless.Status != strategy.StatusAvailable {
			wireless.Status = strategy.StatusAvailable
			wireless.NextAction = "An authorized phone is reachable."
		}
	}
	// Keep a truthful reason on whichever route stayed unavailable.
	for _, device := range devices {
		if device.Kind == "emulator" || strings.HasPrefix(device.Endpoint, "emulator-") {
			continue
		}
		var target *Rung
		switch device.Transport {
		case "usb":
			target = wired
		case "wireless":
			target = wireless
		default:
			continue
		}
		if target != nil && target.Status != strategy.StatusAvailable && device.HealthReason != "" {
			target.NextAction = device.HealthReason
		}
	}
	if wireless != nil && wireless.Status == strategy.StatusAvailable && wired != nil {
		wired.Optional = true
	}
}

// NearbyChecks projects a completed browse without initiating another one.
func (s *Service) NearbyChecks(services []DiscoveredService, err error) []Rung {
	return applyGoogleTVOnboardingProbe(s.Onboarding("google-tv"), services, err)
}

func applyGoogleTVOnboardingProbe(rungs []Rung, services []DiscoveredService, discoverErr error) []Rung {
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
		if !remoteFound && (rungs[i].ID == "remote-pairing" || rungs[i].ID == "paired-transport") {
			rungs[i].Optional = true
			rungs[i].NextAction = "Only Android TV Remote needs a pairing code. Select a Cast receiver to verify it and use volume or mute."
		}
		switch rungs[i].ID {
		case "lan-multicast":
			if discoverErr == nil && !found {
				continue
			}
			if discoverErr == nil {
				rungs[i].Status = "available"
				rungs[i].NextAction = "No action required."
			} else if found {
				rungs[i].Status = "degraded"
				rungs[i].NextAction = "Multicast browse partially succeeded: " + discoverErr.Error()
			} else {
				rungs[i].Status = "unreachable"
				rungs[i].NextAction = "Multicast browse failed: " + discoverErr.Error()
			}
		case "google-tv-discovery":
			if found {
				rungs[i].Status = "available"
				rungs[i].NextAction = "Discovered: " + strings.Join(instances, ", ")
				if discoverErr != nil {
					rungs[i].NextAction += " (degraded: " + discoverErr.Error() + ")"
				}
			}
		case "remote-pairing":
			if remotePaired {
				rungs[i].Status = "available"
				rungs[i].NextAction = "The Android TV Remote certificate is stored."
			}
		case "paired-transport":
			if remotePaired {
				rungs[i].Status = "available"
				rungs[i].NextAction = "Open Live to check whether the stored certificate connects without another code."
			}
		}
	}
	return rungs
}

// A registered host or installed runtime alone does not prove that this
// Device Control instance can operate the selected Apple target.
func (s *Service) probeAppleTarget(ctx context.Context, rung *Rung, required ...string) {
	if s.registry == nil {
		return
	}
	adapter, ok := s.registry.Get(rung.ID)
	if !ok {
		return
	}
	d, err := adapter.Describe(ctx)
	if err != nil || d.StrategyID != rung.ID {
		return
	}
	if d.Status == strategy.StatusUnsupported {
		rung.Status = strategy.StatusUnsupported
		return
	}
	if d.Status != strategy.StatusAvailable {
		if len(d.NextActions) > 0 {
			rung.NextAction = strings.Join(d.NextActions, " ")
		}
		return
	}
	for _, name := range required {
		cap := d.Capabilities[name]
		if cap.Status != strategy.StatusAvailable {
			if cap.NextAction != "" {
				rung.NextAction = cap.NextAction
			}
			return
		}
	}
	rung.Status = strategy.StatusAvailable
	rung.NextAction = "No action required."
}
