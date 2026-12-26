package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"audio-tools/internal/modules"
	"audio-tools/testsupport/testutil/mocks"

	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
)

// TestCompose_MountsEveryDeclaredEndpoint is the composition drift gate.
// modules.AllEndpoints() is the static endpoint inventory used by docs and
// gateway registration; Compose is the only runtime mount point. A module that
// stops mounting a procedure, or an endpoint descriptor that is added without
// a module, fails here instead of surfacing as a 404 in production.
func TestCompose_MountsEveryDeclaredEndpoint(t *testing.T) {
	srv := Compose(CompositionDeps{
		Logger: &mocks.FakeLogger{},
		Env:    Env{TestIsolationActive: func() bool { return false }},
	})
	require.NotNil(t, srv)
	require.NotNil(t, srv.router)

	mounted := routeTemplates(t, srv)
	require.NotEmpty(t, mounted, "compose registered no routes")

	for _, endpoint := range modules.AllEndpoints() {
		require.Truef(t, routeServes(mounted, endpoint.Path),
			"endpoint %s %s is declared in modules.AllEndpoints but no module mounts it (mounted: %v)",
			endpoint.Method, endpoint.Path, mounted)
	}
}

func TestCompose_ResolveModelUsesSingleCatalog(t *testing.T) {
	srv := Compose(CompositionDeps{
		Logger: &mocks.FakeLogger{},
		Env:    Env{TestIsolationActive: func() bool { return false }},
	})

	modelResp := serveConnect(t, srv, "/vrooli.audio_tools.v1.models.ModelRegistryService/ResolveModel", `{"capability":"tts"}`)
	require.Equal(t, http.StatusOK, modelResp.Code, modelResp.Body.String())
	require.Contains(t, modelResp.Body.String(), "kokoro-82m-v1.0")
}

func TestCompose_RetiredLabMeasuresFailClosed(t *testing.T) {
	srv := Compose(CompositionDeps{
		Logger: &mocks.FakeLogger{},
		Env:    Env{TestIsolationActive: func() bool { return false }},
	})
	measureResp := serveConnect(t, srv, "/vrooli.audio_tools.v1.measures.MeasuresService/CountExperiments", `{}`)
	require.Equal(t, http.StatusBadRequest, measureResp.Code, measureResp.Body.String())
	require.Contains(t, measureResp.Body.String(), "lab measures retired")
}

func TestCompose_MountsNoDuplexRoute(t *testing.T) {
	srv := Compose(CompositionDeps{
		Logger: &mocks.FakeLogger{},
		Env:    Env{TestIsolationActive: func() bool { return false }},
	})
	for _, path := range routeTemplates(t, srv) {
		require.NotContains(t, path, "duplex", "unwired duplex route must be deleted")
	}
}

func serveConnect(t *testing.T, srv *Server, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Connect-Protocol-Version", "1")
	resp := httptest.NewRecorder()
	srv.router.ServeHTTP(resp, req)
	return resp
}

func routeTemplates(t *testing.T, srv *Server) []string {
	t.Helper()
	mounted := make([]string, 0, 32)
	err := srv.router.Walk(func(route *mux.Route, _ *mux.Router, _ []*mux.Route) error {
		template, err := route.GetPathTemplate()
		if err == nil {
			mounted = append(mounted, template)
		}
		return nil
	})
	require.NoError(t, err)
	return mounted
}

// routeServes reports whether a mounted route template serves path. Connect
// mounts use PathPrefix (one procedure per method under the service prefix),
// while simple probes are exact routes.
func routeServes(templates []string, path string) bool {
	for _, template := range templates {
		if template == path {
			return true
		}
		if strings.HasSuffix(template, "/") && strings.HasPrefix(path, template) {
			return true
		}
	}
	return false
}
