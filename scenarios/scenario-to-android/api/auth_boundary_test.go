package main

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/vrooli/api-core/identity"
)

func TestAndroidDeploymentRoutesRequireScopedCapabilities(t *testing.T) {
	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	read := requireAndroidCapability("scenario-to-android:read", next)
	write := requireAndroidCapability("scenario-to-android:write", next)
	readOnly := identity.Principal{Kind: identity.ActorService, Subject: "dm", Verified: true, Scopes: []string{"scenario-to-android:read"}}

	for _, tc := range []struct {
		name      string
		handler   http.Handler
		principal *identity.Principal
		want      int
	}{
		{name: "anonymous denied", handler: read, want: http.StatusForbidden},
		{name: "scoped read allowed", handler: read, principal: &readOnly, want: http.StatusNoContent},
		{name: "read scope cannot write", handler: write, principal: &readOnly, want: http.StatusForbidden},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			if tc.principal != nil {
				req = req.WithContext(identity.WithPrincipal(req.Context(), *tc.principal))
			}
			recorder := httptest.NewRecorder()
			tc.handler.ServeHTTP(recorder, req)
			if recorder.Code != tc.want {
				t.Fatalf("status=%d want %d", recorder.Code, tc.want)
			}
		})
	}
}

func TestAndroidArtifactReadAllowsOnlyLocalProducerOrScopedRemoteCaller(t *testing.T) {
	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	read := requireAndroidArtifactRead(next)
	readOnly := identity.Principal{Kind: identity.ActorService, Subject: "dc", Verified: true, Scopes: []string{"scenario-to-android:read"}}

	for _, tc := range []struct {
		name      string
		remote    string
		proxy     string
		principal *identity.Principal
		want      int
	}{
		{name: "loopback producer", remote: "127.0.0.1:3210", want: http.StatusNoContent},
		{name: "ipv6 loopback producer", remote: "[::1]:3210", want: http.StatusNoContent},
		{name: "network caller denied", remote: "198.51.100.2:3210", want: http.StatusForbidden},
		{name: "network caller with read capability", remote: "198.51.100.2:3210", principal: &readOnly, want: http.StatusNoContent},
		{name: "UI proxy rejected even on loopback", remote: "127.0.0.1:3210", proxy: "scenario-to-android", want: http.StatusForbidden},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			req.RemoteAddr = tc.remote
			if tc.proxy != "" {
				req.Header.Set("X-Vrooli-Scenario-UI-Proxy", tc.proxy)
			}
			if tc.principal != nil {
				req = req.WithContext(identity.WithPrincipal(req.Context(), *tc.principal))
			}
			recorder := httptest.NewRecorder()
			read.ServeHTTP(recorder, req)
			if recorder.Code != tc.want {
				t.Fatalf("status=%d want %d", recorder.Code, tc.want)
			}
		})
	}
}

func TestAndroidArtifactMetadataAndAPKRoutesShareReadBoundary(t *testing.T) {
	apiHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Artifact-Route", r.URL.Path)
		w.WriteHeader(http.StatusNoContent)
	})
	mux := http.NewServeMux()
	registerAndroidArtifactRoutes(mux, apiHandler)

	for _, route := range []string{"/api/v1/android/artifacts/metadata", "/api/v1/android/artifacts/apk"} {
		t.Run(route, func(t *testing.T) {
			remote := httptest.NewRequest(http.MethodGet, route, nil)
			remote.RemoteAddr = "198.51.100.4:4321"
			denied := httptest.NewRecorder()
			mux.ServeHTTP(denied, remote)
			if denied.Code != http.StatusForbidden {
				t.Fatalf("remote anonymous request status=%d, want %d", denied.Code, http.StatusForbidden)
			}

			local := httptest.NewRequest(http.MethodGet, route, nil)
			local.RemoteAddr = "127.0.0.1:4321"
			allowed := httptest.NewRecorder()
			mux.ServeHTTP(allowed, local)
			if allowed.Code != http.StatusNoContent || allowed.Header().Get("X-Artifact-Route") != route {
				t.Fatalf("local request response status=%d route=%q", allowed.Code, allowed.Header().Get("X-Artifact-Route"))
			}
		})
	}
}
