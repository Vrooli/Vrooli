package surfaces

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/api-core/identity"
	cliv1 "github.com/vrooli/vrooli/packages/proto/gen/go/cli/v1"
	wire "github.com/vrooli/vrooli/packages/proto/gen/go/portal/v1/surfaces"
	rpc "github.com/vrooli/vrooli/packages/proto/gen/go/portal/v1/surfaces/surfacesv1connect"
	domain "portal/internal/surfaces"
)

type lifecycleVerifier struct{ principal identity.Principal }

func (v lifecycleVerifier) Verify(context.Context, string) (identity.Principal, error) {
	return v.principal, nil
}

func TestApplicationLifecycleRequiresVerifiedScopedOperator(t *testing.T) {
	calls := 0
	catalog := &domain.Applications{ListScenarios: func(context.Context) (*cliv1.ScenarioListResponse, error) {
		return &cliv1.ScenarioListResponse{Success: true, Scenarios: []*cliv1.Scenario{{Name: "example", Status: "running"}}}, nil
	}, RunLifecycle: func(context.Context, string, string) error { calls++; return nil }}
	principal := identity.Principal{Kind: identity.ActorHuman, Subject: "owner", Verified: true, Scopes: []string{"vrooli:write"}, ExpiresAt: time.Now().Add(time.Hour)}
	h := &applicationLifecycleHandler{catalog: catalog, verifier: lifecycleVerifier{principal}}
	request := func(token string) *connect.Request[wire.ApplicationLifecycleRequest] {
		r := connect.NewRequest(&wire.ApplicationLifecycleRequest{Scenario: "example", Action: wire.ApplicationLifecycleAction_APPLICATION_LIFECYCLE_ACTION_STOP})
		if token != "" {
			r.Header().Set("Authorization", "Bearer "+token)
		}
		return r
	}
	_, err := h.Act(context.Background(), request(""))
	require.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err))
	principal.Scopes = []string{"vrooli:read"}
	h.verifier = lifecycleVerifier{principal}
	_, err = h.Act(context.Background(), request("token"))
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
	principal.Kind = identity.ActorAgent
	principal.Scopes = []string{"vrooli:write"}
	h.verifier = lifecycleVerifier{principal}
	_, err = h.Act(context.Background(), request("token"))
	require.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err))
	require.Zero(t, calls)
	principal.Kind = identity.ActorHuman
	h.verifier = lifecycleVerifier{principal}
	response, err := h.Act(context.Background(), request("token"))
	require.NoError(t, err)
	require.Equal(t, "unverified", response.Msg.Outcome)
	require.Equal(t, 1, calls)
}

func TestApplicationArtworkEndpointAndMetadata(t *testing.T) {
	root := t.TempDir()
	public := filepath.Join(root, "web-console", "ui", "public", "public")
	require.NoError(t, os.MkdirAll(public, 0700))
	var imageData bytes.Buffer
	require.NoError(t, png.Encode(&imageData, image.NewRGBA(image.Rect(0, 0, 192, 192))))
	require.NoError(t, os.WriteFile(filepath.Join(public, "icon-192.png"), imageData.Bytes(), 0600))
	catalog := &domain.Applications{Branding: &domain.ApplicationBranding{ScenarioRoot: func(name string) (string, error) { return filepath.Join(root, name), nil }}}
	router := mux.NewRouter()
	ApplicationsModule(catalog).Mount(router)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/applications/web-console/icon", nil)
	res := httptest.NewRecorder()
	router.ServeHTTP(res, req)
	require.Equal(t, http.StatusOK, res.Code)
	require.Equal(t, "image/png", res.Header().Get("Content-Type"))
	require.Equal(t, imageData.Bytes(), res.Body.Bytes())
	require.Equal(t, "nosniff", res.Header().Get("X-Content-Type-Options"))
	cached := httptest.NewRequest(http.MethodGet, req.URL.String(), nil)
	cached.Header.Set("If-None-Match", res.Header().Get("ETag"))
	cachedRes := httptest.NewRecorder()
	router.ServeHTTP(cachedRes, cached)
	require.Equal(t, http.StatusNotModified, cachedRes.Code)
	require.Empty(t, cachedRes.Body.Bytes())
	missing := httptest.NewRecorder()
	router.ServeHTTP(missing, httptest.NewRequest(http.MethodGet, "/api/v1/applications/missing/icon", nil))
	require.Equal(t, http.StatusNotFound, missing.Code)
	app := applicationProto(domain.Application{Scenario: "web-console", Label: "Aquila", State: wire.ApplicationState_APPLICATION_STATE_TROUBLE, IconPath: "/api/v1/applications/web-console/icon"})
	require.Equal(t, "Aquila", app.Label)
	require.Equal(t, "running", app.RuntimeState)
	require.Equal(t, "web-console", app.Scenario)
	require.Equal(t, "unverified", app.TvQualification)
	require.NotEmpty(t, app.IconPath)
	_, _, err := catalog.Branding.Icon(context.Background(), "../web-console")
	require.Error(t, err)
}

func TestResolveApplicationReportsSelectedInstance(t *testing.T) {
	ports := map[string]int{"notes": 22001, "notes@live": 22000, "notes@shadow": 22001}
	h := applicationHandler{catalog: &domain.Applications{ListScenarios: func(context.Context) (*cliv1.ScenarioListResponse, error) {
		return &cliv1.ScenarioListResponse{Success: true, Scenarios: []*cliv1.Scenario{{Name: "notes", Status: "running"}}}, nil
	}, ResolvePort: func(_ context.Context, name, key string) (int, error) {
		require.Equal(t, "UI_PORT", key)
		return ports[name], nil
	}}}
	resolve := func(host, variant string, gateway bool) (*connect.Response[wire.ResolveApplicationResponse], error) {
		return h.ResolveApplication(discovery.ContextWithExternalHost(context.Background(), host), connect.NewRequest(&wire.ResolveApplicationRequest{Scenario: "notes", InstanceVariant: variant, UseGateway: gateway}))
	}
	for _, tc := range []struct {
		host, requested, selected, url string
		gateway, shadow                bool
	}{
		{"localhost", "live", "live", "http://localhost:22000", false, true},
		{"localhost", "auto", "shadow", "http://localhost:22001", false, true},
		{"192.168.1.2", "shadow", "shadow", "http://192.168.1.2:22001", false, true},
		{"portal.example.test", "live", "live", "https://notes.example.test", false, false},
		{"localhost", "live", "live", "/apps/notes/proxy/", true, false},
	} {
		response, err := resolve(tc.host, tc.requested, tc.gateway)
		require.NoError(t, err)
		require.Equal(t, tc.selected, response.Msg.InstanceVariant)
		require.Equal(t, tc.url, response.Msg.Url)
		require.Equal(t, tc.shadow, response.Msg.ShadowAvailable)
	}
	_, err := resolve("portal.example.test", "shadow", false)
	require.Error(t, err)
	_, err = resolve("localhost", "shadow", true)
	require.Error(t, err)
	_, err = resolve("localhost", "bogus", false)
	require.Error(t, err)
	delete(ports, "notes@shadow")
	_, err = resolve("localhost", "shadow", false)
	require.Error(t, err)
}

// The platform's rule shows Portal, so it wakes apps; nothing else.
func TestOpeningNeedsNoSignInButStoppingDoes(t *testing.T) {
	var ran []string
	catalog := &domain.Applications{ListScenarios: func(context.Context) (*cliv1.ScenarioListResponse, error) {
		return &cliv1.ScenarioListResponse{Success: true, Scenarios: []*cliv1.Scenario{{Name: "example", Status: "running"}}}, nil
	}, RunLifecycle: func(_ context.Context, name, action string) error { ran = append(ran, action); return nil }}
	_, lifecycle := rpc.NewApplicationLifecycleServiceHandler(&applicationLifecycleHandler{catalog: catalog})
	server := httptest.NewServer(platformAccess(authn.Config{}, lifecycle))
	defer server.Close()
	client := rpc.NewApplicationLifecycleServiceClient(server.Client(), server.URL)
	act := func(action wire.ApplicationLifecycleAction, token string) error {
		request := connect.NewRequest(&wire.ApplicationLifecycleRequest{Scenario: "example", Action: action})
		if token != "" {
			request.Header().Set("Authorization", "Bearer "+token)
		}
		_, err := client.Act(context.Background(), request)
		return err
	}

	require.NoError(t, act(wire.ApplicationLifecycleAction_APPLICATION_LIFECYCLE_ACTION_START, ""))
	for _, action := range []wire.ApplicationLifecycleAction{wire.ApplicationLifecycleAction_APPLICATION_LIFECYCLE_ACTION_STOP, wire.ApplicationLifecycleAction_APPLICATION_LIFECYCLE_ACTION_RESTART} {
		for _, token := range []string{"", "unchecked"} {
			require.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(act(action, token)))
		}
	}
	require.Equal(t, []string{"start"}, ran)
}
