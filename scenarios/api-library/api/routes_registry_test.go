package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gorilla/mux"
)

func TestExternalSearchRoutesAreRegisteredAndValidateBeforeOutboundRequest(t *testing.T) {
	previousLimiter := rateLimiter
	rateLimiter = &RateLimiter{clients: make(map[string]*ClientRateInfo)}
	t.Cleanup(func() { rateLimiter = previousLimiter })
	router := mux.NewRouter()
	registerRoutes(router, time.Now, func(string) string { return "off" })
	request := httptest.NewRequest(http.MethodGet, "/api/v1/integrations/registry?search=AI", nil)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusBadRequest {
		t.Fatalf("status = %d body=%s, want 400 for a query below Registry's minimum", response.Code, response.Body.String())
	}
	request = httptest.NewRequest(http.MethodGet, "/api/v1/integrations/repositories?search=x", nil)
	response = httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusBadRequest {
		t.Fatalf("GitHub repository search status = %d body=%s, want 400 before outbound request", response.Code, response.Body.String())
	}
}
