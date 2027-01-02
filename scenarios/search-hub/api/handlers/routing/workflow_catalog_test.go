package routing_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	aisearch "github.com/vrooli/ai-go/search"
	registryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/search-hub/v1/registry"
	routingv1 "github.com/vrooli/vrooli/packages/proto/gen/go/search-hub/v1/routing"
	"google.golang.org/protobuf/encoding/protojson"

	"search-hub/internal/routing"
)

func workflowTestLeaf(t *testing.T) *registryv1.ProviderDescriptor {
	t.Helper()
	file, err := aisearch.LoadSearchFile("../../../../workflow-health/.vrooli/search.json")
	require.NoError(t, err)
	for _, descriptor := range file.Providers {
		if descriptor.Type != "workflow.test" {
			continue
		}
		p := apiTestProvider(descriptor.ProviderID, descriptor.ProviderGroup, descriptor.Description, descriptor.ProviderGroup)
		p.Type = descriptor.Type
		require.NoError(t, protojson.Unmarshal(descriptor.Endpoint, p.Endpoint))
		require.NoError(t, protojson.Unmarshal(descriptor.ResultMapping, p.ResultMapping))
		return p
	}
	t.Fatal("missing workflow test catalog")
	return nil
}

func TestWorkflowCatalogScopeThroughConnect(t *testing.T) {
	p := workflowTestLeaf(t)
	requests := make(chan string, 10)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var q struct {
			Scenario string
			Types    []string
		}
		if json.NewDecoder(r.Body).Decode(&q) != nil || len(q.Types) != 1 || q.Types[0] != "workflow.test" {
			http.Error(w, "wrong request", 400)
			return
		}
		requests <- q.Scenario
		_ = json.NewEncoder(w).Encode(map[string]any{"results": []any{map[string]any{"id": q.Scenario + ":case", "title": "Case", "score": 1}}})
	}))
	defer server.Close()
	client := newClient(t, routing.NewRouter(routing.Deps{Lister: apiTestLister{providers: []*registryv1.ProviderDescriptor{p}}, Resolver: apiTestResolver{urls: map[string]string{p.ProviderGroup: server.URL}}, Doer: server.Client()}))
	for _, scope := range []string{"path:test-genie", "scenario:../other", "path:other", "path:other", "path:other", "scenario:test-genie", ""} {
		resp, err := client.Query(t.Context(), connect.NewRequest(&routingv1.QueryRequest{Query: "remediation evidence journey", Types: []string{p.Type}, Scope: scope, Limit: 5}))
		require.NoError(t, err)
		require.Len(t, resp.Msg.Groups, 1)
		group := resp.Msg.Groups[0]
		if scope != "" && scope != "scenario:test-genie" {
			require.True(t, group.Degraded)
			require.Empty(t, group.Hits)
			require.Empty(t, requests)
			continue
		}
		want := "test-genie"
		if scope == "" {
			want = "workflow-health"
		}
		require.False(t, group.Degraded, group.Note)
		require.Len(t, requests, 1)
		require.Equal(t, want, <-requests)
		require.Len(t, group.Hits, 1)
		require.Equal(t, want+":case", group.Hits[0].Id)
	}
}
