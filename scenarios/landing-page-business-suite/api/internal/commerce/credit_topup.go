package commerce

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"strings"

	shared "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1/shared"
)

// BundleProductReader is the narrow catalog dependency needed to turn a
// provider payment into wallet credits.
//
// seam: BundleProductReader keeps provider-event processing independent of the
// concrete plan catalog while preserving its configured credit conversion rule.
type BundleProductReader interface {
	GetBundleProduct() (*BundleProduct, error)
}

// CreditTopupService owns the provider-neutral portion of a credit top-up.
// Stripe webhook parsing stays at the integration edge; this service validates
// the normalized event and records the immutable ledger mutation.
type CreditTopupService struct {
	plans  BundleProductReader
	wallet CreditWallet
	logf   func(string, map[string]interface{})
}

func NewCreditTopupService(plans BundleProductReader, wallet CreditWallet, logf func(string, map[string]interface{})) *CreditTopupService {
	return &CreditTopupService{plans: plans, wallet: wallet, logf: logf}
}

func (s *CreditTopupService) ApplyContext(ctx context.Context, customerEmail string, amountCents int64, plan *PlanOption, providerEventID string, metadata map[string]interface{}) error {
	return s.apply(ctx, nil, customerEmail, amountCents, plan, providerEventID, metadata)
}

func (s *CreditTopupService) ApplyTx(ctx context.Context, tx *sql.Tx, customerEmail string, amountCents int64, plan *PlanOption, providerEventID string, metadata map[string]interface{}) error {
	if tx == nil {
		return errors.New("checkout transaction required")
	}
	return s.apply(ctx, tx, customerEmail, amountCents, plan, providerEventID, metadata)
}

func (s *CreditTopupService) apply(ctx context.Context, tx *sql.Tx, customerEmail string, amountCents int64, plan *PlanOption, providerEventID string, metadata map[string]interface{}) error {
	if ctx == nil {
		return errors.New("credit top-up context is required")
	}
	if customerEmail == "" {
		return errors.New("customer email required for credit top-up")
	}
	if plan == nil {
		return errors.New("plan required for credit top-up")
	}
	if !strings.EqualFold(plan.PlanTier, "credits") && plan.Kind != shared.PlanKind_PLAN_KIND_CREDITS_TOPUP {
		return errors.New("plan is not a credit top-up")
	}
	if amountCents == 0 && !plan.IsVariableAmount {
		amountCents = plan.AmountCents
	}
	// The catalog decides which paid amounts a top-up accepts: a fixed pack
	// accepts its price, a variable top-up any in-range amount on a step.
	if err := ValidatePlanAmount(plan, amountCents); err != nil {
		return fmt.Errorf("credit top-up rejected: %w", err)
	}
	if s.plans == nil {
		return errors.New("plan catalog unavailable for credit top-up")
	}
	bundle, err := s.plans.GetBundleProduct()
	if err != nil {
		return err
	}
	if bundle == nil {
		if s.logf != nil {
			s.logf("bundle_product_not_configured", map[string]interface{}{
				"customer_email":  customerEmail,
				"amount_cents":    amountCents,
				"stripe_event_id": providerEventID,
			})
		}
		return errors.New("bundle product not configured - cannot process credit topup")
	}
	if amountCents == 0 {
		return errors.New("amount is zero - cannot process credit topup")
	}

	if bundle.CreditsPerUsd <= 0 || amountCents > math.MaxInt64/bundle.CreditsPerUsd {
		return errors.New("credit top-up conversion is invalid or overflows")
	}
	credits := (bundle.CreditsPerUsd * amountCents) / 100
	if credits <= 0 {
		return errors.New("credit top-up must grant a positive amount")
	}
	if metadata == nil {
		metadata = make(map[string]interface{})
	}
	metadata["price_id"] = plan.StripePriceId
	metadata["session_type"] = "credits_topup"
	if s.wallet == nil {
		return errors.New("credit wallet unavailable for credit top-up")
	}
	if strings.TrimSpace(providerEventID) == "" {
		return errors.New("provider event attribution is required")
	}
	accountID := metadataString(metadata, "business_account_id")
	if accountID == "" {
		return ErrBusinessAccountRequired
	}
	if _, err := knownGrantMode(metadata); err != nil {
		return err
	}
	if tx != nil {
		return s.wallet.AddCreditsForBusinessAccountTx(ctx, tx, accountID, customerEmail, credits, "credit_topup", "stripe", providerEventID, metadata)
	}
	return s.wallet.AddCreditsForBusinessAccountContext(ctx, accountID, customerEmail, credits, "credit_topup", "stripe", providerEventID, metadata)
}
