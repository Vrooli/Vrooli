package control

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/devices"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

// Presentation hints only. An advertised name can never grant TV controls,
// select a route or merge two device identities.
var (
	tvModel      = regexp.MustCompile(`(?i)(^|[^a-z0-9])((smart|android|google|fire|bravia|shield)[ _-]*)?tv([0-9]|[^a-z0-9]|$)|^(bravia|chromecast|nvidia[ _-]shield)([^a-z0-9]|$)`)
	speakerModel = regexp.MustCompile(`(?i)(^|[^a-z0-9])(speakers?|sound[ _-]?bar|google[ _-]home([ _-](mini|max))?|nest[ _-](mini|audio)|chromecast[ _-]audio|audio[ _-]group)([^a-z0-9]|$)`)
	privateLabel = regexp.MustCompile(`(?i)([0-9a-f]{2}[:-]){5}[0-9a-f]{2}|[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}|[0-9a-f]{12,}|([0-9]{1,3}\.){3}[0-9]{1,3}|\.local\b`)
)

func mediaClass(r devices.Record) string {
	if strategy.IsDeviceClass(r.DeviceClass) {
		return r.DeviceClass
	}
	for _, profile := range r.Transports {
		if strategy.IsDeviceClass(profile.DeviceClass) {
			return profile.DeviceClass
		}
	}
	return legacyMediaClass(r)
}

// legacyMediaClass keeps restoring retained records written before DeviceClass
// was declared and persisted. New observations carry a declared class; this
// compatibility path is the only remaining model-label heuristic.
func legacyMediaClass(r devices.Record) string {
	if recordHasTransportKind(r, strategy.TransportKindTVRemote) {
		return strategy.ClassTV
	}
	if recordHasTransportKind(r, strategy.TransportKindCast) {
		if speakerModel.MatchString(r.Model) || speakerModel.MatchString(r.Name) {
			return strategy.ClassSpeaker
		}
		return strategy.ClassTV
	}
	if recordHasTransportKind(r, strategy.TransportKindADB) && tvModel.MatchString(r.Model) {
		return strategy.ClassTV
	}
	return ""
}

func recordStrategyID(r devices.Record) string {
	return strings.TrimSpace(r.StrategyID)
}

func (s *Service) strategyProfile(strategyID string) (strategy.Profile, bool) {
	if s == nil || s.registry == nil || strings.TrimSpace(strategyID) == "" {
		return strategy.Profile{}, false
	}
	return s.registry.Profile(strategyID)
}

func (s *Service) transportKindForID(strategyID string) string {
	if profile, ok := s.strategyProfile(strategyID); ok && profile.TransportKind != "" {
		return profile.TransportKind
	}
	return strategy.LegacyTransportKind(strategyID)
}

func recordTransportKind(r devices.Record) string {
	if kind := strings.TrimSpace(r.TransportKind); kind != "" {
		return kind
	}
	for _, profile := range r.Transports {
		if kind := recordProfileTransportKind(profile); kind != "" {
			return kind
		}
	}
	return strategy.LegacyTransportKind(r.StrategyID)
}

func recordProfileTransportKind(profile strategy.DeviceTransport) string {
	if kind := strings.TrimSpace(profile.TransportKind); kind != "" {
		return kind
	}
	return strategy.LegacyTransportKind(profile.StrategyID)
}

// recordHasTransportKind reports whether any declared transport on the record
// has the given protocol kind. It reads persisted kinds first and falls back to
// the centralized legacy map only for retained rows written before kinds were
// stored.
func recordHasTransportKind(r devices.Record, kind string) bool {
	if recordTransportKind(r) == kind {
		return true
	}
	for _, profile := range r.Transports {
		if recordProfileTransportKind(profile) == kind {
			return true
		}
	}
	return false
}

// onboardingKindForRecord derives the owner-facing setup family from declared
// transport topology rather than a strategy id. A merged TV with ADB plus a
// screenless companion keeps the TV onboarding family.
func onboardingKindForRecord(r devices.Record) string {
	has := map[string]bool{}
	if kind := recordTransportKind(r); kind != "" {
		has[kind] = true
	}
	for _, profile := range r.Transports {
		if kind := recordProfileTransportKind(profile); kind != "" {
			has[kind] = true
		}
	}
	switch {
	case has[strategy.TransportKindTVRemote] || has[strategy.TransportKindCast]:
		return "google-tv"
	case has[strategy.TransportKindADB]:
		return "android"
	case has[strategy.TransportKindIOSSimulator]:
		return "ios-simulator"
	case has[strategy.TransportKindIOSDevice]:
		return "ios"
	default:
		return ""
	}
}

func (s *Service) transportKindForProfile(profile strategy.DeviceTransport) string {
	if kind := strings.TrimSpace(profile.TransportKind); kind != "" {
		return kind
	}
	return s.transportKindForID(profile.StrategyID)
}

func targetName(r devices.Record, fallback string) string {
	labels := []string{r.Name, r.Model}
	if r.StrategyID == "android-adb" {
		labels = []string{r.Model}
	}
	for _, raw := range labels {
		if label := safeDeviceLabel(r, raw); label != "" {
			return label
		}
	}
	return fallback
}

func safeDeviceLabel(r devices.Record, raw string) string {
	label := strings.TrimSpace(strings.Map(func(c rune) rune {
		if unicode.IsControl(c) || unicode.Is(unicode.Cf, c) {
			return -1
		}
		return c
	}, raw))
	if label == "" || len(label) > 128 || !utf8.ValidString(raw) || privateLabel.MatchString(label) {
		return ""
	}
	if strings.EqualFold(label, r.Serial) || strings.EqualFold(label, r.Endpoint) || strings.EqualFold(label, r.IdentityKey) || strings.EqualFold(label, r.ID) {
		return ""
	}
	return strings.ReplaceAll(label, "_", " ")
}
