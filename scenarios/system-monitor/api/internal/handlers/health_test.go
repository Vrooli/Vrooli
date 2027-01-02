package handlers

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/config"
	handlermocks "github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/handlers/mocks"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/models"
)

func TestHealthResponseReportsLifecycleBuildIdentity(t *testing.T) {
	ollama := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer ollama.Close()
	environment := map[string]string{"API_PORT": "8080", "VROOLI_BUILD_IDENTITY": "sha256:test-system-monitor", "OLLAMA_BASE_URL": ollama.URL}
	cfg, err := config.LoadFrom(func(key string) (string, bool) {
		value, ok := environment[key]
		return value, ok
	})
	if err != nil {
		t.Fatalf("load test config: %v", err)
	}

	handler := NewHealthHandler(
		cfg,
		handlermocks.NewMonitorQuerier().WithCurrentMetrics(&models.MetricsResponse{}),
		nil,
	)

	response := handler.buildHealthResponse(t.Context())
	if got := response["build_identity"]; got != "sha256:test-system-monitor" {
		t.Fatalf("build_identity = %v, want sha256:test-system-monitor", got)
	}
}

func TestHealthResponseServesTheLifecycleStartIdentity(t *testing.T) {
	t.Setenv("VROOLI_START_OPERATION_ID", "start-op-test")
	cfg, err := config.LoadFrom(func(key string) (string, bool) {
		return map[string]string{"API_PORT": "8080", "OLLAMA_BASE_URL": "http://127.0.0.1:1"}[key], key == "API_PORT" || key == "OLLAMA_BASE_URL"
	})
	if err != nil {
		t.Fatalf("load test config: %v", err)
	}
	handler := NewHealthHandler(cfg, handlermocks.NewMonitorQuerier().WithCurrentMetrics(&models.MetricsResponse{}), nil)
	response := handler.buildHealthResponse(t.Context())
	if got := response["start_operation_id"]; got != "start-op-test" {
		t.Fatalf("start_operation_id = %v, want start-op-test", got)
	}
	if _, ok := response["processor_active"]; !ok {
		t.Fatal("monitor-specific top-level fields must be kept for the UI and CLI")
	}
}

func TestParseHealthDependencyURL(t *testing.T) {
	tests := []struct {
		name    string
		value   string
		wantErr bool
	}{
		{name: "operator configured http", value: "http://nodered:1880"},
		{name: "operator configured https path", value: "https://ollama.example.test/api"},
		{name: "reject unsupported scheme", value: "file:///etc/passwd", wantErr: true},
		{name: "reject missing host", value: "http:///missing-host", wantErr: true},
		{name: "reject credentials", value: "http://user:secret@example.test", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := parseHealthDependencyURL(tt.value)
			if (err != nil) != tt.wantErr {
				t.Fatalf("parseHealthDependencyURL(%q) error = %v, wantErr %v", tt.value, err, tt.wantErr)
			}
		})
	}
}
