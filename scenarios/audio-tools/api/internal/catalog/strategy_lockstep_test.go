package catalog_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"audio-tools/internal/catalog"
	"audio-tools/internal/stt/chain"
)

// TestKnownStrategiesMatchSttchain keeps the manifest's allowed strategy ids in
// lockstep with the canonical sttchain.StrategyKind constants. This is the
// reason the catalog never imports sttchain (which would cycle via egress)
// without the two sets silently drifting.
func TestKnownStrategiesMatchSttchain(t *testing.T) {
	canonical := map[string]struct{}{
		string(sttchain.StrategyVADSegment):   {},
		string(sttchain.StrategyOverlapAgree): {},
		string(sttchain.StrategyPassthrough):  {},
		string(sttchain.StrategyBuffered):     {},
	}
	for strategy := range canonical {
		require.Truef(t, catalog.IsKnownStrategy(strategy), "sttchain strategy %q is missing from the catalog", strategy)
	}
	require.False(t, catalog.IsKnownStrategy("not_a_strategy"))
}
