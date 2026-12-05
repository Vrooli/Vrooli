package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRequestToPrettyAndRaw(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"root":"/tmp/data","jobs":{"total":2}}`))
	}))
	defer server.Close()
	t.Setenv("MODEL_STUDIO_API_URL", server.URL)

	var pretty bytes.Buffer
	if err := requestTo(&pretty, http.MethodGet, "/api/report", nil, false); err != nil {
		t.Fatalf("requestTo: %v", err)
	}
	if !strings.Contains(pretty.String(), "\n  \"root\": \"/tmp/data\"") {
		t.Fatalf("pretty output = %s", pretty.String())
	}
	var raw bytes.Buffer
	if err := requestTo(&raw, http.MethodGet, "/api/report", nil, true); err != nil {
		t.Fatal(err)
	}
	if raw.String() != `{"root":"/tmp/data","jobs":{"total":2}}` {
		t.Fatalf("raw output = %s", raw.String())
	}
}

func TestRequestToReturnsServerError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"ok":false,"error":"nope"}`, http.StatusBadGateway)
	}))
	defer server.Close()
	t.Setenv("MODEL_STUDIO_API_URL", server.URL)
	err := requestTo(&bytes.Buffer{}, http.MethodPost, "/api/actions/experiments/compare", []byte(`{"id":"x"}`), false)
	if err == nil || !strings.Contains(err.Error(), "HTTP 502") || !strings.Contains(err.Error(), "nope") {
		t.Fatalf("error = %v", err)
	}
}

func TestBaseURL(t *testing.T) {
	original := discoverScenarioPort
	t.Cleanup(func() { discoverScenarioPort = original })
	discoverScenarioPort = func() string { return "" }
	t.Setenv("MODEL_STUDIO_API_URL", "http://example.test/")
	if got := baseURL(); got != "http://example.test" {
		t.Fatalf("baseURL = %q", got)
	}
	t.Setenv("MODEL_STUDIO_API_URL", "")
	t.Setenv("API_PORT", "18001")
	if got := baseURL(); got != "http://127.0.0.1:18001" {
		t.Fatalf("baseURL = %q", got)
	}
	t.Setenv("API_PORT", "")
	discoverScenarioPort = func() string { return "18002" }
	if got := baseURL(); got != "http://127.0.0.1:18002" {
		t.Fatalf("discovered baseURL = %q", got)
	}
	discoverScenarioPort = func() string { return "" }
	if got := baseURL(); got != "http://127.0.0.1:17555" {
		t.Fatalf("fallback baseURL = %q", got)
	}
}

func TestParseScenarioPort(t *testing.T) {
	if got := parseScenarioPort([]byte(`{"ports":[{"port":16556}]}`)); got != "16556" {
		t.Fatalf("port = %q", got)
	}
	if got := parseScenarioPort([]byte(`{"ports":[]}`)); got != "" {
		t.Fatalf("empty port = %q", got)
	}
	if got := parseScenarioPort([]byte(`not json`)); got != "" {
		t.Fatalf("invalid port = %q", got)
	}
}

func TestDiscoverScenarioPortWithoutVrooli(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	if got := discoverScenarioPort(); got != "" {
		t.Fatalf("discovered port = %q, want empty", got)
	}
}

func TestWatchToReadsSSE(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/jobs/job-1/events" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		flusher, _ := w.(http.Flusher)
		_, _ = w.Write([]byte("event: ready\ndata: {\"type\":\"snapshot\",\"job_id\":\"job-1\",\"state\":\"running\"}\n\n"))
		flusher.Flush()
		_, _ = w.Write([]byte("data: {\"type\":\"progress\",\"progress\":{\"message\":\"training\",\"percent\":40}}\n\n"))
		flusher.Flush()
	}))
	defer server.Close()
	t.Setenv("MODEL_STUDIO_API_URL", server.URL)
	var out bytes.Buffer
	if err := watchTo(&out, []string{"job-1", "--json"}); err != nil {
		t.Fatalf("watchTo: %v", err)
	}
	if !strings.Contains(out.String(), `"type":"snapshot"`) || !strings.Contains(out.String(), `"message":"training"`) {
		t.Fatalf("watch output = %s", out.String())
	}
}

func TestWatchToSurfacesErrorEvent(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("event: error\ndata: {\"error\":\"forge unavailable\"}\n\n"))
	}))
	defer server.Close()
	t.Setenv("MODEL_STUDIO_API_URL", server.URL)
	err := watchTo(&bytes.Buffer{}, []string{"job-1"})
	if err == nil || !strings.Contains(err.Error(), "forge unavailable") {
		t.Fatalf("error = %v", err)
	}
}
