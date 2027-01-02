package targets

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	deliveryramp "github.com/vrooli/vrooli/packages/delivery-ramp-go"
)

func TestProbeLinuxSimulatorIsUnsupported(t *testing.T) {
	inventory, err := Discover(context.Background(), Prober{GOOS: "linux"})
	if err != nil {
		t.Fatal(err)
	}
	if inventory.Targets[0].Available || inventory.Targets[0].MissingCapability == "" || inventory.Targets[0].NextAction == "" {
		t.Fatalf("invalid Linux disposition: %+v", inventory.Targets[0])
	}
	if inventory.Targets[0].Reason != "iOS Simulator requires Apple tooling and cannot run on Linux" {
		t.Fatalf("reason = %q", inventory.Targets[0].Reason)
	}
}

func TestProbeWithoutMacBridgeIsUnavailable(t *testing.T) {
	inventory, err := Discover(context.Background(), Prober{GOOS: "linux"})
	if err != nil {
		t.Fatal(err)
	}
	bridge := inventory.Targets[1]
	if bridge.Available || bridge.MissingCapability != CapabilityMacOSBridge || bridge.NextAction == "" {
		t.Fatalf("bridge disposition = %+v", bridge)
	}
}

func TestProbeMacToolchainUsesInjectedTools(t *testing.T) {
	for _, tc := range []struct {
		family string
		ready  bool
	}{{"iOS", true}, {"tvOS", false}, {"iOS-invalid", false}} {
		p := Prober{GOOS: "darwin", LookPath: func(name string) (string, error) { return name, nil }, Run: func(_ context.Context, name string, args ...string) ([]byte, error) {
			return []byte(`{"runtimes":[{"identifier":"com.apple.CoreSimulator.SimRuntime.iOS-16","isAvailable":false},{"identifier":"com.apple.CoreSimulator.SimRuntime.` + tc.family + `-18","isAvailable":true}]}`), nil
		}}
		inv, err := p.Probe(context.Background(), deliveryramp.ProbeRequest{})
		if err != nil {
			t.Fatal(err)
		}
		target := inv.Targets[0]
		if target.Available != tc.ready || slices.Contains(target.Capabilities, CapabilityWebDriver) {
			t.Fatalf("unexpected target %+v", target)
		}
	}
}

type failedFleet struct{}

func (failedFleet) Discover(context.Context) ([]deliveryramp.Target, error) {
	return nil, errors.New("registry unreachable")
}
func TestFailedFleetIdentifiesMacHostAndPreservesCause(t *testing.T) {
	inv, err := Discover(context.Background(), Prober{GOOS: "linux"}, failedFleet{})
	if err != nil {
		t.Fatal(err)
	}
	b := inv.Targets[1]
	if b.Available || b.Platform != "ios" || b.DeviceKind != "host" || b.OS != "macOS" || !strings.Contains(b.Reason, "registry unreachable") || b.BridgeTrust == nil || b.NextAction == "" {
		t.Fatalf("unexpected fleet failure: %+v", b)
	}
}
