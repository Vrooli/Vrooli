// Package integration contains narrow cross-scenario clients. It does not
// duplicate either scenario's database or business rules.
package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
	credentialclient "github.com/vrooli/vrooli/packages/credentialclient-go"

	"compute-manager/internal/clock"
	"compute-manager/internal/meter"
)

type LPBSCredits struct {
	BaseURL  string
	Bindings []authn.OwnerBinding
	Token    func(context.Context) (string, error)
	Client   *http.Client
	Now      func() time.Time
}

func NewLPBSCredits(base string, bindings []authn.OwnerBinding, credentials credentialclient.Client) *LPBSCredits {
	client := &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resolver := &credentialclient.ConsumerSessionResolver{Credentials: credentials, LPBSBaseURL: base, HTTPClient: client}
	return &LPBSCredits{BaseURL: base, Bindings: bindings, Client: client, Token: func(ctx context.Context) (string, error) {
		session, err := resolver.Resolve(ctx)
		return session.AccessToken, err
	}}
}

// Payer resolves the subscription subject from the same scoped policy that
// canonicalizes the local operator. Never choose between ambiguous accounts.
func (c *LPBSCredits) Payer(owner string) (string, error) {
	var payer string
	for _, b := range c.Bindings {
		if b.Source != identity.SourceConsumerAccessToken {
			continue
		}
		if b.CanonicalSubject == owner {
			if payer != "" && payer != b.Subject {
				return "", fmt.Errorf("multiple subscription accounts bound to compute owner")
			}
			payer = b.Subject
		}
	}
	if owner == "" || payer == "" || strings.TrimSpace(payer) != payer {
		return "", fmt.Errorf("subscription account binding required")
	}
	for _, b := range c.Bindings {
		if b.Source == identity.SourceConsumerAccessToken && b.Subject == payer && b.CanonicalSubject != owner {
			return "", fmt.Errorf("conflicting subscription owner bindings")
		}
	}
	return payer, nil
}

func (c *LPBSCredits) access(ctx context.Context) (string, error) {
	if c.Token == nil {
		return "", fmt.Errorf("subscription session required")
	}
	token, err := c.Token(ctx)
	if err != nil || strings.TrimSpace(token) == "" {
		return "", fmt.Errorf("subscription session unavailable")
	}
	return token, nil
}

func (c *LPBSCredits) VerifyPayer(ctx context.Context, payer string) error {
	token, err := c.access(ctx)
	if err != nil {
		return err
	}
	return c.checkSession(ctx, token, payer)
}

func (c *LPBSCredits) checkSession(ctx context.Context, token, payer string) error {
	// Pin one session across both calls. Older subscription servers may not
	// enforce expected_user_id themselves.
	var session struct {
		User struct {
			ID string `json:"id"`
		} `json:"user"`
	}
	if err := c.call(ctx, token, http.MethodGet, "/api/v1/auth/me", nil, &session); err != nil {
		return err
	}
	if session.User.ID != payer {
		return fmt.Errorf("subscription session does not match the compute owner")
	}
	return nil
}

type quotaReceipt struct {
	ReservationID string `json:"reservation_id"`
	Status        string `json:"status"`
}

func (c *LPBSCredits) ReserveCredits(ctx context.Context, user, limit string, amount float64, window time.Duration) (meter.Reservation, error) {
	payer, err := c.Payer(user)
	if err != nil {
		return meter.Reservation{}, err
	}
	token, err := c.access(ctx)
	if err != nil {
		return meter.Reservation{}, err
	}
	if err := c.checkSession(ctx, token, payer); err != nil {
		return meter.Reservation{}, err
	}
	var response quotaReceipt
	if err := c.call(ctx, token, http.MethodPost, "/api/v1/usage/reservations", map[string]any{"expected_user_id": payer, "limit_key": limit, "amount": int64(amount), "window_seconds": int64(window.Seconds())}, &response); err != nil {
		return meter.Reservation{}, err
	}
	if response.ReservationID == "" || response.Status != "pending" {
		return meter.Reservation{}, fmt.Errorf("landing-page-business-suite did not confirm a pending reservation")
	}
	now := c.Now
	if now == nil {
		now = clock.System{}.Now
	}
	return meter.Reservation{ID: response.ReservationID, ExpiresAt: now().Add(window)}, nil
}

func (c *LPBSCredits) ReleaseReservation(ctx context.Context, id string) error {
	return c.settle(ctx, id, "release", "released", map[string]any{})
}

func (c *LPBSCredits) FinalizeReservation(ctx context.Context, id string, amount float64) error {
	return c.settle(ctx, id, "finalize", "finalized", map[string]any{"actual_amount": int64(amount)})
}

func (c *LPBSCredits) settle(ctx context.Context, id, action, status string, payload any) error {
	token, err := c.access(ctx)
	if err != nil {
		return err
	}
	var receipt quotaReceipt
	if err := c.call(ctx, token, http.MethodPost, "/api/v1/usage/reservations/"+url.PathEscape(id)+"/"+action, payload, &receipt); err != nil {
		return err
	}
	if receipt.ReservationID != id || receipt.Status != status {
		return fmt.Errorf("subscription service did not confirm %s for this reservation", action)
	}
	return nil
}

func (c *LPBSCredits) call(ctx context.Context, token, method, path string, payload any, output any) error {
	if strings.TrimSpace(c.BaseURL) == "" {
		return fmt.Errorf("landing-page-business-suite base URL is not configured")
	}
	var body io.Reader
	if payload != nil {
		data, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		body = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(c.BaseURL, "/")+path, body)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	client := http.Client{Timeout: 10 * time.Second}
	if c.Client != nil {
		client = *c.Client
	}
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("landing-page-business-suite request: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusPaymentRequired {
		return meter.ErrInsufficientCredits
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("landing-page-business-suite returned %s", resp.Status)
	}
	if output != nil {
		return json.NewDecoder(resp.Body).Decode(output)
	}
	return nil
}
