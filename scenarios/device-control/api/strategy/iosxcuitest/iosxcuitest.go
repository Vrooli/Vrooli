package iosxcuitest

import (
	"context"
	"fmt"

	"github.com/vrooli/platform-go/substrate"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

type Adapter struct{}

func New() *Adapter           { return &Adapter{} }
func (a *Adapter) ID() string { return "ios-xcuitest" }

// Profile declares the iOS device topology: the ios platform and discovery
// scope, and the phone and tablet classes.
func (a *Adapter) Profile() strategy.Profile {
	return strategy.Profile{
		Platform:        strategy.PlatformIOS,
		DeviceClasses:   []string{strategy.ClassPhone, strategy.ClassTablet},
		DiscoveryScopes: []string{strategy.ScopeIOS},
		TransportKind:   strategy.TransportKindIOSDevice,
		TransportRoles:  []string{strategy.TransportRoleDisplay, strategy.TransportRoleInput, strategy.TransportRoleLifecycle},
		Guidance: []strategy.GuidanceRef{
			{Title: "Connect and authorize an Apple target", Path: "docs/guides/connecting-a-device.md", Kind: strategy.GuidanceGuide},
			{Title: "Device Control capabilities", Path: "docs/reference/capabilities.md", Kind: strategy.GuidanceReference},
		},
	}
}

// Describe stamps the macOS host substrate requirement. devicectl and
// WebDriverAgent require a native macOS host with the Apple toolchain, so a
// Linux or Windows control plane can reach it only through a trusted macOS node.
func (a *Adapter) Describe(ctx context.Context) (strategy.Declaration, error) {
	declaration, err := a.describe(ctx)
	if err != nil {
		return declaration, err
	}
	return strategy.WithSubstrates(declaration, string(substrate.MacOSHost)), nil
}

func (a *Adapter) describe(context.Context) (strategy.Declaration, error) {
	actions := []string{"Enroll in the Apple Developer Program and configure code signing for WebDriverAgent.", "Attach an iPhone to a trusted macOS host node and authorize the device."}
	return strategy.UnavailableDeclaration(a.ID(), "Physical iPhones through devicectl and WebDriverAgent", []strategy.Capability{{Name: strategy.CapSemanticTree, Status: strategy.StatusUnavailable, Prerequisite: actions[0], NextAction: actions[0]}}, actions...), nil
}

func (a *Adapter) Observe(context.Context) (strategy.Frame, error) {
	return strategy.Frame{}, &strategy.AvailabilityError{Reason: "Apple enrollment and an attached iPhone are required", NextAction: "Enroll in the Apple Developer Program and attach an iPhone to a macOS host node."}
}

func (a *Adapter) Actuate(context.Context, strategy.Actuation) error {
	return fmt.Errorf("ios-xcuitest unavailable until code signing and device attachment are complete")
}
