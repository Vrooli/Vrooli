// Package accountview exposes a read-only view of a signed-in customer's
// accounts. It cannot charge a wallet, hold credits or admit paid work.
package accountview

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/vrooli/api-core/discovery"
	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
	credentialclient "github.com/vrooli/vrooli/packages/credentialclient-go"
	entitlementclient "github.com/vrooli/vrooli/packages/entitlementclient-go"
	monetization "github.com/vrooli/vrooli/packages/monetization-go"
)

var client = &http.Client{Timeout: 6 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

// NewReader shares the session resolver across requests. LPBS refresh tokens rotate once,
// so each access check must use the same refresh lock and issuer-bound cache.
func NewReader() Reader {
	var mu sync.Mutex
	var resolver *credentialclient.ConsumerSessionResolver
	resolve := func(ctx context.Context) (*View, error) {
		mu.Lock()
		defer mu.Unlock()
		if resolver == nil {
			authority, err := credentialauthority.Default()
			if err != nil {
				return nil, err
			}
			credentials, err := credentialclient.NewClient(credentialclient.ClientOptions{Authority: authority})
			if err != nil {
				return nil, err
			}
			resolver = &credentialclient.ConsumerSessionResolver{Credentials: credentials, HTTPClient: client}
		}
		var err error
		base := strings.TrimRight(strings.TrimSpace(os.Getenv("LPBS_URL")), "/")
		if base == "" {
			base, err = discovery.ResolveScenarioURLDefault(ctx, "landing-page-business-suite")
			if err != nil {
				return nil, err
			}
		}
		session, err := resolver.ResolveAt(ctx, base)
		if err != nil {
			return nil, err
		}
		return &View{base: base, token: session.AccessToken}, nil
	}
	return func(ctx context.Context) (*View, error) {
		v, err := resolve(ctx)
		if err != nil {
			return nil, err
		}
		return Read(ctx, v.base, v.token)
	}
}

func read(ctx context.Context, address, token string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return err
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return errors.New("owner unavailable")
	}
	return json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(out)
}

type Account struct {
	ID   string `json:"id"`
	Name string `json:"display_name"`
	Role string `json:"role"`
}
type Usage struct {
	ID        string            `json:"business_account_id"`
	Tier      string            `json:"tier"`
	Period    string            `json:"billing_period"`
	Limits    map[string]*int64 `json:"limits"`
	Remaining map[string]*int64 `json:"remaining"`
	Reserved  map[string]*int64 `json:"reserved"`
	Used      map[string]*int64 `json:"usage"`
	Wallet    *struct {
		Live      bool   `json:"livemode"`
		Available *int64 `json:"available"`
		OnHold    *int64 `json:"on_hold"`
	} `json:"wallet,omitempty"`
}

type Reader func(context.Context) (*View, error)

// View keeps session credentials private and exposes only linked accounts.
type View struct {
	base, token string
	accounts    []Account
}

var (
	ErrUnlinked = errors.New("select a linked account")
	ErrIdentity = errors.New("customer identity unavailable")
	ErrGrant    = errors.New("no verified compute allowance")
)

// Read checks membership using a customer session and its issuer.
// Applications that do not manage sessions should use NewReader.
func Read(ctx context.Context, base, token string) (*View, error) {
	var list struct {
		Accounts []Account `json:"accounts"`
	}
	if base == "" || token == "" || read(ctx, base+"/api/v1/business-accounts", token, &list) != nil {
		return nil, errors.New("customer accounts unavailable")
	}
	return &View{base: base, token: token, accounts: list.Accounts}, nil
}

func (v *View) Accounts() []Account { return append([]Account{}, v.accounts...) }

func (v *View) Usage(ctx context.Context, id string) (Usage, error) {
	if !v.linked(id) {
		return Usage{}, ErrUnlinked
	}
	var summary Usage
	if read(ctx, v.base+"/api/v1/usage/business-account-summary?business_account_id="+url.QueryEscape(id), v.token, &summary) != nil || summary.ID != id {
		return Usage{}, errors.New("usage could not be verified")
	}
	return summary, nil
}

func (v *View) linked(id string) bool {
	if id == "" || len(id) > 255 {
		return false
	}
	for _, a := range v.accounts {
		if a.ID == id {
			return true
		}
	}
	return false
}

// The credit view is informational. A signed plan limit is neither a balance
// nor a reservation. Compute Manager is the sole owner of compute_minutes.
type ComputeGrant struct {
	Account string    `json:"business_account_id"`
	Expires time.Time `json:"expiresAt"`
	Limit   int64     `json:"minutesLimit"`
}

func (v *View) ComputeAllowance(ctx context.Context, accountID string) (ComputeGrant, error) {
	if !v.linked(accountID) {
		return ComputeGrant{}, ErrUnlinked
	}
	base, token := v.base, v.token
	identity, err := credentialclient.ResolveConsumerIdentity(ctx, base, token, client)
	if err != nil {
		return ComputeGrant{}, ErrIdentity
	}

	leases := entitlementclient.NewClient(base, nil, client)
	gate := monetization.NewGateForApp(leases, nil, "business_suite", computeApp)
	decision := gate.Meter(monetization.WithAccessToken(ctx, token), identity, "compute_minutes")
	return verifiedAllowance(decision, accountID, identity)
}

const computeApp = "compute-manager"

func verifiedAllowance(decision monetization.Decision, accountID, identity string) (ComputeGrant, error) {
	lease := decision.Lease
	if !decision.Allowed || !decision.LimitFound || lease.BusinessAccountID != accountID || lease.UserIdentity != identity || !time.Now().Before(lease.NotAfter) {
		return ComputeGrant{}, ErrGrant
	}
	// A legacy account-wide limit cannot establish a grant for this app.
	for _, grant := range lease.AppEntitlements {
		if grant.AppKey == computeApp && grant.BundleKey == "business_suite" {
			return ComputeGrant{Account: accountID, Expires: lease.NotAfter, Limit: decision.Limit}, nil
		}
	}
	return ComputeGrant{}, ErrGrant
}
