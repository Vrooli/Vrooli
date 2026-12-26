package setup

import (
	"context"
	"database/sql"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	setupv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/setup"
)

const fixturePrices = `{"pricing":{"currency":"USD","server_types":[{"name":"cx23","prices":[{"location":"nbg1","price_monthly":{"net":"6.49"}}]}],"primary_ips":[{"type":"ipv4","prices":[{"location":"nbg1","price_monthly":{"net":"0.60"}}]}]}}`

func TestVerifySelectedHetznerOfferReplacesFailedEvidence(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err = db.Exec(Schema()); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	now := time.Now().UTC().Add(-time.Second)
	item := findProvider("hetzner")
	repo := NewRepository(db)
	completeConsoleSteps(t, repo, *item, now)
	if err := repo.PutEvidence(ctx, item.ID, Evidence{ID: "console:payment", State: PaymentValid, Verified: true, CheckedAt: now}); err != nil {
		t.Fatal(err)
	}
	responses := map[string]string{
		"/v1/servers":      `{"servers":[]}`,
		"/v1/server_types": `{"server_types":[{"name":"cx23","cores":2,"memory":4,"architecture":"x86","disk":40,"deprecated":false}]}`,
		"/v1/locations":    `{"locations":[{"name":"nbg1"}]}`,
		"/v1/pricing":      fixturePrices,
	}
	configured := func(context.Context, string) (bool, error) { return true, nil }
	check := PurchaseCheck(db, configured)
	svc := &service{repo: repo, configured: configured, resolve: func(context.Context, string) (string, error) { return "fixture-only", nil }, now: func() time.Time { return now }}
	svc.client = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		body, ok := responses[r.URL.Path]
		if !ok || r.Method != http.MethodGet || r.URL.Host != "api.hetzner.cloud" || r.Header.Get("Authorization") != "Bearer fixture-only" {
			t.Fatalf("unexpected simulated provider call %s %s", r.Method, r.URL.Path)
		}
		status := 200
		if body == "" {
			status = 503
		}
		return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	verify := func(t *testing.T, want bool) {
		t.Helper()
		result, err := svc.VerifyProvider(ctx, connect.NewRequest(&setupv1.VerifyProviderRequest{ProviderId: "hetzner", Region: "nbg1", Size: "cx23"}))
		if err != nil {
			t.Fatal(err)
		}
		ready := result.Msg.GetReadiness()
		admitted, err := check(ctx, "hetzner", "nbg1", "cx23")
		if err != nil || admitted != want || ready.GetPurchaseEnabled() != want {
			t.Errorf("purchase enabled=%v, exact selection admitted=%v, want %v (error %v)", ready.GetPurchaseEnabled(), admitted, want, err)
		}
	}
	verify(t, true)
	if allowed, err := check(ctx, "hetzner", "fsn1", "cx23"); err != nil || allowed {
		t.Errorf("unverified second region was admitted: %t, %v", allowed, err)
	}
	for _, tc := range []struct{ name, path, body string }{
		{"failed price refresh", "/v1/pricing", ""},
		{"catalog outage", "/v1/server_types", ""},
		{"missing type", "/v1/server_types", `{"server_types":[]}`},
		{"incompatible architecture", "/v1/server_types", `{"server_types":[{"name":"cx23","cores":2,"memory":4,"architecture":"arm","disk":40}]}`},
		{"missing architecture", "/v1/server_types", `{"server_types":[{"name":"cx23","cores":2,"memory":4,"disk":40}]}`},
		{"undersized disk", "/v1/server_types", `{"server_types":[{"name":"cx23","cores":2,"memory":4,"architecture":"x86","disk":1}]}`},
		{"smaller than offered", "/v1/server_types", `{"server_types":[{"name":"cx23","cores":1,"memory":2,"architecture":"x86","disk":40}]}`},
		{"retired type", "/v1/server_types", `{"server_types":[{"name":"cx23","cores":2,"memory":4,"architecture":"x86","disk":40,"deprecated":true}]}`},
		{"missing location", "/v1/locations", `{"locations":[{"name":"fsn1"}]}`},
		{"missing account result", "/v1/servers", `{"servers":null}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			original := responses[tc.path]
			responses[tc.path] = tc.body
			verify(t, false)
			responses[tc.path] = original
			verify(t, true)
		})
	}
}

func TestHetznerRejectsInconsistentNetPrices(t *testing.T) {
	for _, bad := range []string{
		strings.Replace(fixturePrices, `"net"`, `"gross"`, 1),
		strings.ReplaceAll(fixturePrices, `"net"`, `"gross"`),
		strings.Replace(fixturePrices, `"6.49"`, `"-1"`, 1),
		strings.Replace(fixturePrices, `"6.49"`, `"649/100"`, 1),
		strings.Replace(fixturePrices, `"6.49"`, `"649e-2"`, 1),
		strings.Replace(fixturePrices, `"6.49"`, `"0"`, 1),
		strings.Replace(fixturePrices, `"location":"nbg1"`, `"location":"nbg1","price_monthly":{"net":"2"}},{"location":"nbg1"`, 1),
	} {
		client := &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(bad))}, nil
		})}
		if _, err := FetchPriceFact(context.Background(), client, "fixture", "hetzner", "nbg1", "cx23", true, time.Now()); err == nil {
			t.Errorf("invalid monthly price accepted for pre-tax quote: %s", bad)
		}
	}
}

func TestOfflineProviderPlanningNeedsOnlyCredentialStatus(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err = db.Exec(Schema()); err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) { t.Fatal("planning contacted a provider"); return nil, nil })}
	svc := &service{repo: NewRepository(db), client: client, now: time.Now,
		resolve: func(context.Context, string) (string, error) {
			t.Fatal("planning resolved a credential")
			return "", nil
		},
		configured: func(context.Context, string) (bool, error) { return false, nil }}
	ctx := t.Context()
	public, err := svc.ListProviders(ctx, connect.NewRequest(&setupv1.ListProvidersRequest{}))
	if err != nil || len(public.Msg.Providers) < 3 {
		t.Fatalf("provider list unavailable: %v", err)
	}
	for _, p := range public.Msg.Providers {
		t.Run(p.Id, func(t *testing.T) {
			read := func() *setupv1.ProviderReadiness {
				reply, err := svc.GetReadiness(ctx, connect.NewRequest(&setupv1.GetReadinessRequest{ProviderId: p.Id}))
				if err != nil {
					t.Fatal(err)
				}
				if reply.Msg.Readiness.GetPurchaseEnabled() {
					t.Fatal("account metadata enabled purchase")
				}
				return reply.Msg.Readiness
			}
			read()
			if p.Id == "akash" {
				svc.configured = func(context.Context, string) (bool, error) { return true, nil }
				defer func() { svc.configured = func(context.Context, string) (bool, error) { return false, nil } }()
				status := read()
				if status.GetCredentialStatus() != "ready_for_authorized_verification" || status.GetMarketSourceCredentialStatus() != "credential_present_unverified" {
					t.Fatal("wallet metadata misreported")
				}
				_, err := svc.VerifyProvider(ctx, connect.NewRequest(&setupv1.VerifyProviderRequest{ProviderId: p.Id}))
				if connect.CodeOf(err) != connect.CodeFailedPrecondition {
					t.Fatalf("unsigned provider verification: %v", err)
				}
			}
		})
	}
}
