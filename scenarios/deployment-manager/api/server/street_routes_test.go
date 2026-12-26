package server

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"deployment-manager/internal/authz"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/identity"
)

func TestStreetReadBoundary(t *testing.T) {
	root := mux.NewRouter()
	ok := func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(204) }
	streetRoutes(root).HandleFunc("/api/v1/shops", ok)
	root.HandleFunc("/health", ok)
	for _, tc := range []struct {
		path  string
		scope string
		want  int
	}{
		{"/health", "", 204}, {"/api/v1/shops", "", 401}, {"/api/v1/shops", "other:read", 403}, {"/api/v1/shops", authz.ReadCapability, 204},
	} {
		req := httptest.NewRequest("GET", tc.path, nil)
		req.Header.Set("Cf-Access-Authenticated-User-Email", "owner@example.invalid")
		if tc.scope != "" {
			req = req.WithContext(identity.WithPrincipal(req.Context(), identity.Principal{Kind: identity.ActorHuman, Subject: "test-owner", Verified: true, Scopes: []string{tc.scope}}))
		}
		w := httptest.NewRecorder()
		root.ServeHTTP(w, req)
		if w.Code != tc.want {
			t.Errorf("%s %q returned %d, want %d", tc.path, tc.scope, w.Code, tc.want)
		}
	}
}
