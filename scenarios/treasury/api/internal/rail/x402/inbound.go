package x402

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net/url"
	"strings"
	"time"

	"github.com/vrooli/vrooli/scenarios/treasury/x402order"
)

var (
	ErrNotFound            = errors.New("x402 object not found")
	ErrInProgress          = errors.New("x402 settlement is already in progress")
	ErrUnknown             = errors.New("x402 settlement outcome is unknown")
	ErrRecoveryUnavailable = errors.New("x402 protected payment recovery is unavailable")
	ErrBindingConflict     = errors.New("x402 payment resource binding conflicts")
	ErrStateConflict       = errors.New("x402 admission state does not allow this operation")
)

type Price struct {
	deferredResource  string
	ID                string    `json:"id"`
	ResourceURL       string    `json:"resource_url"`
	Description       string    `json:"description"`
	MIMEType          string    `json:"mime_type"`
	Network           string    `json:"network"`
	Scheme            string    `json:"scheme"`
	Amount            string    `json:"amount"`
	AmountMinor       int64     `json:"amount_minor"`
	Currency          string    `json:"currency"`
	PayTo             string    `json:"pay_to"`
	Asset             string    `json:"asset"`
	AssetDecimals     int       `json:"asset_decimals"`
	MaxTimeoutSeconds uint64    `json:"max_timeout_seconds"`
	ExtraJSON         string    `json:"extra_json"`
	CreatedAt         time.Time `json:"created_at"`
}

type Admission struct {
	nonceClaim        string
	ID                string    `json:"id"`
	PriceID           string    `json:"price_id"`
	PayloadDigest     string    `json:"payload_digest"`
	Status            string    `json:"status"`
	Payer             string    `json:"payer"`
	TransactionID     string    `json:"transaction_id"`
	Network           string    `json:"network"`
	Mode              string    `json:"mode,omitempty"`
	RecoveryReference string    `json:"-"`
	JobID             string    `json:"job_id,omitempty"`
	ResourceID        string    `json:"resource_id,omitempty"`
	OrderID           string    `json:"order_id,omitempty"`
	Detail            string    `json:"detail"`
	Recovery          bool      `json:"-"`
	CreatedAt         time.Time `json:"created_at"`
	UpdatedAt         time.Time `json:"updated_at"`
}

type VerifyResult struct {
	Valid  bool
	Payer  string
	Reason string
}

type SettleResult struct {
	Success     bool
	Payer       string
	Transaction string
	Network     string
	Reason      string
}

type Facilitator interface {
	Verify(context.Context, json.RawMessage, json.RawMessage) (VerifyResult, error)
	Settle(context.Context, json.RawMessage, json.RawMessage) (SettleResult, error)
}

type InboundRepository interface {
	CreatePrice(context.Context, Price) (Price, error)
	GetPrice(context.Context, string) (Price, error)
	GetAdmissionByDigest(context.Context, string) (Admission, error)
	ClaimAdmission(context.Context, Admission) (Admission, bool, error)
	CompleteAdmission(context.Context, string, string, SettleResult, time.Time, Price) (Admission, error)
}

// ResourceAdmissionRepository durably binds a verified payment to the exact
// LPBS job, resource, and order before any facilitator settlement is attempted.
type ResourceAdmissionRepository interface {
	GetResourceAdmission(context.Context, string) (Admission, error)
	ClaimResourceAdmission(context.Context, Admission) (Admission, bool, error)
	BeginResourceSettlement(context.Context, string, time.Time) (Admission, bool, error)
	CompleteResourceSettlement(context.Context, string, string, SettleResult, time.Time, Price) (Admission, error)
	CancelResourceAdmission(context.Context, string, string, string, string, time.Time) (Admission, error)
	ClearResourceRecoveryReference(context.Context, string) error
}

type RecoveryVault interface {
	StoreSettlementRecoveryInput(context.Context, string, string) (string, error)
	ResolveSettlementRecoveryInput(context.Context, string) (string, error)
	DeleteSettlementRecoveryInput(context.Context, string) error
}

type Gate struct {
	repository    InboundRepository
	facilitator   Facilitator
	now           func() time.Time
	mode          string
	recoveryVault RecoveryVault
	broadcast     BroadcastVerifier
}

func (g *Gate) SetRecoveryVault(vault RecoveryVault) { g.recoveryVault = vault }

func NewGate(repository InboundRepository, facilitator Facilitator) (*Gate, error) {
	if repository == nil || facilitator == nil {
		return nil, fmt.Errorf("%w: repository and facilitator are required", ErrInvalid)
	}
	return &Gate{repository: repository, facilitator: facilitator, now: time.Now, mode: "production"}, nil
}

// SetRuntimeMode tags resource admissions with the explicitly configured
// runtime. Local-fork mode requires a loopback facilitator endpoint.
func (g *Gate) SetRuntimeMode(mode string) error {
	mode = strings.ToLower(strings.TrimSpace(mode))
	if mode == "" || mode == "production" {
		g.mode = "production"
		return nil
	}
	if mode != "local-fork" {
		return fmt.Errorf("unsupported x402 runtime mode %q", mode)
	}
	local, ok := g.facilitator.(interface{ LocalOnly() bool })
	if !ok || !local.LocalOnly() {
		return fmt.Errorf("local-fork mode requires a loopback x402 facilitator")
	}
	g.mode = mode
	return nil
}

func (g *Gate) Declare(ctx context.Context, price Price) (Price, error) {
	price.ID = strings.TrimSpace(price.ID)
	price.ResourceURL = strings.TrimSpace(price.ResourceURL)
	price.Description = strings.TrimSpace(price.Description)
	price.MIMEType = strings.TrimSpace(price.MIMEType)
	price.Network = strings.ToLower(strings.TrimSpace(price.Network))
	price.Scheme = strings.ToLower(strings.TrimSpace(price.Scheme))
	price.Amount = strings.TrimSpace(price.Amount)
	price.Currency = strings.ToUpper(strings.TrimSpace(price.Currency))
	price.PayTo = strings.TrimSpace(price.PayTo)
	price.Asset = strings.ToLower(strings.TrimSpace(price.Asset))
	price.ExtraJSON = strings.TrimSpace(price.ExtraJSON)
	if price.CreatedAt.IsZero() {
		price.CreatedAt = g.now().UTC()
	}
	if err := validatePrice(price); err != nil {
		return Price{}, err
	}
	return g.repository.CreatePrice(ctx, price)
}

// A stored service price can never move between fork and real settlement.
// An ordinary facilitator, wallet or immediate price cannot select this route.
func (g *Gate) serviceResource(p Price) bool {
	if g.mode == "local-fork" {
		return x402order.ValidResource(p.ResourceURL)
	}
	f, ok := g.facilitator.(*HTTPFacilitator)
	return g.mode == "production" && ok && f != nil && f.base.Scheme == "https" && !f.LocalOnly() &&
		x402order.HostedResource(p.ResourceURL) && strings.EqualFold(p.Asset, x402order.BaseUSDC) &&
		(p.deferredResource == "" || p.deferredResource == "website-verification:v1")
}

func (g *Gate) OrderMode() string { return g.mode }

// PaymentRequired returns the exact base64 value for the x402 v2
// Payment-Required response header.
func (g *Gate) PaymentRequired(ctx context.Context, priceID string) (string, error) {
	price, err := g.repository.GetPrice(ctx, strings.TrimSpace(priceID))
	if err != nil {
		return "", err
	}
	if price.deferredResource != "" && !g.serviceResource(price) {
		return "", ErrBindingConflict
	}
	return paymentChallenge(price)
}

func paymentChallenge(price Price) (string, error) {
	requirement, err := priceRequirement(price)
	if err != nil {
		return "", err
	}
	body, err := json.Marshal(map[string]any{
		"x402Version": 2,
		"resource":    map[string]any{"url": price.ResourceURL, "description": price.Description, "mimeType": price.MIMEType},
		"accepts":     []json.RawMessage{requirement}, "extensions": map[string]any{},
	})
	if err != nil {
		return "", err
	}
	header := base64.StdEncoding.EncodeToString(body)
	if price.deferredResource != "" {
		var err error
		if x402order.HostedResource(price.ResourceURL) {
			err = x402order.ValidateHostedChallenge(header, price.AmountMinor, price.Currency, price.ResourceURL)
		} else {
			err = x402order.ValidateChallenge(header, price.AmountMinor, price.Currency)
		}
		if err != nil {
			return "", fmt.Errorf("%w: %w", ErrInvalid, err)
		}
	}
	return header, nil
}

// CheckOrderQuote rejects stale prices before verifying a payment or
// dispatching work. Price terms are immutable once declared.
func (g *Gate) CheckOrderQuote(ctx context.Context, priceID, resourceID string, amountMinor int64, currency string) error {
	price, err := g.repository.GetPrice(ctx, priceID)
	if err != nil {
		return err
	}
	if !g.serviceResource(price) || resourceID == "" || price.ID != priceID || price.AmountMinor != amountMinor || price.Currency != currency ||
		price.deferredResource != resourceID {
		return fmt.Errorf("%w: order quote does not match the declared price", ErrBindingConflict)
	}
	return nil
}

// Admit verifies and settles one signed payment. A durable payload claim is
// committed after verification but before settlement, so concurrent replays
// cannot call the facilitator twice. Settled replays return the same receipt.
func (g *Gate) Admit(ctx context.Context, priceID, paymentHeader string) (Admission, error) {
	price, err := g.repository.GetPrice(ctx, strings.TrimSpace(priceID))
	if err != nil {
		return Admission{}, err
	}
	if price.deferredResource != "" {
		return Admission{}, fmt.Errorf("%w: service-order prices require delivery verification before settlement", ErrBindingConflict)
	}
	payment, err := decodeInboundPayment(paymentHeader, price)
	if err != nil {
		return Admission{}, err
	}
	payload, expected, digest := payment.payload, payment.expected, payment.digest
	if existing, getErr := g.repository.GetAdmissionByDigest(ctx, digest); getErr == nil {
		if existing.Mode != g.mode {
			return Admission{}, ErrBindingConflict
		}
		return replayAdmission(existing, price.ID)
	} else if !errors.Is(getErr, ErrNotFound) {
		return Admission{}, getErr
	}
	verified, err := g.facilitator.Verify(ctx, payload, expected)
	if err != nil {
		return Admission{}, fmt.Errorf("verify payment: %w", err)
	}
	if !verified.Valid || strings.TrimSpace(verified.Payer) == "" {
		return Admission{}, fmt.Errorf("%w: facilitator verification refused payment: %s", ErrInvalid, verified.Reason)
	}
	nonceClaim, err := payment.nonceClaim(price, verified.Payer)
	if err != nil {
		return Admission{}, err
	}
	now := g.now().UTC()
	claim, claimed, err := g.repository.ClaimAdmission(ctx, Admission{
		ID: "x402-inbound:" + strings.TrimPrefix(digest, "sha256:"), PriceID: price.ID,
		nonceClaim: nonceClaim, PayloadDigest: digest, Status: "calling", Payer: verified.Payer, Network: price.Network, Mode: g.mode,
		CreatedAt: now, UpdatedAt: now,
	})
	if err != nil {
		return Admission{}, err
	}
	if !claimed {
		if claim.Mode != g.mode {
			return Admission{}, ErrBindingConflict
		}
		return replayAdmission(claim, price.ID)
	}
	settled, settleErr := g.facilitator.Settle(ctx, payload, expected)
	status, settled := settlementOutcome(settled, settleErr, verified.Payer, price.Network, false)
	completed, err := g.repository.CompleteAdmission(context.WithoutCancel(ctx), claim.ID, status, settled, g.now().UTC(), price)
	if err != nil {
		return Admission{}, err
	}
	if status == "unknown" {
		return completed, ErrUnknown
	}
	if status == "failed" {
		return completed, fmt.Errorf("%w: %s", ErrInvalid, completed.Detail)
	}
	return completed, nil
}

// VerifyForResource verifies and durably authorizes an x402 payment for one
// previously-created LPBS job/order. It never calls facilitator settlement.
func (g *Gate) VerifyForResource(ctx context.Context, priceID, jobID, resourceID, orderID, paymentHeader string) (Admission, error) {
	repository, ok := g.repository.(ResourceAdmissionRepository)
	if !ok {
		return Admission{}, fmt.Errorf("resource-scoped x402 admission repository is unavailable")
	}
	price, err := g.repository.GetPrice(ctx, strings.TrimSpace(priceID))
	if err != nil {
		return Admission{}, err
	}
	jobID, resourceID, orderID = strings.TrimSpace(jobID), strings.TrimSpace(resourceID), strings.TrimSpace(orderID)
	if price.deferredResource != "" && (price.deferredResource != resourceID || !g.serviceResource(price)) {
		return Admission{}, fmt.Errorf("%w: staged service price is bound to a different resource or mode", ErrBindingConflict)
	}
	if jobID == "" || resourceID == "" || orderID == "" {
		return Admission{}, fmt.Errorf("%w: job_id, resource_id and order_id are required", ErrInvalid)
	}
	if g.recoveryVault == nil {
		return Admission{}, ErrRecoveryUnavailable
	}
	payment, err := decodeInboundPayment(paymentHeader, price)
	if err != nil {
		return Admission{}, err
	}
	payload, expected, digest := payment.payload, payment.expected, payment.digest
	if existing, getErr := repository.GetResourceAdmission(ctx, digest); getErr == nil {
		if existing.Mode != g.mode {
			return Admission{}, ErrBindingConflict
		}
		return replayResourceAdmission(existing, price.ID, jobID, resourceID, orderID)
	} else if !errors.Is(getErr, ErrNotFound) {
		return Admission{}, getErr
	}
	verified, err := g.facilitator.Verify(ctx, payload, expected)
	if err != nil {
		return Admission{}, fmt.Errorf("verify payment: %w", err)
	}
	if !verified.Valid || strings.TrimSpace(verified.Payer) == "" {
		return Admission{}, fmt.Errorf("%w: facilitator verification refused payment: %s", ErrInvalid, verified.Reason)
	}
	nonceClaim, err := payment.nonceClaim(price, verified.Payer)
	if err != nil {
		return Admission{}, err
	}
	now := g.now().UTC()
	id := "x402-resource:" + strings.TrimPrefix(digest, "sha256:")
	recoveryReference, err := g.recoveryVault.StoreSettlementRecoveryInput(ctx, id, strings.TrimSpace(paymentHeader))
	if err != nil {
		return Admission{}, fmt.Errorf("%w: store protected x402 recovery payload: %v", ErrRecoveryUnavailable, err)
	}
	claim, claimed, err := repository.ClaimResourceAdmission(ctx, Admission{
		ID: id, PriceID: price.ID,
		nonceClaim: nonceClaim, PayloadDigest: digest, Status: "verified", Payer: verified.Payer, Network: price.Network, Mode: g.mode,
		RecoveryReference: recoveryReference, JobID: jobID, ResourceID: resourceID, OrderID: orderID, CreatedAt: now, UpdatedAt: now,
	})
	if err != nil {
		if errors.Is(err, ErrBindingConflict) {
			if cleanupErr := g.recoveryVault.DeleteSettlementRecoveryInput(context.WithoutCancel(ctx), recoveryReference); cleanupErr != nil {
				return Admission{}, errors.Join(err, ErrRecoveryUnavailable)
			}
		}
		return Admission{}, err
	}
	if !claimed {
		if claim.ID != id || claim.RecoveryReference != recoveryReference {
			_ = g.recoveryVault.DeleteSettlementRecoveryInput(context.WithoutCancel(ctx), recoveryReference)
		}
		if claim.Mode != g.mode {
			return Admission{}, ErrBindingConflict
		}
		return replayResourceAdmission(claim, price.ID, jobID, resourceID, orderID)
	}
	return claim, nil
}

// A status check, cancellation and settlement must all reference the
// original admission under the same runtime, job, resource and order.
func (g *Gate) boundAuthorization(ctx context.Context, admissionID, jobID, resourceID, orderID string) (ResourceAdmissionRepository, Admission, error) {
	repository, ok := g.repository.(ResourceAdmissionRepository)
	if !ok {
		return nil, Admission{}, errors.New("resource-scoped x402 admission repository is unavailable")
	}
	stored, err := repository.GetResourceAdmission(ctx, strings.TrimSpace(admissionID))
	if err != nil {
		return nil, Admission{}, err
	}
	if stored.Mode != g.mode || stored.ID == "" || stored.ID != strings.TrimSpace(admissionID) ||
		stored.JobID == "" || stored.JobID != strings.TrimSpace(jobID) || stored.ResourceID == "" ||
		stored.ResourceID != strings.TrimSpace(resourceID) || stored.OrderID == "" || stored.OrderID != strings.TrimSpace(orderID) {
		return nil, Admission{}, ErrBindingConflict
	}
	return repository, stored, nil
}

// ObserveAuthorization reads committed facts only. It cannot open protected
// payment inputs, claim settlement, call a facilitator or emit a posting.
func (g *Gate) ObserveAuthorization(ctx context.Context, admissionID, jobID, resourceID, orderID string) (Admission, error) {
	_, stored, err := g.boundAuthorization(ctx, admissionID, jobID, resourceID, orderID)
	if err != nil {
		return Admission{}, err
	}
	stored.PayloadDigest, stored.RecoveryReference, stored.nonceClaim, stored.Detail = "", "", "", ""
	return stored, nil
}

// SettleAuthorization uses exactly the payment authorized for this resource.
// Only this operation can resume a previously ambiguous dispatch.
func (g *Gate) SettleAuthorization(ctx context.Context, admissionID, jobID, resourceID, orderID string) (Admission, error) {
	repository, stored, err := g.boundAuthorization(ctx, admissionID, jobID, resourceID, orderID)
	if err != nil {
		return Admission{}, err
	}
	if stored.Status == "settled" || stored.Status == "failed" {
		_ = g.cleanupRecoveryPayload(ctx, repository, stored)
		return replayAdmission(stored, stored.PriceID)
	}
	if stored.Status == "cancelled" {
		return stored, ErrStateConflict
	}
	if g.recoveryVault == nil || stored.RecoveryReference == "" {
		return Admission{}, ErrRecoveryUnavailable
	}
	paymentHeader, err := g.recoveryVault.ResolveSettlementRecoveryInput(ctx, stored.RecoveryReference)
	if err != nil {
		return Admission{}, fmt.Errorf("%w: %v", ErrRecoveryUnavailable, err)
	}
	price, err := g.repository.GetPrice(ctx, stored.PriceID)
	if err != nil {
		return Admission{}, err
	}
	payment, err := decodeInboundPayment(paymentHeader, price)
	if err != nil {
		return Admission{}, err
	}
	if payment.digest != stored.PayloadDigest || (price.deferredResource != "" && (price.deferredResource != stored.ResourceID || !g.serviceResource(price))) {
		return Admission{}, fmt.Errorf("%w: protected payment payload does not match the verified admission", ErrInvalid)
	}
	claim, claimed, err := repository.BeginResourceSettlement(ctx, stored.ID, g.now().UTC())
	if err != nil {
		return Admission{}, err
	}
	if !claimed {
		return replayResourceAdmission(claim, price.ID, jobID, resourceID, orderID)
	}
	status, settled := g.settleResource(ctx, claim, price, payment)
	if status == "unknown" && price.deferredResource != "" && x402order.CanonicalTransactionHash(settled.Transaction) {
		// A staged sale with an observed transaction is poll-only, even
		// after the facilitator reports a conflicting payer or amount.
		settled.Reason = settlementPending
	}
	completed, err := repository.CompleteResourceSettlement(context.WithoutCancel(ctx), stored.ID, status, settled, g.now().UTC(), price)
	if err != nil {
		return Admission{}, err
	}
	if status == "settled" || status == "failed" {
		_ = g.cleanupRecoveryPayload(context.WithoutCancel(ctx), repository, completed)
	}
	if status == "unknown" {
		return completed, ErrUnknown
	}
	if status == "failed" {
		return completed, fmt.Errorf("%w: %s", ErrInvalid, completed.Detail)
	}
	return completed, nil
}

// A refused replay cannot disprove a previous dispatch. A success for another
// payer or network also remains inconclusive. Preserve the observed transaction
// for reconciliation and keep the verified payer spelling stable across retries.
func settlementOutcome(result SettleResult, err error, payer, network string, recovery bool) (string, SettleResult) {
	status := "settled"
	switch {
	case err != nil:
		status = "unknown"
		result = SettleResult{Reason: "facilitator settlement response unavailable: " + err.Error()}
	case !result.Success && (result.Reason == settlementPending || result.Transaction != ""):
		status = "unknown"
		result.Reason = settlementPending
		if !x402order.TransactionHash(result.Transaction) || result.Network != network ||
			result.Payer != "" && !strings.EqualFold(result.Payer, payer) {
			// Preserve a non-terminal hold even on a malformed broadcast
			// observation. It never becomes a proof for another transfer.
			result.Transaction = ""
		} else {
			result.Transaction = strings.ToLower(result.Transaction)
		}
	case !result.Success:
		status = "failed"
		if result.Reason == "" || result.Network != network || result.Payer != "" && !strings.EqualFold(result.Payer, payer) {
			status = "unknown"
		}
		if recovery {
			status = "unknown"
		}
		if result.Reason == "" {
			result.Reason = "facilitator refused settlement"
		}
	case !x402order.TransactionHash(result.Transaction):
		status = "unknown"
		result.Transaction = ""
		result.Reason = "facilitator returned an invalid Base transaction hash"
	case !strings.EqualFold(result.Payer, payer) || result.Network != network:
		status = "unknown"
		result.Reason = "facilitator settlement receipt did not match the verified payer and network"
	}
	result.Payer = payer
	result.Transaction = strings.ToLower(result.Transaction)
	if status == "settled" || result.Network == "" {
		result.Network = network
	}
	return status, result
}

func (g *Gate) cleanupRecoveryPayload(ctx context.Context, repository ResourceAdmissionRepository, admission Admission) error {
	if admission.RecoveryReference == "" {
		return nil
	}
	if g.recoveryVault == nil {
		return ErrRecoveryUnavailable
	}
	if err := g.recoveryVault.DeleteSettlementRecoveryInput(ctx, admission.RecoveryReference); err != nil {
		return fmt.Errorf("%w: delete protected payload: %v", ErrRecoveryUnavailable, err)
	}
	if err := repository.ClearResourceRecoveryReference(ctx, admission.ID); err != nil {
		return fmt.Errorf("clear protected payload reference: %w", err)
	}
	return nil
}

// CancelAuthorization terminally releases an authorization that has not begun
// settlement, which LPBS uses after delivery verification fails.
func (g *Gate) CancelAuthorization(ctx context.Context, admissionID, jobID, resourceID, orderID string) (Admission, error) {
	repository, stored, err := g.boundAuthorization(ctx, admissionID, jobID, resourceID, orderID)
	if err != nil {
		return Admission{}, err
	}
	if stored.Status == "cancelled" {
		if err := g.cleanupRecoveryPayload(ctx, repository, stored); err != nil {
			return stored, err
		}
		return stored, nil
	}
	cancelled, err := repository.CancelResourceAdmission(ctx, stored.ID, jobID, resourceID, orderID, g.now().UTC())
	if err != nil {
		return Admission{}, err
	}
	if err := g.cleanupRecoveryPayload(context.WithoutCancel(ctx), repository, cancelled); err != nil {
		return cancelled, err
	}
	return cancelled, nil
}

func replayResourceAdmission(value Admission, priceID, jobID, resourceID, orderID string) (Admission, error) {
	if value.PriceID != priceID || value.JobID != jobID || value.ResourceID != resourceID || value.OrderID != orderID {
		return value, fmt.Errorf("%w: payment authorization is already bound to another job, resource, order, or price", ErrBindingConflict)
	}
	switch value.Status {
	case "verified":
		return value, nil
	case "settled":
		return value, nil
	case "unknown":
		// A verify retry after a lost response must recover the durable
		// admission ID so the caller can continue settlement recovery.
		return value, nil
	case "cancelled":
		return value, nil
	case "failed":
		return value, fmt.Errorf("%w: %s", ErrInvalid, value.Detail)
	default:
		return value, ErrInProgress
	}
}

func replayAdmission(value Admission, priceID string) (Admission, error) {
	if value.PriceID != priceID {
		return Admission{}, fmt.Errorf("%w: payment payload was already bound to another price", ErrInvalid)
	}
	switch value.Status {
	case "settled":
		return value, nil
	case "failed":
		return value, fmt.Errorf("%w: %s", ErrInvalid, value.Detail)
	case "unknown":
		return value, ErrUnknown
	default:
		return value, ErrInProgress
	}
}

func validatePrice(price Price) error {
	resource, resourceErr := url.Parse(price.ResourceURL)
	if resourceErr != nil || resource.Hostname() == "" || resource.User != nil || resource.Fragment != "" || resource.RawQuery != "" || resource.ForceQuery || resource.Scheme != "https" && !(resource.Scheme == "http" && isLoopback(resource.Hostname())) {
		return fmt.Errorf("%w: resource_url must be an absolute HTTPS URL without userinfo, query, or fragment (loopback HTTP is allowed)", ErrInvalid)
	}
	amount, ok := new(big.Int).SetString(price.Amount, 10)
	if !ok || amount.Sign() <= 0 {
		return fmt.Errorf("%w: amount must be a positive base-10 integer", ErrInvalid)
	}
	if price.ID == "" || price.ResourceURL == "" || price.MIMEType == "" || !strings.HasPrefix(price.Network, "eip155:") || price.Scheme != "exact" || price.AmountMinor <= 0 || price.Currency == "" || !isEVMAddress(price.PayTo) || !isEVMAddress(price.Asset) || price.AssetDecimals < 2 || price.AssetDecimals > 30 || price.MaxTimeoutSeconds == 0 || price.ExtraJSON == "" {
		return fmt.Errorf("%w: complete v2 exact EIP-155 price fields are required", ErrInvalid)
	}
	multiplier := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(price.AssetDecimals-2)), nil)
	want := new(big.Int).Mul(big.NewInt(price.AmountMinor), multiplier)
	if amount.Cmp(want) != 0 {
		return fmt.Errorf("%w: amount does not exactly equal amount_minor at the declared asset decimals", ErrInvalid)
	}
	var method transferMethod
	if _, err := paymentObject([]byte(price.ExtraJSON)); err != nil || json.Unmarshal([]byte(price.ExtraJSON), &method) != nil || method.AssetTransferMethod != "eip3009" || (method.PaymentFlow != "" && method.PaymentFlow != "authorization") || method.Name == "" || method.Version == "" {
		return fmt.Errorf("%w: extra_json must declare a complete eip3009 transfer method", ErrInvalid)
	}
	if price.deferredResource != "" {
		_, err := paymentChallenge(price)
		return err
	}
	return nil
}

func priceRequirement(price Price) (json.RawMessage, error) {
	extra, err := paymentObject([]byte(price.ExtraJSON))
	if err != nil {
		return nil, err
	}
	return json.Marshal(map[string]any{
		"scheme": price.Scheme, "network": price.Network, "amount": price.Amount,
		"payTo": price.PayTo, "maxTimeoutSeconds": price.MaxTimeoutSeconds,
		"asset": price.Asset, "extra": extra,
	})
}

type SQLiteInboundRepository struct {
	db interface {
		BeginTx(context.Context, *sql.TxOptions) (*sql.Tx, error)
		QueryRowContext(context.Context, string, ...any) *sql.Row
		ExecContext(context.Context, string, ...any) (sql.Result, error)
	}
}

func NewSQLiteInboundRepository(db interface {
	BeginTx(context.Context, *sql.TxOptions) (*sql.Tx, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
	ExecContext(context.Context, string, ...any) (sql.Result, error)
},
) *SQLiteInboundRepository {
	return &SQLiteInboundRepository{db: db}
}

func (r *SQLiteInboundRepository) CreatePrice(ctx context.Context, value Price) (Price, error) {
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable})
	if err != nil {
		return Price{}, err
	}
	defer func() { _ = tx.Rollback() }()
	result, err := tx.ExecContext(ctx, `INSERT INTO x402_prices(id,resource_url,description,mime_type,network,scheme,amount,amount_minor,currency,pay_to,asset,asset_decimals,max_timeout_seconds,extra_json,created_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(id) DO NOTHING`, value.ID, value.ResourceURL, value.Description, value.MIMEType, value.Network, value.Scheme, value.Amount, value.AmountMinor, value.Currency, value.PayTo, value.Asset, value.AssetDecimals, value.MaxTimeoutSeconds, value.ExtraJSON, value.CreatedAt.Format(time.RFC3339Nano))
	if err != nil {
		return Price{}, err
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return Price{}, err
	}
	if rows == 1 && value.deferredResource != "" {
		if _, err = tx.ExecContext(ctx, `INSERT INTO x402_service_order_prices(price_id,resource_id) VALUES(?,?)`, value.ID, value.deferredResource); err != nil {
			return Price{}, err
		}
	}
	stored, err := scanPrice(tx.QueryRowContext(ctx, selectPrice+` WHERE id=?`, value.ID))
	if err != nil {
		return Price{}, err
	}
	if stored.deferredResource != value.deferredResource || stored.ResourceURL != value.ResourceURL || stored.Description != value.Description || stored.MIMEType != value.MIMEType || stored.Network != value.Network || stored.Scheme != value.Scheme || stored.Amount != value.Amount || stored.AmountMinor != value.AmountMinor || stored.Currency != value.Currency || stored.PayTo != value.PayTo || stored.Asset != value.Asset || stored.AssetDecimals != value.AssetDecimals || stored.MaxTimeoutSeconds != value.MaxTimeoutSeconds || !jsonEqual([]byte(stored.ExtraJSON), []byte(value.ExtraJSON)) {
		return Price{}, fmt.Errorf("%w: price id already names different terms", ErrInvalid)
	}
	if err := tx.Commit(); err != nil {
		return Price{}, err
	}
	return stored, nil
}

func (r *SQLiteInboundRepository) GetPrice(ctx context.Context, id string) (Price, error) {
	return scanPrice(r.db.QueryRowContext(ctx, selectPrice+` WHERE id=?`, id))
}

func (r *SQLiteInboundRepository) GetAdmissionByDigest(ctx context.Context, digest string) (Admission, error) {
	return scanAdmission(r.db.QueryRowContext(ctx, selectAdmission+` WHERE payload_digest=?`, digest))
}

func (r *SQLiteInboundRepository) GetResourceAdmission(ctx context.Context, idOrDigest string) (Admission, error) {
	return scanResourceAdmission(r.db.QueryRowContext(ctx, selectResourceAdmission+` WHERE id=? OR payload_digest=? LIMIT 1`, idOrDigest, idOrDigest))
}

func (r *SQLiteInboundRepository) ClaimResourceAdmission(ctx context.Context, value Admission) (Admission, bool, error) {
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable})
	if err != nil {
		return Admission{}, false, err
	}
	defer func() { _ = tx.Rollback() }()
	if err := claimPaymentPayload(ctx, tx, value, "resource"); err != nil {
		return Admission{}, false, err
	}
	result, err := tx.ExecContext(ctx, `INSERT INTO x402_resource_admissions(id,price_id,payload_digest,status,payer,transaction_id,network,mode,recovery_reference,job_id,resource_id,order_id,detail,created_at,updated_at) VALUES(?,?,?,?,?,'',?,?,?,?,?,?,'',?,?) ON CONFLICT DO NOTHING`, value.ID, value.PriceID, value.PayloadDigest, value.Status, value.Payer, value.Network, value.Mode, value.RecoveryReference, value.JobID, value.ResourceID, value.OrderID, value.CreatedAt.Format(time.RFC3339Nano), value.UpdatedAt.Format(time.RFC3339Nano))
	if err != nil {
		return Admission{}, false, err
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return Admission{}, false, err
	}
	stored, err := scanResourceAdmission(tx.QueryRowContext(ctx, selectResourceAdmission+` WHERE payload_digest=? OR (job_id=? AND resource_id=? AND order_id=?) ORDER BY payload_digest=? DESC LIMIT 1`, value.PayloadDigest, value.JobID, value.ResourceID, value.OrderID, value.PayloadDigest))
	if err != nil {
		return Admission{}, false, err
	}
	if stored.PayloadDigest != value.PayloadDigest {
		return Admission{}, false, fmt.Errorf("%w: order already holds another authorization", ErrBindingConflict)
	}
	if err := tx.Commit(); err != nil {
		return Admission{}, false, err
	}
	return stored, rows == 1, nil
}

func (r *SQLiteInboundRepository) BeginResourceSettlement(ctx context.Context, id string, updatedAt time.Time) (Admission, bool, error) {
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable})
	if err != nil {
		return Admission{}, false, err
	}
	defer func() { _ = tx.Rollback() }()
	previous, err := scanResourceAdmission(tx.QueryRowContext(ctx, selectResourceAdmission+` WHERE id=?`, id))
	if err != nil {
		return Admission{}, false, err
	}
	staleBefore := updatedAt.UTC().Add(-90 * time.Second).Format(time.RFC3339Nano)
	result, err := tx.ExecContext(ctx, `UPDATE x402_resource_admissions SET status=CASE WHEN status IN ('settling','recovering') THEN 'recovering' ELSE 'settling' END,detail=CASE WHEN detail='settlement_pending' THEN detail ELSE '' END,updated_at=? WHERE id=? AND (status IN ('verified','unknown') OR (status IN ('settling','recovering') AND updated_at<=?))`, updatedAt.UTC().Format(time.RFC3339Nano), id, staleBefore)
	if err != nil {
		return Admission{}, false, err
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return Admission{}, false, err
	}
	stored, err := scanResourceAdmission(tx.QueryRowContext(ctx, selectResourceAdmission+` WHERE id=?`, id))
	if err != nil {
		return Admission{}, false, err
	}
	if err := tx.Commit(); err != nil {
		return Admission{}, false, err
	}
	stored.Recovery = rows == 1 && (previous.Status == "unknown" || previous.Status == "settling" || previous.Status == "recovering")
	return stored, rows == 1, nil
}

func (r *SQLiteInboundRepository) CompleteResourceSettlement(ctx context.Context, id, status string, result SettleResult, updatedAt time.Time, price Price) (Admission, error) {
	if status != "settled" && status != "failed" && status != "unknown" {
		return Admission{}, fmt.Errorf("invalid resource admission status %q", status)
	}
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable})
	if err != nil {
		return Admission{}, err
	}
	defer func() { _ = tx.Rollback() }()
	execResult, err := tx.ExecContext(ctx, `UPDATE x402_resource_admissions SET status=?,payer=?,transaction_id=?,network=?,detail=?,updated_at=? WHERE id=? AND status IN ('settling','recovering')`, status, result.Payer, result.Transaction, result.Network, result.Reason, updatedAt.UTC().Format(time.RFC3339Nano), id)
	if err != nil {
		return Admission{}, err
	}
	rows, err := execResult.RowsAffected()
	if err != nil || rows != 1 {
		return Admission{}, fmt.Errorf("complete resource admission: expected one settling row")
	}
	stored, err := scanResourceAdmission(tx.QueryRowContext(ctx, selectResourceAdmission+` WHERE id=?`, id))
	if err != nil {
		return Admission{}, err
	}
	if status == "settled" {
		basis := x402order.PostingBasis(stored.Mode == "production")
		err = queueInflow(ctx, tx, id, result, updatedAt, price, basis)
		if err != nil {
			return Admission{}, fmt.Errorf("queue inbound money-ledger emission: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return Admission{}, err
	}
	return stored, nil
}

func (r *SQLiteInboundRepository) ClearResourceRecoveryReference(ctx context.Context, id string) error {
	_, err := r.db.ExecContext(ctx, `UPDATE x402_resource_admissions SET recovery_reference='' WHERE id=? AND status IN ('settled','failed','cancelled')`, id)
	return err
}

func (r *SQLiteInboundRepository) CancelResourceAdmission(ctx context.Context, id, jobID, resourceID, orderID string, updatedAt time.Time) (Admission, error) {
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable})
	if err != nil {
		return Admission{}, err
	}
	defer func() { _ = tx.Rollback() }()
	stored, err := scanResourceAdmission(tx.QueryRowContext(ctx, selectResourceAdmission+` WHERE id=?`, id))
	if err != nil {
		return Admission{}, err
	}
	if stored.JobID != jobID || stored.ResourceID != resourceID || stored.OrderID != orderID {
		return Admission{}, ErrBindingConflict
	}
	if stored.Status == "cancelled" {
		if err := tx.Commit(); err != nil {
			return Admission{}, err
		}
		return stored, nil
	}
	result, err := tx.ExecContext(ctx, `UPDATE x402_resource_admissions SET status='cancelled',detail='resource verifier declined delivery',updated_at=? WHERE id=? AND status='verified'`, updatedAt.UTC().Format(time.RFC3339Nano), id)
	if err != nil {
		return Admission{}, err
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return Admission{}, err
	}
	if rows != 1 {
		return Admission{}, fmt.Errorf("%w: only a verified admission can be cancelled", ErrStateConflict)
	}
	cancelled, err := scanResourceAdmission(tx.QueryRowContext(ctx, selectResourceAdmission+` WHERE id=?`, id))
	if err != nil {
		return Admission{}, err
	}
	if err := tx.Commit(); err != nil {
		return Admission{}, err
	}
	return cancelled, nil
}

func (r *SQLiteInboundRepository) ClaimAdmission(ctx context.Context, value Admission) (Admission, bool, error) {
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable})
	if err != nil {
		return Admission{}, false, err
	}
	defer func() { _ = tx.Rollback() }()
	if err := claimPaymentPayload(ctx, tx, value, "inbound"); err != nil {
		return Admission{}, false, err
	}
	result, err := tx.ExecContext(ctx, `INSERT INTO x402_inbound_admissions(id,price_id,payload_digest,status,payer,transaction_id,network,mode,detail,created_at,updated_at) VALUES(?,?,?,?,?,'',?,?,'',?,?) ON CONFLICT(payload_digest) DO NOTHING`, value.ID, value.PriceID, value.PayloadDigest, "calling", value.Payer, value.Network, value.Mode, value.CreatedAt.Format(time.RFC3339Nano), value.UpdatedAt.Format(time.RFC3339Nano))
	if err != nil {
		return Admission{}, false, err
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return Admission{}, false, err
	}
	stored, err := scanAdmission(tx.QueryRowContext(ctx, selectAdmission+` WHERE payload_digest=?`, value.PayloadDigest))
	if err != nil {
		return Admission{}, false, err
	}
	if err := tx.Commit(); err != nil {
		return Admission{}, false, err
	}
	return stored, rows == 1, nil
}

// claimPaymentPayload makes the legacy immediate-settlement API and the
// resource-bound deferred API mutually exclusive for a signed payload. The
// transaction-local historical lookups also protect databases created before
// the shared claim table was introduced.
func claimPaymentPayload(ctx context.Context, tx *sql.Tx, value Admission, kind string) error {
	digest, admissionID, createdAt := value.PayloadDigest, value.ID, value.CreatedAt
	otherTable, otherKind := "x402_inbound_admissions", "inbound"
	sameTable := "x402_resource_admissions"
	if kind == "inbound" {
		otherTable, otherKind = "x402_resource_admissions", "resource"
		sameTable = "x402_inbound_admissions"
	}
	var historicalID string
	err := tx.QueryRowContext(ctx, `SELECT id FROM `+otherTable+` WHERE payload_digest=? LIMIT 1`, digest).Scan(&historicalID)
	if err == nil {
		return fmt.Errorf("%w: payment payload already belongs to %s admission %s", ErrBindingConflict, otherKind, historicalID)
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	// When upgrading an existing database, a same-kind admission may predate
	// this shared claim table. Preserve its original admission identity.
	err = tx.QueryRowContext(ctx, `SELECT id FROM `+sameTable+` WHERE payload_digest=? LIMIT 1`, digest).Scan(&historicalID)
	if err == nil {
		admissionID = historicalID
	} else if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	for _, key := range []string{digest, value.nonceClaim} {
		if key == "" {
			return fmt.Errorf("%w: missing payment identity", ErrInvalid)
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO x402_payment_payload_claims(payload_digest,admission_id,admission_kind,created_at) VALUES(?,?,?,?) ON CONFLICT(payload_digest) DO NOTHING`, key, admissionID, kind, createdAt.UTC().Format(time.RFC3339Nano))
		if err != nil {
			return err
		}
		var storedKind, storedID string
		if err := tx.QueryRowContext(ctx, `SELECT admission_kind,admission_id FROM x402_payment_payload_claims WHERE payload_digest=?`, key).Scan(&storedKind, &storedID); err != nil {
			return err
		}
		if storedKind != kind || storedID != admissionID {
			return fmt.Errorf("%w: payment authorization already claimed", ErrBindingConflict)
		}
	}
	return nil
}

func (r *SQLiteInboundRepository) CompleteAdmission(ctx context.Context, id, status string, result SettleResult, updatedAt time.Time, price Price) (Admission, error) {
	if status != "settled" && status != "failed" && status != "unknown" {
		return Admission{}, fmt.Errorf("invalid admission status %q", status)
	}
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable})
	if err != nil {
		return Admission{}, err
	}
	defer func() { _ = tx.Rollback() }()
	execResult, err := tx.ExecContext(ctx, `UPDATE x402_inbound_admissions SET status=?,payer=?,transaction_id=?,network=?,detail=?,updated_at=? WHERE id=? AND status='calling'`, status, result.Payer, result.Transaction, result.Network, result.Reason, updatedAt.Format(time.RFC3339Nano), id)
	if err != nil {
		return Admission{}, err
	}
	rows, err := execResult.RowsAffected()
	if err != nil || rows != 1 {
		return Admission{}, fmt.Errorf("complete inbound admission: expected one calling row")
	}
	stored, err := scanAdmission(tx.QueryRowContext(ctx, selectAdmission+` WHERE id=?`, id))
	if err != nil {
		return Admission{}, err
	}
	if status == "settled" {
		basis := "authoritative"
		if stored.Mode == "local-fork" {
			basis = "derived"
		}
		err = queueInflow(ctx, tx, id, result, updatedAt, price, basis)
		if err != nil {
			return Admission{}, fmt.Errorf("queue inbound money-ledger emission: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return Admission{}, err
	}
	return stored, nil
}

// A transaction cannot back both an immediate and a deferred receipt.
// Abort the entire state transition on any conflicting outbox identity.
func queueInflow(ctx context.Context, tx *sql.Tx, id string, result SettleResult, updatedAt time.Time, price Price, basis string) error {
	var other int
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM ledger_emissions WHERE external_id=?)`, "treasury-x402-inflow:"+result.Transaction).Scan(&other); err != nil {
		return err
	}
	if other != 0 {
		return ErrBindingConflict
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO ledger_emissions(id,settlement_id,external_id,adapter_id,account_id,book_id,amount_minor,currency,basis,occurred_at,fetched_at,description,status,attempts,last_error,created_at,accepted_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,0,'',?,'')`, id+":ledger", id, "treasury-x402-inflow:"+result.Transaction, "treasury-x402", "", "", price.AmountMinor, price.Currency, basis, updatedAt.Format(time.RFC3339Nano), updatedAt.Format(time.RFC3339Nano), "Treasury x402 receipt "+result.Transaction+" for "+price.ResourceURL, "queued", updatedAt.Format(time.RFC3339Nano))
	return err
}

const (
	selectPrice = `SELECT id,resource_url,description,mime_type,network,scheme,amount,amount_minor,currency,pay_to,asset,asset_decimals,max_timeout_seconds,extra_json,created_at,
		COALESCE((SELECT resource_id FROM x402_service_order_prices WHERE price_id=x402_prices.id),'') FROM x402_prices`
	selectAdmission         = `SELECT id,price_id,payload_digest,status,payer,transaction_id,network,mode,detail,created_at,updated_at FROM x402_inbound_admissions`
	selectResourceAdmission = `SELECT id,price_id,payload_digest,status,payer,transaction_id,network,mode,recovery_reference,job_id,resource_id,order_id,detail,created_at,updated_at FROM x402_resource_admissions`
)

type rowScanner interface{ Scan(...any) error }

func scanPrice(row rowScanner) (Price, error) {
	var value Price
	var created string
	err := row.Scan(&value.ID, &value.ResourceURL, &value.Description, &value.MIMEType, &value.Network, &value.Scheme, &value.Amount, &value.AmountMinor, &value.Currency, &value.PayTo, &value.Asset, &value.AssetDecimals, &value.MaxTimeoutSeconds, &value.ExtraJSON, &created, &value.deferredResource)
	if errors.Is(err, sql.ErrNoRows) {
		return Price{}, ErrNotFound
	}
	if err != nil {
		return Price{}, err
	}
	value.CreatedAt, err = time.Parse(time.RFC3339Nano, created)
	return value, err
}

func scanAdmission(row rowScanner) (Admission, error) {
	var value Admission
	var created, updated string
	err := row.Scan(&value.ID, &value.PriceID, &value.PayloadDigest, &value.Status, &value.Payer, &value.TransactionID, &value.Network, &value.Mode, &value.Detail, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return Admission{}, ErrNotFound
	}
	if err != nil {
		return Admission{}, err
	}
	if value.CreatedAt, err = time.Parse(time.RFC3339Nano, created); err != nil {
		return Admission{}, err
	}
	value.UpdatedAt, err = time.Parse(time.RFC3339Nano, updated)
	return value, err
}

func scanResourceAdmission(row rowScanner) (Admission, error) {
	var value Admission
	var created, updated string
	err := row.Scan(&value.ID, &value.PriceID, &value.PayloadDigest, &value.Status, &value.Payer, &value.TransactionID, &value.Network, &value.Mode, &value.RecoveryReference, &value.JobID, &value.ResourceID, &value.OrderID, &value.Detail, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return Admission{}, ErrNotFound
	}
	if err != nil {
		return Admission{}, err
	}
	if value.CreatedAt, err = time.Parse(time.RFC3339Nano, created); err != nil {
		return Admission{}, err
	}
	value.UpdatedAt, err = time.Parse(time.RFC3339Nano, updated)
	return value, err
}

var _ InboundRepository = (*SQLiteInboundRepository)(nil)
