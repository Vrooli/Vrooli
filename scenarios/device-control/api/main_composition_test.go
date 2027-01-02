package main

import (
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/apihttp"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/schedule"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/module"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/server"
)

func requireSecurityHeaders(t *testing.T, header http.Header) {
	t.Helper()
	require.Equal(t, "max-age=31536000; includeSubDomains", header.Get("Strict-Transport-Security"))
	require.Equal(t, "nosniff", header.Get("X-Content-Type-Options"))
	require.Equal(t, "DENY", header.Get("X-Frame-Options"))
	require.Equal(t, "0", header.Get("X-XSS-Protection"))
}

func newPolicyCompositionRoot(t *testing.T) http.Handler {
	t.Helper()
	srv := server.New(
		server.Deps{Clock: schedule.System(), Logger: log.New(io.Discard, "", 0)},
		module.Module{
			Name: "policy-composition",
			Mount: func(r *mux.Router) {
				r.HandleFunc("/api/v1/ok", func(w http.ResponseWriter, _ *http.Request) {
					w.WriteHeader(http.StatusOK)
					_, _ = w.Write([]byte("ok"))
				}).Methods(http.MethodGet)
				r.HandleFunc("/api/v1/forbidden", func(w http.ResponseWriter, _ *http.Request) {
					http.Error(w, "forbidden", http.StatusForbidden)
				}).Methods(http.MethodGet)
				r.HandleFunc("/api/v1/test-mode", func(w http.ResponseWriter, r *http.Request) {
					if !database.IsTestMode(r.Context()) || database.TestLeaseID(r.Context()) != "lease-1" {
						http.Error(w, "missing test routing", http.StatusExpectationFailed)
						return
					}
					w.WriteHeader(http.StatusOK)
					_, _ = w.Write([]byte("test-mode:lease-1"))
				}).Methods(http.MethodGet)
				r.HandleFunc("/api/v1/identity", func(w http.ResponseWriter, r *http.Request) {
					principal, ok := identity.PrincipalFromContext(r.Context())
					if !ok {
						_, _ = w.Write([]byte("none"))
						return
					}
					_, _ = w.Write([]byte(principal.Source))
				}).Methods(http.MethodGet)
			},
		},
	)

	rootMux := http.NewServeMux()
	// External mounts (for example browser/devrouting) sit directly on rootMux
	// outside server.Handler() and before the API fallback route.
	rootMux.HandleFunc("/external/ok", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("external-ok"))
	})
	rootMux.HandleFunc("/external/failure", func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "upstream unavailable", http.StatusBadGateway)
	})
	rootMux.Handle("/", srv.Handler())

	lifecycle := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/lifecycle/closed" {
				http.Error(w, "service unavailable: lifecycle admission closed", http.StatusServiceUnavailable)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
	return productionHandler(rootMux, lifecycle)
}

func TestProductionHandlerSecurityHeadersCoverComposedPathsAndEarlyReturns(t *testing.T) {
	t.Setenv(apihttp.TestModeForceEnableEnv, "1")
	handler := newPolicyCompositionRoot(t)

	newRequest := func(method, target string) *http.Request {
		return httptest.NewRequest(method, target, nil)
	}

	tests := []struct {
		name       string
		request    func() *http.Request
		wantStatus int
		wantBody   string
	}{
		{
			name:       "api root success",
			request:    func() *http.Request { return newRequest(http.MethodGet, "/api/v1/ok") },
			wantStatus: http.StatusOK,
			wantBody:   "ok",
		},
		{
			name:       "api root forbidden error",
			request:    func() *http.Request { return newRequest(http.MethodGet, "/api/v1/forbidden") },
			wantStatus: http.StatusForbidden,
			wantBody:   "forbidden\n",
		},
		{
			name:       "api root router miss",
			request:    func() *http.Request { return newRequest(http.MethodGet, "/api/v1/missing") },
			wantStatus: http.StatusNotFound,
		},
		{
			name: "api root test-mode success",
			request: func() *http.Request {
				req := newRequest(http.MethodGet, "/api/v1/test-mode")
				req.Header.Set(apihttp.TestModeHeader, apihttp.TestModeValue)
				req.Header.Set(apihttp.TestLeaseHeader, "lease-1")
				return req
			},
			wantStatus: http.StatusOK,
			wantBody:   "test-mode:lease-1",
		},
		{
			name: "test-mode invalid lease early return",
			request: func() *http.Request {
				req := newRequest(http.MethodGet, "/api/v1/ok")
				req.Header.Set(apihttp.TestModeHeader, apihttp.TestModeValue)
				req.Header.Set(apihttp.TestLeaseHeader, "not valid")
				return req
			},
			wantStatus: http.StatusBadRequest,
		},
		{
			name: "test-mode websocket-only lease query early return",
			request: func() *http.Request {
				return newRequest(http.MethodGet, "/api/v1/ok?__vrooli_test_lease_id=lease-1")
			},
			wantStatus: http.StatusBadRequest,
		},
		{
			name:       "operator open same-origin fallback identity",
			request:    func() *http.Request { return newRequest(http.MethodGet, "/api/v1/identity") },
			wantStatus: http.StatusOK,
			wantBody:   string(identity.SourceUIFailOpen),
		},
		{
			name: "operator open same-origin websocket origin",
			request: func() *http.Request {
				req := newRequest(http.MethodGet, "/api/v1/identity")
				req.Host = "device.local"
				req.Header.Set("Origin", "http://device.local")
				return req
			},
			wantStatus: http.StatusOK,
			wantBody:   string(identity.SourceUIFailOpen),
		},
		{
			name: "operator open cross-origin passes without fallback identity",
			request: func() *http.Request {
				req := newRequest(http.MethodGet, "/api/v1/identity")
				req.Header.Set("Origin", "http://evil.example")
				return req
			},
			wantStatus: http.StatusOK,
			wantBody:   "none",
		},
		{
			name: "operator open preserves verified principal",
			request: func() *http.Request {
				req := newRequest(http.MethodGet, "/api/v1/identity")
				verified := identity.Principal{
					Kind: identity.ActorAgent, Subject: "agent-1", Verified: true,
					Source: identity.SourceAgentProvenance,
				}
				return req.WithContext(identity.WithPrincipal(req.Context(), verified))
			},
			wantStatus: http.StatusOK,
			wantBody:   string(identity.SourceAgentProvenance),
		},
		{
			name:       "external mount success",
			request:    func() *http.Request { return newRequest(http.MethodGet, "/external/ok") },
			wantStatus: http.StatusOK,
			wantBody:   "external-ok",
		},
		{
			name:       "external mount failure",
			request:    func() *http.Request { return newRequest(http.MethodGet, "/external/failure") },
			wantStatus: http.StatusBadGateway,
			wantBody:   "upstream unavailable\n",
		},
		{
			name:       "lifecycle admission early return",
			request:    func() *http.Request { return newRequest(http.MethodGet, "/lifecycle/closed") },
			wantStatus: http.StatusServiceUnavailable,
			wantBody:   "service unavailable: lifecycle admission closed\n",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, tc.request())
			require.Equal(t, tc.wantStatus, rec.Code)
			if tc.wantBody != "" {
				require.Equal(t, tc.wantBody, rec.Body.String())
			}
			requireSecurityHeaders(t, rec.Header())
		})
	}
}

func TestProductionHandlerPreservesResponseWriterCapabilities(t *testing.T) {
	t.Setenv(apihttp.TestModeForceEnableEnv, "")
	handler := productionHandler(
		http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, hijack := w.(http.Hijacker)
			_, flush := w.(http.Flusher)
			_, _ = fmt.Fprintf(w, "%t:%t", hijack, flush)
		}),
		func(next http.Handler) http.Handler { return next },
	)
	live := httptest.NewServer(handler)
	defer live.Close()

	response, err := live.Client().Get(live.URL + "/ws-probe")
	require.NoError(t, err)
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, response.StatusCode)
	require.Equal(t, "true:true", string(body))
	requireSecurityHeaders(t, response.Header)
}
