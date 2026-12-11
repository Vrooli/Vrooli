package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gorilla/mux"

	metricsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/web-console/v1/metrics/metrics_v1connect"
	"web-console/internal/buildidentity"
	"web-console/internal/errorcontract"
)

type streamingResponseWriter struct {
	header   http.Header
	status   int
	flushed  bool
	pushed   string
	hijacked bool
}

func (w *streamingResponseWriter) Header() http.Header {
	if w.header == nil {
		w.header = make(http.Header)
	}
	return w.header
}
func (w *streamingResponseWriter) WriteHeader(status int)      { w.status = status }
func (w *streamingResponseWriter) Write(p []byte) (int, error) { return len(p), nil }
func (w *streamingResponseWriter) Flush()                      { w.flushed = true }
func (w *streamingResponseWriter) Push(target string, _ *http.PushOptions) error {
	w.pushed = target
	return nil
}
func (w *streamingResponseWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	server, client := net.Pipe()
	_ = client.Close()
	w.hijacked = true
	return server, bufio.NewReadWriter(bufio.NewReader(server), bufio.NewWriter(server)), nil
}

func TestObservedResponseWriter_PreservesStreamingInterfaces(t *testing.T) {
	underlying := &streamingResponseWriter{}
	observed := &observedResponseWriter{ResponseWriter: underlying}

	observed.Flush()
	if !underlying.flushed {
		t.Error("Flush was not forwarded")
	}
	if err := observed.Push("/asset.js", nil); err != nil || underlying.pushed != "/asset.js" {
		t.Errorf("Push result = (%v, %q), want (nil, /asset.js)", err, underlying.pushed)
	}
	hijackWriter := &streamingResponseWriter{}
	hijackObserved := &observedResponseWriter{ResponseWriter: hijackWriter}
	conn, _, err := hijackObserved.Hijack()
	if err != nil || !hijackWriter.hijacked || hijackObserved.status != http.StatusSwitchingProtocols {
		t.Errorf("Hijack = (err %v, hijacked %t, status %d), want success and status 101", err, hijackWriter.hijacked, hijackObserved.status)
	}
	if conn != nil {
		_ = conn.Close()
	}
	if observed.Unwrap() != underlying {
		t.Error("Unwrap did not return the original response writer")
	}
}

func captureStandardLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	logger := log.Default()
	previous := logger.Writer()
	var output bytes.Buffer
	logger.SetOutput(&output)
	t.Cleanup(func() { logger.SetOutput(previous) })
	return &output
}

func TestObservedResponseWriter_LogsUnstructuredHTTPFailureOnce(t *testing.T) {
	logs := captureStandardLog(t)
	router := mux.NewRouter()
	router.Use(captureRouteOperation)
	router.HandleFunc("/api/v1/proxy/{target}", func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "upstream unavailable", http.StatusBadGateway)
	}).Methods(http.MethodGet)
	handler := requestIDMiddleware(loggingMiddleware(router))

	req := httptest.NewRequest(http.MethodGet, "/api/v1/proxy/example", nil)
	req.Header.Set("X-Request-ID", "proxy-test-42")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadGateway {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusBadGateway)
	}
	if !strings.Contains(rec.Body.String(), "upstream unavailable") {
		t.Errorf("fallback logging changed the upstream response body: %q", rec.Body.String())
	}
	if got := rec.Header().Get("X-Web-Console-Error-Code"); got != "upstream_failed" {
		t.Errorf("error code = %q, want upstream_failed", got)
	}
	definition, ok := errorcontract.Lookup("upstream_failed")
	if !ok {
		t.Fatal("upstream_failed is missing from the error catalog")
	}
	if got := rec.Header().Get("X-Web-Console-Error-Category"); got != definition.Category {
		t.Errorf("fallback category = %q, want catalog category %q", got, definition.Category)
	}
	if got := rec.Header().Get("X-Request-ID"); got != "proxy-test-42" {
		t.Errorf("request ID = %q, want proxy-test-42", got)
	}
	if got := rec.Header().Get(errorcontract.FailureLoggedHeader); got != "" {
		t.Errorf("internal failure marker leaked to response: %q", got)
	}
	if got := strings.Count(logs.String(), "api_failure "); got != 1 {
		t.Fatalf("api_failure records = %d, want 1; logs:\n%s", got, logs.String())
	}
	for _, field := range []string{
		`operation="rest.get.api.v1.proxy.{target}"`,
		`request_id="proxy-test-42"`,
		`error_code="upstream_failed"`,
		`transport="http"`,
	} {
		if !strings.Contains(logs.String(), field) {
			t.Errorf("failure log missing %s; logs:\n%s", field, logs.String())
		}
	}
}

func TestRootServeMuxFailureUsesItsStableMountOperation(t *testing.T) {
	logs := captureStandardLog(t)
	rootMux := http.NewServeMux()
	operationCapturingServeMux{mux: rootMux}.Handle("/dev/control/", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "control service unavailable", http.StatusServiceUnavailable)
	}))
	handler := requestIDMiddleware(loggingMiddleware(rootMux))
	req := httptest.NewRequest(http.MethodPost, "/dev/control/Heartbeat", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusServiceUnavailable)
	}
	for _, field := range []string{`operation="root.dev.control"`, `error_code="dependency_unavailable"`} {
		if !strings.Contains(logs.String(), field) {
			t.Errorf("failure log missing %s; logs:\n%s", field, logs.String())
		}
	}
	if strings.Contains(logs.String(), `operation="http.unclassified"`) {
		t.Fatalf("root-mounted failure was left unclassified:\n%s", logs.String())
	}
}

func TestObservedResponseWriter_DoesNotDuplicateCatalogFailure(t *testing.T) {
	logs := captureStandardLog(t)
	router := mux.NewRouter()
	router.Use(captureRouteOperation)
	router.HandleFunc("/api/v1/sessions/{sessionID}/close", func(w http.ResponseWriter, r *http.Request) {
		writeCatalogError(w, r, "session_not_found", "Session was not found")
	}).Methods(http.MethodPost)
	handler := requestIDMiddleware(loggingMiddleware(router))

	req := httptest.NewRequest(http.MethodPost, "/api/v1/sessions/s-123/close", nil)
	req.Header.Set("X-Request-ID", "close-test-7")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusNotFound)
	}
	if got := strings.Count(logs.String(), "api_failure "); got != 1 {
		t.Fatalf("api_failure records = %d, want 1; logs:\n%s", got, logs.String())
	}
	for _, field := range []string{
		`operation="rest.post.api.v1.sessions.{sessionID}.close"`,
		`request_id="close-test-7"`,
		`error_code="session_not_found"`,
	} {
		if !strings.Contains(logs.String(), field) {
			t.Errorf("failure log missing %s; logs:\n%s", field, logs.String())
		}
	}
	if got := rec.Header().Get(errorcontract.FailureLoggedHeader); got != "" {
		t.Errorf("internal failure marker leaked to response: %q", got)
	}
}

func TestLoggedHTTPFailureUsesTheSameCatalogMetadataAsItsLog(t *testing.T) {
	logs := captureStandardLog(t)
	router := mux.NewRouter()
	router.HandleFunc("/api/v1/credentials/test", func(w http.ResponseWriter, r *http.Request) {
		logRequestCatalogFailure(r, "credentials.test", "credential_operation_failed", http.StatusBadGateway, false, nil)
		writeJSON(w, http.StatusBadGateway, map[string]any{"valid": false, "source": "credential_authority"})
	}).Methods(http.MethodPost)
	handler := requestIDMiddleware(loggingMiddleware(router))
	req := httptest.NewRequest(http.MethodPost, "/api/v1/credentials/test", nil)
	req.Header.Set("X-Request-ID", "credential-test-19")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	definition, ok := errorcontract.Lookup("credential_operation_failed")
	if !ok {
		t.Fatal("credential_operation_failed is missing from the error catalog")
	}
	if rec.Code != http.StatusBadGateway || !strings.Contains(rec.Body.String(), `"valid":false`) {
		t.Fatalf("status/body = %d/%q", rec.Code, rec.Body.String())
	}
	for header, want := range map[string]string{
		"X-Web-Console-Error-Code":     "credential_operation_failed",
		"X-Web-Console-Error-Category": definition.Category,
		"X-Web-Console-Retry":          "false",
	} {
		if got := rec.Header().Get(header); got != want {
			t.Errorf("%s = %q, want %q", header, got, want)
		}
	}
	if got := strings.Count(logs.String(), "api_failure "); got != 1 {
		t.Fatalf("api_failure records = %d, want 1; logs:\n%s", got, logs.String())
	}
	if !strings.Contains(logs.String(), `error_code="credential_operation_failed"`) || !strings.Contains(logs.String(), `category="dependency"`) {
		t.Errorf("failure log disagrees with the catalog response metadata:\n%s", logs.String())
	}
}

func TestHTTPFallbackUsesCatalogDefinitionForPaymentRequired(t *testing.T) {
	definition, ok := errorcontract.Lookup("credits_required")
	if !ok || definition.Status != http.StatusPaymentRequired {
		t.Fatal("credits_required must be the catalog definition for HTTP 402")
	}
	if got := errorcontract.FallbackCodeForHTTPStatus(http.StatusPaymentRequired); got != "credits_required" {
		t.Errorf("HTTP 402 fallback code = %q, want credits_required", got)
	}
}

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
