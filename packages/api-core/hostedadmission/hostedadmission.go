package hostedadmission

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/vrooli/api-core/consumeridentity"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/lpbsidentity"
)

var (
	ErrConsentInvalid      = errors.New("audio-tools/duplex: consent is not valid for this source")
	ErrHumanBearerRequired = errors.New("audio-tools/duplex: verified human bearer required for LPBS account credits")
)

// Doer is the optional HTTP client shape accepted by NewLPBSWallet.
type Doer interface {
	Do(*http.Request) (*http.Response, error)
}

// GatewayConsentVerifier verifies the exact source-bound receipt against the
// AI Gateway privacy-consent authority. Redirects are refused so the opaque
// receipt body can never be replayed to another host.
type GatewayConsentVerifier struct {
	endpoint   string
	resolveURL func(context.Context) (string, error)
	client     *http.Client
}

func NewGatewayConsentVerifier(baseURL string, client *http.Client) (*GatewayConsentVerifier, error) {
	u, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return nil, errors.New("audio-tools/duplex: AI Gateway URL is invalid")
	}
	if client == nil {
		client = &http.Client{Timeout: 3 * time.Second}
	}
	return &GatewayConsentVerifier{endpoint: strings.TrimRight(u.String(), "/") + "/api/v1/ai/privacy-consent/verify", client: consentHTTPClient(client)}, nil
}

func NewGatewayConsentVerifierWithResolver(resolve func(context.Context) (string, error), client *http.Client) (*GatewayConsentVerifier, error) {
	if resolve == nil {
		return nil, errors.New("audio-tools/duplex: AI Gateway resolver is required")
	}
	if client == nil {
		client = &http.Client{Timeout: 3 * time.Second}
	}
	return &GatewayConsentVerifier{resolveURL: resolve, client: consentHTTPClient(client)}, nil
}

func consentHTTPClient(client *http.Client) *http.Client {
	copy := *client
	copy.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &copy
}

func (v *GatewayConsentVerifier) Verify(ctx context.Context, _ string, receipt, source string) error {
	token, ok := HumanBearer(ctx)
	if v == nil || !ok || strings.TrimSpace(receipt) == "" || strings.TrimSpace(source) == "" {
		return ErrConsentInvalid
	}
	body, err := json.Marshal(map[string]string{"receipt": receipt, "source": source})
	if err != nil {
		return ErrConsentInvalid
	}
	endpoint := v.endpoint
	if v.resolveURL != nil {
		base, err := v.resolveURL(ctx)
		if err != nil {
			return ErrConsentInvalid
		}
		u, err := url.Parse(strings.TrimSpace(base))
		if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
			return ErrConsentInvalid
		}
		endpoint = strings.TrimRight(u.String(), "/") + "/api/v1/ai/privacy-consent/verify"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return ErrConsentInvalid
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := v.client.Do(req)
	if err != nil {
		return ErrConsentInvalid
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return ErrConsentInvalid
	}
	var result struct {
		Valid bool `json:"valid"`
	}
	if json.NewDecoder(io.LimitReader(resp.Body, 1024)).Decode(&result) != nil || !result.Valid {
		return ErrConsentInvalid
	}
	return nil
}

// ProviderUsage is the provider's measured terminal usage for spend settlement.
type ProviderUsage struct {
	CostMicros        uint64 `json:"cost_micros"`
	ActiveSeconds     uint64 `json:"active_seconds"`
	PausedSeconds     uint64 `json:"paused_seconds"`
	PromptTokens      int    `json:"prompt_tokens,omitempty"`
	CompletionTokens  int    `json:"completion_tokens,omitempty"`
	Model             string `json:"model"`
	Provider          string `json:"provider"`
	ProviderReceiptID string `json:"provider_receipt_id"`
	Confirmed         bool   `json:"confirmed"`
}

// Wallet delegates USD-micro spend reservation to the shared LPBS account
// credit contract. This is an adapter, not a second ledger.
type Wallet interface {
	Reserve(ctx context.Context, request WalletReserveRequest) (WalletHold, error)
}

type WalletReserveRequest struct {
	OperationID  string
	Model        string
	Provider     string
	BudgetMicros uint64
}

type WalletHold interface {
	Dispatch(ctx context.Context) error
	Settle(ctx context.Context, usage ProviderUsage) error
	Release(ctx context.Context) error
	RetainUncertain(ctx context.Context) error
}

// --- Shared LPBS account-credit wallet adapter ------------------------------

const (
	accountCreditLifecycleBasePath = "/api/v1/account-credits/reservations" // #nosec G101 -- route vocabulary, not a credential
	accountCreditUSDV1ReservePath  = accountCreditLifecycleBasePath + "/usd-v1"
)

type accountCreditTokenSource interface {
	Token(context.Context) (string, error)
}

type accountCreditCredentialSource interface {
	Resolve(context.Context, string, string) (string, error)
}

// LPBSWallet adapts the existing shared account-credit lifecycle contract.
type LPBSWallet struct {
	baseURL string
	tokens  accountCreditTokenSource
	doer    Doer
}

func NewLPBSWallet(baseURL string, tokens accountCreditTokenSource, doer Doer) (*LPBSWallet, error) {
	parsed, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil || parsed.Scheme == "" || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") || tokens == nil {
		return nil, errors.New("audio-tools/duplex: valid LPBS base URL and account-credit token source are required")
	}
	if parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return nil, errors.New("audio-tools/duplex: LPBS base URL must not contain user info, query, or fragment")
	}
	if doer == nil {
		doer = &http.Client{Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	}
	return &LPBSWallet{baseURL: strings.TrimRight(parsed.String(), "/"), tokens: tokens, doer: doer}, nil
}

type lifecycleResponse struct {
	ReservationID   string `json:"reservation_id"`
	Created         bool   `json:"created"`
	DispatchAllowed bool   `json:"dispatch_authorized"`
	Phase           string `json:"phase"`
	BudgetMicros    int64  `json:"budget_micros"`
	ReservedAmount  int64  `json:"reserved_amount"`
	ContractVersion int    `json:"contract_version"`
}

func (w *LPBSWallet) Reserve(ctx context.Context, request WalletReserveRequest) (WalletHold, error) {
	if ctx == nil || request.BudgetMicros == 0 || strings.TrimSpace(request.Model) == "" || strings.TrimSpace(request.Provider) == "" || strings.TrimSpace(request.OperationID) == "" {
		return nil, errors.New("audio-tools/duplex: valid USD budget, model, provider and operation are required")
	}
	if _, err := verifiedHumanOwnerKey(ctx); err != nil {
		return nil, ErrHumanBearerRequired
	}
	bearer, ok := HumanBearer(ctx)
	if !ok {
		return nil, ErrHumanBearerRequired
	}
	var response lifecycleResponse
	if err := w.call(ctx, http.MethodPost, accountCreditUSDV1ReservePath, map[string]any{
		"operation_id": request.OperationID, "budget_micros": int64(request.BudgetMicros),
	}, &response); err != nil {
		return nil, err
	}
	if response.ReservationID != request.OperationID || !response.Created || response.Phase != "reserved" ||
		response.ContractVersion != 1 || response.BudgetMicros != int64(request.BudgetMicros) || response.ReservedAmount <= 0 {
		return nil, errors.New("audio-tools/duplex: LPBS did not create a fresh reserved account-credit hold")
	}
	ownerKey, _ := verifiedHumanOwnerKey(ctx)
	return &lpbsHold{wallet: w, operationID: request.OperationID, model: request.Model, provider: request.Provider,
		budgetMicros: request.BudgetMicros, bearer: bearer, ownerKey: ownerKey}, nil
}

type lpbsHold struct {
	wallet       *LPBSWallet
	operationID  string
	model        string
	provider     string
	budgetMicros uint64
	bearer       string
	ownerKey     string

	mu         sync.Mutex
	dispatched bool
	finalized  bool
}

func (h *lpbsHold) ownerContext(ctx context.Context) (context.Context, error) {
	if ctx == nil {
		return nil, errors.New("audio-tools/duplex: nil account-credit request context")
	}
	if h.bearer == "" {
		return nil, ErrHumanBearerRequired
	}
	return context.WithValue(ctx, HumanBearerContextKey{}, h.bearer), nil
}

func (h *lpbsHold) Dispatch(ctx context.Context) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.dispatched || h.finalized {
		return nil
	}
	ctx, err := h.ownerContext(ctx)
	if err != nil {
		return err
	}
	var response lifecycleResponse
	if err := h.wallet.call(ctx, http.MethodPost, accountCreditLifecycleBasePath+"/"+h.operationID+"/dispatch", map[string]any{}, &response); err != nil {
		return err
	}
	if !response.DispatchAllowed || response.Phase != "dispatched" {
		return errors.New("audio-tools/duplex: LPBS refused dispatch authorization")
	}
	h.dispatched = true
	return nil
}

func (h *lpbsHold) Settle(ctx context.Context, usage ProviderUsage) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.finalized {
		return nil
	}
	if !h.dispatched || strings.TrimSpace(usage.ProviderReceiptID) == "" || strings.TrimSpace(usage.Model) != h.model || strings.TrimSpace(usage.Provider) != h.provider {
		return errors.New("audio-tools/duplex: measured terminal usage and dispatched hold are required for settlement")
	}
	if usage.CostMicros > h.budgetMicros {
		return errors.New("audio-tools/duplex: measured provider cost exceeds the reserved USD budget")
	}
	ctx, err := h.ownerContext(ctx)
	if err != nil {
		return err
	}
	var response lifecycleResponse
	if err := h.wallet.call(ctx, http.MethodPost, accountCreditLifecycleBasePath+"/"+h.operationID+"/settle-usd-v1", map[string]any{
		"cost_micros": int64(usage.CostMicros), "active_seconds": int64(usage.ActiveSeconds), "paused_seconds": int64(usage.PausedSeconds),
		"prompt_tokens": usage.PromptTokens, "completion_tokens": usage.CompletionTokens, "model": h.model, "provider": h.provider,
		"provider_receipt_id": strings.TrimSpace(usage.ProviderReceiptID),
	}, &response); err != nil {
		return err
	}
	if response.ReservationID != h.operationID || response.Phase != "settled" {
		return errors.New("audio-tools/duplex: LPBS did not confirm account-credit settlement")
	}
	h.finalized = true
	h.bearer = ""
	return nil
}

func (h *lpbsHold) RetainUncertain(ctx context.Context) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.finalized {
		return nil
	}
	ctx, err := h.ownerContext(ctx)
	if err != nil {
		return err
	}
	var response lifecycleResponse
	if err := h.wallet.call(ctx, http.MethodPost, accountCreditLifecycleBasePath+"/"+h.operationID+"/retain-uncertain", map[string]any{}, &response); err != nil {
		return err
	}
	if response.ReservationID != h.operationID || response.Phase != "uncertain" {
		return errors.New("audio-tools/duplex: LPBS did not confirm the uncertain account-credit state")
	}
	h.finalized = true
	h.bearer = ""
	return nil
}

func (h *lpbsHold) Release(ctx context.Context) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.finalized {
		return nil
	}
	if h.dispatched {
		return errors.New("audio-tools/duplex: dispatched account-credit hold cannot be released; retain uncertain")
	}
	ctx, err := h.ownerContext(ctx)
	if err != nil {
		return err
	}
	var response lifecycleResponse
	if err := h.wallet.call(ctx, http.MethodPost, accountCreditLifecycleBasePath+"/"+h.operationID+"/release", map[string]any{}, &response); err != nil {
		return err
	}
	if response.ReservationID != h.operationID || response.Phase != "released" {
		return errors.New("audio-tools/duplex: LPBS did not confirm account-credit release")
	}
	h.finalized = true
	h.bearer = ""
	return nil
}

func (w *LPBSWallet) call(ctx context.Context, method, path string, body, out any) error {
	if ctx == nil {
		return errors.New("audio-tools/duplex: nil account-credit request context")
	}
	userToken, ok := HumanBearer(ctx)
	if !ok {
		return ErrHumanBearerRequired
	}
	serviceToken, err := w.tokens.Token(ctx)
	if err != nil || strings.TrimSpace(serviceToken) == "" {
		return errors.New("audio-tools/duplex: LPBS account-credit service identity unavailable")
	}
	var payload io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return err
		}
		payload = bytes.NewReader(encoded)
	}
	req, err := http.NewRequestWithContext(ctx, method, w.baseURL+path, payload)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+userToken)
	req.Header.Set(lpbsidentity.AccountCreditLifecycleAuthorizationHeader, "Bearer "+strings.TrimSpace(serviceToken))
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	response, err := w.doer.Do(req)
	if err != nil {
		return fmt.Errorf("audio-tools/duplex: LPBS account-credit request failed: %w", err)
	}
	defer response.Body.Close()
	data, err := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if err != nil {
		return errors.New("audio-tools/duplex: LPBS account-credit response could not be read")
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return fmt.Errorf("audio-tools/duplex: LPBS account-credit request refused (HTTP %d)", response.StatusCode)
	}
	if out != nil {
		if err := json.Unmarshal(data, out); err != nil {
			return errors.New("audio-tools/duplex: invalid LPBS account-credit response")
		}
	}
	return nil
}

// WithVerifiedHumanBearer carries only the exact incoming bearer when the
// identity middleware has verified it as a human consumer access token.
func WithVerifiedHumanBearer(ctx context.Context, authorization string) (context.Context, error) {
	if _, err := verifiedHumanOwnerKey(ctx); err != nil {
		return nil, ErrHumanBearerRequired
	}
	value, found := strings.CutPrefix(strings.TrimSpace(authorization), "Bearer ")
	value = strings.TrimSpace(value)
	if !found || value == "" || strings.ContainsAny(value, " \t\r\n") {
		return nil, ErrHumanBearerRequired
	}
	return context.WithValue(ctx, HumanBearerContextKey{}, value), nil
}

// WithVerifiedHumanRequest carries the exact LPBS access token from the
// authenticated request, whether via Bearer header or supported cookie.
func WithVerifiedHumanRequest(ctx context.Context, req *http.Request) (context.Context, error) {
	if _, err := verifiedHumanOwnerKey(ctx); err != nil || req == nil {
		return nil, ErrHumanBearerRequired
	}
	token := consumeridentity.RequestAccessToken(req)
	if token == "" || strings.ContainsAny(token, " \t\r\n") {
		return nil, ErrHumanBearerRequired
	}
	return context.WithValue(ctx, HumanBearerContextKey{}, token), nil
}

func verifiedHumanOwnerKey(ctx context.Context) (string, error) {
	principal, ok := identity.PrincipalFromContext(ctx)
	if !ok || !principal.Verified || principal.Kind != identity.ActorHuman ||
		principal.Source != identity.SourceConsumerAccessToken || strings.TrimSpace(principal.Subject) == "" {
		return "", ErrHumanBearerRequired
	}
	digest := sha256.Sum256([]byte("audio-tools duplex owner v1\n" + strings.TrimSpace(principal.Subject)))
	return hex.EncodeToString(digest[:]), nil
}

type HumanBearerContextKey struct{}

func HumanBearer(ctx context.Context) (string, bool) {
	if ctx == nil {
		return "", false
	}
	value, ok := ctx.Value(HumanBearerContextKey{}).(string)
	return strings.TrimSpace(value), ok && strings.TrimSpace(value) != ""
}
