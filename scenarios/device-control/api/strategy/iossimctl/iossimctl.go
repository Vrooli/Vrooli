package iossimctl

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/png"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/vrooli/platform-go/substrate"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

// Config supplies the operator-selected simulator and the local host operating
// system. HostOS is the shared substrate.HostOS machine fact, injected rather
// than read from a package global so a test can prove the non-macOS branch
// without pretending to be on another host. An empty HostOS defaults to this
// machine's OS.
type Config struct {
	UDID   string
	HostOS substrate.HostOS
}

type Adapter struct {
	udid   string
	hostOS substrate.HostOS
}

func New() *Adapter { return NewWithConfig(Config{}) }

func NewWithUDID(udid string) *Adapter { return NewWithConfig(Config{UDID: udid}) }

func NewWithConfig(config Config) *Adapter {
	hostOS := config.HostOS
	if hostOS == "" {
		hostOS = substrate.HostOSFromGOOS(runtime.GOOS)
	}
	return &Adapter{udid: strings.TrimSpace(config.UDID), hostOS: hostOS}
}

func (a *Adapter) ID() string { return "ios-simctl" }

// Profile declares the iOS Simulator topology: the ios platform, the
// ios-simulator discovery scope, and the simulator class.
func (a *Adapter) Profile() strategy.Profile {
	return strategy.Profile{
		Platform:        strategy.PlatformIOS,
		DeviceClasses:   []string{strategy.ClassSimulator},
		DiscoveryScopes: []string{strategy.ScopeIOSSimulator},
		TransportKind:   strategy.TransportKindIOSSimulator,
		TransportRoles:  []string{strategy.TransportRoleDisplay, strategy.TransportRoleInput},
		Guidance: []strategy.GuidanceRef{
			{Title: "Connect and authorize an Apple target", Path: "docs/guides/connecting-a-device.md", Kind: strategy.GuidanceGuide},
			{Title: "Device Control capabilities", Path: "docs/reference/capabilities.md", Kind: strategy.GuidanceReference},
		},
	}
}

type simctlDeviceList struct {
	Devices map[string][]simctlDeviceInfo `json:"devices"`
}

type simctlDeviceInfo struct {
	UDID  string `json:"udid"`
	Name  string `json:"name"`
	State string `json:"state"`
}

func selectBootedDevice(listed simctlDeviceList, udid string) (simctlDeviceInfo, error) {
	if strings.TrimSpace(udid) == "" {
		return simctlDeviceInfo{}, &strategy.AvailabilityError{Reason: "no iOS simulator UDID is selected", NextAction: "Set IOS_SIMULATOR_UDID to the UDID of an already booted simulator on this macOS host."}
	}
	for runtimeID, devices := range listed.Devices {
		if !strings.HasPrefix(runtimeID, "com.apple.CoreSimulator.SimRuntime.iOS-") && !strings.HasPrefix(runtimeID, "iOS ") {
			continue
		}
		for _, device := range devices {
			if device.UDID != udid {
				continue
			}
			if device.State != "Booted" {
				return simctlDeviceInfo{}, &strategy.AvailabilityError{Reason: fmt.Sprintf("selected iOS simulator %q is not booted (state %q)", device.Name, device.State), NextAction: "Boot the selected simulator through the authorized simulator workflow, then retry observation."}
			}
			return device, nil
		}
	}
	return simctlDeviceInfo{}, &strategy.AvailabilityError{Reason: "selected iOS simulator UDID is not present in the available simulator inventory", NextAction: "Select an installed simulator UDID reported by xcrun simctl list devices available."}
}

// selectedBootedDevice is deliberately read-only: this adapter never boots,
// shuts down, or changes the selected simulator's configuration.
func (a *Adapter) selectedBootedDevice(ctx context.Context) (simctlDeviceInfo, error) {
	if strings.TrimSpace(a.udid) == "" {
		return selectBootedDevice(simctlDeviceList{}, a.udid)
	}
	if _, err := exec.LookPath("xcrun"); err != nil {
		return simctlDeviceInfo{}, &strategy.AvailabilityError{Reason: "Apple xcrun tooling is unavailable", NextAction: "Run Device Control on a macOS host with Xcode and an iOS Simulator runtime installed."}
	}
	cmd := exec.CommandContext(ctx, "xcrun", "simctl", "list", "devices", "available", "--json")
	output, err := cmd.Output()
	if err != nil {
		return simctlDeviceInfo{}, fmt.Errorf("list available iOS simulators: %w", err)
	}
	var listed simctlDeviceList
	if err := json.Unmarshal(output, &listed); err != nil {
		return simctlDeviceInfo{}, fmt.Errorf("decode iOS simulator inventory: %w", err)
	}
	return selectBootedDevice(listed, a.udid)
}

// Enumerate exposes only the operator-selected, already booted iOS runtime.
// A never-selected simulator cannot acquire a target simply by booting.
func (a *Adapter) Enumerate(ctx context.Context) ([]strategy.Device, error) {
	if a.hostOS != substrate.MacOS || a.udid == "" {
		return nil, nil
	}
	device, err := a.selectedBootedDevice(ctx)
	if err != nil {
		var unavailable *strategy.AvailabilityError
		if errors.As(err, &unavailable) {
			return nil, nil
		}
		return nil, err
	}
	digest := sha256.Sum256([]byte(device.UDID))
	return []strategy.Device{{
		ID: fmt.Sprintf("ios-simulator-%x", digest[:12]), Name: strings.TrimSpace(device.Name), Model: "iOS Simulator",
		Serial: device.UDID, Kind: "emulator", DeviceClass: strategy.ClassSimulator, StrategyID: a.ID(), Transport: "simctl", Health: strategy.StatusAvailable, ObservedAt: time.Now().UTC(),
	}}, nil
}

// ForDevice fences retained identities when the selected UDID changes.
func (a *Adapter) ForDevice(serial string) strategy.Strategy {
	if serial != a.udid {
		return NewWithConfig(Config{HostOS: a.hostOS})
	}
	return a
}

// Describe stamps the adapter's substrate requirement. simctl is a native
// macOS toolchain operation, so the requirement is the macOS host substrate;
// placement resolves it against the fleet, which is what lets a Linux or
// Windows control plane reach a simulator on a trusted macOS node instead of
// reporting a terminal unsupported.
func (a *Adapter) Describe(ctx context.Context) (strategy.Declaration, error) {
	declaration, err := a.describe(ctx)
	if err != nil {
		return declaration, err
	}
	return strategy.WithSubstrates(declaration, string(substrate.MacOSHost)), nil
}

func (a *Adapter) describe(ctx context.Context) (strategy.Declaration, error) {
	if _, err := a.selectedBootedDevice(ctx); err != nil {
		var unavailable *strategy.AvailabilityError
		if errors.As(err, &unavailable) {
			return strategy.UnavailableDeclaration(a.ID(), "iOS Simulator through simctl", []strategy.Capability{{Name: strategy.CapInput, Status: strategy.StatusUnavailable, Prerequisite: unavailable.Reason, NextAction: unavailable.NextAction}, {Name: strategy.CapScreenshot, Status: strategy.StatusUnavailable, Prerequisite: unavailable.Reason, NextAction: unavailable.NextAction}}, unavailable.NextAction), nil
		}
		return strategy.UnavailableDeclaration(a.ID(), "iOS Simulator through simctl", []strategy.Capability{{Name: strategy.CapInput, Status: strategy.StatusUnavailable, Prerequisite: err.Error()}, {Name: strategy.CapScreenshot, Status: strategy.StatusUnavailable, Prerequisite: err.Error()}}, "Check Xcode and the selected simulator runtime."), nil
	}
	caps := map[string]strategy.Capability{}
	caps[strategy.CapInput] = strategy.Capability{Name: strategy.CapInput, Status: strategy.StatusAvailable, InputSteps: []string{"navigate"}, ProbeEvidence: "simctl openurl on selected simulator"}
	caps[strategy.CapScreenshot] = strategy.ProbeCapability(strategy.CapScreenshot, true, "", "", "simctl screenshot on selected simulator")
	d := strategy.Declaration{StrategyID: a.ID(), Description: "Read-only screenshots and URL navigation through iOS Simulator simctl", Status: strategy.StatusAvailable, Capabilities: caps, Promotable: true, EvidenceClass: "release-grade"}
	d.Tiers = strategy.Tiers(d)
	return d, nil
}

func (a *Adapter) Observe(ctx context.Context) (strategy.Frame, error) {
	device, err := a.selectedBootedDevice(ctx)
	if err != nil {
		return strategy.Frame{}, err
	}
	dir, err := os.MkdirTemp("", "device-control-ios-simctl-")
	if err != nil {
		return strategy.Frame{}, fmt.Errorf("create temporary screenshot directory: %w", err)
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "screen.png")
	command := exec.CommandContext(ctx, "xcrun", "simctl", "io", device.UDID, "screenshot", path)
	if output, err := command.CombinedOutput(); err != nil {
		return strategy.Frame{}, fmt.Errorf("capture selected iOS simulator: %w: %s", err, strings.TrimSpace(string(output)))
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return strategy.Frame{}, fmt.Errorf("read iOS simulator screenshot: %w", err)
	}
	config, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return strategy.Frame{}, fmt.Errorf("decode iOS simulator screenshot dimensions: %w", err)
	}
	if config.Width <= 0 || config.Height <= 0 {
		return strategy.Frame{}, fmt.Errorf("iOS simulator returned invalid screenshot dimensions %dx%d", config.Width, config.Height)
	}
	return strategy.Frame{Width: config.Width, Height: config.Height, Scale: 1, Timestamp: time.Now().UTC(), MediaType: "image/png", Bytes: data}, nil
}

func (a *Adapter) Actuate(ctx context.Context, event strategy.Actuation) error {
	device, err := a.selectedBootedDevice(ctx)
	if err != nil {
		return err
	}
	if event.Action != "open-url" || event.Pointer != nil || event.Key != nil || event.Text != "" || event.Package != "" || event.Component != "" || event.LogTag != "" || event.LogPriority != "" || event.Permission != "" || event.Expected != "" || event.Output != nil {
		return &strategy.AvailabilityError{Reason: "simctl supports URL navigation but not arbitrary pointer, keyboard, or text input", NextAction: "Use open-url on a selected, booted iOS simulator."}
	}
	urlValue := strings.TrimSpace(event.Value)
	if urlValue == "" || strings.ContainsAny(urlValue, "\r\n\x00") {
		return fmt.Errorf("open-url requires a non-empty URL without control characters")
	}
	parsed, err := url.Parse(urlValue)
	if err != nil {
		return fmt.Errorf("open-url requires a valid absolute URL")
	}
	if !parsed.IsAbs() || parsed.Scheme == "" {
		return fmt.Errorf("open-url requires an absolute URL with a scheme")
	}
	if (parsed.Scheme == "http" || parsed.Scheme == "https") && parsed.Hostname() == "" {
		return fmt.Errorf("open-url HTTP URL must include a host")
	}
	if parsed.Scheme == "file" || parsed.Scheme == "data" || parsed.Scheme == "javascript" {
		return fmt.Errorf("open-url does not allow the %q URL scheme", parsed.Scheme)
	}
	command := exec.CommandContext(ctx, "xcrun", "simctl", "openurl", device.UDID, urlValue)
	if err := command.Run(); err != nil {
		return fmt.Errorf("navigate selected iOS simulator to URL: %w", err)
	}
	return nil
}
