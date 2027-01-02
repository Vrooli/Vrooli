package studio

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	"prose-studio/internal/prose"
)

type httpAuditGateway struct{ request prose.GatewayRequest }

func (g *httpAuditGateway) Generate(_ context.Context, req prose.GatewayRequest) ([]prose.GatewayCandidate, error) {
	g.request = req
	return []prose.GatewayCandidate{{
		Text:     `{"findings":[{"kind":"identity","severity":"blocking","summary":"Wrong identity","explanation":"A fixed fact conflicts.","actualQuote":"The clock was cold.","planQuote":"The clock struck noon."}]}`,
		Provider: "fixture", Model: "fixture-model",
	}}, nil
}

func TestManuscriptAuditEndpointDoesNotNeedDatabase(t *testing.T) {
	gateway := &httpAuditGateway{}
	// A nil database proves this route never touches the library or run store.
	studio := prose.NewStudio(prose.NewWithGateway(nil, gateway))
	router := mux.NewRouter()
	Module(studio).Mount(router)
	plan := `{"title":"Synthetic Clock","situation":"novel-chapter","audience":"Readers","purpose":"Test","continuity":"The clock struck noon. Mira died in 2019.","chapters":[{"title":"Second","brief":"Mira checks the clock.","carry":"Night falls.","minWords":1,"maxWords":500,"anchors":["clock"]}]}`
	manuscript := "# Synthetic Clock\n\n## Second\n\nThe clock was cold. Mira stood still.\n"
	body, err := json.Marshal(map[string]any{"plan": plan, "manuscript": manuscript, "chapter": 1})
	require.NoError(t, err)
	req := httptest.NewRequest("POST", "/api/v1/studio/manuscript/audit", strings.NewReader(string(body)))
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, req)
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	require.Equal(t, "local_only", gateway.request.Locality)
	require.False(t, gateway.request.CPUOnly)
	require.NotEmpty(t, gateway.request.PrivacySource)
	var result prose.ManuscriptAuditResponse
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &result))
	require.Equal(t, "complete", result.Status)
	require.Len(t, result.Chapters, 1)
	require.Len(t, result.Chapters[0].Findings, 1)
	require.Equal(t, 5, result.Chapters[0].Findings[0].Line)
	require.Equal(t, "continuity", result.Chapters[0].Findings[0].PlanField)
	require.False(t, result.AutomaticApproval)
	require.Equal(t, "none", result.Decision)
	require.Equal(t, "none", result.Guarantee)
	require.False(t, result.Uploaded)
	require.False(t, result.Stored)
	require.NotContains(t, recorder.Body.String(), `"accepted"`)
}
