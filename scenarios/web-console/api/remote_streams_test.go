package main

import (
	"context"
	"errors"
	routesv1 "github.com/vrooli/vrooli/packages/proto/gen/go/tunnel-manager/v1/routes"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
	exposurev1 "github.com/vrooli/vrooli/packages/proto/gen/go/tunnel-manager/v1/exposure"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// Fixture provider stands in for the signature verifier. Real owner binding,
// router, Gorilla upgrade, terminal subscription and stream teardown run here.
type streamIdentity struct{}

func (streamIdentity) Source() identity.AuthSource { return identity.SourceCloudflareAccess }
func (p streamIdentity) VerifyRequest(_ context.Context, r *http.Request) (identity.Principal, error) {
	subject := r.Header.Get("Cf-Access-Jwt-Assertion")
	if subject == "" {
		return identity.Principal{}, identity.NewFailure(identity.FailureMissing, p.Source())
	}
	return identity.Principal{Subject: subject, Kind: identity.ActorHuman, Source: p.Source(), Verified: true, ExpiresAt: time.Now().Add(time.Hour)}, nil
}

func TestPhoneTerminalLifetime(t *testing.T) {
	for _, mode := range []string{"stop", "failed cleanup", "expiry", "manager stop"} {
		t.Run(mode, func(t *testing.T) {
			srv := newFakeTestServer()
			var closed atomic.Bool
			var expiry atomic.Pointer[timestamppb.Timestamp]
			srv.remoteStreams.resolve = func(_ context.Context, host string, _ identity.Principal) grantLookup {
				return func(context.Context) (*exposurev1.Exposure, error) {
					deadline := expiry.Load()
					return &exposurev1.Exposure{Scenario: "web-console", PublicUrl: "https://web-console.example.com", Enabled: !closed.Load(), Tier: "leased", Lease: &exposurev1.Lease{Scenario: "web-console", Id: "phone", Status: exposurev1.LeaseStatus_LEASE_STATUS_ACTIVE, UntilStopped: deadline == nil, ExpiresAt: deadline}}, nil
				}
			}
			rig := newTerminalWSRigWithServer(t, srv, "")
			local := rig.dialReady("?deviceId=local")
			env := map[string]string{"VROOLI_SCENARIO": "web-console", "VROOLI_AUTH_OWNER_BINDINGS": `[{"source":"cloudflare_access","subject":"verified-user","canonical_subject":"owner","scopes":["web-console:write"],"resources":["web-console"]}]`}
			cfg, err := authn.FromEnvironment(func(k string) string { return env[k] })
			if err != nil {
				t.Fatal(err)
			}
			cfg.Providers = []authn.Provider{streamIdentity{}}
			ts := httptest.NewServer(authn.Middleware(cfg)(srv.Handler()))
			defer ts.Close()
			dial := func(user, host string, allowed bool) *websocket.Conn {
				t.Helper()
				headers := http.Header{"X-Forwarded-Host": {host}, "Cf-Connecting-Ip": {"192.0.2.1"}}
				if user != "" {
					headers.Set("Cf-Access-Jwt-Assertion", user)
				}
				conn, resp, err := websocket.DefaultDialer.Dial(wsURL(ts, "/api/v1/sessions/"+rig.sessionID+"/ws?deviceId=phone"), headers)
				if !allowed {
					if conn != nil {
						conn.Close()
						t.Fatal("unauthorized remote connected")
					}
					if resp == nil || resp.StatusCode != http.StatusForbidden {
						t.Fatalf("want 403, got %v: %v", resp, err)
					}
					resp.Body.Close()
					return nil
				}
				if err != nil {
					t.Fatalf("phone connection rejected: %v %v", err, resp)
				}
				t.Cleanup(func() { conn.Close() })
				skipHistoryEnd(t, conn)
				return conn
			}
			const host = "web-console.example.com"
			dial("", host, false)
			dial("other-user", host, false)
			dial("verified-user", "other.example.com", false)
			first := dial("verified-user", host, true)
			first.Close()
			if mode == "expiry" {
				expiry.Store(timestamppb.New(time.Now().Add(500 * time.Millisecond)))
			}
			remote := dial("verified-user", host, true)
			events, err := http.NewRequest("GET", ts.URL+"/api/v1/events/stream", nil)
			if err != nil {
				t.Fatal(err)
			}
			events.Header.Set("X-Forwarded-Host", host)
			events.Header.Set("Cf-Access-Jwt-Assertion", "verified-user")
			response, err := (&http.Client{Timeout: 6 * time.Second}).Do(events)
			if err != nil {
				t.Fatal(err)
			}
			defer response.Body.Close()
			if response.StatusCode != 200 {
				t.Fatalf("remote event stream rejected: %s", response.Status)
			}

			srv.remoteStreams.stop("unrelated")
			rig.send(remote, TerminalMessage{Type: MsgTypePing})
			rig.readUntil(remote, MsgTypePong)
			switch mode {
			case "stop", "failed cleanup":
				b := &phoneBroker{failedRevoke: mode == "failed cleanup",
					saved: &routesv1.Route{Scenario: "web-console", Enabled: true, LeaseId: "phone"},
					lease: &exposurev1.Lease{Id: "phone", RequestedBy: phoneAccessOwner("owner"), Scenario: "web-console", UntilStopped: true, Status: exposurev1.LeaseStatus_LEASE_STATUS_ACTIVE}}
				call := func(method string) *httptest.ResponseRecorder {
					w := httptest.NewRecorder()
					r := httptest.NewRequest(method, "/api/v1/phone-access", strings.NewReader(`{"action":"disable","leaseId":"phone"}`))
					srv.servePhoneAccess(w, r, "owner", "", b, b, b, b, nil)
					return w
				}
				if b.failedRevoke {
					if call("POST").Code != 502 || !strings.Contains(call("GET").Body.String(), `"cleanupPending":true`) {
						t.Fatal("failed cleanup was not reported")
					}
					b.failedRevoke = false
				}
				if w := call("POST"); w.Code != 200 {
					t.Fatalf("stop failed: %s", w.Body.String())
				}
			case "manager stop":
				closed.Store(true)
			}
			remote.SetReadDeadline(time.Now().Add(5 * time.Second))
			for {
				_, _, err = remote.ReadMessage()
				if err != nil {
					break
				}
			}
			var network net.Error
			if errors.As(err, &network) && network.Timeout() {
				t.Fatal("remote stayed connected")
			}
			if _, err = io.Copy(io.Discard, response.Body); err != nil {
				t.Fatalf("expected clean SSE shutdown: %v", err)
			}
			dial("verified-user", host, false)
			rig.send(local, TerminalMessage{Type: MsgTypePing})
			rig.readUntil(local, MsgTypePong)
		})
	}
}
func TestPhoneFallbackCannotManageRemoteAccess(t *testing.T) {
	r := httptest.NewRequest("GET", "http://localhost/api/v1/phone-access", nil)
	r.RemoteAddr = "127.0.0.1:1234"
	w := httptest.NewRecorder()
	webConsoleUIAvailabilityFallback(http.HandlerFunc((&Server{}).phoneAccessHandler)).ServeHTTP(w, r)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("synthetic operator admitted: %d", w.Code)
	}
}
