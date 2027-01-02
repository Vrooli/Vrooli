package benchmarks

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/operator"
)

func TestExperimentRunContextPreservesLocalOperatorWithoutRequestCancellation(t *testing.T) {
	var localCtx context.Context
	handler := operator.Open(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		localCtx = r.Context()
	}))
	handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api/v1/surfaces", nil))
	require.NotNil(t, localCtx)
	require.True(t, operator.Local(localCtx))

	runCtx, cancel := experimentRunContext(localCtx)
	defer cancel()
	require.True(t, operator.Local(runCtx))
	require.NoError(t, runCtx.Err())

	remote := context.Background()
	remoteRun, remoteCancel := experimentRunContext(remote)
	defer remoteCancel()
	require.False(t, operator.Local(remoteRun))
}
