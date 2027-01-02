package acceptance_test

import (
	"context"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/localhttp"
	"github.com/vrooli/cli-core/cliutil"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/modules"
)

// A generated handler accepts only POST. A GET proves dispatch without
// running an operation or needing a personal account, grant or active page.
// A missing service, unknown procedure or sign-in redirect must fail.
func TestPublishedProceduresMounted(t *testing.T) {
	if os.Getenv("DEVICE_CONTROL_PROCEDURE_PROBE") != "1" {
		t.Skip("requires a dedicated Device Control instance")
	}
	require.True(t, strings.HasPrefix(cliutil.ResolveShadowTarget("device-control"), "device-control@"), "select a test instance")
	client := &http.Client{
		Transport:     localhttp.NewScenarioTransport("device-control", false),
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Timeout:       20 * time.Second,
	}
	defer client.CloseIdleConnections()
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	count := 0
	for _, e := range modules.AllEndpoints() {
		if e.RESTException != nil {
			continue
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, localhttp.BaseURL+e.Path, nil)
		require.NoError(t, err)
		resp, err := client.Do(req)
		require.NoError(t, err, e.Path)
		_, err = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		resp.Body.Close()
		require.NoError(t, err)
		if resp.StatusCode != http.StatusMethodNotAllowed || resp.Header.Get("Allow") != e.Method {
			t.Errorf("%s expects %s, got HTTP %d allowing %q", e.Path, e.Method, resp.StatusCode, resp.Header.Get("Allow"))
		}
		count++
	}
	require.Positive(t, count)
	t.Logf("checked %d published procedures", count)
}
