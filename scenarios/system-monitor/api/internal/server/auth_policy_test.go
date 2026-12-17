package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"

	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/config"
)

type stubAuthProvider struct {
	source    identity.AuthSource
	principal identity.Principal
}

func (p stubAuthProvider) Source() identity.AuthSource { return p.source }

func (p stubAuthProvider) VerifyRequest(_ context.Context, r *http.Request) (identity.Principal, error) {
	if r.Header.Get("Authorization") != "Bearer fixture-token" {
		return identity.Principal{}, identity.NewFailure(identity.FailureMissing, p.source)
	}
	principal := p.principal
	if principal.Source == "" {
		principal.Source = p.source
	}
	principal.Verified = true
	return principal, nil
}

func authPolicyForPrincipal(principal identity.Principal) *apiAuthPolicy {
	cfg := authn.Config{Providers: []authn.Provider{stubAuthProvider{source: identity.SourceScenarioAuthenticator, principal: principal}}}
	return &apiAuthPolicy{cfg: cfg}
}

func TestClassifyAPIAuthRoute(t *testing.T) {
	cases := []struct {
		method, path string
		public       bool
		effect       apiAuthEffect
	}{
		{http.MethodGet, "/health", true, ""},
		{http.MethodGet, "/api/v1/health", true, ""},
		{http.MethodPost, "/api/v1/auth/hosted/account", true, ""},
		{http.MethodGet, "/api/v1/owner/alerts", true, ""},
		{http.MethodOptions, "/api/v1/metrics/current", true, ""},
		{http.MethodGet, "/api/v1/metrics/current", false, authEffectRead},
		{http.MethodPost, "/api/v1/machines/abc/rename", false, authEffectWrite},
		{http.MethodPost, "/api/v1/compute/preview", false, authEffectRead},
		{http.MethodPost, "/api/v1/maintenance/metrics/retention/apply", false, authEffectDestructive},
		{http.MethodPost, "/vrooli.system_monitor.v1.metrics.MetricsService/GetCurrentMetrics", false, authEffectRead},
		{http.MethodPost, "/vrooli.system_monitor.v1.settings.SettingsService/UpdateSettings", false, authEffectWrite},
		{http.MethodPost, "/vrooli.system_monitor.v1.maintenance.MaintenanceService/MetricsRetentionApply", false, authEffectDestructive},
		{http.MethodPost, "/vrooli.system_monitor.v1.maintenance.MaintenanceService/MetricsRetentionPreview", false, authEffectRead},
		{http.MethodPost, "/vrooli.system_monitor.v1.capacity.CapacityService/SetCapacityPolicy", false, authEffectWrite},
		{http.MethodPost, "/vrooli.system_monitor.v1.scripts.ScriptsService/ExecuteScript", false, authEffectWrite},
		{http.MethodPost, "/vrooli.system_monitor.v1.alerts.AlertsService/ListAlerts", false, authEffectRead},
		{http.MethodPost, "/vrooli.system_monitor.v1.unknown.Service/DoThing", false, authEffectWrite},
	}
	for _, tc := range cases {
		r := httptest.NewRequest(tc.method, tc.path, nil)
		got := classifyAPIAuthRoute(r)
		if got.public != tc.public || got.effect != tc.effect {
			t.Fatalf("%s %s = %+v, want public=%t effect=%q", tc.method, tc.path, got, tc.public, tc.effect)
		}
	}
}

func TestAPIAuthPolicyKeepsLocalDevelopmentOpen(t *testing.T) {
	policy := &apiAuthPolicy{production: false}
	next := policy.middleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }))
	rec := httptest.NewRecorder()
	next.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/metrics/current", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("development read status = %d, want 200", rec.Code)
	}
}

func TestAPIAuthPolicyRequiresLocalDesktopSession(t *testing.T) {
	tokenPath := filepath.Join(t.TempDir(), "local-session")
	if err := os.WriteFile(tokenPath, []byte("fixture-session-token\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("VROOLI_AUTH_PROVIDERS", "")
	t.Setenv("VROOLI_AUTH_MODE", "personal_local")
	t.Setenv("VROOLI_AUTH_LOCAL_TOKEN_FILE", tokenPath)
	policy := newAPIAuthPolicy(&config.Config{}, nil)
	handlerSawPrincipal := false
	next := policy.middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, ok := identity.PrincipalFromContext(r.Context()); ok {
			handlerSawPrincipal = true
		}
		w.WriteHeader(http.StatusOK)
	}))

	anonymous := httptest.NewRecorder()
	next.ServeHTTP(anonymous, httptest.NewRequest(http.MethodGet, "/api/v1/metrics/current", nil))
	if anonymous.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous read status = %d, want 401", anonymous.Code)
	}

	authenticated := httptest.NewRequest(http.MethodGet, "/api/v1/metrics/current", nil)
	authenticated.RemoteAddr = "127.0.0.1:43121"
	authenticated.Header.Set("X-Vrooli-Local-Session", "fixture-session-token")
	rec := httptest.NewRecorder()
	next.ServeHTTP(rec, authenticated)
	if rec.Code != http.StatusOK {
		t.Fatalf("authenticated read status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
	if !handlerSawPrincipal {
		t.Fatal("authorized handler did not receive a verified principal")
	}

	// The local desktop operator is the machine owner and may use write and
	// destructive operations without coarse capability scopes.
	mutation := httptest.NewRequest(http.MethodPost, "/vrooli.system_monitor.v1.maintenance.MaintenanceService/MetricsRetentionApply", nil)
	mutation.RemoteAddr = "127.0.0.1:43121"
	mutation.Header.Set("X-Vrooli-Local-Session", "fixture-session-token")
	mutation.Header.Set("Content-Type", "application/json")
	mutationRec := httptest.NewRecorder()
	next.ServeHTTP(mutationRec, mutation)
	if mutationRec.Code != http.StatusOK {
		t.Fatalf("local destructive mutation status = %d, want 200 (body %s)", mutationRec.Code, mutationRec.Body.String())
	}

	// Health probes stay public.
	health := httptest.NewRecorder()
	next.ServeHTTP(health, httptest.NewRequest(http.MethodGet, "/health", nil))
	if health.Code != http.StatusOK {
		t.Fatalf("health status = %d, want 200", health.Code)
	}
}

func TestAPIAuthPolicyEnforcesManifestCapabilities(t *testing.T) {
	readOnly := authPolicyForPrincipal(identity.Principal{
		Kind: identity.ActorHuman, Subject: "operator", ExpiresAt: time.Now().Add(time.Hour),
		Scopes: []string{systemMonitorRead},
	})
	next := readOnly.middleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }))

	read := httptest.NewRequest(http.MethodGet, "/api/v1/metrics/current", nil)
	read.Header.Set("Authorization", "Bearer fixture-token")
	rec := httptest.NewRecorder()
	next.ServeHTTP(rec, read)
	if rec.Code != http.StatusOK {
		t.Fatalf("read-scoped principal read status = %d, want 200", rec.Code)
	}

	write := httptest.NewRequest(http.MethodPost, "/vrooli.system_monitor.v1.settings.SettingsService/UpdateSettings", nil)
	write.Header.Set("Authorization", "Bearer fixture-token")
	writeRec := httptest.NewRecorder()
	next.ServeHTTP(writeRec, write)
	if writeRec.Code != http.StatusForbidden {
		t.Fatalf("read-scoped principal write status = %d, want 403", writeRec.Code)
	}

	writer := authPolicyForPrincipal(identity.Principal{
		Kind: identity.ActorHuman, Subject: "operator", ExpiresAt: time.Now().Add(time.Hour),
		Scopes: []string{systemMonitorRead, systemMonitorWrite},
	})
	writeNext := writer.middleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }))
	write.Header.Set("Authorization", "Bearer fixture-token")
	writeRec = httptest.NewRecorder()
	writeNext.ServeHTTP(writeRec, write)
	if writeRec.Code != http.StatusOK {
		t.Fatalf("write-scoped principal write status = %d, want 200", writeRec.Code)
	}

	// Retention apply is destructive and refuses a write-only session.
	apply := httptest.NewRequest(http.MethodPost, "/vrooli.system_monitor.v1.maintenance.MaintenanceService/MetricsRetentionApply", nil)
	apply.Header.Set("Authorization", "Bearer fixture-token")
	applyRec := httptest.NewRecorder()
	writeNext.ServeHTTP(applyRec, apply)
	if applyRec.Code != http.StatusForbidden {
		t.Fatalf("write-only destructive status = %d, want 403", applyRec.Code)
	}

	destructive := authPolicyForPrincipal(identity.Principal{
		Kind: identity.ActorHuman, Subject: "operator", ExpiresAt: time.Now().Add(time.Hour),
		Scopes: []string{systemMonitorDestructive},
	})
	destructiveNext := destructive.middleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }))
	applyRec = httptest.NewRecorder()
	destructiveNext.ServeHTTP(applyRec, apply)
	if applyRec.Code != http.StatusOK {
		t.Fatalf("destructive-scoped principal apply status = %d, want 200", applyRec.Code)
	}
}

func TestAPIAuthPolicyFailsClosedInProductionWithoutProviders(t *testing.T) {
	t.Setenv("VROOLI_AUTH_PROVIDERS", "")
	t.Setenv("VROOLI_AUTH_MODE", "")
	t.Setenv("VROOLI_AUTH_LOCAL_TOKEN_FILE", "")
	policy := newAPIAuthPolicy(&config.Config{Server: config.ServerConfig{Environment: "production"}}, nil)
	next := policy.middleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }))

	rec := httptest.NewRecorder()
	next.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/metrics/current", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("production no-auth read status = %d, want 503", rec.Code)
	}

	health := httptest.NewRecorder()
	next.ServeHTTP(health, httptest.NewRequest(http.MethodGet, "/api/v1/health", nil))
	if health.Code != http.StatusOK {
		t.Fatalf("production health probe status = %d, want 200", health.Code)
	}
}

func TestAPIAuthPolicyFailsClosedOnInvalidConfiguration(t *testing.T) {
	t.Setenv("VROOLI_AUTH_PROVIDERS", "not-a-provider")
	policy := newAPIAuthPolicy(&config.Config{}, nil)
	next := policy.middleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }))

	rec := httptest.NewRecorder()
	next.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/metrics/current", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("invalid auth configuration status = %d, want 503", rec.Code)
	}
	if rec.Body.Len() == 0 {
		t.Fatal("invalid auth configuration produced an empty error body")
	}
}
