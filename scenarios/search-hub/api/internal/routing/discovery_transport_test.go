package routing

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/cli-core/cliutil"
	"search-hub/internal/httpc"
)

// Exercise the production resolver and HTTP client together. Each owner
// answers twice over one connection. A port is reusable, an answer is not.
func TestProviderTransportFollowsRuntimeHomeAndRePort(t *testing.T) {
	t.Setenv("VROOLI_DESKTOP_MODE", "false")
	t.Setenv(cliutil.EnvShadowScenarios, "")
	ctx, counters := discovery.ObserveResolverCache(t.Context())
	_, _, descriptor := sharedReadFixture()
	const provider = "search-hub-resolver-fixture"
	descriptor.GetEndpoint().GetHttpJson().ScenarioId = provider
	router := NewRouter(Deps{Resolver: httpc.ScenarioResolver{}, Doer: httpc.NewDefault()})
	for _, generation := range []string{"initial", "sandbox", "restarted"} {
		if generation != "restarted" {
			t.Setenv("VROOLI_HOME", t.TempDir())
		}
		var connections, requests atomic.Int64
		server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.Copy(io.Discard, r.Body)
			fmt.Fprintf(w, `{"results":[{"id":"%s-%d","title":"fixture","score":0.9}]}`, generation, requests.Add(1))
		}))
		server.Config.ConnState = func(_ net.Conn, state http.ConnState) {
			if state == http.StateNew {
				connections.Add(1)
			}
		}
		server.Start()
		t.Cleanup(server.Close)
		port := server.Listener.Addr().(*net.TCPAddr).Port
		peers := filepath.Join(os.Getenv("VROOLI_HOME"), "peers")
		require.NoError(t, os.MkdirAll(peers, 0700))
		payload := fmt.Sprintf(`{"schema_version":1,"scenario":%q,"owner_pid":%d,"ports":{"api":%d}}`, provider, os.Getpid(), port)
		require.NoError(t, os.WriteFile(filepath.Join(peers, provider+".json"), []byte(payload), 0600))
		if generation == "restarted" {
			require.NoError(t, cliutil.InvalidateScenarioPortCache(ctx, provider, "API_PORT"))
		}
		for i := 1; i <= 2; i++ {
			group := router.runProvider(ctx, descriptor, "same", 1, true, "", false)
			require.Len(t, group.GetHits(), 1, "%v", group.GetDegradations())
			require.Equal(t, fmt.Sprintf("%s-%d", generation, i), group.GetHits()[0].GetId())
		}
		require.EqualValues(t, 1, connections.Load())
	}
	hits, misses := counters.Snapshot()
	require.EqualValues(t, 3, hits)
	require.EqualValues(t, 3, misses)
}
