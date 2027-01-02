package audioports

import commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/common"

// Test-only helpers moved from production files by the private-function debt lens.
func providerTierFromProto(p commonv1.ProviderTier) ProviderTier {
	return ProviderTier(p)
}
