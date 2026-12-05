package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/nodereach"
	"github.com/vrooli/platform-go/desktopowner"
)

func TestDesktopProxyForwardsTypedConnectRequestThroughResolvedScenario(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/vrooli.device_control.v1.desktop.DesktopSessionService/Signal" {
			t.Fatalf("path=%q", r.URL.Path)
		}
		body, _ := io.ReadAll(r.Body)
		if string(body) != `{"payload":"offer"}` {
			t.Fatalf("body=%q", body)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, `{"accepted":true}`)
	}))
	defer upstream.Close()
	proxy := newDesktopProxy(func(context.Context) (string, error) { return upstream.URL, nil })
	record := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/vrooli.device_control.v1.desktop.DesktopSessionService/Signal", strings.NewReader(`{"payload":"offer"}`))
	request.Header.Set("Content-Type", "application/json")
	proxy.ServeHTTP(record, request)
	if record.Code != http.StatusOK || !strings.Contains(record.Body.String(), "accepted") {
		t.Fatalf("status=%d body=%q", record.Code, record.Body.String())
	}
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
			proxy.ServeHTTP(record, request)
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
	proxy.ServeHTTP(record, request)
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
		{signal, http.MethodGet, "", http.StatusMethodNotAllowed},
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
