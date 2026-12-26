package main

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/lpbsidentity"
	credentialclient "github.com/vrooli/vrooli/packages/credentialclient-go"
	"web-console/internal/sessionstore"
)

// connectIssuer is a minimal LPBS: the hosted approval protocol for
// account:connect plus the customer refresh and logout endpoints the machine
// session uses afterwards.
type connectIssuer struct {
	mu        sync.Mutex
	challenge string
	decision  string // "", "approve" or "deny"
	refresh   string // live refresh token, rotated on every refresh
	revoked   bool
	actions   []string
	logouts   int
}

func (l *connectIssuer) handler(t *testing.T, workspace string) http.Handler {
	id := strings.Repeat("A", 43)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		l.mu.Lock()
		defer l.mu.Unlock()
		switch r.URL.Path {
		case lpbsidentity.HostedAccountPath:
			var in lpbsidentity.HostedRequest
			if r.Header.Get("Authorization") != "Bearer installation" || json.NewDecoder(r.Body).Decode(&in) != nil || in.Workspace != workspace || in.Scope != lpbsidentity.HostedScopeConnect {
				t.Error("connect exchange lost its binding")
				w.WriteHeader(400)
				return
			}
			l.actions = append(l.actions, in.Action)
			expiry := time.Now().Add(5 * time.Minute)
			out := lpbsidentity.HostedResponse{ExpiresAt: &expiry}
			switch in.Action {
			case "begin":
				l.challenge, l.decision = in.Challenge, ""
				out.Status, out.RequestID = "pending", id
			case "resume", "cancel":
				digest := sha256.Sum256([]byte(in.Verifier))
				if in.RequestID != id || base64.RawURLEncoding.EncodeToString(digest[:]) != l.challenge {
					t.Error("verifier did not stay on the server")
				}
				switch {
				case in.Action == "cancel":
					out.Status = "canceled"
				case l.decision == "approve":
					l.refresh, l.revoked = "issued-refresh", false
					out.Status, out.RefreshToken = "consumed", l.refresh
				case l.decision == "deny":
					out.Status = "denied"
				default:
					w.WriteHeader(http.StatusTooManyRequests)
					return
				}
			default:
				t.Errorf("unexpected hosted action %s", in.Action)
				w.WriteHeader(400)
				return
			}
			_ = json.NewEncoder(w).Encode(out)
		case "/api/v1/auth/refresh":
			var in struct {
				RefreshToken string `json:"refresh_token"`
			}
			if json.NewDecoder(r.Body).Decode(&in) != nil || l.revoked || in.RefreshToken == "" || in.RefreshToken != l.refresh {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			l.refresh = "rotated-" + in.RefreshToken
			_ = json.NewEncoder(w).Encode(map[string]string{"access_token": "access-" + l.refresh, "refresh_token": l.refresh, "expires_at": time.Now().Add(10 * time.Minute).UTC().Format(time.RFC3339)})
		case "/api/v1/auth/logout":
			if r.Header.Get("Authorization") != "Bearer access-"+l.refresh {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			l.logouts++
			l.revoked = true
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})
}

func (l *connectIssuer) decide(decision string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.decision = decision
}

func (l *connectIssuer) seen() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]string(nil), l.actions...)
}

// A phone on the tunnel connects this machine to the account: begin, poll,
// approve elsewhere, and the machine ends up with the same server-held
// customer session loopback sign-in produces.
func TestHostedConnectSignsMachineIn(t *testing.T) {
	ctx := context.Background()
	sessions := sessionstore.NewInMemory()
	owner := identity.Principal{Kind: identity.ActorHuman, Source: identity.SourceCloudflareAccess, Subject: "phone-owner", CanonicalSubject: "phone-owner", Verified: true, ExpiresAt: time.Now().Add(time.Hour), Scopes: []string{"web-console:write"}}
	if err := sessions.Save(ctx, sessionstore.Metadata{ID: "workspace", Owner: owner.Subject, Status: sessionstore.StatusLive}); err != nil {
		t.Fatal(err)
	}
	issuer := &connectIssuer{}
	server := httptest.NewTLSServer(issuer.handler(t, "workspace"))
	defer server.Close()
	vault := &hostedVault{values: map[string]string{}}
	srv := &Server{credentialClient: vault, sessionStore: sessions, router: mux.NewRouter()}
	srv.subscriptionResolver = &credentialclient.ConsumerSessionResolver{Credentials: vault, LPBSBaseURL: server.URL, HTTPClient: server.Client()}
	flow := hostedAccountClient{sessions: sessions, authority: server.URL, transport: server.Client().Transport, machine: subscriptionMachine{s: srv}, token: func(context.Context) (string, error) { return "installation", nil }}.flow("web-console-home", vault)

	call := func(actor identity.Principal, body string, wantCode int) map[string]any {
		t.Helper()
		req := httptest.NewRequest("POST", "https://phone.example.test"+hostedAccountRoute, strings.NewReader(body))
		req.Header.Set("Sec-Fetch-Site", "same-origin")
		req.Header.Set("Origin", "https://phone.example.test")
		rec := httptest.NewRecorder()
		flow.ServeHTTP(rec, req.WithContext(identity.WithPrincipal(ctx, actor)))
		raw := rec.Body.String()
		if rec.Code != wantCode {
			t.Fatalf("%s: status %d want %d", body, rec.Code, wantCode)
		}
		for _, private := range []string{"refresh", "verifier", "issued", "access-"} {
			if strings.Contains(raw, private) {
				t.Fatalf("%s leaked %q: %s", body, private, raw)
			}
		}
		if wantCode != 200 {
			return nil
		}
		var view map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &view); err != nil || view["scope"] != lpbsidentity.HostedScopeConnect {
			t.Fatalf("%s: %s", body, raw)
		}
		return view
	}
	connect := func(action string) map[string]any {
		t.Helper()
		return call(owner, `{"action":"`+action+`","workspace":"workspace","scope":"account:connect"}`, 200)
	}
	funding := func() string {
		t.Helper()
		return srv.readCreditFacts(ctx, nil, "").State
	}

	if got := connect("resume")["status"]; got != "disconnected" || funding() != fundingSignedOut {
		t.Fatalf("fresh machine reported %v / %s", got, funding())
	}
	intruder := owner
	intruder.Subject, intruder.CanonicalSubject = "someone-else", "someone-else"
	call(intruder, `{"action":"begin","workspace":"workspace","scope":"account:connect"}`, 403)
	call(owner, `{"action":"begin","workspace":"workspace","scope":"account:spend"}`, 400)
	call(owner, `{"action":"summary","workspace":"workspace","scope":"account:connect"}`, 400)

	// Cancel withdraws the request at the issuer without touching sign-in.
	pending := connect("begin")
	if pending["status"] != "pending" || pending["reference"] != "AAAAAAAA" || pending["poll_after_seconds"] != float64(5) || pending["approval_url"] != server.URL+"/auth/hosted#"+strings.Repeat("A", 43) {
		t.Fatalf("pending view %v", pending)
	}
	if got := connect("cancel")["status"]; got != "disconnected" {
		t.Fatalf("cancel %v", got)
	}

	connect("begin")
	issuer.decide("deny")
	if got := connect("resume")["status"]; got != "denied" || funding() != fundingSignedOut {
		t.Fatalf("denial %v", got)
	}

	connect("begin")
	if got := connect("resume")["status"]; got != "pending" {
		t.Fatalf("poll before approval %v", got)
	}
	issuer.decide("approve")
	done := connect("resume")
	if done["status"] != "connected" || done["reference"] != "AAAAAAAA" || done["approval_url"] != nil {
		t.Fatalf("connected view %v", done)
	}
	stored := vault.values[credentialclient.SubscriptionIdentity+"/"+credentialclient.SubscriptionField]
	if stored != "rotated-issued-refresh" {
		t.Fatalf("machine session not rotated into the credential authority: %q", stored)
	}
	if state := funding(); state == fundingSignedOut || state == fundingNotOffered {
		t.Fatalf("credits still %s after connecting", state)
	}
	if got := connect("resume")["status"]; got != "connected" {
		t.Fatalf("resume after connect %v", got)
	}
	before := len(issuer.seen())
	if got := connect("begin")["status"]; got != "connected" || len(issuer.seen()) != before {
		t.Fatal("began a second approval for a machine that is already signed in")
	}

	// Disconnect revokes at the issuer before forgetting the session locally.
	if got := connect("disconnect")["status"]; got != "disconnected" {
		t.Fatalf("disconnect %v", got)
	}
	if issuer.logouts != 1 || !issuer.revoked || len(vault.values) != 0 || funding() != fundingSignedOut {
		t.Fatalf("disconnect left logouts=%d revoked=%v vault=%v", issuer.logouts, issuer.revoked, vault.values)
	}

	// A session revoked from the website must not block connecting again.
	connect("begin")
	issuer.decide("approve")
	if got := connect("resume")["status"]; got != "connected" {
		t.Fatalf("reconnect %v", got)
	}
	issuer.mu.Lock()
	issuer.revoked = true
	issuer.mu.Unlock()
	srv.subscriptionResolver.Clear()
	if got := connect("resume")["status"]; got != "disconnected" {
		t.Fatalf("revoked session reported %v", got)
	}
	if pending := connect("begin"); pending["status"] != "pending" {
		t.Fatalf("could not start over after website revocation: %v", pending)
	}
	issuer.decide("approve")
	if got := connect("resume")["status"]; got != "connected" {
		t.Fatalf("replace revoked session %v", got)
	}
	want := []string{"begin", "cancel", "begin", "resume", "begin", "resume", "resume", "begin", "resume", "begin", "resume"}
	if got := issuer.seen(); strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("issuer saw %v", got)
	}
}

func TestHostedAccountUnregisteredInstallationExplainsItself(t *testing.T) {
	t.Setenv("WC_HOSTED_ACCOUNT_SOURCE", "")
	srv := &Server{router: mux.NewRouter()}
	if srv.registerHostedAccount() {
		t.Fatal("registered without an installation principal")
	}
	req := httptest.NewRequest("POST", "http://127.0.0.1"+hostedAccountRoute, strings.NewReader(`{"action":"begin","workspace":"w","scope":"account:connect"}`))
	req.RemoteAddr = "127.0.0.1:5555"
	rec := httptest.NewRecorder()
	srv.router.ServeHTTP(rec, req)
	if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), `"reason":"installation_not_registered"`) || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("unregistered: %d %s", rec.Code, rec.Body.String())
	}
	cross := httptest.NewRequest("POST", "https://console.example.test"+hostedAccountRoute, strings.NewReader(`{}`))
	cross.Header.Set("Origin", "https://evil.example.test")
	rec = httptest.NewRecorder()
	srv.router.ServeHTTP(rec, cross)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("cross-site probe answered %d", rec.Code)
	}
}

func TestHostedAuthenticatorMustBeAnHTTPSOrigin(t *testing.T) {
	for raw, want := range map[string]int{"": 0, "https://auth.vrooli.example": 1, "http://auth.vrooli.example": -1, "https://auth.vrooli.example/path": -1, "https://user@auth.vrooli.example": -1} {
		options, ok := hostedAuthenticatorOptions(raw)
		if (want < 0) == ok || (want >= 0 && len(options) != want) {
			t.Fatalf("%q: ok=%v options=%d", raw, ok, len(options))
		}
	}
}
