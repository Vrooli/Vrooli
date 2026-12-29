package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/provenance"
	sessionsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/web-console/v1/sessions/sessions_v1connect"
	sessionsH "web-console/handlers/sessions"
	"web-console/internal/events"
	"web-console/internal/metrics"
	"web-console/internal/ptyfake"
	"web-console/internal/sessionstore"
	"web-console/session"
)

func TestLocalWorkspaceAccess(t *testing.T) {
	for _, tc := range []struct {
		path, key, value string
		allow            bool
	}{
		{browserTargetsPath, "", "", true},
		{deviceTargetsPath, "", "", true},
		{browserExtensionsPath, "", "", true},
		{browserExtensionsPath, "Sec-Fetch-Site", "cross-site", false},
		{"/api/v1/desktop-bridge/", "", "", true},
		{"/api/v1/desktop-bridge/", "X-Forwarded-For", "192.0.2.1", false},
		{"/api/v1/desktop-bridge/", "Sec-Fetch-Site", "cross-site", false},
		{"/api/v1/browser/pane/pair", "", "", true},
		{chromeHostsPath + "/offer", "", "", true},
		{chromeHostsPath + "/open-extension", "", "", true},
		{chromeHostsPath + "/open-extension", "Sec-Fetch-Site", "cross-site", false},
		{chromeHostsPath + "/open-extension", "Origin", "https://example.org", false},
		{chromeHostsPath + "/tabs", "", "", false},
		{chromeHostsPath + "/pending", "", "", false},
		{chromeHostsPath + "/access", "", "", true},
		{chromeHostsPath + "/access", "Sec-Fetch-Site", "cross-site", false},
		{chromeHostsPath + "/offer", "Origin", "https://example.org", false},
		{"/api/v1/browser/stream", "", "", true},
		{"/api/v1/browser/stream", "Origin", "http://localhost:4001", false},
		{"/api/v1/browser/stream", "Origin", "", false},
		{"/api/v1/browser/stream", "Sec-Fetch-Site", "cross-site", false},
		{"/api/v1/browser/stream", "Upgrade", "", false},
		{browserTargetsPath, "Sec-Fetch-Site", "", false},
		{"/api/v1/credentials", "", "", false},
		{browserTargetsPath, workspaceProof, "bad", false},
		{browserTargetsPath, "X-Forwarded-Host", "localhost:4001", false},
		{browserTargetsPath, "X-Forwarded-For", "192.0.2.1", false},
		{browserTargetsPath, "CF-Connecting-IP", "192.0.2.1", false},
		{browserTargetsPath, "Origin", "https://example.org", false},
		{browserTargetsPath, "Sec-Fetch-Site", "cross-site", false},
		{browserTargetsPath, "Authorization", "Bearer invalid", false},
	} {
		t.Run(tc.path+tc.key, func(t *testing.T) {
			router := mux.NewRouter()
			router.Use(localWorkspaceAccess("4000", "proof", "owner"))
			router.HandleFunc(tc.path, func(w http.ResponseWriter, r *http.Request) {
				p, ok := identity.PrincipalFromContext(r.Context())
				if ok != tc.allow || (ok && p.Subject != "owner") || r.Header.Get(workspaceProof) != "" {
					t.Fatal("unexpected local access or retained proof")
				}
				w.WriteHeader(204)
			})
			r := httptest.NewRequest("POST", tc.path, nil)
			r.RemoteAddr = "127.0.0.1:1234"
			r.Header.Set(workspaceProof, "proof")
			r.Header.Set("X-Forwarded-Host", "localhost:4000")
			r.Header.Set("Sec-Fetch-Site", "same-origin")
			r.Header.Set("Origin", "http://localhost:4000")
			if tc.path == "/api/v1/browser/stream" {
				r.Method = "GET"
				r.Header.Set("Connection", "Upgrade")
				r.Header.Set("Upgrade", "websocket")
				r.Header.Del("Sec-Fetch-Site")
			}
			if tc.key != "" {
				r.Header.Set(tc.key, tc.value)
			}
			w := httptest.NewRecorder()
			router.ServeHTTP(w, r)
			if w.Code != 204 {
				t.Fatal(w.Code)
			}
		})
	}
}

type browserAccountFixture struct{ subject string }

func (browserAccountFixture) Source() identity.AuthSource { return identity.SourceCloudflareAccess }
func (f browserAccountFixture) VerifyRequest(context.Context, *http.Request) (identity.Principal, error) {
	return identity.Principal{Subject: f.subject, Source: f.Source(), Kind: identity.ActorHuman, Verified: true, ExpiresAt: time.Now().Add(time.Hour)}, nil
}

func TestBrowserWorkspaceVerifiedAccountPrecedesLocalProof(t *testing.T) {
	for _, subject := range []string{"verified-user", "other-user"} {
		t.Run(subject, func(t *testing.T) {
			env := map[string]string{
				"VROOLI_SCENARIO":            "web-console",
				"VROOLI_AUTH_OWNER_BINDINGS": `[{"source":"cloudflare_access","subject":"verified-user","canonical_subject":"existing-owner","scopes":["web-console:read"],"resources":["web-console"]}]`,
			}
			cfg, err := authn.FromEnvironment(func(k string) string { return env[k] })
			if err != nil {
				t.Fatal(err)
			}
			cfg.Providers = []authn.Provider{browserAccountFixture{subject}}
			router := mux.NewRouter()
			router.Use(localWorkspaceAccess("4000", "proof", "existing-owner"))
			router.HandleFunc(browserTargetsPath, func(w http.ResponseWriter, r *http.Request) {
				p, err := authn.RequireIndependentHuman(r.Context())
				if err != nil || !validPaneHuman(p) || p.Source != identity.SourceCloudflareAccess {
					t.Fatalf("verified account lost: %+v %v", p, err)
				}
				_, readErr := authn.RequireCapability(r.Context(), "web-console:read")
				_, writeErr := authn.RequireCapability(r.Context(), "web-console:write")
				wantOwner := subject
				if subject == "verified-user" {
					wantOwner = "existing-owner"
				}
				if p.OwnerSubject() != wantOwner || (readErr == nil) != (subject == "verified-user") || writeErr == nil {
					t.Fatalf("unexpected account or scopes: %+v", p)
				}
				w.WriteHeader(http.StatusNoContent)
			})
			r := httptest.NewRequest(http.MethodGet, browserTargetsPath, nil)
			r.RemoteAddr = "127.0.0.1:1234"
			r.Header.Set(workspaceProof, "proof")
			r.Header.Set("X-Forwarded-Host", "localhost:4000")
			r.Header.Set("Sec-Fetch-Site", "same-origin")
			r.Header.Set("Origin", "http://localhost:4000")
			w := httptest.NewRecorder()
			authn.Middleware(cfg)(webConsoleUIAvailabilityFallback(router)).ServeHTTP(w, r)
			if w.Code != http.StatusNoContent {
				t.Fatal(w.Code)
			}
		})
	}
}

func TestBrowserPaneRejectsSyntheticOperatorRegardlessOfExpiry(t *testing.T) {
	if validPaneHuman(identity.Principal{Kind: identity.ActorHuman, Subject: "existing-owner", Source: identity.SourceUIFailOpen, Verified: true, ExpiresAt: time.Now().Add(time.Hour)}) {
		t.Fatal("UI availability fallback cannot prove browser ownership")
	}
}

// Exercise the direct extension hop with an invalid registration code. The
// handler sets its exact origin only after all transport checks have passed.
func TestBrowserHostPollReachesRegistrationCheckWithoutAccount(t *testing.T) {
	t.Setenv("VROOLI_AUTH_MODE", "personal_local")
	t.Setenv("VROOLI_DESKTOP_MODE", "false")
	t.Setenv("API_PORT", "5000")
	router := mux.NewRouter()
	router.Use(discovery.ExternalHostMiddleware, localWorkspaceAccess("4000", "proof", "owner"))
	(&chromeHosts{}).mount(router, nil)
	cfg := pointerToManagedAuthentication(authn.Config{})
	handler := provenance.Middleware(provenance.CLIUtilVerifier{})(authn.Middleware(*cfg)(webConsoleUIAvailabilityFallback(router)))
	r := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:5000"+chromeHostsPath+"/poll", strings.NewReader(`{"token":"invalid"}`))
	r.RemoteAddr = "127.0.0.1:12345"
	r.Header.Set("Origin", chromeExtensionOrigin)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, r)
	if w.Code != http.StatusForbidden || w.Header().Get("Access-Control-Allow-Origin") != chromeExtensionOrigin {
		t.Fatalf("expected rejection by registration check, got %d %v", w.Code, w.Header())
	}
}

func TestLocalWorkspaceDesktopBrowserDecision(t *testing.T) {
	t.Setenv("VROOLI_DESKTOP_MODE", "true")
	t.Setenv("VROOLI_AUTH_MODE", "personal_local")
	t.Setenv("UI_PORT", "4000")
	const decision = chromeHostsPath + "/access"
	for _, tc := range []struct {
		name, path, header, value string
		scopes                    []string
		want                      bool
	}{
		{"same-origin desktop renderer", decision, "", "", nil, true},
		{"separate credential endpoint", "/api/v1/credentials", "", "", nil, false},
		{"direct desktop RPC", "/vrooli.device_control.v1.DesktopSessionService/Control", "", "", nil, false},
		{"explicit read-only", decision, "", "", []string{"web-console:read"}, false},
		{"missing renderer credential", decision, "X-Vrooli-Local-Session", "", nil, false},
		{"wrong credential", decision, "X-Vrooli-Local-Session", "other", nil, false},
		{"mixed authority", decision, "Authorization", "Bearer unknown", nil, false},
		{"wrong port", decision, "X-Forwarded-Host", "localhost:4001", nil, false},
		{"cross-site", decision, "Sec-Fetch-Site", "cross-site", nil, false},
		{"untrusted proxy", decision, "X-Forwarded-For", "192.0.2.7", nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const token = "synthetic-renderer-session"
			cfg := authn.Config{Providers: []authn.Provider{authn.NewPersonalLocalProviderWithSessionToken(token, tc.scopes...)}}
			router := mux.NewRouter()
			installLocalWorkspace(router)
			router.HandleFunc(tc.path, func(w http.ResponseWriter, r *http.Request) {
				if (chromeOwner(r) != "") != tc.want {
					t.Fatal("unexpected browser decision authority")
				}
				if _, err := authn.RequireCapability(r.Context(), "device-control:write"); err == nil {
					t.Fatal("renderer inherited a native Device Control grant")
				}
				w.WriteHeader(http.StatusNoContent)
			})
			r := httptest.NewRequest("POST", tc.path, nil)
			r.RemoteAddr = "127.0.0.1:4567"
			r.Header.Set("X-Vrooli-Local-Session", token)
			r.Header.Set("X-Forwarded-Host", "localhost:4000")
			r.Header.Set("Sec-Fetch-Site", "same-origin")
			r.Header.Set("Origin", "http://localhost:4000")
			if tc.header != "" {
				r.Header.Set(tc.header, tc.value)
			}
			w := httptest.NewRecorder()
			authn.Middleware(cfg)(router).ServeHTTP(w, r)
			if w.Code != http.StatusNoContent {
				t.Fatal(w.Code)
			}
		})
	}
}

// The same local proxy proof must identify the person at conversation creation
// and later at tab approval. A synthetic UI principal cannot claim that owner.
func TestLocalWorkspaceConversationBrowserOwner(t *testing.T) {
	store := sessionstore.NewInMemory()
	manager := session.NewManagerWithFactory(ptyfake.NewFactory())
	manager.SetStore(store)
	adapter := &sessionsH.Adapter{Manager: manager, Store: store, Events: events.NewLogger(20), Metrics: metrics.New()}
	path, handler := sessionsconnect.NewSessionsServiceHandler(sessionsH.NewConnectHandler(sessionsH.Deps{Service: adapter}))
	router := mux.NewRouter()
	router.Use(localWorkspaceAccess("4000", "proof", "local-workspace"))
	router.PathPrefix(path).Handler(handler)
	hosts := newChromeHosts(nil)
	router.HandleFunc(chromeHostsPath+"/access", hosts.conversationAccess(nil))
	serve := webConsoleUIAvailabilityFallback(router)

	post := func(path, body, proof string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
		r.RemoteAddr = "127.0.0.1:4567"
		r.Header.Set(workspaceProof, proof)
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Connect-Protocol-Version", "1")
		r.Header.Set("X-Forwarded-Host", "localhost:4000")
		r.Header.Set("Sec-Fetch-Site", "same-origin")
		r.Header.Set("Origin", "http://localhost:4000")
		r.Header.Set("X-Human-Owner-Subject", "forged-owner")
		w := httptest.NewRecorder()
		serve.ServeHTTP(w, r)
		return w
	}
	list := post(sessionsconnect.SessionsServiceListProcedure, "{}", "proof")
	var advertised struct {
		Owner string `json:"stableCreateOwner"`
	}
	if list.Code != http.StatusOK || json.Unmarshal(list.Body.Bytes(), &advertised) != nil || advertised.Owner != "local-workspace" {
		t.Fatalf("missing trusted local creator, list status %d owner %q", list.Code, advertised.Owner)
	}
	create := post(sessionsconnect.SessionsServiceCreateProcedure, `{"shell":"/bin/sh","backend":"standard","origin":"SESSION_ORIGIN_UI","owner":"forged"}`, "proof")
	var created struct {
		Session struct {
			ID    string `json:"id"`
			Owner string `json:"owner"`
		} `json:"session"`
	}
	if create.Code != http.StatusOK || json.Unmarshal(create.Body.Bytes(), &created) != nil || created.Session.ID == "" {
		t.Fatalf("session create status %d", create.Code)
	}
	id := created.Session.ID
	t.Cleanup(func() { _ = manager.Delete(context.Background(), id) })
	meta, err := store.Get(t.Context(), id)
	if err != nil || meta.Owner != advertised.Owner || created.Session.Owner != meta.Owner {
		t.Fatalf("stored conversation owner %q does not match verified local owner", meta.Owner)
	}
	if !hosts.requestAccess(chromeRun{Session: id, ID: "run"}, chromeDigest(meta.Owner)) {
		t.Fatal("missing request")
	}
	body := `{"action":"check","web_console_session_id":"` + id + `"}`
	if post(chromeHostsPath+"/access", body, "").Code != http.StatusForbidden || post(chromeHostsPath+"/access", body, "proof").Code != http.StatusOK {
		t.Fatal("only the verified owner should receive the tab request")
	}
}
