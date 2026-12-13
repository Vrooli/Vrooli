//nolint:goconst // test data deliberately reuses stable scenario fixtures.
package scenario

import (
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	testkitgo "github.com/vrooli/repo-contract-go/repocontracttest"
)

func TestEvaluateHealth(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	ports := map[string]int{"API_PORT": extractPort(t, server.URL)}
	health := &HealthConfig{
		Checks: []HealthCheck{
			{
				Name:     "api",
				Type:     "http",
				Target:   "http://127.0.0.1:${API_PORT}/health",
				Critical: true,
				Timeout:  1000,
			},
		},
	}

	if got := EvaluateHealth(health, ports); got != "healthy" {
		t.Fatalf("EvaluateHealth = %q, want healthy", got)
	}
	if got := EvaluateHealth(nil, ports); got != "running" {
		t.Fatalf("EvaluateHealth(nil) = %q, want running", got)
	}
}

func TestReadServicePromotesTopLevelHealthConfig(t *testing.T) {
	root := t.TempDir()
	servicePath := filepath.Join(root, "service.json")
	testkitgo.WriteJSON(t, servicePath, ServiceManifest{
		Version: "1.0.0",
		Service: ServiceMetadata{Name: "alpha"},
		Health: &HealthConfig{
			Checks: []HealthCheck{{
				Name:     "api",
				Type:     "http",
				Target:   "http://127.0.0.1:${API_PORT}/health",
				Critical: true,
			}},
		},
		Lifecycle: Lifecycle{
			Version: "2.0.0",
		},
	})

	manifest, err := ReadService(servicePath)
	if err != nil {
		t.Fatalf("ReadService: %v", err)
	}
	if manifest.Lifecycle.Health == nil {
		t.Fatalf("expected lifecycle health to be promoted from top-level health")
	}
	if manifest.HealthConfig() == nil {
		t.Fatalf("expected HealthConfig helper to return promoted health")
	}
	if got := manifest.HealthConfig().Checks[0].Target; got != "http://127.0.0.1:${API_PORT}/health" {
		t.Fatalf("health target = %q", got)
	}
}

func TestHealthConfigFallsBackToTopLevelHealth(t *testing.T) {
	topLevel := &HealthConfig{Description: "top-level"}
	manifest := ServiceManifest{Health: topLevel}

	if got := manifest.HealthConfig(); got != topLevel {
		t.Fatalf("HealthConfig fallback = %+v, want %+v", got, topLevel)
	}
}

func TestEvaluateHealthDetectsDegradedAndUnhealthyStates(t *testing.T) {
	healthyServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer healthyServer.Close()

	failingServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer failingServer.Close()

	degraded := &HealthConfig{
		Checks: []HealthCheck{
			{
				Name:     "api",
				Type:     "http",
				Target:   healthyServer.URL,
				Critical: true,
				Timeout:  1000,
			},
			{
				Name:     "ui",
				Type:     "http",
				Target:   failingServer.URL,
				Critical: false,
				Timeout:  1000,
			},
		},
	}
	if got := EvaluateHealth(degraded, nil); got != "degraded" {
		t.Fatalf("EvaluateHealth(degraded) = %q, want degraded", got)
	}

	unhealthy := &HealthConfig{
		Checks: []HealthCheck{
			{
				Name:     "custom",
				Type:     "unsupported",
				Critical: true,
			},
		},
	}
	if got := EvaluateHealth(unhealthy, nil); got != "unhealthy" {
		t.Fatalf("EvaluateHealth(unhealthy) = %q, want unhealthy", got)
	}
}

func TestPerformHealthCheckPostgresTarget(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("Listen: %v", err)
	}
	defer listener.Close()

	address := listener.Addr().String()
	check := HealthCheck{
		Name:    "db",
		Type:    "postgres",
		Target:  fmt.Sprintf("postgres://user:pass@%s/example", address),
		Timeout: 1000,
	}

	if err := PerformHealthCheck(check, nil); err != nil {
		t.Fatalf("PerformHealthCheck postgres: %v", err)
	}
}

func TestPerformHealthCheckRejectsInvalidHTTPURL(t *testing.T) {
	check := HealthCheck{
		Name:   "api",
		Type:   "http",
		Target: "http://[::1",
	}

	if err := PerformHealthCheck(check, nil); err == nil {
		t.Fatalf("expected invalid URL to fail health check")
	}
}

func TestExpandHealthTargetAndParsePostgresAddress(t *testing.T) {
	expanded, err := ExpandHealthTarget("http://127.0.0.1:${API_PORT}/health?ui=$UI_PORT", map[string]int{
		"API_PORT": 18080,
		"UI_PORT":  38080,
	})
	if err != nil {
		t.Fatalf("ExpandHealthTarget: %v", err)
	}
	if expanded != "http://127.0.0.1:18080/health?ui=38080" {
		t.Fatalf("expanded target = %q", expanded)
	}

	tests := []struct {
		name   string
		target string
		want   string
	}{
		{name: "empty", target: "", want: ""},
		{name: "dsn", target: "postgres://user:pass@db.example.com:5440/app", want: "db.example.com:5440"},
		{name: "hostport", target: "127.0.0.1:5433", want: "127.0.0.1:5433"},
		{name: "no port in dsn", target: "postgresql://user:pass@db.example.com/app", want: "db.example.com:5432"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := parsePostgresAddress(tc.target)
			if err != nil {
				t.Fatalf("parsePostgresAddress(%q): %v", tc.target, err)
			}
			if got != tc.want {
				t.Fatalf("parsePostgresAddress(%q) = %q, want %q", tc.target, got, tc.want)
			}
		})
	}

	if _, err := parsePostgresAddress("[::1"); err == nil {
		t.Fatalf("expected invalid host:port input to return an error")
	}
}

func TestHealthConfigPrefersLifecycleHealth(t *testing.T) {
	topLevel := &HealthConfig{Description: "top-level"}
	lifecycle := &HealthConfig{Description: "lifecycle"}
	manifest := ServiceManifest{
		Health: topLevel,
		Lifecycle: Lifecycle{
			Health: lifecycle,
		},
	}

	if got := manifest.HealthConfig(); got != lifecycle {
		t.Fatalf("HealthConfig should prefer lifecycle health, got %+v", got)
	}
}
