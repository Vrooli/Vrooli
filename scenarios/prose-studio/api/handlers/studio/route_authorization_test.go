package studio

import (
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/schedule"
	_ "modernc.org/sqlite"
	"prose-studio/internal/prose"
	"prose-studio/internal/server"
)

type routeAuditGateway struct{ calls atomic.Int32 }

func (g *routeAuditGateway) Generate(_ context.Context, req prose.GatewayRequest) ([]prose.GatewayCandidate, error) {
	g.calls.Add(1)
	return []prose.GatewayCandidate{{
		Text:     `{"findings":[]}`,
		Provider: "fixture", Model: "fixture-model",
	}}, nil
}

func routeTestServer(t *testing.T, gateway prose.Gateway) http.Handler {
	t.Helper()
	t.Setenv("PATH", t.TempDir())
	t.Setenv("MODEL_FORGE_ROOT", t.TempDir())
	t.Setenv("MODEL_FORGE_DATA_ROOT", t.TempDir())
	db, err := sql.Open("sqlite", ":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	require.NoError(t, prose.EnsureSchema(db))
	studio := prose.NewStudio(prose.NewWithGateway(db, gateway))
	srv := server.New(server.Deps{Clock: schedule.System(), Logger: log.New(io.Discard, "", 0)}, Module(studio))
	return srv.Handler()
}

func routeRequest(method, path, body, token string) *http.Request {
	r := httptest.NewRequest(method, "http://localhost"+path, strings.NewReader(body))
	r.RemoteAddr = "127.0.0.1:43210"
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Sec-Fetch-Site", "same-origin")
	if token != "" {
		r.Header.Set("X-Agent-Identity-Token", token)
	}
	return r
}

func TestManuscriptAuditRouteAuthorization(t *testing.T) {
	gateway := &routeAuditGateway{}
	handler := routeTestServer(t, gateway)
	plan := `{"title":"Synthetic Clock","situation":"novel-chapter","audience":"Readers","purpose":"Test","continuity":"The clock struck noon.","chapters":[{"title":"Second","brief":"Mira checks the clock.","carry":"Night falls.","minWords":1,"maxWords":500,"anchors":["clock"]}]}`
	manuscript := "# Synthetic Clock\n\n## Second\n\nThe clock was cold.\n"
	body, err := json.Marshal(map[string]any{"plan": plan, "manuscript": manuscript, "chapter": 1})
	require.NoError(t, err)

	owner := httptest.NewRecorder()
	handler.ServeHTTP(owner, routeRequest("POST", "/api/v1/studio/manuscript/audit", string(body), ""))
	require.Equal(t, http.StatusOK, owner.Code, owner.Body.String())
	require.Positive(t, gateway.calls.Load())

	wrongMethod := httptest.NewRecorder()
	handler.ServeHTTP(wrongMethod, routeRequest("GET", "/api/v1/studio/manuscript/audit", "", ""))
	require.Equal(t, http.StatusMethodNotAllowed, wrongMethod.Code)

	agent := httptest.NewRecorder()
	handler.ServeHTTP(agent, routeRequest("POST", "/api/v1/studio/manuscript/audit", string(body), "fixture-agent"))
	require.Equal(t, http.StatusForbidden, agent.Code, agent.Body.String())
	require.Contains(t, agent.Body.String(), `"code":"permission_denied"`)
	require.Equal(t, int32(1), gateway.calls.Load(), "denied agent must not reach the local gateway")
}

func TestResumeRoutesAuthorization(t *testing.T) {
	handler := routeTestServer(t, &routeAuditGateway{})
	for _, method := range []string{"GET", "POST"} {
		t.Run(method, func(t *testing.T) {
			owner := httptest.NewRecorder()
			handler.ServeHTTP(owner, routeRequest(method, "/api/v1/models/jobs/job-1/resume", "", ""))
			require.Equal(t, http.StatusNotFound, owner.Code, owner.Body.String())

			agent := httptest.NewRecorder()
			handler.ServeHTTP(agent, routeRequest(method, "/api/v1/models/jobs/job-1/resume", "", "fixture-agent"))
			require.Equal(t, http.StatusForbidden, agent.Code, agent.Body.String())
			require.Contains(t, agent.Body.String(), "Open Training on this computer or sign in as the installation owner.")
		})
	}
	wrongMethod := httptest.NewRecorder()
	handler.ServeHTTP(wrongMethod, routeRequest("PUT", "/api/v1/models/jobs/job-1/resume", "", ""))
	require.Equal(t, http.StatusMethodNotAllowed, wrongMethod.Code)
}
