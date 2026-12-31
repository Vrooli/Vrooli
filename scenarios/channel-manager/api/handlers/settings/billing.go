package settings

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"channel-manager/internal/operator"
	"connectrpc.com/connect"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/localhttp"

	authority "github.com/vrooli/vrooli/packages/credential-authority-go"
	credential "github.com/vrooli/vrooli/packages/credentialclient-go"
	lpbs "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1"
	pricing "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1/landing_page_business_suite_v1connect"
)

type billing struct {
	session       *credential.ConsumerSessionResolver
	mu            sync.Mutex
	pending       credential.DeviceStart
	expires, next time.Time
	owner         string
}

func newBilling(client *http.Client) *billing {
	base := strings.TrimRight(strings.TrimSpace(os.Getenv("LPBS_URL")), "/")
	if base == "" {
		base = "https://vrooli.com"
	}
	issuer, err := url.Parse(base)
	if err != nil || issuer.Path != "" || strings.Contains(base, "#") || credential.ValidateSubscriptionAuthority(base) != nil {
		return nil
	}
	a, err := authority.Default()
	if err != nil {
		return nil
	}
	credentials, err := credential.NewClient(credential.ClientOptions{Authority: a})
	if err != nil {
		return nil
	}
	return &billing{session: &credential.ConsumerSessionResolver{Credentials: credentials, LPBSBaseURL: base, HTTPClient: client}}
}

type account struct {
	ID   string `json:"id"`
	Name string `json:"display_name"`
	Role string `json:"role"`
}
type usage struct {
	ID        string           `json:"business_account_id"`
	Period    string           `json:"billing_period"`
	Tier      string           `json:"tier"`
	Limits    map[string]int64 `json:"limits"`
	Used      map[string]int64 `json:"usage"`
	Reserved  map[string]int64 `json:"reserved"`
	Remaining map[string]int64 `json:"remaining"`
	Wallet    *struct {
		Available *int64 `json:"available"`
		Held      *int64 `json:"on_hold"`
		Live      bool   `json:"livemode"`
		History   []struct {
			Feature string `json:"feature_id"`
			Credits int64  `json:"credits"`
			Calls   int64  `json:"calls"`
		} `json:"history"`
	} `json:"wallet"`
}

func (b *billing) serve(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if !operator.Verified(ctx) {
		fail(w, 403, "Verify your operator identity to view business accounts.")
		return
	}
	p, _ := identity.PrincipalFromContext(ctx)
	owner := p.OwnerSubject()
	if localhttp.IsOwner(ctx) {
		owner = "local-owner"
	}
	if owner == "" {
		fail(w, 403, "A verified account is required.")
		return
	}
	if b == nil {
		fail(w, 503, "Vrooli account storage is unavailable.")
		return
	}
	if r.Method == "POST" {
		b.signin(w, r, owner)
		return
	}
	access, err := b.session.Resolve(ctx)
	if errors.Is(err, credential.ErrCredentialAbsent) {
		send(w, map[string]any{"linked": false})
		return
	}
	if err != nil || access.AccessToken == "" {
		fail(w, 503, "Vrooli could not verify this computer’s session. Check your linked account.")
		return
	}
	b.summary(w, r, access.AccessToken)
}

// The configured issuer is the sole account destination. Only the account
// query and a validated receipt segment can vary across browser requests.
func (b *billing) get(ctx context.Context, token, accountID, reservation string, out any) bool {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, b.session.LPBSBaseURL+"/api/v1/business-accounts", nil)
	if err != nil {
		return false
	}
	if accountID != "" {
		req.URL.Path = "/api/v1/usage/business-account-summary"
		if reservation != "" {
			if !receiptID.MatchString(reservation) {
				return false
			}
			req.URL.Path = "/api/v1/usage/business-accounts/" + reservation + "/browser-receipt"
		}
		req.URL.RawQuery = url.Values{"business_account_id": {accountID}}.Encode()
	}
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := b.session.HTTPClient.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	return resp.StatusCode == 200 && read(resp.Body, out)
}

var receiptID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)

type receipt struct {
	ID          string `json:"business_account_id"`
	Reservation string `json:"reservation_id"`
	Status      string `json:"status"`
	Model       string `json:"model"`
	Provider    string `json:"provider"`
	Credits     *int64 `json:"credits_charged"`
	Actions     *int64 `json:"browser_actions"`
}

func (b *billing) summary(w http.ResponseWriter, r *http.Request, token string) {
	ctx := r.Context()
	var list struct {
		Accounts []account `json:"accounts"`
		Default  string    `json:"default_business_account_id"`
	}
	if !b.get(ctx, token, "", "", &list) || list.Accounts == nil {
		fail(w, 503, "Could not verify business account membership.")
		return
	}
	result := map[string]any{"linked": true, "accounts": list.Accounts, "portal": b.session.LPBSBaseURL + "/account"}
	selected := r.URL.Query().Get("account")
	if selected != "" {
		if !slices.ContainsFunc(list.Accounts, func(a account) bool { return a.ID == selected && a.Role != "" }) {
			fail(w, 403, "This business account is no longer available.")
			return
		}
		if reservation := r.URL.Query().Get("receipt"); reservation != "" {
			b.sendReceipt(w, ctx, token, selected, reservation)
			return
		}
		b.sendUsage(w, ctx, token, selected, list.Default, result)
		return
	}
	send(w, result)
}

func (b *billing) sendReceipt(w http.ResponseWriter, ctx context.Context, token, selected, reservation string) {
	var item receipt
	if !b.get(ctx, token, selected, reservation, &item) || item.Reservation != reservation || item.ID != selected {
		fail(w, 404, "No verified receipt for that account and reservation.")
		return
	}
	send(w, map[string]any{"receipt": item})
}

func (b *billing) sendUsage(w http.ResponseWriter, ctx context.Context, token, selected, defaultID string, result map[string]any) {
	var u usage
	if !b.get(ctx, token, selected, "", &u) || u.ID != selected {
		fail(w, 503, "Could not verify the selected account’s usage.")
		return
	}
	result["usage"] = u
	result["default_payer"] = defaultID == selected
	// The catalog owns the display unit. Never treat integer ledger units as customer credits.
	client := pricing.NewPricingServiceClient(b.session.HTTPClient, b.session.LPBSBaseURL)
	if resp, err := client.GetPricing(ctx, connect.NewRequest(&lpbs.GetPricingRequest{})); err == nil {
		bundle := resp.Msg.GetPricing().GetBundle()
		result["multiplier"] = bundle.GetDisplayCreditsMultiplier()
		result["label"] = bundle.GetDisplayCreditsLabel()
	}
	send(w, result)
}

// Keep the device secret in this process, bound to the verified operator.
// Only an explicit approval on Vrooli can create a new machine session.
func (b *billing) signin(w http.ResponseWriter, r *http.Request, owner string) {
	var input struct {
		Action string
		Code   string
	}
	if !read(http.MaxBytesReader(w, r.Body, 1024), &input) {
		fail(w, 400, "Choose a sign-in action.")
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	ctx := r.Context()
	if input.Action == "begin" {
		b.beginSignin(w, ctx, owner)
		return
	}
	if owner != b.owner || input.Code != b.pending.Code || !time.Now().Before(b.expires) {
		fail(w, 409, "Start a new sign-in.")
		return
	}
	if input.Action == "cancel" {
		b.clearSignin()
		send(w, map[string]bool{"cancelled": true})
		return
	}
	if input.Action != "check" {
		fail(w, 400, "Choose a sign-in action.")
		return
	}
	b.pollSignin(w, ctx)
}

func (b *billing) clearSignin() {
	b.pending = credential.DeviceStart{}
	b.owner = ""
}

func (b *billing) beginSignin(w http.ResponseWriter, ctx context.Context, owner string) {
	s := b.session
	current, err := s.Credentials.Status(ctx, credential.SubscriptionIdentity, credential.SubscriptionField)
	if err != nil || current.Configured {
		fail(w, 409, "Check this computer’s existing Vrooli session first.")
		return
	}
	start, err := credential.BeginDevice(ctx, s.HTTPClient, s.LPBSBaseURL, "Channel Manager")
	if err != nil {
		fail(w, 503, "Vrooli sign-in is unavailable.")
		return
	}
	b.pending = start
	b.expires = time.Now().Add(start.ExpiresIn)
	b.owner = owner
	b.next = time.Now().Add(start.Interval)
	send(w, map[string]string{"code": start.Code, "url": s.LPBSBaseURL + credential.DeviceVerificationPath})
}

func (b *billing) pollSignin(w http.ResponseWriter, ctx context.Context) {
	s := b.session
	pending := func() { send(w, map[string]bool{"pending": true}) }
	if time.Now().Before(b.next) {
		pending()
		return
	}
	token, err := credential.PollDevice(ctx, s.HTTPClient, s.LPBSBaseURL, b.pending.Secret)
	if errors.Is(err, credential.ErrDevicePending) || errors.Is(err, credential.ErrDeviceSlowDown) {
		if errors.Is(err, credential.ErrDeviceSlowDown) {
			b.pending.Interval += 5 * time.Second
		}
		b.next = time.Now().Add(b.pending.Interval)
		pending()
		return
	}
	b.clearSignin()
	if err != nil {
		fail(w, 409, "Approval could not be verified. Start a new sign-in.")
		return
	}
	err = s.ChangeCredential(func() error {
		current, err := s.Credentials.Status(ctx, credential.SubscriptionIdentity, credential.SubscriptionField)
		if err != nil || current.Configured {
			return errors.New("session changed")
		}
		_, err = s.Credentials.Provision(ctx, credential.ProvisionRequest{Identity: credential.SubscriptionIdentity, Field: credential.SubscriptionField, Value: token})
		return err
	})
	if err != nil {
		fail(w, 409, "Could not link the session. Refresh to check this computer’s account.")
		return
	}
	send(w, map[string]bool{"linked": true})
}
