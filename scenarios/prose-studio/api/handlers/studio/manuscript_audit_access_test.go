package studio

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/provenance"
	"github.com/vrooli/cli-core/cliutil"
	"prose-studio/internal/access"
	"prose-studio/internal/prose"
)

type auditAccessGateway struct{ calls atomic.Int32 }

func (g *auditAccessGateway) Generate(_ context.Context, req prose.GatewayRequest) ([]prose.GatewayCandidate, error) {
	g.calls.Add(1)
	return []prose.GatewayCandidate{{
		Text:     `{"findings":[{"kind":"identity","severity":"blocking","summary":"Wrong identity","explanation":"A fixed fact conflicts.","actualQuote":"The clock was cold.","planQuote":"The clock struck noon."}]}`,
		Provider: "fixture", Model: "fixture-model",
	}}, nil
}

func TestManuscriptAuditAccessBoundary(t *testing.T) {
	gateway := &auditAccessGateway{}
	studio := prose.NewStudio(prose.NewWithGateway(nil, gateway))
	router := mux.NewRouter()
	router.Use(access.Workspace)
	Module(studio).Mount(router)

	verifier := provenance.VerifierFunc(func(token string) (*cliutil.VerifyResult, error) {
		if token != "fixture-verified-agent" {
			return &cliutil.VerifyResult{Valid: false}, nil
		}
		return &cliutil.VerifyResult{Valid: true, Claims: &cliutil.VerifiedClaims{
			RunID: "run-audit", Subject: "owner-1", ProfileKey: "fixture-profile",
			Scopes: []string{"prose-studio:write"}, ExpiresAt: time.Now().Add(time.Hour).Unix(),
		}}, nil
	})
	handler := provenance.Middleware(verifier)(router)

	plan := `{"title":"Synthetic Clock","situation":"novel-chapter","audience":"Readers","purpose":"Test","continuity":"The clock struck noon. Mira died in 2019.","chapters":[{"title":"Second","brief":"Mira checks the clock.","carry":"Night falls.","minWords":1,"maxWords":500,"anchors":["clock"]}]}`
	manuscript := "# Synthetic Clock\n\n## Second\n\nThe clock was cold. Mira stood still.\n"
	body, err := json.Marshal(map[string]any{"plan": plan, "manuscript": manuscript, "chapter": 1})
	require.NoError(t, err)

	post := func(token string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("POST", "/api/v1/studio/manuscript/audit", strings.NewReader(string(body)))
		req.Host = "localhost"
		req.RemoteAddr = "127.0.0.1:43210"
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Sec-Fetch-Site", "same-origin")
		if token != "" {
			req.Header.Set("X-Agent-Identity-Token", token)
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}

	agent := post("fixture-verified-agent")
	require.Equal(t, http.StatusForbidden, agent.Code, agent.Body.String())
	require.Contains(t, agent.Body.String(), `"code":"permission_denied"`)
	require.Zero(t, gateway.calls.Load(), "denied agent request must not reach the local gateway")

	local := post("")
	require.Equal(t, http.StatusOK, local.Code, local.Body.String())
	require.Positive(t, gateway.calls.Load(), "local owner request reaches the local gateway")
}
