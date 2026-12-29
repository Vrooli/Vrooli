package routes_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
	"tunnel-manager/internal/scenarioroot"

	"tunnel-manager/handlers/routes"
	"tunnel-manager/internal/authz"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/connectx"
	connectxtest "github.com/vrooli/api-core/connectxtest"
	"google.golang.org/protobuf/types/known/timestamppb"

	routesv1 "github.com/vrooli/vrooli/packages/proto/gen/go/tunnel-manager/v1/routes"
	routesconnect "github.com/vrooli/vrooli/packages/proto/gen/go/tunnel-manager/v1/routes/routes_v1connect"

	internalroutes "tunnel-manager/internal/routes"
)

// fakeService implements internalroutes.Service for handler tests.
type fakeService struct {
	updateIn    internalroutes.UpdateInput
	listOut     []internalroutes.Route
	getOut      internalroutes.Route
	getErr      error
	createOut   internalroutes.Route
	createErr   error
	createIn    internalroutes.CreateInput
	createCalls int
	deletedOut  bool
	deleteCalls int
}

func (f *fakeService) Create(_ context.Context, in internalroutes.CreateInput) (internalroutes.Route, error) {
	f.createCalls++
	f.createIn = in
	return f.createOut, f.createErr
}

func (f *fakeService) Get(_ context.Context, _ string) (internalroutes.Route, error) {
	return f.getOut, f.getErr
}

func (f *fakeService) GetBySubdomain(_ context.Context, _ string) (internalroutes.Route, error) {
	return f.getOut, f.getErr
}

func (f *fakeService) List(_ context.Context, _ internalroutes.Tier) ([]internalroutes.Route, error) {
	return f.listOut, nil
}

func (f *fakeService) Update(_ context.Context, _ string, in internalroutes.UpdateInput) (internalroutes.Route, error) {
	f.updateIn = in
	return f.getOut, f.getErr
}

func (f *fakeService) Delete(_ context.Context, _ string) (bool, error) {
	f.deleteCalls++
	return f.deletedOut, nil
}

func newClient(t *testing.T, svc internalroutes.Service) routesconnect.RoutesServiceClient {
	t.Helper()
	return newClientWithAuthorizer(t, svc, nil)
}

func newClientWithAuthorizer(t *testing.T, svc internalroutes.Service, authorizer authz.Authorizer) routesconnect.RoutesServiceClient {
	t.Helper()
	logger, _ := connectxtest.NewLogger(t)
	path, handler := routesconnect.NewRoutesServiceHandler(routes.NewConnectHandler(routes.Deps{
		Service:    svc,
		Logger:     logger,
		Authorizer: authorizer,
	}))
	server := connectxtest.StartTestServer(t, connectx.ServiceMount{Path: path, Handler: handler})
	return routesconnect.NewRoutesServiceClient(server.Client(), server.URL)
}

func TestHandlerListDerivesPublicURL(t *testing.T) {
	now := time.Date(2026, 5, 4, 12, 0, 0, 0, time.UTC)
	client := newClient(t, &fakeService{listOut: []internalroutes.Route{
		{ID: "a", Subdomain: "agent-manager", Scenario: "agent-manager", Domain: "example.invalid", LocalPort: 21100, Tier: internalroutes.TierCore, Enabled: true, CreatedAt: now, UpdatedAt: now},
	}})

	resp, err := client.ListRoutes(context.Background(), connect.NewRequest(&routesv1.ListRoutesRequest{}))
	require.NoError(t, err)
	require.Len(t, resp.Msg.Routes, 1)
	require.Equal(t, "https://agent-manager.example.invalid", resp.Msg.Routes[0].PublicUrl)
	require.Equal(t, routesv1.Tier_TIER_CORE, resp.Msg.Routes[0].Tier)
}

func TestHandlerCreateMapsInput(t *testing.T) {
	now := time.Date(2026, 5, 4, 12, 0, 0, 0, time.UTC)
	fake := &fakeService{createOut: internalroutes.Route{ID: "new", Subdomain: "web-console", Scenario: "web-console", Domain: "example.invalid", LocalPort: 3000, Tier: internalroutes.TierLeased, Enabled: true, CreatedAt: now, UpdatedAt: now}}
	client := newClient(t, fake)

	resp, err := client.CreateRoute(context.Background(), connect.NewRequest(&routesv1.CreateRouteRequest{
		Subdomain: "web-console", Scenario: "web-console", LocalPort: 3000, Tier: routesv1.Tier_TIER_LEASED,
	}))
	require.NoError(t, err)
	require.Equal(t, "new", resp.Msg.Route.Id)
	require.Equal(t, "web-console", fake.createIn.Subdomain)
	require.Equal(t, internalroutes.TierLeased, fake.createIn.Tier)
	require.Equal(t, 3000, fake.createIn.LocalPort)
}

func TestHandlerCreateInvalidArgument(t *testing.T) {
	client := newClient(t, &fakeService{createErr: internalroutes.ErrInvalidRoute{Field: "subdomain", Reason: "required"}})
	_, err := client.CreateRoute(context.Background(), connect.NewRequest(&routesv1.CreateRouteRequest{}))
	require.Error(t, err)
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
}

func TestHandlerCreateConflict(t *testing.T) {
	client := newClient(t, &fakeService{createErr: internalroutes.ErrRouteConflict{Subdomain: "dup"}})
	_, err := client.CreateRoute(context.Background(), connect.NewRequest(&routesv1.CreateRouteRequest{Subdomain: "dup", Scenario: "s", LocalPort: 1}))
	require.Error(t, err)
	require.Equal(t, connect.CodeAlreadyExists, connect.CodeOf(err))
}

func TestHandlerCreateRequiresOperatorTokenWhenEnforced(t *testing.T) {
	fake := &fakeService{}
	client := newClientWithAuthorizer(t, fake, authz.StaticTokenAuthorizer{Enforced: true, Token: "secret"})

	_, err := client.CreateRoute(context.Background(), connect.NewRequest(&routesv1.CreateRouteRequest{
		Subdomain: "web-console", Scenario: "web-console", LocalPort: 3000,
	}))
	require.Error(t, err)
	require.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err))
	require.Zero(t, fake.createCalls, "denied create must not reach the service")
}

func TestHandlerDeleteAcceptsOperatorBearer(t *testing.T) {
	fake := &fakeService{deletedOut: true}
	client := newClientWithAuthorizer(t, fake, authz.StaticTokenAuthorizer{Enforced: true, Token: "secret"})
	req := connect.NewRequest(&routesv1.DeleteRouteRequest{Id: "x"})
	req.Header().Set("Authorization", "Bearer secret")

	resp, err := client.DeleteRoute(context.Background(), req)
	require.NoError(t, err)
	require.True(t, resp.Msg.Deleted)
	require.Equal(t, 1, fake.deleteCalls)
}

func TestHandlerGetNotFound(t *testing.T) {
	client := newClient(t, &fakeService{getErr: internalroutes.ErrRouteNotFound{ID: "ghost"}})
	_, err := client.GetRoute(context.Background(), connect.NewRequest(&routesv1.GetRouteRequest{Id: "ghost"}))
	require.Error(t, err)
	require.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
}

func TestHandlerDelete(t *testing.T) {
	client := newClient(t, &fakeService{deletedOut: true})
	resp, err := client.DeleteRoute(context.Background(), connect.NewRequest(&routesv1.DeleteRouteRequest{Id: "x"}))
	require.NoError(t, err)
	require.True(t, resp.Msg.Deleted)
}

func TestListRoutesDiscoversInstalledUIsWithoutStartingThem(t *testing.T) {
	root := t.TempDir()
	t.Setenv("VROOLI_SCENARIOS_ROOT", root)
	for slug, manifest := range map[string]string{
		"fixed":    `{"service":{"displayName":"Fixed App","category":"research"},"ports":{"ui":{"port":21042}}}`,
		"ranged":   `{"ports":{"ui":{"range":"20000-24999"}}}`,
		"api-only": `{"ports":{"api":{"port":18000}}}`,
		"invalid":  `{"ports":{"ui":{"port":65536}}}`,
		"broken":   `{`,
	} {
		dir := filepath.Join(root, slug, ".vrooli")
		require.NoError(t, os.MkdirAll(dir, 0755))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "service.json"), []byte(manifest), 0600))
	}
	handler := routes.NewConnectHandler(routes.Deps{Service: &fakeService{listOut: []internalroutes.Route{{Scenario: "fixed"}}}, Catalog: scenarioroot.New()})
	list := func(discover bool) *routesv1.ListRoutesResponse {
		resp, err := handler.ListRoutes(t.Context(), connect.NewRequest(&routesv1.ListRoutesRequest{IncludeAvailableApps: discover}))
		require.NoError(t, err)
		require.Len(t, resp.Msg.Routes, 1)
		return resp.Msg
	}
	require.Empty(t, list(false).AvailableApps)
	apps := list(true).AvailableApps
	require.Len(t, apps, 2)
	require.Equal(t, "fixed", apps[0].Scenario)
	require.Equal(t, "Fixed App", apps[0].Name)
	require.Equal(t, "research", apps[0].Category)
	require.EqualValues(t, 21042, apps[0].LocalPort)
	require.Equal(t, "ranged", apps[1].Name)
	require.Zero(t, apps[1].LocalPort)
	require.NoError(t, os.RemoveAll(root))
	require.Empty(t, list(true).AvailableApps)
}

func TestLocalWebAppMustBeSavedDisabled(t *testing.T) {
	svc := new(fakeService)
	client := newClient(t, svc)
	_, err := client.CreateRoute(context.Background(), connect.NewRequest(&routesv1.CreateRouteRequest{Source: routesv1.RouteSource_ROUTE_SOURCE_EXTERNAL, ServiceTarget: "http://127.0.0.1:3000"}))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	require.Zero(t, svc.createCalls)
}

func TestUpdatePortPreservesReviewPrecondition(t *testing.T) {
	fake := &fakeService{}
	client := newClient(t, fake)
	reviewed := time.Unix(1700000000, 123456789).UTC()
	_, err := client.UpdateRoute(t.Context(), connect.NewRequest(&routesv1.UpdateRouteRequest{Id: "phone", LocalPort: 21233, ExpectedUpdatedAt: timestamppb.New(reviewed)}))
	require.NoError(t, err)
	require.Equal(t, &reviewed, fake.updateIn.ExpectedUpdatedAt)
	require.Nil(t, fake.updateIn.Enabled)
	require.Equal(t, 21233, fake.updateIn.LocalPort)
	_, err = client.UpdateRoute(t.Context(), connect.NewRequest(&routesv1.UpdateRouteRequest{Id: "phone", LocalPort: 21234, ExpectedUpdatedAt: &timestamppb.Timestamp{Nanos: -1}}))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	require.Equal(t, 21233, fake.updateIn.LocalPort)
}
