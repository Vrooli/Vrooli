package main

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/database"
	intelligencehandler "landing-page-business-suite-api/handlers/intelligence"
)

func TestAIRoutesKeepStandardInferenceAheadOfCodingDoorFallback(t *testing.T) {
	db, _, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	server := &Server{
		router:                  mux.NewRouter(),
		db:                      db,
		routedDB:                database.NewFromPrimary(db), // the coding door registers only with one
		meteredInferenceHandler: intelligencehandler.New(intelligencehandler.Dependencies{}),
	}
	registerAIRoutes(server)

	for _, route := range []struct {
		method, path, template string
	}{
		{http.MethodPost, "/api/v1/ai/inference", "/api/v1/ai/inference"},
		{http.MethodPost, "/api/v1/ai/inference-stream", "/api/v1/ai/inference-stream"},
		{http.MethodPost, "/api/v1/ai/chat", "/api/v1/ai/chat"},
		{http.MethodPost, "/api/v1/ai/stream", "/api/v1/ai/stream"},
		{http.MethodPost, "/api/v1/ai/chat/completions", "/api/v1/ai/chat/completions"},
		{http.MethodPost, "/api/v1/ai/keys/device", "/api/v1/ai/keys/device"},
		{http.MethodPost, "/api/v1/ai/keys/session", "/api/v1/ai/"},
		{http.MethodGet, "/api/v1/ai/receipt", "/api/v1/ai/receipt"},
		{http.MethodPost, "/api/v1/ai/v1/messages", "/api/v1/ai/"},
	} {
		request := httptest.NewRequest(route.method, route.path, nil)
		var match mux.RouteMatch
		if !server.router.Match(request, &match) {
			t.Errorf("%s %s did not match a route", route.method, route.path)
			continue
		}
		if template, err := match.Route.GetPathTemplate(); err != nil || template != route.template {
			t.Errorf("%s %s matched %q (%v), want %q", route.method, route.path, template, err, route.template)
		}
	}
}

func TestSecurityHeadersMiddleware(t *testing.T) {
	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})

	recorder := httptest.NewRecorder()
	securityHeadersMiddleware(next).ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/health", nil))

	if recorder.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusNoContent)
	}
	for name, want := range map[string]string{
		"X-Content-Type-Options":    "nosniff",
		"X-Frame-Options":           "DENY",
		"X-XSS-Protection":          "0",
		"Strict-Transport-Security": "max-age=31536000; includeSubDomains",
	} {
		if got := recorder.Header().Get(name); got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
}
