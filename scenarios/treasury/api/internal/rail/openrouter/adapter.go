// Package openrouter settles a single, fixed denomination of OpenRouter credits.
// Only the settlement service owns the durable dispatch claim. Reconciliation
// reads the provider purchase and never invokes the wallet again.
package openrouter

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"
	"treasury/internal/rail/tempopay"

	"treasury/internal/rail"
)

const (
	endpoint = "https://openrouter.ai/api/v1/credits/purchases"
	payload  = `{"credit_amount_usd":"10.00"}`
	ousd     = tempopay.OUSD
)

type Adapter struct {
	client *http.Client
	now    func() time.Time
	sign   func(context.Context, string) string
}

func New(binary string, now func() time.Time) *Adapter {
	return &Adapter{client: &http.Client{Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, now: now, sign: func(ctx context.Context, h string) string { return wallet(ctx, binary, h) }}
}
func (*Adapter) Name() string { return "openrouter-tempo" }
func pending(id string) rail.Result {
	return rail.Result{Outcome: rail.OutcomeUnknown, ExternalID: id, Basis: "openrouter_unconfirmed", Detail: "Check purchase history and wallet activity before any new payment"}
}
func (a *Adapter) Settle(ctx context.Context, c rail.SettleCommand) (rail.Result, error) {
	if err := rail.ValidateSettle(c); err != nil {
		return rail.Result{}, err
	}
	if c.Counterparty != "openrouter.ai" || c.Currency != "USD" || c.AmountMinor != 1050 || c.InstrumentID == "" || c.Credential == "" || c.Attestation != nil {
		return rail.Result{}, rail.ErrInvalid
	}
	// Scope the provider retry key to Treasury's persisted settlement identity.
	digest := sha256.Sum256([]byte("openrouter-tempo/" + c.SettlementID))
	digest[6] = digest[6]&15 | 64
	digest[8] = digest[8]&63 | 128
	key := fmt.Sprintf("%x-%x-%x-%x-%x", digest[:4], digest[4:6], digest[6:8], digest[8:10], digest[10:16])
	res, err := a.post(ctx, key, c.Credential, "")
	if err != nil {
		return pending(""), nil
	}
	res.Body.Close()
	if res.StatusCode != 402 {
		return pending(""), nil
	}
	challenge := selectCharge(res.Header, a.now())
	if challenge == "" {
		return rail.Result{Outcome: rail.OutcomeFailed, Basis: "openrouter_quote_rejected", Detail: "No matching 10.50 OUSD charge for 10 USD credits"}, nil
	}
	payment := a.sign(ctx, challenge)
	if !strings.HasPrefix(payment, "Payment ") {
		return pending(""), nil
	}
	res, err = a.post(ctx, key, c.Credential, payment)
	if err != nil {
		return pending(""), nil
	}
	defer res.Body.Close()
	id := locationID(res)
	if res.StatusCode != 202 && res.StatusCode != 503 {
		return pending(""), nil
	}
	if id == "" {
		var reply struct {
			Data  struct{ ID string }
			Error struct {
				Metadata struct {
					PurchaseID string `json:"purchase_id"`
				}
			}
		}
		if json.NewDecoder(io.LimitReader(res.Body, 65536)).Decode(&reply) == nil {
			id = reply.Data.ID
			if res.StatusCode == 503 {
				id = reply.Error.Metadata.PurchaseID
			}
		}
		if !purchaseID.MatchString(id) {
			return pending(""), nil
		}
	}
	return a.QueryOutcome(ctx, rail.Query{ExternalID: id, Counterparty: c.Counterparty, Credential: c.Credential})
}

var purchaseID = regexp.MustCompile(`^pi_[A-Za-z0-9]{1,128}$`)

func locationID(res *http.Response) string {
	id, ok := strings.CutPrefix(res.Header.Get("Location"), "/api/v1/credits/purchases/")
	if ok && purchaseID.MatchString(id) {
		return id
	}
	return ""
}
func (a *Adapter) QueryOutcome(ctx context.Context, q rail.Query) (rail.Result, error) {
	if !purchaseID.MatchString(q.ExternalID) || q.Counterparty != "openrouter.ai" || q.Credential == "" {
		return pending(""), nil
	}
	req, err := http.NewRequestWithContext(ctx, "GET", endpoint+"/"+q.ExternalID, nil)
	if err != nil {
		return pending(q.ExternalID), nil
	}
	req.Header.Set("X-Api-Key", q.Credential)
	res, err := a.client.Do(req)
	if err != nil {
		return pending(q.ExternalID), nil
	}
	defer res.Body.Close()
	var result struct {
		Data struct {
			ID, Status, Network, Protocol string
			Credits                       string `json:"credit_amount_usd"`
			Total                         string `json:"total_charged_usd"`
			Fee                           string `json:"platform_fee_usd"`
		}
	}
	raw, err := io.ReadAll(io.LimitReader(res.Body, 65537))
	if res.StatusCode != 200 || err != nil || len(raw) > 65536 || json.Unmarshal(raw, &result) != nil {
		return pending(q.ExternalID), nil
	}
	d := result.Data
	if d.ID != q.ExternalID || d.Status != "credited" || d.Credits != "10.00" || d.Fee != "0.50" || d.Total != "10.50" || !strings.EqualFold(d.Network, "tempo") || !strings.EqualFold(d.Protocol, "mpp") {
		return pending(q.ExternalID), nil
	}
	return rail.Result{Outcome: rail.OutcomeSettled, ExternalID: d.ID, ReceiptReference: endpoint + "/" + d.ID, Basis: "openrouter_credited", OccurredAt: a.now().UTC()}, nil
}

func selectCharge(h http.Header, now time.Time) string {
	return tempopay.SelectCharge(h, now, "openrouter.ai", "10500000", "")
}

func (a *Adapter) post(ctx context.Context, key, credential, payment string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, "POST", endpoint, strings.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Api-Key", credential)
	req.Header.Set("Idempotency-Key", key)
	// Go treats an Idempotency-Key as permission to replay a POST on a
	// stale pooled connection. Keep retries under Treasury control.
	req.GetBody = nil
	if payment != "" {
		req.Header.Set("Payment-Authorization", payment)
	}
	return a.client.Do(req)
}
