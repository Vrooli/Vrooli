package access_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/identity"

	"personal-planner/handlers/access"
	"personal-planner/internal/workspaceaccess"
)

func TestStatusReusesVerifiedAuthority(t *testing.T) {
	router := mux.NewRouter()
	access.Module(workspaceaccess.OwnerKey).Mount(router)
	for _, test := range []struct {
		name      string
		principal identity.Principal
		failure   identity.FailureClass
		code      int
		body      string
	}{
		{name: "absent identity", code: http.StatusOK, body: `{"session":null}`},
		{name: "expired proof", failure: identity.FailureExpired, code: http.StatusOK, body: `{"session":null}`},
		{name: "provider unavailable", failure: identity.FailureUnavailable, code: http.StatusServiceUnavailable, body: `{"code":"unavailable"}`},
		{name: "upstream Access", principal: identity.Principal{
			Verified: true, Kind: identity.ActorHuman, Source: identity.SourceCloudflareAccess,
			Subject: "owner-fixture", Issuer: "https://access.example.test", Email: "owner@example.test",
		}, code: http.StatusOK, body: `{"session":{"workspace":"` +
			workspaceaccess.PartitionKey("cloudflare_access", "https://access.example.test", "owner-fixture") +
			`","email":"owner@example.test","canSignOut":false}}`},
		{name: "verified agent has no private authority", principal: identity.Principal{
			Verified: true, Kind: identity.ActorAgent, Source: identity.SourceAgentProvenance, Subject: "fixture-run", Owner: "owner-fixture",
		}, code: http.StatusOK, body: `{"session":null}`},
	} {
		t.Run(test.name, func(t *testing.T) {
			ctx := identity.WithStatus(identity.WithPrincipal(t.Context(), test.principal), identity.Status{FailureClass: test.failure})
			request := httptest.NewRequestWithContext(ctx, http.MethodPost, access.StatusPath, nil)
			request.Header.Set("X-Vrooli-Local-HTTP-Role", "personal-browser")
			response := httptest.NewRecorder()
			router.ServeHTTP(response, request)
			require.Equal(t, test.code, response.Code)
			require.JSONEq(t, test.body, response.Body.String())
			require.Equal(t, "no-store", response.Header().Get("Cache-Control"))
			require.Empty(t, response.Result().Cookies())
		})
	}
	for _, removed := range []string{"/api/v1/access/sign-in", "/api/v1/access/sign-out"} {
		response := httptest.NewRecorder()
		router.ServeHTTP(response, httptest.NewRequest(http.MethodPost, removed, nil))
		require.Equal(t, http.StatusNotFound, response.Code)
	}
}
