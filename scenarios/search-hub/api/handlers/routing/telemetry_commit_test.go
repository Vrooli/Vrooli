package routing_test

import (
	"bytes"
	"log"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	db "github.com/vrooli/api-core/databasetest"
	"github.com/vrooli/api-core/scheduletest"
	registryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/search-hub/v1/registry"
	routingv1 "github.com/vrooli/vrooli/packages/proto/gen/go/search-hub/v1/routing"

	bridge "search-hub/handlers/metrics"
	"search-hub/internal/metrics"
	"search-hub/internal/routing"
)

// TestLocalTimingReportsCommittedAndDroppedObservations [REQ:REQ-P1-003]
func TestLocalTimingReportsCommittedAndDroppedObservations(t *testing.T) {
	ctx := t.Context()
	database := db.NewSQLite(t)
	_, err := database.ExecContext(ctx, metrics.Schema())
	require.NoError(t, err)
	var logs bytes.Buffer
	sink := bridge.NewTelemetryBridge(metrics.NewSQLiteStore(database, scheduletest.New(time.Now())), log.New(&logs, "", 0))
	p := apiTestProvider("example.commands", "example", "Run tests", "example")
	client := newClient(t, routing.NewRouter(routing.Deps{
		Lister:   apiTestLister{providers: []*registryv1.ProviderDescriptor{p}},
		Resolver: apiTestResolver{}, Doer: &apiTestDoer{}, Recorder: sink,
	}))
	call := func(want string) *routingv1.QueryResponse {
		t.Helper()
		req := connect.NewRequest(&routingv1.QueryRequest{Query: "private-term", Group: "example"})
		req.Header().Set("Search-Hub-Timing", "1")
		res, err := client.Query(ctx, req)
		require.NoError(t, err)
		require.Equal(t, want, res.Header().Get("Search-Hub-Telemetry"))
		return res.Msg
	}
	first := call("recorded")
	_, err = database.ExecContext(ctx, `CREATE TRIGGER fail_provider BEFORE INSERT ON query_telemetry_provider
 BEGIN SELECT RAISE(ABORT,'private-storage-error'); END`)
	require.NoError(t, err)
	second := call("dropped")
	require.NotEmpty(t, first.GetCorporaSearched())
	require.Equal(t, first.GetCorporaSearched(), second.GetCorporaSearched())
	require.Equal(t, first.GetDegraded(), second.GetDegraded())
	require.NotContains(t, logs.String(), "private")
	var queries, providers int
	require.NoError(t, database.QueryRowContext(ctx, "SELECT (SELECT count(*) FROM query_telemetry),(SELECT count(*) FROM query_telemetry_provider)").Scan(&queries, &providers))
	require.Equal(t, 1, queries)
	require.Equal(t, 1, providers)
}
