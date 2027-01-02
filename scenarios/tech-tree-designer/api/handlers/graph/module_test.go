package graph

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"

	graphdomain "tech-tree-designer/internal/graph"

	graphv1 "github.com/vrooli/vrooli/packages/proto/gen/go/tech-tree-designer/v1/graph"
	graphconnect "github.com/vrooli/vrooli/packages/proto/gen/go/tech-tree-designer/v1/graph/graph_v1connect"
)

type fakeSource struct{}

func (fakeSource) Graph(context.Context, graphdomain.SourceRequest) (*graphv1.TechTreeGraph, error) {
	return &graphv1.TechTreeGraph{
		Nodes: []*graphv1.TechNode{{Scenario: "api"}, {Scenario: "ui"}},
		Edges: []*graphv1.TechEdge{{FromScenario: "ui", ToScenario: "api"}},
	}, nil
}

func TestModuleRegistersGraphConnectHandler(t *testing.T) {
	mod := Module(graphdomain.NewService(fakeSource{}))
	require.Equal(t, "graph", mod.Name)
	require.Len(t, mod.Endpoints, 6)

	router := http.NewServeMux()
	path, handler := graphconnect.NewGraphServiceHandler(NewHandler(graphdomain.NewService(fakeSource{})))
	router.Handle(path, handler)

	client := graphconnect.NewGraphServiceClient(&http.Client{
		Transport: localRoundTripper{handler: router},
		Timeout:   5 * time.Second,
	}, "http://tech-tree-designer.test")
	resp, err := client.DescribeTechTree(context.Background(), connect.NewRequest(&graphv1.DescribeTechTreeRequest{}))

	require.NoError(t, err)
	require.Len(t, resp.Msg.GetGraph().GetNodes(), 2)
	require.Len(t, resp.Msg.GetGraph().GetEdges(), 1)
	inventory, err := client.ListSystems(context.Background(), connect.NewRequest(&graphv1.ListSystemsRequest{}))
	require.NoError(t, err)
	var found bool
	for _, item := range inventory.Msg.Systems {
		if item.Id == "ui" {
			found = true
			require.True(t, item.Scanned)
			require.Contains(t, item.Imports, "api")
		}
	}
	require.True(t, found)
	require.NotEmpty(t, inventory.Msg.Revision)
}

type localRoundTripper struct {
	handler http.Handler
}

func (rt localRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	rec := httptest.NewRecorder()
	rt.handler.ServeHTTP(rec, req)
	return rec.Result(), nil
}

func TestPortalLinksUseOneBrowserResolutionAndOnlyKnownWebApps(t *testing.T) {
	items := []*graphv1.SystemItem{
		{Id: "portal", Kind: "scenario", HasUi: true},
		{Id: "agent-manager", Kind: "scenario", HasUi: true},
		{Id: "cli", Kind: "scenario"},
		{Id: "orphan", Kind: "scenario", HasUi: true, Missing: true},
		{Id: "resource:agent-manager", Kind: "resource"},
	}
	r := &graphv1.ListSystemsResponse{Systems: items}
	calls := 0
	attachPortalURLs(t.Context(), r, func(_ context.Context, id string) (string, error) {
		calls++
		require.Equal(t, "portal", id)
		return "https://portal.example.org/", nil
	})
	require.Equal(t, 1, calls)
	require.Equal(t, "https://portal.example.org/", items[0].Url)
	require.Equal(t, "https://portal.example.org/apps/agent-manager", items[1].Url)
	for _, item := range items[2:] {
		require.Empty(t, item.Url)
	}
}
