package validation

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCatalogSearchDoesNotFetchReadiness(t *testing.T) {
	root := makeValidationFixture(t)
	reads := 0
	e := &Engine{ReadinessFetcher: func(context.Context, string, string) (*readinessProfile, error) { reads++; return nil, nil }}
	catalog, err := e.ScanSearchCatalog(t.Context(), "", root)
	require.NoError(t, err)
	require.Equal(t, "sample-scenario", catalog.Scenario)
	require.NotEmpty(t, catalog.Assets)
	require.Zero(t, reads)
	report, err := e.ValidateScenario(t.Context(), "", root)
	require.NoError(t, err)
	require.Equal(t, 1, reads, "validation still consults the readiness owner")
	require.Equal(t, report.Catalog.Assets, catalog.Assets)
	_, err = e.ScanSearchCatalog(t.Context(), "../test-genie", "")
	require.Error(t, err)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err = e.ScanSearchCatalog(ctx, "test-genie", "")
	require.ErrorIs(t, err, context.Canceled)
}
