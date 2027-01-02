package accounts_test

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	accountsH "compute-manager/handlers/accounts"
	costsH "compute-manager/handlers/costs"
	"compute-manager/internal/accounts"
	"compute-manager/internal/costs"
	"compute-manager/internal/limit"
	"compute-manager/internal/pretend"
	"compute-manager/internal/provider"
	"compute-manager/internal/provider/clouds"
	"compute-manager/internal/rates"
	"compute-manager/internal/reconcile"
	"compute-manager/internal/rental"
	"compute-manager/internal/server"
	"compute-manager/internal/store"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/schedule"
	accountsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/accounts"
	accountsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/accounts/accounts_v1connect"
	costsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/costs/costs_v1connect"
	rentalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental"
	_ "modernc.org/sqlite"
)

type keys map[string]string

func (k keys) Resolve(_ context.Context, field string) (string, error) { return k[field], nil }
func (k keys) Configured(_ context.Context, field string) (bool, error) {
	return k[field] != "", nil
}

type none struct{}

func (none) OutOfSight(context.Context, string, []string) ([]*rentalv1.Consequence, error) {
	return nil, nil
}

func (none) Rented(context.Context) ([]reconcile.Rented, error) { return nil, nil }

// tenant is somebody else's verified account, with every scope.
type tenant struct{}

func (tenant) Source() identity.AuthSource { return identity.SourceScenarioAuthenticator }
func (a tenant) VerifyRequest(_ context.Context, r *http.Request) (identity.Principal, error) {
	if r.Header.Get("Authorization") != "Bearer tenant" {
		return identity.Principal{}, identity.NewFailure(identity.FailureMissing, a.Source())
	}
	return identity.Principal{Kind: identity.ActorHuman, Verified: true, Subject: "account", Source: a.Source(), Scopes: []string{"compute-manager:write", "compute-manager:read"}}, nil
}

type treasury struct {
	err error
	set *accountsv1.AgentAllowance
}

func (t *treasury) List(context.Context, string) ([]*accountsv1.AgentAllowance, error) {
	return nil, t.err
}
func (t *treasury) Set(_ context.Context, _ string, a *accountsv1.AgentAllowance) (*accountsv1.AgentAllowance, error) {
	t.set = a
	return a, t.err
}

type rig struct {
	t     *testing.T
	cloud *pretend.Cloud
	parts func(provider authn.Provider) http.Handler
	// treasury is what Treasury answers with.
	treasury *treasury
}

func newRig(t *testing.T) *rig {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+filepath.Join(t.TempDir(), "accounts.db")+"?_pragma=synchronous(off)")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if _, err := db.Exec(store.Schema() + accounts.Schema() + reconcile.Schema() + limit.Schema() + rates.Schema() + costs.Schema()); err != nil {
		t.Fatal(err)
	}
	cloud, base, stop := pretend.Serve("digitalocean", time.Now)
	t.Cleanup(stop)
	cloud.Plant(pretend.Machine{Name: "blog", Size: "s-2vcpu-4gb", Region: "nyc3"})
	svc := &accounts.Service{Repo: accounts.NewRepository(db), Keys: keys{"digitalocean-api-token": pretend.FullKey}, Rentals: none{}}
	adapters, err := clouds.New(clouds.Options{Token: svc.Token, BaseURLs: map[string]string{"digitalocean": base}})
	if err != nil {
		t.Fatal(err)
	}
	svc.Providers = provider.NewRegistry(adapters...)
	svc.Reconcile = &reconcile.Service{DB: db, Providers: svc.Providers, Rentals: none{}}
	fx := &rates.Store{DB: db}
	gate := &limit.Gate{DB: db, Rates: fx, Elsewhere: func(context.Context, limit.Querier) ([]limit.Commitment, []limit.Unpriced, error) {
		return nil, []limit.Unpriced{{ID: "found:digitalocean/9", Name: "Old box"}}, nil
	}}
	figures := &costs.Service{DB: db, Providers: svc.Providers, Rentals: none{}, Reconcile: svc.Reconcile, Accounts: svc, Prices: svc, Rates: fx, Limit: gate}
	svc.Costs = figures
	away := &treasury{err: errors.New("down")}
	return &rig{t: t, cloud: cloud, treasury: away, parts: func(p authn.Provider) http.Handler {
		return server.New(server.Deps{Auth: authn.Config{Providers: []authn.Provider{p}}, Clock: schedule.System(), Logger: log.New(io.Discard, "", 0)},
			accountsH.NewModule(svc, gate, away), costsH.NewModule(figures)).Handler()
	}}
}

func (r *rig) send(who, route, body string) (int, string) {
	r.t.Helper()
	var p authn.Provider = authn.NewPersonalLocalProviderWithSessionToken("fixture")
	if strings.HasPrefix(who, "tenant") {
		p = tenant{}
	}
	req := httptest.NewRequest(http.MethodPost, route, bytes.NewBufferString(body))
	req.RemoteAddr, req.Host = "127.0.0.1:4000", "127.0.0.1:9000"
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Connect-Protocol-Version", "1")
	switch who {
	case "operator", "agent":
		req.Header.Set("X-Vrooli-Local-Session", "fixture")
		if who == "agent" {
			req.Header.Set("X-Agent-Identity-Token", "untrusted")
		}
	case "tunnel", "tenant elsewhere":
		req.Header.Set("X-Forwarded-Host", "vrooli.example.com")
	case "network":
		req.RemoteAddr = "192.0.2.1:4000"
	case "phone":
		req.Header.Set("X-Forwarded-For", "192.168.1.9")
		req.Header.Set("X-Forwarded-Host", "192.168.1.2:3000")
		req.Header.Set("Origin", "http://192.168.1.2:3000")
	case "rebound":
		req.Host = "attacker.example"
	}
	if p.Source() == (tenant{}).Source() {
		req.Header.Set("Authorization", "Bearer tenant")
	}
	w := httptest.NewRecorder()
	r.parts(p).ServeHTTP(w, req)
	return w.Code, w.Body.String()
}

const provided = `{"providerId":"digitalocean"}`

func TestWhoMayLookAndWhoMayChange(t *testing.T) {
	r := newRig(t)
	if code, body := r.send("operator", accountsconnect.AccountsServiceConnectProcedure, provided); code != 200 || !strings.Contains(body, "PERMISSION_LOOK") {
		t.Fatalf("connecting starts at looking: %d %s", code, body)
	}
	looks := map[string]string{
		accountsconnect.AccountsServiceListAccountsProcedure: `{}`, accountsconnect.AccountsServiceCheckAccountProcedure: provided,
		accountsconnect.AccountsServiceReviewDisconnectProcedure: provided, accountsconnect.AccountsServiceGetLimitProcedure: `{}`,
		accountsconnect.AccountsServiceListAgentAllowancesProcedure: `{}`, costsconnect.CostsServiceGetMonthProcedure: `{}`,
	}
	for route, body := range looks {
		for _, who := range []string{"nobody", "operator", "agent", "phone"} {
			want := 200
			if who == "phone" && route == accountsconnect.AccountsServiceCheckAccountProcedure {
				want = 401 // It asks the provider with the stored key.
			}
			if code, answer := r.send(who, route, body); code != want {
				t.Errorf("%s at home, %s: %d %s", who, route, code, answer)
			}
		}
		// Signing in would help someone elsewhere; it would not help another tenant.
		for who, want := range map[string]int{"tunnel": 401, "network": 401, "rebound": 401, "tenant elsewhere": 403} {
			if code, _ := r.send(who, route, body); code != want {
				t.Errorf("%s, %s: %d", who, route, code)
			}
		}
	}
	changes := map[string]string{
		accountsconnect.AccountsServiceConnectProcedure: `{"providerId":"digitalocean","permission":"PERMISSION_RENT"}`, accountsconnect.AccountsServiceDisconnectProcedure: provided,
		accountsconnect.AccountsServiceSetRegionProcedure: `{"providerId":"digitalocean","region":"nyc3"}`, accountsconnect.AccountsServiceSetLimitProcedure: `{"monthly":{"currency":"USD","micros":"900000000"}}`,
		accountsconnect.AccountsServiceSetAgentAllowanceProcedure: `{"agentId":"a","enabled":true}`, costsconnect.CostsServiceSetAgentsWaitProcedure: `{"wait":true}`,
	}
	for route, body := range changes {
		for who, want := range map[string]int{"nobody": 401, "phone": 401, "agent": 403, "tenant": 403, "tunnel": 401, "network": 401} {
			if code, answer := r.send(who, route, body); code != want {
				t.Errorf("%s, %s: %d %s", who, route, code, answer)
			}
		}
	}
	// Nothing keeps to these two choices yet, so not even the owner is told that
	// they were taken.
	for _, route := range []string{accountsconnect.AccountsServiceSetRegionProcedure, costsconnect.CostsServiceSetAgentsWaitProcedure} {
		if code, answer := r.send("operator", route, changes[route]); code != 501 {
			t.Errorf("%s: %d %s", route, code, answer)
		}
	}
	if _, body := r.send("operator", accountsconnect.AccountsServiceListAccountsProcedure, `{}`); strings.Contains(body, "PERMISSION_RENT") {
		t.Errorf("a refused change took effect: %s", body)
	}
	if len(r.cloud.Writes()) != 0 {
		t.Errorf("the provider was asked to change something: %v", r.cloud.Writes())
	}
}

func TestAllowancesSayWhenASignInWouldShowThem(t *testing.T) {
	for name, tc := range map[string]struct {
		err  error
		want bool
	}{
		"nobody signed in":      {&rental.PersonNeeded{Reason: "Sign in."}, true},
		"an old sign-in":        {connect.NewError(connect.CodeUnauthenticated, errors.New("expired")), true},
		"Treasury is not there": {errors.New("down"), false},
	} {
		r := newRig(t)
		r.treasury.err = tc.err
		if code, body := r.send("nobody", accountsconnect.AccountsServiceListAgentAllowancesProcedure, `{}`); code != 200 || strings.Contains(body, `"signInNeeded":true`) != tc.want || !strings.Contains(body, "unavailableReason") {
			t.Errorf("%s: %d %s", name, code, body)
		}
	}
}

func TestLimitAndAllowances(t *testing.T) {
	r := newRig(t)
	if _, body := r.send("nobody", accountsconnect.AccountsServiceGetLimitProcedure, `{}`); strings.Contains(body, `"monthly"`) || !strings.Contains(body, `"suggested"`) {
		t.Errorf("before a choice there is only a suggestion: %s", body)
	}
	if code, body := r.send("operator", accountsconnect.AccountsServiceSetLimitProcedure, `{"monthly":{"currency":"USD","micros":"40000000"}}`); code != 200 || !strings.Contains(body, `"40000000"`) || !strings.Contains(body, `"due"`) || !strings.Contains(body, `"withoutPrice":["Old box"]`) {
		t.Errorf("%d %s", code, body)
	}
	if code, _ := r.send("operator", accountsconnect.AccountsServiceSetLimitProcedure, `{}`); code != 400 {
		t.Errorf("no amount: %d", code)
	}
	if code, body := r.send("nobody", accountsconnect.AccountsServiceListAgentAllowancesProcedure, `{}`); code != 200 || !strings.Contains(body, "unavailableReason") {
		t.Errorf("Treasury is down: %d %s", code, body)
	}
	for body, want := range map[string]int{`{"providerId":"nowhere"}`: 404, `{"providerId":"hetzner"}`: 400} {
		if code, answer := r.send("nobody", accountsconnect.AccountsServiceCheckAccountProcedure, body); code != want {
			t.Errorf("%s: %d %s", body, code, answer)
		}
	}
	if code, _ := r.send("nobody", costsconnect.CostsServiceGetMonthProcedure, `{"month":"2999-01"}`); code != 400 {
		t.Errorf("a month to come: %d", code)
	}
}

// TestSetAgentAllowancePreservesWeeklyAskAboveAndEnabled proves the API layer
// passes the three allowance values through without swapping or rescaling them,
// and refuses an allowance with no agent or a negative amount before Treasury is
// called.
func TestSetAgentAllowancePreservesWeeklyAskAboveAndEnabled(t *testing.T) {
	r := newRig(t)
	r.treasury.err = nil
	code, body := r.send("operator", accountsconnect.AccountsServiceSetAgentAllowanceProcedure,
		`{"agentId":"sessions:opencode","enabled":true,"weekly":{"currency":"USD","micros":"10000000"},"askAbove":{"currency":"USD","micros":"5250000"}}`)
	if code != 200 {
		t.Fatalf("set allowance: %d %s", code, body)
	}
	if r.treasury.set == nil || r.treasury.set.GetAgentId() != "sessions:opencode" || !r.treasury.set.GetEnabled() ||
		r.treasury.set.GetWeekly().GetMicros() != 10_000_000 || r.treasury.set.GetAskAbove().GetMicros() != 5_250_000 ||
		r.treasury.set.GetWeekly().GetCurrency() != "USD" {
		t.Fatalf("Treasury was asked for %v", r.treasury.set)
	}
	if !strings.Contains(body, `"10000000"`) || !strings.Contains(body, `"5250000"`) {
		t.Fatalf("response lost the allowance amounts: %s", body)
	}
	r.treasury.set = nil
	for _, invalid := range []string{
		`{"enabled":true}`,
		`{"agentId":"sessions:opencode","enabled":true,"weekly":{"currency":"USD","micros":"-1"}}`,
	} {
		if code, body := r.send("operator", accountsconnect.AccountsServiceSetAgentAllowanceProcedure, invalid); code != 400 {
			t.Errorf("%s: %d %s", invalid, code, body)
		}
	}
	if r.treasury.set != nil {
		t.Fatalf("invalid allowance reached Treasury: %v", r.treasury.set)
	}
}
