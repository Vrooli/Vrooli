package fakes

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"sync"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

// Strategy is a deterministic adapter fake used by conformance and flow
// tests. It records the exact calls while returning a valid PNG frame.
type Strategy struct {
	Declaration strategy.Declaration
	// ProfileValue overrides the declared topology. When zero, Profile derives
	// the topology of the real adapter this fake stands in for, so a fake is
	// discovered in the same scope as the adapter it replaces.
	ProfileValue strategy.Profile
	ObserveErr   error
	ActuateErr   error
	LifecycleErr error
	mu           sync.Mutex
	Actuations   []strategy.Actuation
	Lifecycles   []strategy.AppLifecycleRequest
}

// Profile implements strategy.Profiler. A fake declares the topology of the
// adapter it stands in for unless a test overrides it, so discovery-scope and
// device-class selection behave exactly as they do with the real adapter.
func (s *Strategy) Profile() strategy.Profile {
	if s.ProfileValue.Platform != "" || len(s.ProfileValue.DeviceClasses) > 0 || len(s.ProfileValue.DiscoveryScopes) > 0 || s.ProfileValue.TransportKind != "" || len(s.ProfileValue.TransportRoles) > 0 {
		return s.ProfileValue
	}
	return ProfileForID(s.ID())
}

// ProfileForID returns the declared topology for the strategy ids the test
// doubles stand in for. An unknown id yields the zero profile.
func ProfileForID(id string) strategy.Profile {
	switch id {
	case "android-adb":
		return strategy.Profile{Platform: strategy.PlatformAndroid, DeviceClasses: []string{strategy.ClassPhone, strategy.ClassTablet, strategy.ClassTV}, DiscoveryScopes: []string{strategy.ScopeAndroid}, TransportKind: strategy.TransportKindADB, TransportRoles: []string{strategy.TransportRoleDisplay, strategy.TransportRoleInput, strategy.TransportRoleState, strategy.TransportRoleLifecycle, strategy.TransportRoleRecording, strategy.TransportRoleController}, Components: []strategy.ComponentRequirement{{Name: strategy.ComponentADB, Required: true, Reason: "every ADB command runs through the adb host tool"}}}
	case "android-tv-remote":
		return strategy.Profile{Platform: strategy.PlatformAndroid, DeviceClasses: []string{strategy.ClassTV}, DiscoveryScopes: []string{strategy.ScopeGoogleTV}, TransportKind: strategy.TransportKindTVRemote, TransportRoles: []string{strategy.TransportRoleInput, strategy.TransportRoleMedia, strategy.TransportRoleState, strategy.TransportRoleController, strategy.TransportRolePairing}}
	case "google-cast":
		return strategy.Profile{Platform: strategy.PlatformCast, DeviceClasses: []string{strategy.ClassTV, strategy.ClassSpeaker}, DiscoveryScopes: []string{strategy.ScopeGoogleTV}, TransportKind: strategy.TransportKindCast, TransportRoles: []string{strategy.TransportRoleState, strategy.TransportRoleMedia, strategy.TransportRoleProperty, strategy.TransportRoleSensor}}
	case "host-desktop":
		return strategy.Profile{Platform: strategy.PlatformDesktop, DeviceClasses: []string{strategy.ClassDesktop}, DiscoveryScopes: []string{strategy.ScopeDesktop}, TransportKind: strategy.TransportKindDesktop, TransportRoles: []string{strategy.TransportRoleDisplay, strategy.TransportRoleInput, strategy.TransportRoleState}}
	case "home-assistant-rest":
		return strategy.Profile{Platform: strategy.PlatformHomeAssistant, DeviceClasses: []string{strategy.ClassAppliance}, DiscoveryScopes: []string{strategy.ScopeHomeAssistant}, TransportKind: strategy.TransportKindHomeAssistant, TransportRoles: []string{strategy.TransportRoleProperty, strategy.TransportRoleSensor, strategy.TransportRoleMedia}}
	case "ios-simctl":
		return strategy.Profile{Platform: strategy.PlatformIOS, DeviceClasses: []string{strategy.ClassSimulator}, DiscoveryScopes: []string{strategy.ScopeIOSSimulator}, TransportKind: strategy.TransportKindIOSSimulator, TransportRoles: []string{strategy.TransportRoleDisplay, strategy.TransportRoleInput}}
	case "ios-xcuitest", "ios-mirror":
		return strategy.Profile{Platform: strategy.PlatformIOS, DeviceClasses: []string{strategy.ClassPhone, strategy.ClassTablet}, DiscoveryScopes: []string{strategy.ScopeIOS}, TransportKind: strategy.TransportKindIOSDevice, TransportRoles: []string{strategy.TransportRoleDisplay, strategy.TransportRoleInput}}
	}
	return strategy.Profile{}
}

func New(id string, status string, capabilities ...string) *Strategy {
	caps := make(map[string]strategy.Capability, len(capabilities))
	for _, name := range capabilities {
		capability := strategy.Capability{Name: name, Status: status}
		if name == strategy.CapInput {
			capability.InputSteps = append(strategy.TouchInputSteps(), "screen")
		}
		caps[name] = capability
	}
	var operations []string
	if _, ok := caps[strategy.CapMedia]; ok {
		operations = []string{"play", "pause", "stop", "next", "previous", "volume"}
	}
	return &Strategy{Declaration: strategy.Declaration{Operations: operations, StrategyID: id, Description: "deterministic test strategy", Status: status, Capabilities: caps, EvidenceClass: "release-grade", MinimumUsefulFPS: 5, Promotable: true}}
}
func (s *Strategy) ID() string                                             { return s.Declaration.StrategyID }
func (s *Strategy) Describe(context.Context) (strategy.Declaration, error) { return s.Declaration, nil }
func (s *Strategy) Observe(context.Context) (strategy.Frame, error) {
	if s.ObserveErr != nil {
		return strategy.Frame{}, s.ObserveErr
	}
	var out bytes.Buffer
	_ = png.Encode(&out, image.NewRGBA(image.Rect(0, 0, 2, 2)))
	return strategy.Frame{Width: 2, Height: 2, Scale: 1, Timestamp: time.Now().UTC(), MediaType: "image/png", Bytes: out.Bytes()}, nil
}

func (s *Strategy) Actuate(_ context.Context, a strategy.Actuation) error {
	s.mu.Lock()
	s.Actuations = append(s.Actuations, a)
	s.mu.Unlock()
	return s.ActuateErr
}

func (s *Strategy) Calls() []strategy.Actuation {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]strategy.Actuation(nil), s.Actuations...)
}

func (s *Strategy) AppLifecycle(_ context.Context, request strategy.AppLifecycleRequest) (strategy.AppLifecycleResult, error) {
	s.mu.Lock()
	s.Lifecycles = append(s.Lifecycles, request)
	s.mu.Unlock()
	if s.LifecycleErr != nil {
		return strategy.AppLifecycleResult{Operation: request.Operation, Package: request.Package, Status: strategy.StatusUnavailable, Reason: s.LifecycleErr.Error()}, s.LifecycleErr
	}
	return strategy.AppLifecycleResult{Operation: request.Operation, Package: request.Package, Status: strategy.StatusAvailable}, nil
}

func (s *Strategy) LifecycleCalls() []strategy.AppLifecycleRequest {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]strategy.AppLifecycleRequest(nil), s.Lifecycles...)
}
