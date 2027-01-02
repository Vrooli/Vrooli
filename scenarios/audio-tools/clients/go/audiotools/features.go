package audiotools

import (
	"sort"
	"strings"

	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/common"
)

// CapabilitySlug is the Audio Tools dependency identifier.
const CapabilitySlug = "audio-tools"

// FeatureSlug derives the published slug from the generated enum name.
func FeatureSlug(feature commonv1.AudioToolsFeature) string {
	if feature == commonv1.AudioToolsFeature_AUDIO_TOOLS_FEATURE_UNSPECIFIED {
		return ""
	}
	name, ok := strings.CutPrefix(feature.String(), "AUDIO_TOOLS_FEATURE_")
	if !ok {
		return ""
	}
	return strings.ToLower(strings.ReplaceAll(name, "_", "-"))
}

// AllFeatureSlugs returns the registered slugs in alphabetical order.
func AllFeatureSlugs() []string {
	slugs := make([]string, 0, len(commonv1.AudioToolsFeature_name)-1)
	for value := range commonv1.AudioToolsFeature_name {
		if slug := FeatureSlug(commonv1.AudioToolsFeature(value)); slug != "" {
			slugs = append(slugs, slug)
		}
	}
	sort.Strings(slugs)
	return slugs
}
