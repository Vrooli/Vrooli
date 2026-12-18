package handlers

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/config"
)

func TestMachineMutationOperatorGuard(t *testing.T) {
	tokenPath := filepath.Join(t.TempDir(), "local-session")
	if err := os.WriteFile(tokenPath, []byte("fixture-session-token\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("VROOLI_AUTH_PROVIDERS", "")
	t.Setenv("VROOLI_AUTH_MODE", "personal_local")
	t.Setenv("VROOLI_AUTH_LOCAL_TOKEN_FILE", tokenPath)
	h := &MetricsHandler{log: slog.Default()}

	anonymous := httptest.NewRequest(http.MethodPost, "/api/v1/machines/m1/rename", strings.NewReader(`{}`))
	anonymous.RemoteAddr = "127.0.0.1:43121"
	rec := httptest.NewRecorder()
	if h.requireMachineMutationOperator(rec, anonymous) {
		t.Fatal("anonymous mutation was admitted when a local session was configured")
	}
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous status = %d, want 401", rec.Code)
	}

	authenticated := httptest.NewRequest(http.MethodPost, "/api/v1/machines/m1/rename", strings.NewReader(`{}`))
	authenticated.RemoteAddr = "127.0.0.1:43121"
	authenticated.Header.Set("X-Vrooli-Local-Session", "fixture-session-token")
	rec = httptest.NewRecorder()
	if !h.requireMachineMutationOperator(rec, authenticated) {
		t.Fatalf("valid local session was refused: status=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestMachineMutationOperatorGuardFailsClosedOnBadConfig(t *testing.T) {
	t.Setenv("VROOLI_AUTH_PROVIDERS", "not-a-provider")
	h := &MetricsHandler{log: slog.Default()}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/machines/m1/forget", nil)
	rec := httptest.NewRecorder()
	if h.requireMachineMutationOperator(rec, req) {
		t.Fatal("invalid auth configuration left machine mutations open")
	}
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("invalid configuration status = %d, want 503", rec.Code)
	}
}

func TestMachineMutationGuardFailsClosedInProductionWithoutAuth(t *testing.T) {
	t.Setenv("VROOLI_AUTH_PROVIDERS", "")
	t.Setenv("VROOLI_AUTH_MODE", "")
	t.Setenv("VROOLI_AUTH_LOCAL_TOKEN_FILE", "")
	handler := &MetricsHandler{log: slog.Default(), config: &config.Config{Server: config.ServerConfig{Environment: "production"}}}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/machines/m1/forget", nil)
	rec := httptest.NewRecorder()
	if handler.requireMachineMutationOperator(rec, req) {
		t.Fatal("production machine mutation admitted without configured authorization")
	}
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("production no-auth status = %d, want 503", rec.Code)
	}
}
