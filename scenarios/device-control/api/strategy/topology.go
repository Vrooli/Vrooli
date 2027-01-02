package strategy

import (
	"path"
	"slices"
	"strings"
)

// Guidance reference kinds. A guidance reference points a caller at the guide,
// skill or reference that explains how to use one transport without listing
// every transport's commands in one place.
const (
	GuidanceGuide     = "guide"
	GuidanceReference = "reference"
	GuidanceSkill     = "skill"
)

// GuidanceKinds is the closed vocabulary of guidance reference kinds.
func GuidanceKinds() []string {
	return []string{GuidanceGuide, GuidanceReference, GuidanceSkill}
}

// IsGuidanceKind reports membership in the closed guidance kind vocabulary.
func IsGuidanceKind(value string) bool { return slices.Contains(GuidanceKinds(), value) }

// GuidanceRef is one declared pointer to documentation that helps a caller use
// an adapter well. Path is relative to the scenario root so the reference
// travels with the declaration instead of naming an absolute machine path.
type GuidanceRef struct {
	Title string `json:"title"`
	Path  string `json:"path"`
	Kind  string `json:"kind"`
}

// A Profile is an adapter's declared static topology: the facts the control
// plane would otherwise hardcode by strategy id. It is declared, never probed,
// so discovery scope, device class and platform can be read without describing
// a device. The catalogs in this package describe what an operation reads; a
// Profile describes where an adapter sits in the topology.
//
// Vocabulary is closed. A value outside these lists is a declaration error the
// conformance check reports, so a new adapter cannot silently invent a scope the
// control plane will never route to.

// Device classes name the kind of target an adapter serves. They are a stable
// vocabulary the control plane selects on, so presentation and routing read a
// declared class instead of branching on a strategy id.
const (
	ClassPhone     = "phone"
	ClassTablet    = "tablet"
	ClassTV        = "tv"
	ClassSpeaker   = "speaker"
	ClassDesktop   = "desktop"
	ClassSimulator = "simulator"
	ClassAppliance = "appliance"
	// ClassCustom names a device whose class is declared by its pack rather
	// than a built-in platform adapter.
	ClassCustom = "custom"
)

// Discovery scopes name the operator-facing groups a discovery scan can target.
// A scope is the union of the adapters that declare it, so a new adapter joins a
// scope by declaring it rather than by editing the control plane.
const (
	ScopeAndroid       = "android"
	ScopeGoogleTV      = "google-tv"
	ScopeDesktop       = "desktop"
	ScopeIOS           = "ios"
	ScopeIOSSimulator  = "ios-simulator"
	ScopeHomeAssistant = "home-assistant"
	// ScopePack answers active device capability packs (assembled by the
	// operator from a verified, reviewed pack).
	ScopePack = "pack"
)

// ScopeAll is the meta-scope that selects every adapter. It is not a declared
// profile scope; it is accepted only as a scan request.
const ScopeAll = "all"

// Platforms name the target platform family an adapter operates. An adapter
// that is not tied to one platform leaves Platform empty.
const (
	PlatformAndroid       = "android"
	PlatformIOS           = "ios"
	PlatformDesktop       = "desktop"
	PlatformHomeAssistant = "home-assistant"
	PlatformCast          = "cast"
)

// Transport kinds name the protocol family an adapter speaks. They are static
// topology data carried on the profile and persisted with each transport, so
// the control plane and UI do not have to switch on a strategy id.
const (
	TransportKindADB           = "adb"
	TransportKindTVRemote      = "tv-remote"
	TransportKindCast          = "cast"
	TransportKindDesktop       = "desktop"
	TransportKindIOSSimulator  = "ios-simulator"
	TransportKindIOSDevice     = "ios-device"
	TransportKindHomeAssistant = "home-assistant"
	// TransportKindPack is the generic transport for a data-driven pack whose
	// tools speak whatever protocol the pack documents.
	TransportKindPack = "pack"
)

// Transport roles name the capabilities a transport contributes, independent
// of device class and protocol. A caller asks "does this route have a display
// role?" instead of checking whether it is called android-adb.
const (
	TransportRoleDisplay    = "display"
	TransportRoleInput      = "input"
	TransportRoleState      = "state"
	TransportRoleMedia      = "media"
	TransportRoleProperty   = "property"
	TransportRoleSensor     = "sensor"
	TransportRoleLifecycle  = "lifecycle"
	TransportRoleRecording  = "recording"
	TransportRoleController = "controller"
	TransportRolePairing    = "pairing"
)

// TransportKinds returns every declared transport kind in stable order.
func TransportKinds() []string {
	return slices.Clone([]string{
		TransportKindADB, TransportKindTVRemote, TransportKindCast, TransportKindDesktop,
		TransportKindIOSSimulator, TransportKindIOSDevice, TransportKindHomeAssistant,
		TransportKindPack,
	})
}

// TransportRoles returns every declared transport role in stable order.
func TransportRoles() []string {
	return slices.Clone([]string{
		TransportRoleDisplay, TransportRoleInput, TransportRoleState, TransportRoleMedia,
		TransportRoleProperty, TransportRoleSensor, TransportRoleLifecycle, TransportRoleRecording,
		TransportRoleController, TransportRolePairing,
	})
}

// IsTransportKind reports membership in the closed transport kind vocabulary.
func IsTransportKind(value string) bool { return slices.Contains(TransportKinds(), value) }

// IsTransportRole reports membership in the closed transport role vocabulary.
func IsTransportRole(value string) bool { return slices.Contains(TransportRoles(), value) }

// DeviceClasses returns every class an adapter may declare, in stable order.
func DeviceClasses() []string {
	return slices.Clone([]string{ClassPhone, ClassTablet, ClassTV, ClassSpeaker, ClassDesktop, ClassSimulator, ClassAppliance, ClassCustom})
}

// DiscoveryScopes returns every concrete discovery scope in stable order. ScopeAll
// is excluded: it is a scan request, not something an adapter declares.
func DiscoveryScopes() []string {
	return slices.Clone([]string{ScopeAndroid, ScopeGoogleTV, ScopeDesktop, ScopeIOS, ScopeIOSSimulator, ScopeHomeAssistant, ScopePack})
}

// Platforms returns every platform an adapter may declare, in stable order.
func Platforms() []string {
	return slices.Clone([]string{PlatformAndroid, PlatformIOS, PlatformDesktop, PlatformHomeAssistant, PlatformCast})
}

// IsDeviceClass, IsDiscoveryScope and IsPlatform report membership in the
// closed vocabularies above.
func IsDeviceClass(value string) bool    { return slices.Contains(DeviceClasses(), value) }
func IsDiscoveryScope(value string) bool { return slices.Contains(DiscoveryScopes(), value) }
func IsPlatform(value string) bool       { return slices.Contains(Platforms(), value) }

// Profile is one adapter's declared static topology.
type Profile struct {
	// Platform is the target platform family, or "" for a cross-platform adapter.
	Platform string `json:"platform,omitempty"`
	// DeviceClasses are the target classes this adapter serves.
	DeviceClasses []string `json:"device_classes,omitempty"`
	// DiscoveryScopes are the discovery scopes this adapter answers. A scan for a
	// scope probes exactly the adapters that declare it.
	DiscoveryScopes []string `json:"discovery_scopes,omitempty"`
	// TransportKind names the protocol family (adb, tv-remote, cast, ...).
	TransportKind string `json:"transport_kind,omitempty"`
	// TransportRoles name what the transport contributes (display, input,
	// state, media, ...). They are declarative roles, never a substitute for a
	// probed capability.
	TransportRoles []string `json:"transport_roles,omitempty"`
	// Components declares the host runtime components this adapter needs. The
	// component catalog owns the per-OS/arch artifacts, health check and
	// install/repair/verify actions; a requirement only names the dependency
	// and whether it is required or an optional enhancement.
	Components []ComponentRequirement `json:"components,omitempty"`
	// Guidance names the docs, references or skills that help a caller use this
	// adapter. A caller reads only the guidance of the transport it is about to
	// use instead of loading every transport's documentation up front.
	Guidance []GuidanceRef `json:"guidance,omitempty"`
}

// Zero reports whether the profile declares nothing. A test double or a
// synthetic fixture may stand in for no real adapter and so assert no topology;
// a shipped adapter must declare one, which the registry guard enforces.
func (p Profile) Zero() bool {
	return p.Platform == "" && len(p.DeviceClasses) == 0 && len(p.DiscoveryScopes) == 0 && p.TransportKind == "" && len(p.TransportRoles) == 0 && len(p.Components) == 0 && len(p.Guidance) == 0
}

// DeclaresScope reports whether the profile answers the given discovery scope.
func (p Profile) DeclaresScope(scope string) bool { return slices.Contains(p.DiscoveryScopes, scope) }

// DeclaresClass reports whether the profile serves the given device class.
func (p Profile) DeclaresClass(class string) bool { return slices.Contains(p.DeviceClasses, class) }

// DeclaresRole reports whether the profile declares the given transport role.
func (p Profile) DeclaresRole(role string) bool { return slices.Contains(p.TransportRoles, role) }

// Profiler is implemented by an adapter to publish its static Profile. Profile
// must not perform I/O or a device probe; it is a constant declaration, which is
// what lets the control plane select an adapter before describing a device.
type Profiler interface {
	Profile() Profile
}

// ProfileOf returns the declared Profile for an adapter, or the zero Profile
// when the adapter does not implement Profiler.
func ProfileOf(s Strategy) Profile {
	if p, ok := s.(Profiler); ok {
		return p.Profile()
	}
	return Profile{}
}

// LegacyTransportKind resolves the protocol kind for a retained identity or
// transport row persisted before transport_kind was stored. New observations
// carry the declared profile kind; control calls this only as a migration
// fallback, keeping the old strategy-id vocabulary in one place.
func LegacyTransportKind(strategyID string) string {
	switch strings.ToLower(strings.TrimSpace(strategyID)) {
	case "android-adb":
		return TransportKindADB
	case "android-tv-remote":
		return TransportKindTVRemote
	case "google-cast":
		return TransportKindCast
	case "host-desktop":
		return TransportKindDesktop
	case "ios-simctl":
		return TransportKindIOSSimulator
	case "ios-xcuitest", "ios-mirror":
		return TransportKindIOSDevice
	case "home-assistant-rest":
		return TransportKindHomeAssistant
	default:
		return ""
	}
}

// ValidateProfile reports every declaration error in a Profile: an unknown
// platform, class or scope, or a missing class or scope. An empty result means
// the profile is well-formed and safe to route on.
func ValidateProfile(p Profile) []string {
	var problems []string
	if p.Platform != "" && !IsPlatform(p.Platform) {
		problems = append(problems, "unknown platform "+p.Platform)
	}
	if len(p.DeviceClasses) == 0 {
		problems = append(problems, "no device class declared")
	}
	for _, class := range p.DeviceClasses {
		if !IsDeviceClass(class) {
			problems = append(problems, "unknown device class "+class)
		}
	}
	if len(p.DiscoveryScopes) == 0 {
		problems = append(problems, "no discovery scope declared")
	}
	for _, scope := range p.DiscoveryScopes {
		if !IsDiscoveryScope(scope) {
			problems = append(problems, "unknown discovery scope "+scope)
		}
	}
	if p.TransportKind != "" && !IsTransportKind(p.TransportKind) {
		problems = append(problems, "unknown transport kind "+p.TransportKind)
	}
	seenRoles := map[string]bool{}
	for _, role := range p.TransportRoles {
		if !IsTransportRole(role) {
			problems = append(problems, "unknown transport role "+role)
		}
		if seenRoles[role] {
			problems = append(problems, "duplicate transport role "+role)
		}
		seenRoles[role] = true
	}
	seenComponents := map[string]bool{}
	for _, requirement := range p.Components {
		if problem := ValidateComponentRequirement(requirement); problem != "" {
			problems = append(problems, problem)
		}
		name := strings.TrimSpace(requirement.Name)
		if seenComponents[name] {
			problems = append(problems, "duplicate component requirement "+name)
		}
		seenComponents[name] = true
	}
	seenGuidance := map[string]bool{}
	for _, reference := range p.Guidance {
		title := strings.TrimSpace(reference.Title)
		location := strings.TrimSpace(reference.Path)
		if title == "" || len(title) > 160 {
			problems = append(problems, "guidance reference needs a bounded title")
		}
		if !IsGuidanceKind(reference.Kind) {
			problems = append(problems, "unknown guidance kind "+reference.Kind)
		}
		if location == "" || len(location) > 256 || strings.HasPrefix(location, "/") || path.Clean(location) != location || location == ".." || strings.HasPrefix(location, "../") {
			problems = append(problems, "guidance path must be a clean scenario-relative path: "+location)
		}
		if seenGuidance[location] {
			problems = append(problems, "duplicate guidance path "+location)
		}
		seenGuidance[location] = true
	}
	return problems
}
