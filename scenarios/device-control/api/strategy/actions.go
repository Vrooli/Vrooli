package strategy

import (
	"slices"
	"strings"
)

// Action identifiers are stable, machine-actionable handles shared by
// onboarding rungs, component lifecycle and operator instructions. A UI renders
// a fix from the id and its ActionSpec instead of matching prose; every id used
// by a rung or component must exist in the catalog.
const (
	ActionInstallAndroidSDK       = "install.android-sdk"
	ActionUpdateADB               = "update.adb"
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
	ActionRepairADB               = "repair.adb"
	ActionVerifyADB               = "verify.adb"
	ActionInstallFFmpeg           = "install.ffmpeg"
	ActionUpdateFFmpeg            = "update.ffmpeg"
	ActionRepairFFmpeg            = "repair.ffmpeg"
	ActionVerifyFFmpeg            = "verify.ffmpeg"
	ActionUpdateFFprobe           = "update.ffprobe"
	ActionVerifyFFprobe           = "verify.ffprobe"
)

// ActionInput describes one input an action may ask the operator or caller for.
type ActionInput struct {
	Name        string `json:"name"`
	Type        string `json:"type"`
	Required    bool   `json:"required,omitempty"`
	Description string `json:"description,omitempty"`
	Sensitive   bool   `json:"sensitive,omitempty"`
}

// ActionSpec is the executable description of one fix or setup step. It says
// who owns the step, whether the scenario can run it unattended, what it needs,
// the exact human guidance when a person must act, and the verification probe
// that closes the loop. It is data, so the UI, CLI, docs and agent read one
// declaration instead of re-encoding setup prose per surface.
type ActionSpec struct {
	ID               string        `json:"id"`
	Title            string        `json:"title"`
	Description      string        `json:"description"`
	Owner            string        `json:"owner"`
	Kind             string        `json:"kind"`
	AutoRunnable     bool          `json:"auto_runnable"`
	RequiresApproval bool          `json:"requires_approval,omitempty"`
	Inputs           []ActionInput `json:"inputs,omitempty"`
	Instructions     string        `json:"instructions"`
	Verification     string        `json:"verification"`
	VerifyCommand    string        `json:"verify_command,omitempty"`
	Command          string        `json:"command,omitempty"`
}

var actionOrder = [...]string{
	ActionInstallAndroidSDK, ActionUpdateADB, ActionRepairADB, ActionVerifyADB,
	ActionInstallFFmpeg, ActionUpdateFFmpeg, ActionRepairFFmpeg, ActionVerifyFFmpeg, ActionUpdateFFprobe, ActionVerifyFFprobe,
	ActionConnectUSB, ActionEnableUSBDebugging, ActionEnableWirelessDebugging, ActionProvisionUnlock,
	ActionJoinLANMulticast, ActionDiscoverTV, ActionPairAndroidTVRemote, ActionSavePairingCertificate,
	ActionBootIOSSimulator, ActionAttachIPhone, ActionChooseDeviceKind,
}

var actionSpecs = map[string]ActionSpec{
	ActionInstallAndroidSDK: {
		ID: ActionInstallAndroidSDK, Title: "Install Android platform-tools",
		Description: "Provide adb for Android and Android TV network/USB transports.",
		Owner:       "scenario", Kind: "host-install", AutoRunnable: false,
		Instructions:  "A packaged build ships adb in resources/host-tools. In development, install the android-sdk resource or place platform-tools on the host after reviewing its license terms.",
		Verification:  "adb resolves as bundled or on PATH and `adb version` succeeds.",
		VerifyCommand: "adb version",
		Command:       "vrooli resource install android-sdk",
	},
	ActionUpdateADB: {
		ID: ActionUpdateADB, Title: "Update pinned adb",
		Description: "Move a bundled adb to a newer reviewed release artifact.",
		Owner:       "scenario", Kind: "host-update", AutoRunnable: false,
		Instructions:  "Re-stage host tools from the reviewed provisioned directory with a newer pinned platform-tools archive, then verify `adb version` and the recorded digest.",
		Verification:  "The staged manifest names the new pinned digest and `adb version` succeeds.",
		VerifyCommand: "adb version",
	},
	ActionRepairADB: {
		ID: ActionRepairADB, Title: "Repair bundled adb",
		Description: "Restore an existing but missing or corrupted bundled adb installation.",
		Owner:       "scenario", Kind: "host-repair", AutoRunnable: false,
		Instructions:  "Re-run host-tool staging from a provisioned platform-tools directory or install the android-sdk resource, then invalidate the host-tool cache.",
		Verification:  "adb resolves from the app bundle and `adb version` succeeds.",
		VerifyCommand: "adb version",
	},
	ActionVerifyADB: {
		ID: ActionVerifyADB, Title: "Verify adb readiness",
		Description: "Check that the resolved adb binary runs.",
		Owner:       "scenario", Kind: "verify", AutoRunnable: true,
		Instructions:  "Run the health probe and inspect the resolved path and source.",
		Verification:  "`adb version` exits successfully.",
		VerifyCommand: "adb version",
	},
	ActionInstallFFmpeg: {
		ID: ActionInstallFFmpeg, Title: "Install media tools",
		Description: "Provide ffmpeg and ffprobe for recording muxing and media evidence.",
		Owner:       "owner", Kind: "host-install",
		Inputs:        []ActionInput{{Name: "package_manager", Type: "string", Description: "Optional package manager command to use on this host"}},
		Instructions:  "A packaged build ships ffmpeg and ffprobe only when a reviewed redistributable build is recorded in the host-tools lock; otherwise install the host media package (brew install ffmpeg on macOS, winget install Gyan.FFmpeg on Windows, or the distribution package on Linux) and review its license.",
		Verification:  "ffmpeg and ffprobe resolve and `-version` succeeds; recording evidence measures the resulting file.",
		VerifyCommand: "ffmpeg -version && ffprobe -version",
	},
	ActionUpdateFFmpeg: {
		ID: ActionUpdateFFmpeg, Title: "Update pinned media tools",
		Description: "Move bundled ffmpeg and ffprobe to a newer reviewed release artifact.",
		Owner:       "scenario", Kind: "host-update", AutoRunnable: true,
		Instructions:  "Re-stage the host tools from a reviewed build with updated digests and license notices, then verify both version probes.",
		Verification:  "The staged manifest names the new pinned digests and both version probes succeed.",
		VerifyCommand: "ffmpeg -version && ffprobe -version",
	},
	ActionRepairFFmpeg: {
		ID: ActionRepairFFmpeg, Title: "Repair media tools",
		Description: "Restore a missing or broken bundled ffmpeg/ffprobe pair.",
		Owner:       "scenario", Kind: "host-repair", AutoRunnable: true,
		Instructions:  "Re-stage the bundled host tools from the reviewed provisioned directory, or repair the host media package.",
		Verification:  "ffmpeg and ffprobe resolve from the bundle and both version probes succeed.",
		VerifyCommand: "ffmpeg -version && ffprobe -version",
	},
	ActionVerifyFFmpeg: {
		ID: ActionVerifyFFmpeg, Title: "Verify ffmpeg readiness",
		Description: "Check that the resolved ffmpeg binary runs.",
		Owner:       "scenario", Kind: "verify", AutoRunnable: true,
		Instructions:  "Run the health probe and inspect the resolved path and source.",
		Verification:  "`ffmpeg -version` exits successfully.",
		VerifyCommand: "ffmpeg -version",
	},
	ActionUpdateFFprobe: {
		ID: ActionUpdateFFprobe, Title: "Update pinned ffprobe",
		Description: "Keep ffprobe paired with the reviewed ffmpeg release.",
		Owner:       "scenario", Kind: "host-update", AutoRunnable: true,
		Instructions:  "Re-stage the host tools together so ffprobe matches the reviewed ffmpeg build and its recorded digest.",
		Verification:  "ffprobe resolves from the same staged release and `ffprobe -version` succeeds.",
		VerifyCommand: "ffprobe -version",
	},
	ActionVerifyFFprobe: {
		ID: ActionVerifyFFprobe, Title: "Verify ffprobe readiness",
		Description: "Check that the resolved ffprobe binary runs.",
		Owner:       "scenario", Kind: "verify", AutoRunnable: true,
		Instructions:  "Run the health probe and inspect the resolved path and source.",
		Verification:  "`ffprobe -version` exits successfully.",
		VerifyCommand: "ffprobe -version",
	},
	ActionConnectUSB: {
		ID: ActionConnectUSB, Title: "Connect an Android device over USB",
		Description: "Make a phone visible on the host USB bus.",
		Owner:       "owner", Kind: "device-setup",
		Instructions: "Connect a data-capable USB cable, unlock the device, and set USB mode to File Transfer if required.",
		Verification: "The host USB probe sees a device and adb lists it after debugging authorization.",
	},
	ActionEnableUSBDebugging: {
		ID: ActionEnableUSBDebugging, Title: "Enable USB debugging and authorize this host",
		Description: "Allow the host to operate the Android device over USB.",
		Owner:       "owner", Kind: "device-setup",
		Inputs:       []ActionInput{{Name: "device_name", Type: "string", Description: "Display name to show in the guidance"}},
		Instructions: "Enable Developer options and USB debugging on the device, then accept the \"Allow USB debugging\" prompt and choose Always allow.",
		Verification: "adb reports the device as authorized and a live state read succeeds.",
	},
	ActionEnableWirelessDebugging: {
		ID: ActionEnableWirelessDebugging, Title: "Enable wireless ADB",
		Description: "Connect an Android device without a cable.",
		Owner:       "owner", Kind: "device-setup",
		Inputs:       []ActionInput{{Name: "pairing_code", Type: "string", Description: "Six-digit wireless debugging pairing code", Sensitive: true}},
		Instructions: "Enable Wireless debugging on the device and pair it with the code shown on screen; alternatively enable network debugging on an Android TV and enter its host:5555 endpoint.",
		Verification: "The device is authorized over a wireless transport and identity is verified against its hardware serial.",
	},
	ActionProvisionUnlock: {
		ID: ActionProvisionUnlock, Title: "Provision unattended unlock",
		Description: "Let a locked Android device unlock itself through the credential authority.",
		Owner:       "owner", Kind: "device-setup",
		Inputs:       []ActionInput{{Name: "pin", Type: "string", Description: "Device unlock PIN, provided over stdin and never stored in a command line", Sensitive: true}},
		Instructions: "Create a reference-only unlock profile, then pipe the PIN to auth provision over stdin so the credential authority holds it.",
		Verification: "The profile reports configured and a ready operation unlocks the device.",
	},
	ActionJoinLANMulticast: {
		ID: ActionJoinLANMulticast, Title: "Join the television's LAN",
		Description: "Allow multicast discovery of Cast and Android TV Remote services.",
		Owner:       "owner", Kind: "network",
		Instructions: "Put the television and this host on the same Wi-Fi/LAN, allow multicast discovery, and permit the app on private networks: macOS System Settings > Privacy & Security > Local Network, or Windows Security > Firewall & network protection > Allow an app through firewall on Private networks. If a VLAN or guest network separates them, enter the television endpoint manually.",
		Verification: "mDNS discovery returns a service for the television.",
	},
	ActionDiscoverTV: {
		ID: ActionDiscoverTV, Title: "Discover the television",
		Description: "Find the television's Cast and Android TV Remote advertisements.",
		Owner:       "scenario", Kind: "discovery", AutoRunnable: true,
		Instructions: "Turn on the television and run LAN discovery from the Connect flow or CLI.",
		Verification: "Discovery returns at least one Cast or Android TV Remote service.",
		Command:      "device-control device discover --scope google-tv",
	},
	ActionPairAndroidTVRemote: {
		ID: ActionPairAndroidTVRemote, Title: "Pair Android TV Remote",
		Description: "Establish the on-TV prompt and certificate for remote control.",
		Owner:       "owner", Kind: "device-setup",
		Inputs:       []ActionInput{{Name: "pairing_code", Type: "string", Required: true, Description: "Six hexadecimal characters shown on the television", Sensitive: true}, {Name: "device_id", Type: "string", Description: "Selected Android TV Remote device id"}},
		Instructions: "In Devices choose Pair TV, start pairing, then enter the six-character code shown on the television.",
		Verification: "The pairing completes and the certificate is stored so a later lease connects without another code.",
	},
	ActionSavePairingCertificate: {
		ID: ActionSavePairingCertificate, Title: "Store the Android TV Remote certificate",
		Description: "Persist the paired certificate in the credential owner.",
		Owner:       "scenario", Kind: "credential", AutoRunnable: true,
		Instructions: "Complete pairing once while the credential authority is available.",
		Verification: "The certificate is stored and a fresh connection does not request another pairing code.",
	},
	ActionBootIOSSimulator: {
		ID: ActionBootIOSSimulator, Title: "Select a booted iOS Simulator",
		Description: "Make a selected booted simulator available on the macOS host.",
		Owner:       "owner", Kind: "device-setup",
		Inputs:       []ActionInput{{Name: "udid", Type: "string", Description: "Booted simulator UDID"}},
		Instructions: "On a macOS host, boot the target simulator and select it with IOS_SIMULATOR_UDID.",
		Verification: "The simulator reports booted and declares screenshot and navigate capability.",
	},
	ActionAttachIPhone: {
		ID: ActionAttachIPhone, Title: "Attach a physical iPhone",
		Description: "Connect a signed WebDriverAgent-backed iPhone to a trusted Mac.",
		Owner:       "owner", Kind: "device-setup",
		Instructions: "Connect the iPhone to a trusted Mac, trust this computer, and complete WebDriverAgent enrollment.",
		Verification: "The ios-xcuitest adapter reports the selected device available.",
	},
	ActionChooseDeviceKind: {
		ID: ActionChooseDeviceKind, Title: "Choose a supported device kind",
		Description: "Select the device class to onboard.",
		Owner:       "owner", Kind: "discovery",
		Inputs:       []ActionInput{{Name: "kind", Type: "string", Required: true, Description: "android, google-tv, ios, ios-simulator or another supported kind"}},
		Instructions: "Choose a supported device kind in the Connect flow.",
		Verification: "An onboarding ladder for the selected kind is returned.",
	},
}

// Actions returns every ActionSpec in stable order.
func Actions() []ActionSpec {
	out := make([]ActionSpec, 0, len(actionOrder))
	for _, id := range actionOrder {
		if spec, ok := actionSpecs[id]; ok {
			out = append(out, spec)
		}
	}
	return out
}

// Action looks up one ActionSpec by its stable identifier.
func Action(id string) (ActionSpec, bool) {
	spec, ok := actionSpecs[strings.TrimSpace(id)]
	return spec, ok
}

// ActionIDs returns the declared action identifiers in stable order.
func ActionIDs() []string { return slices.Clone(actionOrder[:]) }
