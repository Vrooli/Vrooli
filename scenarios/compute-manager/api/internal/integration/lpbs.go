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

// CheckComputeMinutes is a read-only preview. The subsequent reservation
// repeats the subject check and atomically claims capacity inside LPBS.
func (c *LPBSCredits) CheckComputeMinutes(ctx context.Context, payer string, minutes int64) error {
	if minutes <= 0 || strings.TrimSpace(payer) == "" {
		return fmt.Errorf("a subscription and positive compute minutes are required")
	}
	token, err := c.access(ctx)
	if err != nil {
		return err
	}
	if err := c.checkSession(ctx, token, payer); err != nil {
		return err
	}
	var quota struct {
		CanProceed *bool  `json:"can_proceed"`
		Remaining  *int64 `json:"remaining"`
		LimitKey   string `json:"limit_key"`
	}
	if err := c.call(ctx, token, http.MethodGet, "/api/v1/usage/check?limit_key=compute_minutes", "", nil, &quota); err != nil {
		return err
	}
	if quota.LimitKey != "compute_minutes" || quota.CanProceed == nil || quota.Remaining == nil || *quota.Remaining < -1 ||
		*quota.CanProceed != (*quota.Remaining != 0) {
		return fmt.Errorf("invalid subscription capacity response")
	}
	if *quota.Remaining != -1 && *quota.Remaining < minutes {
		return meter.ErrInsufficientCredits
	}
	return nil
}

func (c *LPBSCredits) checkSession(ctx context.Context, token, payer string) error {
	// Pin one session across both calls. Older subscription servers may not
	// enforce expected_user_id themselves.
	var session struct {
		User struct {
			ID string `json:"id"`
		} `json:"user"`
	}
	if err := c.call(ctx, token, http.MethodGet, "/api/v1/auth/me", "", nil, &session); err != nil {
		return err
	}
	if session.User.ID != payer {
		return fmt.Errorf("subscription session does not match the compute owner")
	}
	return nil
}

type quotaReceipt struct {
	ActualAmount  *int64    `json:"actual_amount,omitempty"`
	ReservationID string    `json:"reservation_id"`
	Status        string    `json:"status"`
	LimitKey      string    `json:"limit_key"`
	Amount        int64     `json:"amount"`
	ExpiresAt     time.Time `json:"expires_at"`
}

func (c *LPBSCredits) ReserveComputeMinutes(ctx context.Context, user, intentID string, quantity int64, window time.Duration) (meter.Reservation, error) {
	if intentID == "" || strings.TrimSpace(intentID) != intentID || strings.ContainsAny(intentID, "\x00\r\n") || len(intentID) > 120 ||
		quantity <= 0 || window < time.Second || window > 24*time.Hour || window%time.Second != 0 {
		return meter.Reservation{}, fmt.Errorf("compute reservation requires a durable intent, whole minutes and a bounded whole-second window")
	}
	// A caller may have to reconstruct the client after losing a committed
	// reply. The persisted intent remains the same across that restart.
	return c.hold(ctx, user, "compute-manager:reserve:"+intentID, quantity, window, meter.Reservation{})
}

func (c *LPBSCredits) RefreshReservation(ctx context.Context, user string, previous meter.Reservation, quantity int64, window time.Duration) (meter.Reservation, error) {
	if previous.ID == "" || previous.ExpiresAt.IsZero() || quantity <= 0 || window < 2*time.Second || window > 24*time.Hour || window%time.Second != 0 {
		return meter.Reservation{}, fmt.Errorf("invalid compute refresh")
	}
	return c.hold(ctx, user, fmt.Sprintf("refresh:%s:%d", previous.ID, previous.ExpiresAt.UnixMicro()), quantity, window, previous)
}

func (c *LPBSCredits) hold(ctx context.Context, user, key string, quantity int64, window time.Duration, previous meter.Reservation) (meter.Reservation, error) {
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
	const limit = "compute_minutes"
	path := "/api/v1/usage/reservations"
	payload := map[string]any{"expected_user_id": payer, "limit_key": limit, "amount": quantity, "window_seconds": int64(window / time.Second)}
	if previous.ID != "" {
		path += "/" + url.PathEscape(previous.ID) + "/refresh"
		payload["previous_expiry"] = previous.ExpiresAt.UTC()
	}
	var response quotaReceipt
	if err := c.call(ctx, token, http.MethodPost, path, key, payload, &response); err != nil {
		return meter.Reservation{}, err
	}
	now := c.Now
	if now == nil {
		now = clock.System{}.Now
	}
	received := now().UTC()
	if response.ReservationID == "" || response.Status != "pending" || response.Amount != quantity || response.LimitKey != limit ||
		!response.ExpiresAt.After(received) || response.ExpiresAt.After(received.Add(window)) ||
		previous.ID != "" && (response.ReservationID != previous.ID || !response.ExpiresAt.Equal(previous.ExpiresAt.Add(window/2))) {
		return meter.Reservation{}, fmt.Errorf("landing-page-business-suite did not confirm the exact pending compute reservation")
	}
	return meter.Reservation{ID: response.ReservationID, ExpiresAt: response.ExpiresAt.UTC()}, nil
}

func (c *LPBSCredits) ReleaseReservation(ctx context.Context, id string) error {
	return c.settle(ctx, id, "release", "released", 0)
}

func (c *LPBSCredits) FinalizeReservation(ctx context.Context, id string, amount float64) error {
	quantity, err := meter.Minutes(amount)
	if err != nil || float64(quantity) != amount {
		return fmt.Errorf("compute settlement requires whole minutes")
	}
	return c.settle(ctx, id, "finalize", "finalized", quantity)
}

func (c *LPBSCredits) settle(ctx context.Context, id, action, status string, quantity int64) error {
	if id == "" {
		return fmt.Errorf("missing subscription reservation")
	}
	payload := map[string]any{}
	if action == "finalize" {
		payload["actual_amount"] = quantity
	}
	token, err := c.access(ctx)
	if err != nil {
		return err
	}
	var receipt quotaReceipt
	if err := c.call(ctx, token, http.MethodPost, "/api/v1/usage/reservations/"+url.PathEscape(id)+"/"+action, action+":"+id, payload, &receipt); err != nil {
		return err
	}
	if receipt.ReservationID != id || receipt.Status != status || action == "finalize" && (receipt.ActualAmount == nil || *receipt.ActualAmount != quantity) {
		return fmt.Errorf("subscription service did not confirm %s for this reservation", action)
	}
	return nil
}

func (c *LPBSCredits) call(ctx context.Context, token, method, path, key string, payload any, output any) error {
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
	if key != "" {
		req.Header.Set("Idempotency-Key", key)
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	client := http.Client{Timeout: 10 * time.Second}
	if c.Client != nil {
		client = *c.Client
	}
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	// A reservation may already have been committed when the reply was lost.
	// Replay only the same operation with the same subject and exact body.
	for attempt := 0; ; attempt++ {
		retry, err := quotaAttempt(&client, req, output)
		if !retry || key == "" || attempt != 0 || ctx.Err() != nil {
			return err
		}
		req = req.Clone(ctx)
		req.Body, err = req.GetBody()
		if err != nil {
			return err
		}
	}
}

func quotaAttempt(client *http.Client, req *http.Request, output any) (bool, error) {
	resp, err := client.Do(req)
	if err != nil {
		return true, fmt.Errorf("landing-page-business-suite request: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusPaymentRequired {
		return false, meter.ErrInsufficientCredits
	}
	if resp.StatusCode != http.StatusOK {
		return resp.StatusCode >= 500, fmt.Errorf("landing-page-business-suite returned %s", resp.Status)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, (64<<10)+1))
	if err != nil {
		return true, err
	}
	if len(body) > 64<<10 {
		return false, fmt.Errorf("oversized subscription receipt")
	}
	if err := json.Unmarshal(body, output); err != nil {
		return false, fmt.Errorf("invalid subscription receipt")
	}
	return false, nil
}
