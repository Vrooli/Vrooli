package routes

import (
	"connectrpc.com/connect"
	"context"
	"github.com/stretchr/testify/require"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/tunnel-manager/v1/routes"
	rpc "github.com/vrooli/vrooli/packages/proto/gen/go/tunnel-manager/v1/routes/routes_v1connect"
	"testing"
	"tunnel-manager/cli/internal/manifesttest"
)

type catalogClient struct {
	rpc.RoutesServiceClient
	created  *v1.CreateRouteRequest
	discover bool
}

func (c *catalogClient) ListRoutes(_ context.Context, request *connect.Request[v1.ListRoutesRequest]) (*connect.Response[v1.ListRoutesResponse], error) {
	c.discover = request.Msg.IncludeAvailableApps
	return connect.NewResponse(&v1.ListRoutesResponse{Routes: []*v1.Route{{Scenario: "saved"}}, AvailableApps: []*v1.AvailableApp{{Scenario: "notes", Name: "Notes"}}}), nil
}
func (c *catalogClient) CreateRoute(_ context.Context, req *connect.Request[v1.CreateRouteRequest]) (*connect.Response[v1.CreateRouteResponse], error) {
	c.created = req.Msg
	return connect.NewResponse(&v1.CreateRouteResponse{Route: &v1.Route{}}), nil
}
func TestDiscoverAndSaveRangedApp(t *testing.T) {
	client := &catalogClient{}
	h := handlers{client: client}
	ctx := manifesttest.Invocation(t, GroupName, "list", "--available-apps")
	resp, err := h.listCall(ctx)
	require.NoError(t, err)
	require.Empty(t, resp.Routes)
	require.Len(t, resp.AvailableApps, 1)
	require.True(t, client.discover)
	require.Contains(t, h.listReport(ctx, resp).Results[0], "assigned on exposure")
	routes, err := h.listCall(manifesttest.Invocation(t, GroupName, "list"))
	require.NoError(t, err)
	require.Empty(t, routes.AvailableApps)
	require.False(t, client.discover)
	require.Len(t, routes.Routes, 1)
	_, err = h.createCall(manifesttest.Invocation(t, GroupName, "create", "--scenario", "notes", "--subdomain", "notes", "--disabled"))
	require.NoError(t, err)
	require.NotNil(t, client.created.Enabled)
	require.False(t, *client.created.Enabled)
	require.Zero(t, client.created.LocalPort)
}
