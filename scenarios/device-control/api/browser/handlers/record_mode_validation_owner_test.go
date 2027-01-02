package handlers

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/internal/httpjson"
)

func TestValidateSelectorRejectsMissingSessionAndOversizeBody(t *testing.T) {
	for _, tc := range []struct {
		name    string
		session string
		body    []byte
	}{
		{name: "missing session", body: []byte(`{}`)},
		{name: "body over limit", session: "session", body: bytes.Repeat([]byte(" "), int(httpjson.MaxBodyBytes())+1)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/api/v1/browser/recordings/live/"+tc.session+"/validate-selector", bytes.NewReader(tc.body))
			routeContext := chi.NewRouteContext()
			routeContext.URLParams.Add("sessionId", tc.session)
			req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, routeContext))
			response := httptest.NewRecorder()
			(&Handler{}).ValidateSelector(response, req)
			if response.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want %d: %s", response.Code, http.StatusBadRequest, response.Body.String())
			}
			if tc.session == "" && !strings.Contains(response.Body.String(), `"sessionId"`) && !strings.Contains(response.Body.String(), `"session_id"`) {
				t.Fatalf("missing-session response does not identify its field: %s", response.Body.String())
			}
		})
	}
}
