package capabilities

import (
	"audio-tools/internal/catalog"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/common"
	diagv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/diagnostics"
)

// CapabilityForFeature maps a Def.Features[] entry to its proto Capability. The
// feature vocabulary and its capability mapping live in providercatalog; this
// function only translates the catalogue vocabulary to the diagnostics proto.
//
// The second return is false for feature strings outside the declared
// vocabulary. The diagnostics proto has no speaker capability, so speaker
// evidence is folded into CAPABILITY_STT to preserve the existing health rollup.
func CapabilityForFeature(feature string) (diagv1.Capability, bool) {
	capability, ok := catalog.CapabilityForFeature(feature)
	if !ok {
		return diagv1.Capability_CAPABILITY_UNSPECIFIED, false
	}
	return protoCapability(capability), true
}

func protoCapability(capability catalog.Capability) diagv1.Capability {
	switch capability {
	case catalog.CapabilityTTS:
		return diagv1.Capability_CAPABILITY_TTS
	case catalog.CapabilitySummarize:
		return diagv1.Capability_CAPABILITY_SUMMARIZE
	case catalog.CapabilityTranscode:
		return diagv1.Capability_CAPABILITY_TRANSCODE
	case catalog.CapabilitySTT, catalog.CapabilitySpeaker:
		return diagv1.Capability_CAPABILITY_STT
	default:
		return diagv1.Capability_CAPABILITY_UNSPECIFIED
	}
}

// TierForProviderID maps a stable provider ID to its ProviderTier. Provider
// tiers are declared in providercatalog; this function translates them to the
// shared proto vocabulary.
func TierForProviderID(id string) commonv1.ProviderTier {
	return protoTier(catalog.TierForProviderID(id))
}

func protoTier(tier catalog.Tier) commonv1.ProviderTier {
	switch tier {
	case catalog.TierLocal:
		return commonv1.ProviderTier_PROVIDER_TIER_LOCAL
	case catalog.TierBYOK:
		return commonv1.ProviderTier_PROVIDER_TIER_BYOK
	case catalog.TierVrooli:
		return commonv1.ProviderTier_PROVIDER_TIER_VROOLI
	case catalog.TierBrowser:
		return commonv1.ProviderTier_PROVIDER_TIER_BROWSER
	default:
		return commonv1.ProviderTier_PROVIDER_TIER_UNSPECIFIED
	}
}
