package main

import (
	"bytes"
	"log"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/storage"

	accessH "personal-planner/handlers/access"
	"personal-planner/internal/module"
)

func plannerConfiguredHandlerForTest(t *testing.T, mode, authMode string, handler http.Handler) http.Handler {
	t.Helper()
	selected, authConfig, err := plannerAccessConfiguration(func(key string) string {
		if key == "VROOLI_AUTH_MODE" {
			return authMode
		}
		return ""
	})
	require.NoError(t, err)
	require.Equal(t, mode, selected)
	config := plannerServerConfiguration(selected, authConfig, handler)
	return authn.Middleware(*config.Authentication)(config.Handler)
}

func TestPlannerHTTPBoundaryRecoversBeforeWritingAndKeepsQueriesOutOfLogs(t *testing.T) {
	t.Setenv("PERSONAL_PLANNER_NOTIFICATION_URL", "")
	t.Setenv("PERSONAL_PLANNER_GOOGLE_CLIENT_ID", "")
	var logs bytes.Buffer
	runtimeHandler, cleanup, err := plannerRuntime(t.Context(), filepath.Join(t.TempDir(), "workspaces"),
		storage.Paths{}, log.New(&logs, "", 0), module.Module{
			Name: "fixture-session",
			Mount: func(r *mux.Router) {
				r.HandleFunc(accessH.StatusPath, func(http.ResponseWriter, *http.Request) {
					panic("fixture failure")
				})
			},
		})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, cleanup()) })
	handler := plannerConfiguredHandlerForTest(t, personalLocalMode, personalLocalMode, runtimeHandler)

	request := func(path string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, path+"?value=fixture-query-value", nil)
		req.RemoteAddr = "127.0.0.1:43210"
		req.Host = "127.0.0.1:16000"
		handler.ServeHTTP(rec, req)
		require.Equal(t, "nosniff", rec.Header().Get("X-Content-Type-Options"))
		require.Equal(t, "DENY", rec.Header().Get("X-Frame-Options"))
		return rec
	}

	failed := request(accessH.StatusPath)
	require.Equal(t, http.StatusInternalServerError, failed.Code)
	require.JSONEq(t, `{"error":"internal server error"}`, failed.Body.String())
	require.Equal(t, http.StatusOK, request("/health").Code)
	require.Contains(t, logs.String(), "fixture failure")
	require.Contains(t, logs.String(), "[GET] /health ")
	require.NotContains(t, logs.String(), "fixture-query-value")
}

// TestPlannerConfiguredHandlerSecurityHeaders proves the production handler
// root stamps the baseline security policy on denials before the workspace
// gate, service responses, and error responses, and that it adds no CORS
// permission.
func TestPlannerConfiguredHandlerSecurityHeaders(t *testing.T) {
	assertBaseline := func(t *testing.T, rec *httptest.ResponseRecorder) {
		t.Helper()
		for name, want := range map[string]string{
			"Strict-Transport-Security": "max-age=31536000; includeSubDomains",
			"X-Content-Type-Options":    "nosniff",
			"X-Frame-Options":           "DENY",
			"X-XSS-Protection":          "0",
		} {
			require.Equal(t, want, rec.Header().Get(name), name)
		}
		for _, name := range []string{"Access-Control-Allow-Origin", "Access-Control-Allow-Credentials", "Access-Control-Allow-Methods", "Access-Control-Allow-Headers"} {
			require.Empty(t, rec.Header().Get(name), name)
		}
	}

	for _, tc := range []struct {
		name       string
		inner      http.Handler
		remoteAddr string
		host       string
		wantStatus int
		wantBody   string
	}{
		{
			name: "denial before workspace gate",
			inner: http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
				t.Fatal("denied request reached the runtime")
			}),
			remoteAddr: "192.0.2.10:43210",
			host:       "public.example.test",
			wantStatus: http.StatusForbidden,
		},
		{
			name: "service response",
			inner: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte("ok"))
			}),
			remoteAddr: "127.0.0.1:43210",
			host:       "127.0.0.1:16000",
			wantStatus: http.StatusOK,
			wantBody:   "ok",
		},
		{
			name:       "handler without write",
			inner:      http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}),
			remoteAddr: "127.0.0.1:43210",
			host:       "127.0.0.1:16000",
			wantStatus: http.StatusOK,
		},
		{
			name: "error response",
			inner: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				http.Error(w, "fixture error", http.StatusNotFound)
			}),
			remoteAddr: "127.0.0.1:43210",
			host:       "127.0.0.1:16000",
			wantStatus: http.StatusNotFound,
			wantBody:   "fixture error",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			handler := plannerConfiguredHandlerForTest(t, personalLocalMode, personalLocalMode, tc.inner)
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodGet, "/probe", nil)
			req.RemoteAddr = tc.remoteAddr
			req.Host = tc.host
			handler.ServeHTTP(rec, req)
			require.Equal(t, tc.wantStatus, rec.Code)
			require.Contains(t, rec.Body.String(), tc.wantBody)
			assertBaseline(t, rec)
		})
	}
}
