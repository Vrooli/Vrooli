package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gorilla/mux"

	metricsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/web-console/v1/metrics/metrics_v1connect"
	"web-console/internal/buildidentity"
)

// [REQ:P0-004a] Proxy-Correct Networking - all expected routes are registered
func TestSetupRoutes_AllEndpointsRegistered(t *testing.T) {
	srv := newFakeTestServer()
	srv.setupRoutes()

	routes := []struct {
		method string
		path   string
	}{
		{"GET", "/health"},
		{"GET", "/api/v1/health"},
		{"GET", "/api/v1/sessions/test-id/ws"},
		// NOTE: ai/*, shortcuts/*, files/resolve, files/content,
		// conversation/*, sessions/*, tts/*, voice/*, events, and
		// metrics routes have moved to Connect-RPC under
		// /vrooli.web_console.v1.<domain>.<Service>/<RPC>. Per-RPC
		// registration is covered by Connect-handler tests in the
		// matching domain test files; the parity test in
		// internal/modules ensures registry coverage. The Connect
		// procedure path constants below are spot-checked here to
		// guarantee the router actually mounts them.
		{"POST", metricsconnect.MetricsServiceGetProcedure},
	}

	for _, rt := range routes {
		req := httptest.NewRequest(rt.method, rt.path, nil)
		var match mux.RouteMatch
		if !srv.router.Match(req, &match) {
			t.Errorf("route not registered: %s %s", rt.method, rt.path)
		}
	}
}

func TestBridgeURLSecurityWarning(t *testing.T) {
	for _, tc := range []struct {
		name, raw, want string
	}{
		{name: "empty", raw: "", want: ""},
		{name: "loopback http", raw: "http://127.0.0.1:18767", want: ""},
		{name: "remote http", raw: "http://bridge.example.test:18767", want: "not encrypted"},
		{name: "remote https", raw: "https://bridge.example.test:18767", want: ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := bridgeURLSecurityWarning(tc.raw)
			if tc.want == "" && got != "" {
				t.Fatalf("warning = %q, want none", got)
			}
			if tc.want != "" && !strings.Contains(got, tc.want) {
				t.Fatalf("warning = %q, want %q", got, tc.want)
			}
		})
	}
}

// [REQ:P0-004a] Proxy-Correct Networking - request ID middleware sets header via handler
func TestRequestIDMiddleware_ViaHandler(t *testing.T) {
	srv := newFakeTestServer()
	srv.setupRoutes()
	handler := srv.Handler()

	req := httptest.NewRequest("GET", "/health", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	reqID := rec.Header().Get("X-Request-ID")
	if reqID == "" {
		t.Error("X-Request-ID header should be set by middleware")
	}
}

// [REQ:P0-004a] Proxy-Correct Networking - health endpoint works through full handler stack
func TestHandler_HealthEndpoint(t *testing.T) {
	srv := newFakeTestServer()
	srv.setupRoutes()
	handler := srv.Handler()

	req := httptest.NewRequest("GET", "/health", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	// Health may return 200 or 503 depending on DB, but should not panic
	if rec.Code != http.StatusOK && rec.Code != http.StatusServiceUnavailable {
		t.Errorf("expected 200 or 503, got %d", rec.Code)
	}
}

func TestHandler_HealthReportsLifecycleBuildIdentity(t *testing.T) {
	previousArtifactIdentity := buildidentity.SourceIdentity
	buildidentity.SourceIdentity = "sha256:embedded-web-console-build"
	t.Cleanup(func() { buildidentity.SourceIdentity = previousArtifactIdentity })
	t.Setenv("VROOLI_BUILD_IDENTITY", "sha256:test-web-console-build")
	srv := newFakeTestServer()
	srv.setupRoutes()
	handler := srv.Handler()

	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	var got struct {
		BuildIdentity         string `json:"build_identity"`
		ArtifactBuildIdentity string `json:"artifact_build_identity"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode health response: %v; body=%s", err, rec.Body.String())
	}
	if got.BuildIdentity != "sha256:test-web-console-build" {
		t.Fatalf("build_identity = %q, want sha256:test-web-console-build", got.BuildIdentity)
	}
	if got.ArtifactBuildIdentity != "sha256:embedded-web-console-build" {
		t.Fatalf("artifact_build_identity = %q, want sha256:embedded-web-console-build", got.ArtifactBuildIdentity)
	}
}

func TestHandler_SecurityHeaders(t *testing.T) {
	srv := &Server{router: mux.NewRouter()}
	srv.router.HandleFunc("/health", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}).Methods(http.MethodGet)

	req := httptest.NewRequest(http.MethodGet, "http://localhost/health", nil)
	req.Header.Set("X-Forwarded-Proto", "https")
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)

	for header, want := range map[string]string{
		"X-Content-Type-Options":    "nosniff",
		"X-Frame-Options":           "SAMEORIGIN",
		"X-XSS-Protection":          "0",
		"Referrer-Policy":           "strict-origin-when-cross-origin",
		"Strict-Transport-Security": "max-age=31536000; includeSubDomains",
	} {
		if got := rec.Header().Get(header); got != want {
			t.Errorf("%s = %q, want %q", header, got, want)
		}
	}
}

// [REQ:P1-004b] Metrics - MetricsService.Get responds through the full
// handler stack (CORS + request-ID middleware + Connect mux).
func TestHandler_MetricsEndpoint(t *testing.T) {
	srv := newFakeTestServer()
	srv.setupRoutes()
	handler := srv.Handler()

	// Connect's JSON codec accepts an empty body for a request with no
	// fields. Using application/json keeps the test independent of the
	// generated protobuf wire format.
	req := httptest.NewRequest("POST", metricsconnect.MetricsServiceGetProcedure, bytes.NewReader([]byte("{}")))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Errorf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
}

// [REQ:P1-004a] Request ID extraction from context
func TestGetRequestID_WithContext(t *testing.T) {
	srv := newFakeTestServer()
	srv.setupRoutes()

	var capturedID string
	// Use the full handler stack which injects request ID
	handler := requestIDMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		capturedID = getRequestID(r)
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest("GET", "/test", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if capturedID == "" {
		t.Error("getRequestID should return non-empty ID from middleware context")
	}
}

// [REQ:P1-004a] Request ID extraction without context returns empty
func TestGetRequestID_WithoutContext(t *testing.T) {
	req := httptest.NewRequest("GET", "/test", nil)
	id := getRequestID(req)
	if id != "" {
		t.Errorf("expected empty ID without middleware, got %q", id)
	}
}

// [REQ:P0-004a] Method not allowed returns 405. The terminal WS path is
// still a raw REST route registered as GET-only, so a PATCH against it is
// the canonical method-not-allowed probe after the Connect-RPC migration.
func TestHandler_MethodNotAllowed(t *testing.T) {
	srv := newFakeTestServer()
	srv.setupRoutes()
	handler := srv.Handler()

	req := httptest.NewRequest("PATCH", "/api/v1/sessions/test-id/ws", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("expected 405, got %d", rec.Code)
	}
}
