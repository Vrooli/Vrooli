package control

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/devices"
)

// Presentation hints only. An advertised name can never grant TV controls,
// select a route or merge two device identities.
var (
	tvModel      = regexp.MustCompile(`(?i)(^|[^a-z0-9])((smart|android|google|fire|bravia|shield)[ _-]*)?tv([0-9]|[^a-z0-9]|$)|^(bravia|chromecast|nvidia[ _-]shield)([^a-z0-9]|$)`)
	speakerModel = regexp.MustCompile(`(?i)(^|[^a-z0-9])(speakers?|sound[ _-]?bar|google[ _-]home([ _-](mini|max))?|nest[ _-](mini|audio)|chromecast[ _-]audio|audio[ _-]group)([^a-z0-9]|$)`)
	privateLabel = regexp.MustCompile(`(?i)([0-9a-f]{2}[:-]){5}[0-9a-f]{2}|[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}|[0-9a-f]{12,}|([0-9]{1,3}\.){3}[0-9]{1,3}|\.local\b`)
)

func mediaClass(r devices.Record) string {
	if deviceTargetIsTelevision(r) {
		return "tv"
	}
	if r.StrategyID == "google-cast" {
		if speakerModel.MatchString(r.Model) || speakerModel.MatchString(r.Name) {
			return "speaker"
		}
		return "tv"
	}
	if r.StrategyID == "android-adb" && tvModel.MatchString(r.Model) {
		return "tv"
	}
	return ""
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
