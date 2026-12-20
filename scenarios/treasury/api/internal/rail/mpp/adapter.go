// Package mpp serves individually authorized, content-bound Tempo API requests.
// Treasury owns the durable dispatch claim. QueryOutcome only reads the private
// result retained after the gateway acknowledged a payment.
package mpp

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/vrooli/api-core/database"
	"treasury/internal/rail"
	"treasury/internal/rail/tempopay"
)

const (
	Name       = "tempo-mpp"
	Currency   = "OUSD"
	OpenRouter = "openrouter.mpp.tempo.xyz"
	Firecrawl  = "firecrawl.mpp.tempo.xyz"
	recipient  = "0xca4e835f803cb0b7c428222b3a3b98518d4779fe"
)

type Adapter struct {
	localSigner string
	dir         string
	client      *http.Client
	now         func() time.Time
	sign        func(context.Context, string, string) string
}

func New(binary, dir string, now func() time.Time) (*Adapter, error) {
	info, err := os.Lstat(dir)
	if !filepath.IsAbs(dir) || err != nil || !info.IsDir() || info.Mode().Perm() != 0700 {
		return nil, errors.New("Tempo MPP needs an absolute private result directory (0700)")
	}
	file, err := os.Stat(binary)
	if !filepath.IsAbs(binary) || err != nil || !file.Mode().IsRegular() || file.Mode().Perm()&0111 == 0 || file.Mode().Perm()&0022 != 0 {
		return nil, errors.New("Tempo MPP needs a trusted absolute tempo-request executable")
	}
	return &Adapter{dir: dir, now: now, client: &http.Client{Timeout: 45 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, sign: func(ctx context.Context, challenge, limit string) string {
		// No request data, operator credential or model input enters argv.
		return tempopay.Sign(ctx, binary, challenge, "vrooli-api-trial", limit, "{}")
	}}, nil
}
func (*Adapter) Name() string { return Name }
func Digest(mandate, party, input string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(mandate+"\n"+party+"\n"+input)))
}
func request(party, input string) (string, []byte, error) {
	if len(input) > 16384 || strings.TrimSpace(input) == "" {
		return "", nil, rail.ErrInvalid
	}
	switch party {
	case OpenRouter:
		data, err := json.Marshal(map[string]any{"model": "openai/gpt-4o-mini", "messages": []map[string]string{{"role": "user", "content": input}}, "max_tokens": 256})
		return "https://" + party + "/v1/chat/completions", data, err
	case Firecrawl:
		u, err := url.Parse(input)
		if err != nil || u.Scheme != "https" || u.User != nil || u.Hostname() == "" || u.Port() != "" || u.Fragment != "" {
			return "", nil, rail.ErrInvalid
		}
		data, err := json.Marshal(map[string]any{"url": input, "formats": []string{"markdown"}})
		return "https://" + party + "/v2/scrape", data, err
	}
	return "", nil, rail.ErrInvalid
}
func (a *Adapter) post(ctx context.Context, endpoint string, body []byte, credential string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(string(body)))
	if err != nil {
		return nil, err
	}
	req.GetBody = nil
	req.Header.Set("Content-Type", "application/json")
	if credential != "" {
		req.Header.Set("Authorization", credential)
	}
	return a.client.Do(req)
}
func unknown() rail.Result {
	return rail.Result{Outcome: rail.OutcomeUnknown, Basis: "tempo_payment_unconfirmed", Detail: "Check wallet and gateway before any new payment"}
}
func (a *Adapter) Settle(ctx context.Context, c rail.SettleCommand) (rail.Result, error) {
	if database.IsTestMode(ctx) || !privateDir(a.dir) || rail.ValidateSettle(c) != nil || c.Attestation != nil || c.Currency != Currency || c.AmountMinor > 10000 || c.InstrumentID != "mpp-"+Digest(c.MandateReference, c.Counterparty, c.Credential) {
		return rail.Result{}, rail.ErrInvalid
	}
	endpoint, body, err := request(c.Counterparty, c.Credential)
	if err != nil {
		return rail.Result{}, err
	}
	if a.localSigner != "" {
		binary, dir, err := RuntimeConfig()
		if err != nil || binary != a.localSigner || dir != a.dir {
			return rail.Result{}, rail.ErrInvalid
		}
	}
	path := a.path(c.SettlementID)
	if _, err = os.Lstat(path); !os.IsNotExist(err) {
		return unknown(), nil
	}
	rejected := rail.Result{Outcome: rail.OutcomeFailed, Basis: "tempo_quote_rejected", Detail: "No matching one-time sponsored offer. No signature requested."}
	res, err := a.post(ctx, endpoint, body, "")
	if err != nil {
		return rejected, nil
	}
	res.Body.Close()
	if res.StatusCode != 402 {
		return rejected, nil
	}
	challenge := tempopay.SelectCharge(res.Header, a.now(), c.Counterparty, strconv.FormatInt(c.AmountMinor, 10), recipient)
	if challenge == "" {
		return rejected, nil
	}
	// Reserve before signing. A process interruption leaves a non-replayable marker.
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return unknown(), nil
	}
	defer f.Close()
	auth := a.sign(ctx, challenge, fmt.Sprintf("0.%06d", c.AmountMinor))
	if !strings.HasPrefix(auth, "Payment ") {
		return unknown(), nil
	}
	paid, err := a.post(ctx, endpoint, body, auth)
	if err != nil {
		return unknown(), nil
	}
	defer paid.Body.Close()
	values := paid.Header.Values("Payment-Receipt")
	if len(values) != 1 {
		return unknown(), nil
	}
	result, ok := parseReceipt(values[0], a.now())
	if !ok {
		return unknown(), nil
	}
	// The receipt proves payment even if the gateway's response body is lost.
	data, err := io.ReadAll(io.LimitReader(paid.Body, maxBody+1))
	if err != nil || len(data) > maxBody || paid.StatusCode != 200 || !json.Valid(data) {
		data = nil
	}
	snapshot := saved{Settlement: c.SettlementID, Authorization: c.AuthorizationID, Amount: c.AmountMinor, Instrument: c.InstrumentID, Reference: result.ExternalID, OccurredAt: result.OccurredAt, Response: data}
	if json.NewEncoder(f).Encode(snapshot) != nil || f.Sync() != nil || len(data) == 0 {
		result.Detail = "Payment acknowledged. Response unavailable. Do not retry."
	}
	return result, nil
}

const maxBody = 4 << 20

type saved struct {
	Settlement    string          `json:"settlement"`
	Authorization string          `json:"authorization"`
	Amount        int64           `json:"micro_ousd"`
	Instrument    string          `json:"instrument"`
	Reference     string          `json:"reference"`
	OccurredAt    time.Time       `json:"occurred_at"`
	Response      json.RawMessage `json:"response"`
}

func (a *Adapter) path(id string) string {
	return filepath.Join(a.dir, fmt.Sprintf("%x.json", sha256.Sum256([]byte(id))))
}

var hash = regexp.MustCompile("^0x[0-9a-fA-F]{64}$")

func confirmed(ref string, at time.Time) rail.Result {
	return rail.Result{Outcome: rail.OutcomeSettled, ExternalID: ref, ReceiptReference: "https://explore.tempo.xyz/tx/" + ref, Basis: "tempo_gateway_receipt", OccurredAt: at.UTC()}
}
func parseReceipt(value string, now time.Time) (rail.Result, bool) {
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(value, "="))
	var r struct {
		FundingCurrency, Method, Status, Reference string
		Timestamp                                  time.Time
	}
	if err != nil || json.Unmarshal(raw, &r) != nil || r.Method != "tempo" || r.Status != "success" || !strings.EqualFold(r.FundingCurrency, tempopay.OUSD) || !hash.MatchString(r.Reference) || r.Timestamp.Before(now.Add(-5*time.Minute)) || r.Timestamp.After(now.Add(time.Minute)) {
		return unknown(), false
	}
	return confirmed(r.Reference, r.Timestamp), true
}
func (a *Adapter) QueryOutcome(ctx context.Context, q rail.Query) (rail.Result, error) {
	if database.IsTestMode(ctx) || !privateDir(a.dir) || q.SettlementID == "" || q.InstrumentID != "mpp-"+Digest(q.MandateReference, q.Counterparty, q.Credential) {
		return unknown(), nil
	}
	s, ok := a.readSnapshot(q)
	if !ok {
		return unknown(), nil
	}
	return confirmed(s.Reference, s.OccurredAt), nil
}

// PrivateResponse is used only after Treasury verifies the signed settlement.
// Missing delivery never authorizes another dispatch.
func (a *Adapter) PrivateResponse(ctx context.Context, q rail.Query) string {
	if database.IsTestMode(ctx) || q.ExternalID == "" || q.SettlementID == "" {
		return ""
	}
	s, ok := a.readSnapshot(q)
	if !ok || len(s.Response) > maxBody || string(s.Response) == "null" {
		return ""
	}
	return string(s.Response)
}

func (a *Adapter) readSnapshot(q rail.Query) (saved, bool) {
	if !privateDir(a.dir) {
		return saved{}, false
	}
	path := a.path(q.SettlementID)
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0600 || info.Size() > 6*maxBody+65536 {
		return saved{}, false
	}
	raw, err := os.ReadFile(path)
	var s saved
	if err != nil || json.Unmarshal(raw, &s) != nil || s.Settlement != q.SettlementID || s.Authorization != q.AuthorizationID || s.Amount != q.AmountMinor || q.Currency != Currency || s.Instrument != q.InstrumentID || !hash.MatchString(s.Reference) || s.OccurredAt.IsZero() || q.ExternalID != "" && q.ExternalID != s.Reference {
		return saved{}, false
	}
	return s, true
}

// NewLocal rechecks the installation opt-in and signer digest before each dispatch.
func NewLocal(binary, dir string, now func() time.Time) (*Adapter, error) {
	a, err := New(binary, dir, now)
	if err == nil {
		a.localSigner = binary
	}
	return a, err
}
