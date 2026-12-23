package iosmirror

import (
	"context"
	"fmt"

	"github.com/vrooli/platform-go/substrate"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

type Adapter struct{}

func New() *Adapter           { return &Adapter{} }
func (a *Adapter) ID() string { return "ios-mirror" }

// Profile declares the iOS mirroring topology: the ios platform and discovery
// scope, and the phone and tablet classes.
func (a *Adapter) Profile() strategy.Profile {
	return strategy.Profile{
		Platform:        strategy.PlatformIOS,
		DeviceClasses:   []string{strategy.ClassPhone, strategy.ClassTablet},
		DiscoveryScopes: []string{strategy.ScopeIOS},
		TransportKind:   strategy.TransportKindIOSDevice,
		TransportRoles:  []string{strategy.TransportRoleDisplay, strategy.TransportRoleInput},
		Guidance: []strategy.GuidanceRef{
			{Title: "Connect and authorize an Apple target", Path: "docs/guides/connecting-a-device.md", Kind: strategy.GuidanceGuide},
			{Title: "Device Control capabilities", Path: "docs/reference/capabilities.md", Kind: strategy.GuidanceReference},
		},
	}
}

// Describe stamps the macOS host substrate requirement. iPhone Mirroring only
// exists on a native macOS host, so a Linux or Windows control plane can reach
// it only through a trusted macOS node.
func (a *Adapter) Describe(ctx context.Context) (strategy.Declaration, error) {
	declaration, err := a.describe(ctx)
	if err != nil {
		return declaration, err
	}
	return strategy.WithSubstrates(declaration, string(substrate.MacOSHost)), nil
}

func (a *Adapter) describe(context.Context) (strategy.Declaration, error) {
	next := "Pair iPhone Mirroring on a macOS node and grant Accessibility and Screen Recording permissions."
	d := strategy.UnavailableDeclaration(a.ID(), "Physical iPhones through iPhone Mirroring and OCR", []strategy.Capability{{Name: strategy.CapInput, Prerequisite: next, NextAction: next}, {Name: strategy.CapScreenshot, Prerequisite: next, NextAction: next}}, next)
	d.Promotable = false
	d.EvidenceClass = "advisory-ocr"
	return d, nil
}

func (a *Adapter) Observe(context.Context) (strategy.Frame, error) {
	return strategy.Frame{}, &strategy.AvailabilityError{Reason: "iPhone Mirroring is not paired", NextAction: "Pair iPhone Mirroring on a macOS node and grant Accessibility and Screen Recording permissions."}
}

func (a *Adapter) Actuate(context.Context, strategy.Actuation) error {
	return fmt.Errorf("ios-mirror unavailable until pairing and permissions are complete")
}
