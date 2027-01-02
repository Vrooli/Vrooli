package serviceoffer

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestOtherOffersKeepExistingOpenAPIProjection(t *testing.T) {
	original, samples, err := Prototype()
	require.NoError(t, err)
	for _, test := range []struct {
		id      string
		version int
	}{
		{"company-market-scan", 2},
		{"other-offer", 1},
	} {
		record := original
		record.ID, record.Version = test.id, test.version
		record.MPPResourcePath = "/api/v1/services/" + test.id
		projection, err := Project(record, samples)
		require.NoError(t, err)
		paths := projection.OpenAPI["paths"].(map[string]any)
		require.Contains(t, paths, record.MPPResourcePath)
		require.Contains(t, paths, "/checkout/"+test.id)
		require.NotContains(t, paths, "/api/v1/service-orders")
		post := paths[record.MPPResourcePath].(map[string]any)["post"].(map[string]any)
		require.Equal(t, record.ID, post["x-vrooli-offer-id"])
		require.Equal(t, record.X402PriceID, post["x-vrooli-price-id"])
	}
}
