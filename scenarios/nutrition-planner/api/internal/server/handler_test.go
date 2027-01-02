package server_test

import (
	"context"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/filerouting"
	"github.com/vrooli/api-core/schedule"
	"github.com/vrooli/api-core/storage"
	_ "modernc.org/sqlite"

	diagnosticsH "nutrition-planner/handlers/diagnostics"
	healthH "nutrition-planner/handlers/health"
	"nutrition-planner/internal/modules"
	"nutrition-planner/internal/server"
	"nutrition-planner/internal/workspace"
)

type headersPinger struct{}

func (headersPinger) PingContext(context.Context) error { return nil }

func newProductionHandler(t *testing.T) (http.Handler, string) {
	t.Helper()
	db, err := database.Open(t.Context(), database.Config{
		Driver:       database.DriverSQLite,
		Scenario:     "nutrition-planner",
		DSN:          filepath.Join(t.TempDir(), "headers.db"),
		MaxOpenConns: 1,
		MaxIdleConns: 1,
	})
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	require.NoError(t, modules.InitializeDatabase(t.Context(), db))

	clock := schedule.System()
	repo := workspace.NewSQLiteRepository(db, clock)
	_, err = repo.Create(t.Context(), workspace.Workspace{
		ID: "ws-headers", Name: "Headers", OwnerSubject: workspace.LocalOwnerSubject,
	})
	require.NoError(t, err)

	handler := server.NewHTTPHandler(
		db,
		filerouting.New(storage.Paths{}),
		server.Deps{Clock: clock, Logger: log.New(io.Discard, "", 0)},
		healthH.Module(headersPinger{}, "nutrition-planner-api", "1.0.0"),
		diagnosticsH.Module(db, workspace.NewService(repo), nil, diagnosticsH.Config{Clock: clock}),
	)
	return handler, "ws-headers"
}

func requireBaselineSecurityHeaders(t *testing.T, rec *httptest.ResponseRecorder) {
	t.Helper()
	want := map[string]string{
		"X-Content-Type-Options":    "nosniff",
		"X-Frame-Options":           "DENY",
		"X-XSS-Protection":          "0",
		"Strict-Transport-Security": "max-age=31536000; includeSubDomains",
	}
	for name, value := range want {
		values := rec.Header().Values(name)
		require.Len(t, values, 1, "%s must be stamped exactly once", name)
		require.Equal(t, value, values[0], name)
	}
}

func requireNoCORSHeaders(t *testing.T, rec *httptest.ResponseRecorder) {
	t.Helper()
	for _, name := range []string{
		"Access-Control-Allow-Origin",
		"Access-Control-Allow-Credentials",
		"Access-Control-Allow-Methods",
		"Access-Control-Allow-Headers",
	} {
		require.Empty(t, rec.Header().Values(name), "%s must stay absent", name)
	}
}

func TestProductionHandlerAppliesSecurityHeadersAtBoundary(t *testing.T) {
	handler, workspaceID := newProductionHandler(t)
	evilOrigin := map[string]string{
		"Origin":         "https://evil.example",
		"Sec-Fetch-Site": "cross-site",
	}
	evilPreflight := map[string]string{
		"Origin":                        "https://evil.example",
		"Sec-Fetch-Site":                "cross-site",
		"Access-Control-Request-Method": "GET",
	}
	evilTestMode := map[string]string{
		"Origin":             "https://evil.example",
		"Sec-Fetch-Site":     "cross-site",
		"X-Vrooli-Test-Mode": "1",
	}
	remoteForwarded := map[string]string{
		"X-Forwarded-For":   "203.0.113.10",
		"X-Forwarded-Host":  "nooch.example.com",
		"X-Forwarded-Proto": "https",
	}

	cases := []struct {
		name       string
		method     string
		path       string
		headers    map[string]string
		remoteAddr string
		wantStatus int
	}{
		{
			name: "health succeeds", method: http.MethodGet, path: "/health",
			wantStatus: http.StatusOK,
		},
		{
			name: "diagnostics succeeds", method: http.MethodGet,
			path: "/api/v1/diagnostics?workspace_id=" + workspaceID,
			wantStatus: http.StatusOK,
		},
		{
			name: "diagnostics missing parameter errors", method: http.MethodGet,
			path: "/api/v1/diagnostics",
			wantStatus: http.StatusBadRequest,
		},
		{
			name: "unmatched route errors", method: http.MethodGet,
			path: "/api/v1/not-a-route",
			wantStatus: http.StatusNotFound,
		},
		{
			name: "cross-origin browser request rejected", method: http.MethodGet,
			path: "/api/v1/calendar-target", headers: evilOrigin,
			wantStatus: http.StatusForbidden,
		},
		{
			name: "cross-origin preflight rejected", method: http.MethodOptions,
			path: "/api/v1/calendar-target", headers: evilPreflight,
			wantStatus: http.StatusForbidden,
		},
		{
			name: "cross-origin test-mode request rejected", method: http.MethodGet,
			path: "/api/v1/calendar-target", headers: evilTestMode,
			wantStatus: http.StatusForbidden,
		},
		{
			name: "remote anonymous request rejected", method: http.MethodGet,
			path: "/api/v1/calendar-target", headers: remoteForwarded,
			remoteAddr: "203.0.113.10:4000", wantStatus: http.StatusUnauthorized,
		},
		{
			name: "public health cross-origin response", method: http.MethodGet,
			path: "/health", headers: map[string]string{
				"Origin":         "https://evil.example",
				"Sec-Fetch-Site": "cross-site",
			},
			wantStatus: http.StatusOK,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			remoteAddr := tc.remoteAddr
			if remoteAddr == "" {
				remoteAddr = "127.0.0.1:4000"
			}
			req := httptest.NewRequest(tc.method, tc.path, nil)
			req.RemoteAddr = remoteAddr
			req.Host = "127.0.0.1:8080"
			for name, value := range tc.headers {
				req.Header.Set(name, value)
			}
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)

			require.Equal(t, tc.wantStatus, rec.Code, strings.TrimSpace(rec.Body.String()))
			requireBaselineSecurityHeaders(t, rec)
			requireNoCORSHeaders(t, rec)
		})
	}
}
