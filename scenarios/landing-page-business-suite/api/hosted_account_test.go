package main

import (
	"context"
	"encoding/json"
	"github.com/vrooli/api-core/health"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/lpbsidentity"
	"landing-page-business-suite-api/internal/nativegrants"
)

type hostedVerifier struct{}

func (hostedVerifier) Verify(_ context.Context, token string) (identity.Principal, error) {
	role := lpbsidentity.HostedAccount
	if token == "inference" {
		role = lpbsidentity.GatewayCreditInference
	}
	return identity.Principal{Kind: identity.ActorService, Verified: true, Subject: role.Principal("web-console-" + token), Audience: role.Audience, Scopes: []string{role.Scope}}, nil
}

type hostedFixture struct {
	hostedStore
	seen []nativegrants.HostedBinding
}

func (f *hostedFixture) BeginHosted(_ context.Context, b nativegrants.HostedBinding, _ string) (nativegrants.HostedRequest, error) {
	f.seen = append(f.seen, b)
	return nativegrants.HostedRequest{ID: "fixture"}, nil
}
func (f *hostedFixture) ResumeHosted(_ context.Context, r nativegrants.HostedRequest, _ string, cancel bool) (string, nativegrants.HostedSession, error) {
	f.seen = append(f.seen, r.HostedBinding)
	if cancel {
		return "canceled", nativegrants.HostedSession{}, nil
	}
	return "", nativegrants.HostedSession{}, nativegrants.ErrPollTooSoon
}
func TestHostedInstallationAuthority(t *testing.T) {
	store := &hostedFixture{}
	handler := hostedDevice(hostedVerifier{}, map[string]hostedInstallation{"web-console-one": {Tenant: "tenant", Installation: "machine"}, "web-console-inference": {Tenant: "tenant", Installation: "machine2"}}, store, nil)
	call := func(token, action, extra string, want int) {
		t.Helper()
		req := httptest.NewRequest("POST", lpbsidentity.HostedAccountPath, strings.NewReader(`{"principal":"local","workspace":"workspace","action":"`+action+`"`+extra+`}`))
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		req.Header.Set("X-Forwarded-Host", "untrusted.example")
		rec := httptest.NewRecorder()
		handler(rec, req)
		if rec.Code != want || rec.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("%s got %d want %d", action, rec.Code, want)
		}
		if want == 429 && rec.Header().Get("Retry-After") != "5" {
			t.Fatal("missing polling guidance")
		}
	}
	call("", "begin", "", 403)
	call("unknown", "begin", "", 403)
	call("inference", "begin", "", 403)
	call("one", "begin", `,"tenant":"other"`, 400)
	call("one", "begin", `,"installation":"other"`, 400)
	call("one", "begin", `,"scope":"spend"`, 400)
	call("one", "begin", `,"scope":"account:connect"`, 403)
	call("one", "begin", "", 200)
	call("one", "resume", "", 429)
	call("one", "cancel", "", 200)
	if len(store.seen) != 3 {
		t.Fatal("unexpected calls")
	}
	for _, b := range store.seen {
		if b.Tenant != "tenant" || b.Installation != "machine" || b.Scope != "account:read" || b.Client != "web-console" || b.Principal != "local" || b.Workspace != "workspace" {
			t.Fatalf("wrong binding %+v", b)
		}
	}
}

type summaryGrant struct {
	hostedStore
	remaining int
}

func (g *summaryGrant) ResolveHostedAccount(_ context.Context, b nativegrants.HostedBinding, secret string) (string, error) {
	if secret != "fixture-only" || b.Installation != "machine" || g.remaining == 0 {
		return "", nativegrants.ErrRejected
	}
	g.remaining--
	return "verified-subject", nil
}

func TestHostedSummaryRechecksRevocation(t *testing.T) {
	for remaining := 0; remaining <= 2; remaining++ {
		reads := 0
		handler := hostedDevice(hostedVerifier{}, map[string]hostedInstallation{"web-console-one": {Tenant: "tenant", Installation: "machine"}}, &summaryGrant{remaining: remaining}, func(_ context.Context, subject string) (*lpbsidentity.HostedSummary, error) {
			reads++
			if subject != "verified-subject" {
				t.Fatal("wrong account")
			}
			return &lpbsidentity.HostedSummary{PlanTier: "pro", BalanceCredits: 12345}, nil
		})
		req := httptest.NewRequest("POST", lpbsidentity.HostedAccountPath, strings.NewReader(`{"action":"summary","workspace":"workspace","principal":"local","secret":"fixture-only"}`))
		req.Header.Set("Authorization", "Bearer one")
		rec := httptest.NewRecorder()
		handler(rec, req)
		if remaining == 2 {
			if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"balance_credits":"12345"`) || strings.Contains(rec.Body.String(), "fixture-only") {
				t.Fatal("invalid connected response")
			}
		} else if rec.Code != 409 || rec.Body.Len() != 0 || reads != remaining {
			t.Fatalf("revoked grant returned data, checks=%d reads=%d", remaining, reads)
		}
	}
}

type productVerifier string

func (product productVerifier) Verify(_ context.Context, token string) (identity.Principal, error) {
	role := lpbsidentity.HostedAccount
	return identity.Principal{Kind: identity.ActorService, Verified: true, Subject: role.Principal(string(product) + "-" + token), Audience: role.Audience, Scopes: []string{role.Scope}}, nil
}

func TestHostedProductRegistration(t *testing.T) {
	for _, product := range []string{"system-monitor", "prompt-manager"} {
		t.Run(product, func(t *testing.T) {
			testProductRegistration(t, product)
		})
	}
}

func testProductRegistration(t *testing.T, product string) {
	legacy := `{"web-console-one":{"tenant":"original","installation":"pc"},"` + product + `-one":{"tenant":"wrong","installation":"pc"}}`
	shared := `{"` + product + `-one":{"tenant":"shared","installation":"laptop"}}`
	if len(hostedRegistrations(legacy, "")) != 1 {
		t.Fatal("legacy map must not enable another product")
	}
	if hostedRegistrations(legacy, `{"web-console-one":{"tenant":"different","installation":"pc"}}`) != nil {
		t.Fatal("accepted conflicting registrations")
	}
	store := &hostedFixture{}
	handler := hostedDevice(productVerifier(product), hostedRegistrations(legacy, shared), store, nil)
	for _, tc := range []struct {
		token, body string
		status      int
	}{
		{"unknown", `{"action":"begin"}`, 403},
		{"one", `{"action":"begin","client":"web-console"}`, 400},
		{"one", `{"action":"begin","workspace":"local","principal":"owner"}`, 200},
	} {
		req := httptest.NewRequest("POST", lpbsidentity.HostedAccountPath, strings.NewReader(tc.body))
		req.Header.Set("Authorization", "Bearer "+tc.token)
		rec := httptest.NewRecorder()
		handler(rec, req)
		if rec.Code != tc.status {
			t.Fatalf("got %d want %d", rec.Code, tc.status)
		}
	}
	if len(store.seen) != 1 || store.seen[0].Client != product || store.seen[0].Scope != "account:read" || store.seen[0].Tenant != "shared" {
		t.Fatal("wrong binding")
	}
}

func TestHostedRegistrationHealth(t *testing.T) {
	srv, cleanup := newHealthTestServer(t)
	defer cleanup()
	srv.servicePrincipalVerifier = hostedVerifier{}
	srv.nativeGrants = nativegrants.NewRepository(srv.db)
	t.Setenv("LPBS_HOSTED_WEB_CONSOLES", "")
	t.Setenv("LPBS_HOSTED_INSTALLATIONS", `{"web-console-one":{"tenant":"private-tenant","installation":"private-installation"}}`)
	router := productionHealthHandler(srv)
	for _, enabled := range []bool{false, true} {
		if enabled {
			srv.registerHostedDevices()
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest("GET", "/health", nil))
		var report health.Response
		if err := json.Unmarshal(w.Body.Bytes(), &report); err != nil {
			t.Fatal(err)
		}
		if report.Metrics["hosted_web_console_registered"] != enabled || strings.Contains(w.Body.String(), "private-tenant") || strings.Contains(w.Body.String(), "private-installation") {
			t.Fatalf("unexpected registration metric with enabled=%v", enabled)
		}
	}
}

type connectFixture struct {
	hostedStore
	seen []nativegrants.HostedBinding
}

func (f *connectFixture) BeginHosted(_ context.Context, b nativegrants.HostedBinding, _ string) (nativegrants.HostedRequest, error) {
	f.seen = append(f.seen, b)
	return nativegrants.HostedRequest{ID: "fixture"}, nil
}

func (f *connectFixture) ResumeHosted(_ context.Context, r nativegrants.HostedRequest, _ string, _ bool) (string, nativegrants.HostedSession, error) {
	f.seen = append(f.seen, r.HostedBinding)
	return "consumed", nativegrants.HostedSession{RefreshToken: "machine-refresh", ExpiresAt: time.Now().Add(time.Hour)}, nil
}

// account:connect must be listed by the registration and allowed for the
// product. The refresh token goes only to the registered server.
func TestHostedConnectRequiresRegisteredScope(t *testing.T) {
	both := []string{lpbsidentity.HostedScopeRead, lpbsidentity.HostedScopeConnect}
	if hostedRegistrations("", `{"system-monitor-one":{"tenant":"t","installation":"i","scopes":["account:connect"]}}`) != nil {
		t.Fatal("registered spend authority for a read-only product")
	}
	if hostedRegistrations("", `{"web-console-one":{"tenant":"t","installation":"i","scopes":["account:spend"]}}`) != nil {
		t.Fatal("registered an unknown scope")
	}
	if hostedRegistrations(`{"web-console-one":{"tenant":"t","installation":"i"}}`, `{"web-console-one":{"tenant":"t","installation":"i","scopes":["account:read","account:connect"]}}`) != nil {
		t.Fatal("conflicting scopes for one installation accepted")
	}
	registered := hostedRegistrations("", `{"web-console-one":{"tenant":"t","installation":"i","scopes":["account:read","account:connect"]}}`)
	if reg := registered["web-console-one"]; !slices.Equal(reg.Scopes, both) {
		t.Fatalf("lost registered scopes: %+v", registered)
	}
	store := &connectFixture{}
	handler := hostedDevice(hostedVerifier{}, map[string]hostedInstallation{"web-console-one": {Tenant: "tenant", Installation: "machine", Scopes: both}}, store, nil)
	call := func(body string, want int) string {
		t.Helper()
		req := httptest.NewRequest("POST", lpbsidentity.HostedAccountPath, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer one")
		rec := httptest.NewRecorder()
		handler(rec, req)
		if rec.Code != want {
			t.Fatalf("%s got %d want %d", body, rec.Code, want)
		}
		return rec.Body.String()
	}
	call(`{"action":"begin","scope":"account:connect","principal":"local","workspace":"w","challenge":"c"}`, 200)
	body := call(`{"action":"resume","scope":"account:connect","principal":"local","workspace":"w","request_id":"r","verifier":"v"}`, 200)
	if !strings.Contains(body, `"refresh_token":"machine-refresh"`) || strings.Contains(body, `"secret"`) || !strings.Contains(body, `"status":"consumed"`) {
		t.Fatalf("connect handoff %s", body)
	}
	call(`{"action":"summary","scope":"account:connect","principal":"local","workspace":"w","secret":"s"}`, 400)
	call(`{"action":"disconnect","scope":"account:connect","principal":"local","workspace":"w","secret":"s"}`, 400)
	if len(store.seen) != 2 {
		t.Fatalf("unexpected store calls %d", len(store.seen))
	}
	for _, b := range store.seen {
		if b.Scope != lpbsidentity.HostedScopeConnect || b.Installation != "machine" || b.Client != "web-console" {
			t.Fatalf("wrong binding %+v", b)
		}
	}
}
