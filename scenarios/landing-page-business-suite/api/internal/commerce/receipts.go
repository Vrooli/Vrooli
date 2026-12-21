package commerce

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

var (
	ErrReceiptUnsupported = errors.New("receipt source is unsupported")
	ErrReceiptInvalid     = errors.New("receipt could not be verified")
	ErrReceiptBound       = errors.New("receipt is bound to another account")
	ErrReceiptReplay      = errors.New("receipt has already been registered")
)

// Receipt is the platform-neutral input accepted by the purchase rail seam.
// The token is verified by the selected platform validator before persistence.
type Receipt struct {
	Restore           bool
	Source            string
	Token             string
	UserIdentity      string
	BusinessAccountID string
}

// NormalizedSubscription is the only shape the commerce core consumes. Once
// normalized, entitlement resolution is deliberately unaware of the source.
type NormalizedSubscription struct {
	ExpiresAt            time.Time
	SubscriptionID       string
	ExternalSubscription string
	UserIdentity         string
	Status               string
	PlanTier             string
	PriceID              string
	BundleKey            string
}

// ReceiptValidator turns one verified platform receipt into a subscription.
// Implementations must reject unverifiable or already-bound receipts.
type ReceiptValidator interface {
	Validate(context.Context, Receipt) (NormalizedSubscription, error)
}

// ReceiptValidators routes sources to independent platform seams.
type ReceiptValidators map[string]ReceiptValidator

// Validate selects a source validator without exposing source branches to
// account, wallet, lease, or gate code.
func (v ReceiptValidators) Validate(ctx context.Context, receipt Receipt) (NormalizedSubscription, error) {
	source := strings.ToLower(strings.TrimSpace(receipt.Source))
	validator, ok := v[source]
	if !ok {
		return NormalizedSubscription{}, fmt.Errorf("%w: %s", ErrReceiptUnsupported, source)
	}
	return validator.Validate(ctx, receipt)
}

// VerifiedReceiptFunc adapts a platform SDK verifier to ReceiptValidator.
type VerifiedReceiptFunc func(context.Context, Receipt) (NormalizedSubscription, error)

// Validate implements ReceiptValidator.
func (f VerifiedReceiptFunc) Validate(ctx context.Context, receipt Receipt) (NormalizedSubscription, error) {
	if f == nil {
		return NormalizedSubscription{}, ErrReceiptInvalid
	}
	return f(ctx, receipt)
}

// AppleReceiptValidator is the StoreKit seam. The verifier is where Apple
// signed-transaction/JWS and root-certificate validation is injected.
type AppleReceiptValidator struct{ Verify VerifiedReceiptFunc }

// Validate verifies an Apple transaction and normalizes it.
func (v AppleReceiptValidator) Validate(ctx context.Context, receipt Receipt) (NormalizedSubscription, error) {
	if strings.ToLower(strings.TrimSpace(receipt.Source)) != "apple" {
		return NormalizedSubscription{}, ErrReceiptInvalid
	}
	return v.Verify.Validate(ctx, receipt)
}

// GoogleReceiptValidator is the Play Billing seam. The verifier is where the
// Play Developer API purchase-token validation is injected.
type GoogleReceiptValidator struct{ Verify VerifiedReceiptFunc }

// Validate verifies a Google purchase token and normalizes it.
func (v GoogleReceiptValidator) Validate(ctx context.Context, receipt Receipt) (NormalizedSubscription, error) {
	if strings.ToLower(strings.TrimSpace(receipt.Source)) != "google" {
		return NormalizedSubscription{}, ErrReceiptInvalid
	}
	return v.Verify.Validate(ctx, receipt)
}

// StripeReceiptValidator adapts the existing webhook-derived subscription
// record to the same normalized shape as mobile receipts.
type StripeReceiptValidator struct{ Verify VerifiedReceiptFunc }

// Validate verifies a Stripe event-derived subscription.
func (v StripeReceiptValidator) Validate(ctx context.Context, receipt Receipt) (NormalizedSubscription, error) {
	if strings.ToLower(strings.TrimSpace(receipt.Source)) != "stripe" {
		return NormalizedSubscription{}, ErrReceiptInvalid
	}
	return v.Verify.Validate(ctx, receipt)
}

// Apple renewals share the original transaction ID. Play renewals share
// the purchase token digest. Keep the first subscription ID stable on Play.
// A concurrent renewal can only move the same active purchase forward.
const renewalGuard = `
 WHERE subscriptions.source=excluded.source
 AND subscriptions.business_account_id=excluded.business_account_id
 AND subscriptions.customer_email=excluded.customer_email
 AND subscriptions.status='active' AND excluded.status='active'
 AND subscriptions.plan_tier=excluded.plan_tier AND subscriptions.price_id=excluded.price_id
 AND subscriptions.bundle_key=excluded.bundle_key
 AND subscriptions.receipt_expires_ms < excluded.receipt_expires_ms`

const appleRenewal = `
 ON CONFLICT(subscription_id) DO UPDATE SET
 external_subscription_id=excluded.external_subscription_id,
 receipt_expires_ms=excluded.receipt_expires_ms, updated_at=CURRENT_TIMESTAMP` + renewalGuard + `
 AND subscriptions.external_subscription_id<>excluded.external_subscription_id`

const playRenewal = `
 ON CONFLICT(source,external_subscription_id) WHERE external_subscription_id IS NOT NULL
 DO UPDATE SET receipt_expires_ms=excluded.receipt_expires_ms, updated_at=CURRENT_TIMESTAMP` + renewalGuard

// RegisterReceipt revalidates with the provider even on restore. An explicit
// restore of the current period reads the entitlement without changing it.
func (s *Service) RegisterReceipt(ctx context.Context, validators ReceiptValidators, receipt Receipt) (*EntitlementPayload, error) {
	user := s.normalizeEmail(receipt.UserIdentity)
	accountID := strings.TrimSpace(receipt.BusinessAccountID)
	if user == "" || strings.TrimSpace(receipt.Token) == "" || accountID == "" {
		return nil, ErrReceiptInvalid
	}
	normalized, err := validators.Validate(ctx, receipt)
	if err != nil {
		return nil, err
	}
	if s.normalizeEmail(normalized.UserIdentity) != user {
		return nil, ErrReceiptBound
	}
	if normalized.SubscriptionID == "" || normalized.ExternalSubscription == "" {
		return nil, ErrReceiptInvalid
	}
	source := strings.ToLower(strings.TrimSpace(receipt.Source))
	var deadline *int64
	if source == "apple" || source == "google" {
		ms := normalized.ExpiresAt.UnixMilli()
		if ms <= time.Now().UnixMilli() {
			return nil, ErrReceiptInvalid
		}
		deadline = &ms
	}
	conflict := " ON CONFLICT DO NOTHING"
	switch source {
	case "apple":
		conflict = appleRenewal
	case "google":
		conflict = playRenewal
	}
	result, err := s.db.ExecContext(ctx, `
		INSERT INTO subscriptions (subscription_id, customer_email, business_account_id, status, source, external_subscription_id, plan_tier, price_id, bundle_key, receipt_expires_ms, created_at, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP)
	`+conflict, normalized.SubscriptionID, user, accountID, normalized.Status, source, normalized.ExternalSubscription, normalized.PlanTier, normalized.PriceID, normalized.BundleKey, deadline)
	if err != nil {
		return nil, fmt.Errorf("persist validated receipt: %w", err)
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return nil, err
	}
	if rows == 0 {
		if !receipt.Restore || deadline == nil {
			return nil, ErrReceiptReplay
		}
		var current bool
		err := s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM subscriptions
 WHERE source=$1 AND external_subscription_id=$2 AND business_account_id=$3 AND customer_email=$4
 AND status='active' AND receipt_expires_ms=$5 AND price_id=$6 AND plan_tier=$7 AND bundle_key=$8
 AND (source='google' OR subscription_id=$9))`, source, normalized.ExternalSubscription, accountID, user, deadline, normalized.PriceID, normalized.PlanTier, normalized.BundleKey, normalized.SubscriptionID).Scan(&current)
		if err != nil {
			return nil, err
		}
		if !current {
			return nil, ErrReceiptBound
		}
	}
	s.cacheMutex.Lock()
	delete(s.cache, user)
	delete(s.cache, accountID+"\x00"+user)
	s.cacheMutex.Unlock()
	return s.GetEntitlementsForBusinessAccountContext(ctx, user, accountID)
}
