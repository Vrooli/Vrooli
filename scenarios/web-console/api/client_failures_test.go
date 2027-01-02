package main

import (
	"bytes"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gorilla/mux"
)

func TestClientFailureReportLogsOnceAndDeduplicates(t *testing.T) {
	var output bytes.Buffer
	previousOutput, previousFlags := log.Writer(), log.Flags()
	log.SetOutput(&output)
	log.SetFlags(0)
	t.Cleanup(func() { log.SetOutput(previousOutput); log.SetFlags(previousFlags) })

	server := &Server{}
	router := mux.NewRouter()
	registerClientFailureRoute(router, server)
	body := `{"event_id":"a1b2c3-abc123def456","operation":"react_query.query.status","code":"dependency_unavailable","category":"dependency","retry":true,"status":503,"request_id":"origin-request-5","operation_id":"op-42","resource_id":"session-42"}`
	for i := 0; i < 2; i++ {
		req := sameOriginClientFailureRequest(body)
		req.Header.Set("X-Request-ID", "report-request-7")
		response := httptest.NewRecorder()
		router.ServeHTTP(response, req)
		if response.Code != http.StatusNoContent {
			t.Fatalf("request %d status = %d, body = %q", i, response.Code, response.Body.String())
		}
	}
	logged := output.String()
	for _, field := range []string{`operation="react_query.query.status"`, `request_id="origin-request-5"`, `error_code="dependency_unavailable"`, `category="dependency"`, `retry=true`, `failure_status=503`, `response_status=503`, `transport="browser"`, `operation_id="op-42"`, `resource_id="session-42"`, `client_event_id="a1b2c3-abc123def456"`} {
		if !strings.Contains(logged, field) {
			t.Errorf("log missing %s: %s", field, logged)
		}
	}
	if count := strings.Count(logged, "api_failure "); count != 1 {
		t.Fatalf("logged %d failures for repeated delivery, want 1: %s", count, logged)
	}
}

func TestClientFailureReportRejectsInvalidRequests(t *testing.T) {
	router := mux.NewRouter()
	registerClientFailureRoute(router, &Server{})
	valid := `{"event_id":"evt-1","operation":"operation.run","code":"internal_error","category":"internal","retry":false}`
	tests := []struct {
		name   string
		body   string
		origin string
		want   int
	}{
		{name: "unknown field", body: strings.TrimSuffix(valid, "}") + `,"error":"secret"}`, want: http.StatusBadRequest},
		{name: "missing retry", body: `{"event_id":"evt-1","operation":"operation.run","code":"internal_error","category":"internal"}`, want: http.StatusBadRequest},
		{name: "invalid category falls back to catalog", body: strings.Replace(valid, `"internal"`, `"other"`, 1), want: http.StatusNoContent},
		{name: "catalogued code uses canonical category", body: strings.Replace(valid, `"internal_error"`, `"dependency_unavailable"`, 1), want: http.StatusNoContent},
		{name: "client-only code with unknown category falls back", body: strings.Replace(strings.Replace(valid, `"internal_error"`, `"terminal.transport.connection"`, 1), `"internal"`, `"other"`, 1), want: http.StatusNoContent},
		{name: "invalid status", body: strings.TrimSuffix(valid, "}") + `,"status":99}`, want: http.StatusBadRequest},
		{name: "oversized", body: strings.Repeat(" ", clientFailureBodyLimit+1), want: http.StatusRequestEntityTooLarge},
		{name: "cross origin", body: valid, origin: "https://attacker.example", want: http.StatusForbidden},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			req := sameOriginClientFailureRequest(test.body)
			if test.origin != "" {
				req.Header.Set("Origin", test.origin)
			}
			response := httptest.NewRecorder()
			router.ServeHTTP(response, req)
			if response.Code != test.want {
				t.Fatalf("status = %d, want %d; body=%q", response.Code, test.want, response.Body.String())
			}
		})
	}
}

func TestClientFailureCacheIsBoundedAndEventuallyEvicts(t *testing.T) {
	var cache clientFailureEventCache
	for i := 0; i < clientFailureEventLimit; i++ {
		if cache.seenOrAdd(strings.Repeat("x", i+1)) {
			t.Fatalf("new event %d unexpectedly existed", i)
		}
	}
	if !cache.seenOrAdd("x") {
		t.Fatal("most recent event was not deduplicated")
	}
	cache.seenOrAdd("evict-the-first")
	if cache.seenOrAdd("x") {
		t.Fatal("oldest event remained after bounded cache eviction")
	}
}

func sameOriginClientFailureRequest(body string) *http.Request {
	req := httptest.NewRequest(http.MethodPost, "/api/v1/client-failures", strings.NewReader(body))
	req.RemoteAddr = "127.0.0.1:1234"
	req.Host = "api.internal:8080"
	req.Header.Set("Origin", "http://console.example")
	req.Header.Set("X-Forwarded-Host", "console.example")
	req.Header.Set("Content-Type", "application/json")
	return req
}
