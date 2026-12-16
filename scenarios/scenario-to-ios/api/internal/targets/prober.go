// Package targets owns iOS target observation for the delivery ramp.
package targets

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"regexp"
	"runtime"
	"strings"
	"time"

	deliveryramp "github.com/vrooli/vrooli/packages/delivery-ramp-go"
	"github.com/vrooli/vrooli/packages/delivery-ramp-go/validationmatrix"
)

const (
	CapabilityMacOSBridge = "macos-bridge-node"
	CapabilityXcode       = validationmatrix.CapabilityXcode
	CapabilitySimctl      = validationmatrix.CapabilitySimctl
	CapabilityWebDriver   = "ios-webdriver"
)

// LookPath is injectable so target probing remains deterministic in tests.
type LookPath func(string) (string, error)

// Prober observes host tooling. It
// never infers Apple readiness from the host OS alone.
type Prober struct {
	discoveringBridge bool
	LookPath          LookPath
	GOOS              string
	Now               func() time.Time
	Run               func(context.Context, string, ...string) ([]byte, error)
}

var _ deliveryramp.Prober = Prober{}

// Probe returns an explicit unsupported simulator target on non-Apple hosts.
func (p Prober) Probe(ctx context.Context, request deliveryramp.ProbeRequest) (deliveryramp.Inventory, error) {
	goos := p.GOOS
	if goos == "" {
		goos = runtime.GOOS
	}
	lookPath := p.LookPath
	if lookPath == nil {
		lookPath = exec.LookPath
	}
	now := time.Now
	if p.Now != nil {
		now = p.Now
	}
	targets := make([]deliveryramp.Target, 0, 1)
	if goos == "darwin" {
		targets = append(targets, p.localMacTarget(ctx, lookPath, request.RequiredCapability))
	} else {
		targets = append(targets, deliveryramp.Target{
			ID: "ios:simulator:" + goos, Ramp: "scenario-to-ios", Label: "iOS simulator (" + goos + " host)",
			Platform: "ios", OS: "iOS", Architecture: runtime.GOARCH, DeviceKind: "emulator", Mode: "simulator",
			Transport: deliveryramp.Transport{Kind: deliveryramp.TransportLocal, ID: goos, Available: false},
			Available: false, Reason: "iOS Simulator requires Apple tooling and cannot run on " + hostLabel(goos),
			MissingCapability: "macOS iOS Simulator runtime", NextAction: "For native apps use a macOS target below. For web checks run python3 scenarios/device-control/ops/mobile-webkit.py portal",
			Health: deliveryramp.TargetHealth{Status: "unsupported", Reason: "Apple simulator is unsupported on " + hostLabel(goos)},
		})
	}
	if !p.discoveringBridge {
		targets = append(targets, unavailableBridgeTarget())
	}
	for i := range targets {
		if err := targets[i].Validate(); err != nil {
			return deliveryramp.Inventory{}, fmt.Errorf("validate iOS target %q: %w", targets[i].ID, err)
		}
	}
	return deliveryramp.Inventory{Targets: targets, Observed: now().UTC()}, nil
}

// Discover adds a placeholder only after all bridge sources have answered.
func Discover(ctx context.Context, p Prober, sources ...deliveryramp.BridgeSource) (deliveryramp.Inventory, error) {
	p.discoveringBridge = true
	inv, err := deliveryramp.Discover(ctx, p, sources...)
	if err != nil {
		return inv, err
	}
	// Fleet-level failures use a generic desktop placeholder. Preserve the
	// failure and trust evidence while identifying the host this ramp needs.
	for i := range inv.Targets {
		t := &inv.Targets[i]
		if !t.Available && t.Transport.Kind == deliveryramp.TransportBridge && t.MissingCapability == "bridge inventory" && t.Platform == "desktop" {
			host := unavailableBridgeTarget()
			t.ID, t.Ramp, t.Label = host.ID, host.Ramp, host.Label
			t.Platform, t.OS, t.DeviceKind, t.Mode = host.Platform, host.OS, host.DeviceKind, host.Mode
		}
	}
	// Keep the local unsupported disposition and fleet errors. A known
	// non-Apple remote host cannot supply an iOS Simulator.
	relevant := inv.Targets[:0]
	for _, target := range inv.Targets {
		if target.Transport.Kind == deliveryramp.TransportBridge && target.NodeID != "" && target.BridgeTrust != nil && !target.BridgeTrust.Registered {
			continue
		}
		if target.Transport.Kind == deliveryramp.TransportBridge && target.OS != "" && !strings.EqualFold(target.OS, "darwin") && !strings.EqualFold(target.OS, "macOS") && !strings.EqualFold(target.OS, "iOS") {
			continue
		}
		relevant = append(relevant, target)
	}
	inv.Targets = relevant
	if len(inv.Targets) == 1 {
		inv.Targets = append(inv.Targets, unavailableBridgeTarget())
	}
	return inv, inv.Validate()
}

func (p Prober) localMacTarget(ctx context.Context, lookPath LookPath, required []string) deliveryramp.Target {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	missing := make([]string, 0, 2)
	run := p.Run
	if run == nil {
		run = func(ctx context.Context, name string, args ...string) ([]byte, error) {
			return exec.CommandContext(ctx, name, args...).Output()
		}
	}
	var caps []string
	if path, err := lookPath("xcodebuild"); err == nil {
		if _, err := run(ctx, path, "-version"); err == nil {
			caps = append(caps, CapabilityXcode)
		}
	}
	if len(caps) == 0 {
		missing = append(missing, CapabilityXcode)
	}
	var list struct {
		Runtimes []struct {
			Identifier  string
			IsAvailable bool
		}
	}
	if path, err := lookPath("xcrun"); err == nil {
		if out, err := run(ctx, path, "simctl", "list", "runtimes", "--json"); err == nil && json.Unmarshal(out, &list) == nil && list.Runtimes != nil {
			caps = append(caps, CapabilitySimctl)
			for _, r := range list.Runtimes {
				if r.IsAvailable && iosRuntimeID.MatchString(r.Identifier) {
					caps = append(caps, validationmatrix.CapabilityIOSSimulator)
					break
				}
			}
		}
	}
	if !supports([]string{CapabilitySimctl}, caps) {
		missing = append(missing, CapabilitySimctl)
	} else if !supports([]string{validationmatrix.CapabilityIOSSimulator}, caps) {
		missing = append(missing, validationmatrix.CapabilityIOSSimulator)
	}
	available := len(missing) == 0 && supports(required, caps)
	if len(missing) == 0 && !available {
		missing = append(missing, "requested iOS capability")
	}
	return deliveryramp.Target{
		ID: "ios:macos:local", Ramp: "scenario-to-ios", Label: "Local macOS iOS toolchain", Platform: "ios", OS: "macOS", Architecture: runtime.GOARCH,
		DeviceKind: "host", Mode: "xcode", Transport: deliveryramp.Transport{Kind: deliveryramp.TransportLocal, ID: "local-macos", Available: available},
		Capabilities: caps, Available: available,
		Reason: availabilityReason(available, missing), MissingCapability: strings.Join(missing, ", "), NextAction: nextAction(available, "install Xcode and an available iOS Simulator runtime or select a node with the requested capability, then probe again"),
		Health: deliveryramp.TargetHealth{Status: healthStatus(available)},
	}
}

var iosRuntimeID = regexp.MustCompile(`^com\.apple\.CoreSimulator\.SimRuntime\.iOS-[0-9]+(-[0-9]+)*$`)

func unavailableBridgeTarget() deliveryramp.Target {
	return deliveryramp.Target{
		ID: "ios:macos:bridge-unavailable", Ramp: "scenario-to-ios", Label: "macOS bridge node", Platform: "ios", OS: "macOS", DeviceKind: "host", Mode: "bridge",
		Transport: deliveryramp.Transport{Kind: deliveryramp.TransportBridge, ID: "vrooli-bridge", Available: false}, Available: false,
		Reason: "no registered macOS bridge node is available", MissingCapability: CapabilityMacOSBridge, NextAction: "register a trusted macOS bridge node and probe again",
		Health: deliveryramp.TargetHealth{Status: "unavailable", Reason: "no macOS bridge node"},
	}
}

func supports(required, observed []string) bool {
	for _, want := range required {
		found := false
		for _, got := range observed {
			if strings.EqualFold(strings.TrimSpace(want), strings.TrimSpace(got)) {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

func availabilityReason(available bool, missing []string) string {
	if available {
		return "macOS iOS toolchain is present"
	}
	return "macOS iOS toolchain is unavailable: " + strings.Join(missing, ", ")
}

func nextAction(available bool, action string) string {
	if available {
		return "no action required"
	}
	return action
}

func healthStatus(available bool) string {
	if available {
		return "ready"
	}
	return "unavailable"
}

func hostLabel(os string) string {
	if os == "linux" {
		return "Linux"
	}
	return os
}
