package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/nodereach"
	"github.com/vrooli/api-core/workspaceipc"
	"github.com/vrooli/platform-go/desktopowner"
)

func TestDesktopProxyOnlyForwardsApprovedPrivateControl(t *testing.T) {
	const offer = `{"payload":"offer"}`
	const read, write = "device-control:read", "device-control:write"
	for _, test := range []struct {
		name, method, scope string
		kind                identity.ActorKind
		status              int
	}{
		{"readiness", "GetReadiness", read, identity.ActorHuman, 200},
		{"frame", "ReadFrame", read, identity.ActorHuman, 200},
		{"signal", "Signal", write, identity.ActorHuman, 200},
		{"input", "Input", write, identity.ActorHuman, 200},
		{"agent", "Input", write, identity.ActorAgent, 403},
		{"service", "Signal", write, identity.ActorService, 403},
		{"workspace only", "Signal", "web-console:write", identity.ActorHuman, 403},
		{"viewer", "Input", read, identity.ActorHuman, 403},
		{"expired", "Input", write, identity.ActorHuman, 403},
		{"fail-open", "Input", write, identity.ActorHuman, 403},
		{"wrong origin", "Input", write, identity.ActorHuman, 403},
		{"unknown", "SendOther", write, identity.ActorHuman, 400},
		{"query", "Input?route=other", write, identity.ActorHuman, 400},
		{"oversize", "Input", write, identity.ActorHuman, 400},
	} {
		t.Run(test.name, func(t *testing.T) {
			proxy := newDesktopProxy()
			calls := 0
			proxy.client.Transport = proxyRoundTripper(func(r *http.Request) (*http.Response, error) {
				calls++
				if r.URL.String() != workspaceipc.BaseURL+desktopServicePath+test.method {
					t.Fatalf("path=%q", r.URL)
				}
				if r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "" || r.Header.Get("Origin") != "" ||
					r.Header.Get("X-Vrooli-Local-Session") != "" || r.Header.Get("Content-Type") != "application/json" {
					t.Error("gateway forwarded untrusted request headers")
				}
				body, _ := io.ReadAll(r.Body)
				if string(body) != offer {
					t.Fatalf("body=%q", body)
				}
				res := httptest.NewRecorder()
				res.Header().Set("Content-Type", "application/json")
				res.Header().Set("Set-Cookie", "ignored")
				_, _ = io.WriteString(res, `{"accepted":true}`)
				return res.Result(), nil
			})
			principal := identity.Principal{Kind: test.kind, Verified: true, Subject: "owner", Source: identity.SourcePersonalLocal, Scopes: []string{test.scope}}
			if test.name == "expired" {
				principal.ExpiresAt = time.Now().Add(-time.Minute)
			}
			if test.name == "fail-open" {
				principal.Source = identity.SourceUIFailOpen
			}
			body := offer
			if test.name == "oversize" {
				body = strings.Repeat("x", (128<<10)+1)
			}
			r := httptest.NewRequest(http.MethodPost, desktopServicePath+test.method, strings.NewReader(body))
			r = r.WithContext(identity.WithPrincipal(r.Context(), principal))
			r.Header.Set("Content-Type", "application/json; charset=utf-8")
			r.Header.Set("Cookie", "session=fixture")
			r.Header.Set("Authorization", "Bearer fixture")
			r.Header.Set("X-Vrooli-Local-Session", "fixture")
			r.Header.Set("Origin", "http://"+r.Host)
			if test.name == "wrong origin" {
				r.Header.Set("Origin", "https://other.example")
			}
			out := httptest.NewRecorder()
			proxy.ServeHTTP(out, r)
			if out.Code != test.status || (test.status != 200 && calls != 0) || (test.status == 200 && (calls != 1 || !strings.Contains(out.Body.String(), "accepted"))) {
				t.Fatalf("result=%d calls=%d body=%s", out.Code, calls, out.Body.String())
			}
			if out.Header().Get("Set-Cookie") != "" || out.Header().Get("Cache-Control") != "no-store" {
				t.Error("unsafe private response headers")
			}
		})
	}
}

func desktopHumanRequest(r *http.Request) *http.Request {
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Sec-Fetch-Site", "same-origin")
	return r.WithContext(identity.WithPrincipal(r.Context(), identity.Principal{Kind: identity.ActorHuman, Verified: true, Subject: "owner", Source: identity.SourcePersonalLocal, Scopes: []string{"web-console:read", "web-console:write"}}))
}
func TestDesktopTargetProxyUsesBridgeTargetRouteAndServerSideAuth(t *testing.T) {
	for _, tc := range []struct {
		method, request, response string
	}{
		{"GetReadiness", `{"surface":{}}`, `{"state":6}`},
		{"SetPreviewPrivacy", `{"paused":false,"leaseEpoch":"2"}`, `{"paused":false}`},
	} {
		t.Run(tc.method, func(t *testing.T) {
			procedure := desktopowner.Service + "/" + tc.method
			bridge := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/api/v1/targets/node-1/scenarios/device-control/"+procedure {
					t.Errorf("path=%q", r.URL.Path)
				}
				if r.Header.Get("Authorization") != "Bearer owner-token" {
					t.Error("missing Bridge owner authorization")
				}
				body, err := io.ReadAll(r.Body)
				if err != nil || string(body) != tc.request {
					t.Errorf("request body=%q, error=%v", body, err)
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, tc.response)
			}))
			defer bridge.Close()
			client := nodereach.New(nodereach.Config{BridgeURL: bridge.URL, Token: "owner-token"})
			proxy := newDesktopTargetProxy(func(context.Context) (*nodereach.Client, error) { return client, nil })
			record := httptest.NewRecorder()
			request := httptest.NewRequest(http.MethodPost, "/api/v1/desktop/node-1/"+procedure, strings.NewReader(tc.request))
			request.Header.Set("Content-Type", "application/json")
			request = mux.SetURLVars(request, map[string]string{"nodeID": "node-1"})
			proxy.ServeHTTP(record, desktopHumanRequest(request))
			if record.Code != http.StatusOK || record.Body.String() != tc.response {
				t.Fatalf("status=%d body=%q", record.Code, record.Body.String())
			}
			if record.Header().Get("Cache-Control") != "no-store" {
				t.Fatal("desktop response must not be cached")
			}
		})
	}
}

func TestBridgeControlProxyKeepsInteractiveRPCOnBridge(t *testing.T) {
	bridge := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/vrooli.vrooli_bridge.v1.interactive.InteractiveDesktopService/Signal" {
			t.Fatalf("path=%q", r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer owner-token" {
			t.Fatalf("authorization=%q", r.Header.Get("Authorization"))
		}
		_, _ = io.WriteString(w, `{"accepted":true}`)
	}))
	defer bridge.Close()
	client := nodereach.New(nodereach.Config{BridgeURL: bridge.URL, Token: "owner-token"})
	proxy := newBridgeControlProxy(func(context.Context) (*nodereach.Client, error) { return client, nil })
	record := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/api/v1/desktop-bridge/vrooli.vrooli_bridge.v1.interactive.InteractiveDesktopService/Signal", strings.NewReader(`{"requestId":"r1"}`))
	request.Header.Set("Content-Type", "application/json")
	proxy.ServeHTTP(record, desktopHumanRequest(request))
	if record.Code != http.StatusOK || !strings.Contains(record.Body.String(), "accepted") {
		t.Fatalf("status=%d body=%q", record.Code, record.Body.String())
	}
}

func TestDesktopBridgeRejectsUnrelatedAndCrossSiteRequestsBeforeResolvingCredentials(t *testing.T) {
	resolve := func(context.Context) (*nodereach.Client, error) {
		t.Fatal("rejected request attempted to resolve Bridge credentials")
		return nil, nil
	}
	signal := "/api/v1/desktop-bridge/vrooli.vrooli_bridge.v1.interactive.InteractiveDesktopService/Signal"
	for _, test := range []struct {
		path, method, site string
		status             int
	}{
		{signal, http.MethodGet, "", http.StatusBadRequest},
		{signal, http.MethodPost, "cross-site", http.StatusForbidden},
		{"/api/v1/desktop-bridge/unrelated.BridgeService/Write", http.MethodPost, "", http.StatusNotFound},
	} {
		request := httptest.NewRequest(test.method, test.path, nil)
		request.Header.Set("Sec-Fetch-Site", test.site)
		w := httptest.NewRecorder()
		newBridgeControlProxy(resolve).ServeHTTP(w, request)
		if w.Code != test.status {
			t.Errorf("%s %s: response %d, want %d", test.method, test.path, w.Code, test.status)
		}
	}
}
func TestDesktopCompanionOnlyForwardsLocalOwnerDecisions(t *testing.T) {
	const proc = "/vrooli.vrooli_bridge.v1.companion.CompanionService/Install"
	const body = `{"nodeId":"node-1","confirmed":true}`
	for _, tc := range []struct {
		name, body string
		status     int
	}{
		{"selected", body, 200}, {"agent", body, 403}, {"missing", body, 403}, {"unconfirmed", `{"nodeId":"node-1"}`, 400}, {"artifact", `{"nodeId":"node-1","confirmed":true,"artifactSourceRef":"file"}`, 400},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			bridge := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != proc || r.Header.Get("Authorization") != "Bearer test-owner" {
					t.Error("unexpected owner or path")
				}
				got, _ := io.ReadAll(r.Body)
				if strings.ReplaceAll(string(got), " ", "") != `{"nodeId":"node-1","displayId":"main"}` {
					t.Errorf("unexpected payload %s", got)
				}
				w.Header().Set("Set-Cookie", "test-only")
				_, _ = io.WriteString(w, `{"operationId":"o","nodeId":"node-1"}`)
			}))
			defer bridge.Close()
			proxy := newBridgeControlProxy(func(context.Context) (*nodereach.Client, error) {
				calls++
				return nodereach.New(nodereach.Config{BridgeURL: bridge.URL, Token: "test-owner"}), nil
			})
			req := desktopHumanRequest(httptest.NewRequest(http.MethodPost, "/api/v1/desktop-bridge"+proc, strings.NewReader(tc.body)))
			if tc.name == "missing" {
				req = req.WithContext(t.Context())
			}
			if tc.name == "agent" {
				req = req.WithContext(identity.WithPrincipal(t.Context(), identity.Principal{Kind: identity.ActorAgent, Subject: "run", Verified: true, Source: identity.SourcePersonalLocal, Scopes: []string{"web-console:write"}}))
			}
			res := httptest.NewRecorder()
			proxy.ServeHTTP(res, req)
			if res.Code != tc.status || (tc.status == 200) != (calls == 1) || res.Header().Get("Set-Cookie") != "" {
				t.Fatalf("response=%d resolved=%d", res.Code, calls)
			}
		})
	}
}
