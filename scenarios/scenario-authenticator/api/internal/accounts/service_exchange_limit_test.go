package accounts

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/api-core/schedule"
	"scenario-authenticator/internal/authcrypto"
	"scenario-authenticator/internal/ratelimit"
	"scenario-authenticator/internal/redisstate"
)

// exchangeLimitFixture is a service with two issued principals and exchange
// budgets small enough to spend in a test. Credentials exist only here.
type exchangeLimitFixture struct {
	service *Service
	clock   *schedule.Fake
	creds   map[string]string
}

func newExchangeLimitFixture(t *testing.T, perPrincipal, rejected int, store redisstate.Store) exchangeLimitFixture {
	t.Helper()
	clock := schedule.NewFake(time.Date(2026, 11, 14, 12, 0, 10, 0, time.UTC))
	repo, _ := newRepo(t)
	keys, err := authcrypto.LoadOrGenerate(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	signer := authcrypto.NewSigner(keys, authcrypto.SignerConfig{Issuer: "scenario-authenticator", Expiry: time.Hour, Now: clock.Now})
	profiles, err := ParseServicePrincipalProfiles(`[
		{"name":"alpha-hub","resource":"hub","scopes":["hub:send"],"issuers":["operator"]},
		{"name":"beta-hub","resource":"hub","scopes":["hub:send"],"issuers":["operator"]}]`)
	if err != nil {
		t.Fatal(err)
	}
	custody := &memoryServiceCustody{values: map[string]string{}}
	creds := map[string]string{}
	for _, name := range []string{"alpha-hub", "beta-hub"} {
		creds[name] = serviceCredentialPrefix + name + ".0123456789abcdef0123456789abcdef0123456789a"
		if err := custody.Put(name, "hub", creds[name]); err != nil {
			t.Fatal(err)
		}
	}
	limiter := func(limit int) *ratelimit.Limiter {
		return ratelimit.New(store, ratelimit.Config{Limit: limit, Window: time.Minute}, clock.Now)
	}
	svc := NewService(ServiceConfig{
		Repo: repo, Signer: signer, Clock: clock,
		ResourceAudiences: map[string]string{"hub": "scenario-authenticator:hub"},
		ServicePrincipals: profiles, ServiceCustody: custody,
		ExchangeLimits: ExchangeLimits{PerPrincipal: limiter(perPrincipal), Rejected: limiter(rejected)},
	})
	return exchangeLimitFixture{service: svc, clock: clock, creds: creds}
}

func (f exchangeLimitFixture) exchange(name string) error {
	_, err := f.service.ExchangeServiceCredential(context.Background(), f.creds[name], RequestMeta{})
	return err
}

// One principal's burst spends only its own budget. This is the regression: the
// budget was one per host, so a single noisy caller made every service's token
// refresh fail.
func TestExchangeBudgetIsPerPrincipal(t *testing.T) {
	f := newExchangeLimitFixture(t, 3, 20, redisstate.NewMemory())
	for i := 0; i < 3; i++ {
		if err := f.exchange("alpha-hub"); err != nil {
			t.Fatalf("exchange %d within budget: %v", i+1, err)
		}
	}
	err := f.exchange("alpha-hub")
	var limited *ExchangeRateLimitedError
	if !errors.As(err, &limited) || !errors.Is(err, ErrExchangeRateLimited) || errors.Is(err, ErrServiceCredentialRejected) {
		t.Fatalf("exchange over budget = %v, want a rate limit that is not a rejected credential", err)
	}
	if limited.RetryAfter != 50*time.Second {
		t.Fatalf("retry after %v, want the 50s left of the window", limited.RetryAfter)
	}
	if !strings.Contains(err.Error(), "retry after 50s") {
		t.Fatalf("message %q does not say when to retry", err)
	}
	for i := 0; i < 3; i++ {
		if err := f.exchange("beta-hub"); err != nil {
			t.Fatalf("other principal's exchange %d refused while alpha was limited: %v", i+1, err)
		}
	}

	f.clock.Advance(50 * time.Second)
	if err := f.exchange("alpha-hub"); err != nil {
		t.Fatalf("exchange in the next window: %v", err)
	}
}

// Failed exchanges are counted against a budget of their own: they can be
// refused when it is spent, and they never use up a principal's budget or turn
// away a valid credential.
func TestRejectedExchangesNeverSpendOrBlockAValidPrincipal(t *testing.T) {
	f := newExchangeLimitFixture(t, 2, 3, redisstate.NewMemory())
	bad := serviceCredentialPrefix + "alpha-hub.wrong"
	for i := 0; i < 3; i++ {
		if _, err := f.service.ExchangeServiceCredential(context.Background(), bad, RequestMeta{}); !errors.Is(err, ErrServiceCredentialRejected) {
			t.Fatalf("bad credential %d = %v, want rejected", i+1, err)
		}
	}
	if _, err := f.service.ExchangeServiceCredential(context.Background(), bad, RequestMeta{}); !errors.Is(err, ErrExchangeRateLimited) {
		t.Fatalf("bad credential over the rejected budget = %v, want rate limited", err)
	}
	for i := 0; i < 2; i++ {
		if err := f.exchange("alpha-hub"); err != nil {
			t.Fatalf("valid exchange %d refused after a flood of bad credentials: %v", i+1, err)
		}
	}
}

func TestExchangeFailsClosedWhenTheLimitStoreIsUnavailable(t *testing.T) {
	f := newExchangeLimitFixture(t, 3, 3, nil)
	if err := f.exchange("alpha-hub"); !errors.Is(err, ErrExchangeLimitUnavailable) {
		t.Fatalf("valid exchange with no limit store = %v, want ErrExchangeLimitUnavailable", err)
	}
	if _, err := f.service.ExchangeServiceCredential(context.Background(), "garbage", RequestMeta{}); !errors.Is(err, ErrServiceCredentialRejected) {
		t.Fatalf("bad credential with no limit store = %v, want rejected", err)
	}
}
