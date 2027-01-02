package commerce

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	entitlement "github.com/vrooli/vrooli/packages/entitlementclient-go"
	shared "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1/shared"
)

// A household buys one app at one fixed price. The checkout snapshots the
// offer so removing a price from sale cannot take a purchase away.
func householdFeatures(p *PlanOption) ([]string, error) {
	if p.PlanTier != "household" || p.Kind != shared.PlanKind_PLAN_KIND_HOUSEHOLD_LICENSE ||
		p.BillingInterval != shared.BillingInterval_BILLING_INTERVAL_ONE_TIME ||
		p.AmountCents <= 0 || p.IntroEnabled || p.IsVariableAmount || p.VariableAmount != nil ||
		p.MonthlyIncludedCredits != 0 || p.OneTimeBonusCredits != 0 {
		return nil, errors.New("a household license needs a fixed one-time price without credits")
	}
	grants, _, err := parseAppEntitlementDeclarations(p.Metadata)
	if err != nil {
		return nil, err
	}
	if len(grants) != 1 {
		return nil, errors.New("choose exactly one app for a household license")
	}
	for _, grant := range grants {
		if len(grant.features) > 0 && len(grant.limits) == 0 {
			return grant.features, nil
		}
	}
	return nil, errors.New("declare the household features without subscription limits")
}

func verifyHouseholdPayment(obj map[string]any, session *CheckoutSessionRecord, amount int64, currency, email string) error {
	paidCurrency, _ := session.Metadata["currency"].(string)
	if obj["mode"] != "payment" || stripeReference(obj["payment_intent"]) == "" || email == "" ||
		!session.AmountCents.Valid || session.AmountCents.Int64 != amount || amount <= 0 ||
		currency == "" || !strings.EqualFold(paidCurrency, currency) {
		return errors.New("payment does not match the household checkout")
	}
	return nil
}

// HouseholdGrant contains only the portable purchase and its release cutoff.
// Neither the account's subscription status nor its wallet can travel with it.
type HouseholdGrant struct {
	Claims         entitlement.Payload
	UpdatesThrough time.Time
}

func (s *Service) HouseholdLicenses(ctx context.Context, user, account string) ([]HouseholdGrant, error) {
	email := s.normalizeEmail(user)
	if email == "" || account == "" {
		return nil, sql.ErrNoRows
	}
	var purchases []HouseholdGrant
	// Only the verified payment receipt can unlock a download. An older
	// purchase remains valid after a separate later purchase is refunded.
	rows, err := s.db.QueryContext(ctx, `SELECT DISTINCT ON(c.metadata->>'app_key') c.metadata->>'app_key',c.session_id,c.completed_at,c.metadata->>'features',
		COALESCE(c.metadata->>'refunded','')='true' AS refunded
		FROM checkout_sessions c
		WHERE c.customer_email=$1 AND (COALESCE(c.business_account_id,'')='' OR c.business_account_id=$2)
		AND c.status='complete' AND c.session_type='household_license' AND c.completed_at IS NOT NULL
		AND c.metadata->>'bundle_key'=$3
		AND EXISTS (SELECT 1 FROM stripe_webhook_events e
			JOIN stripe_checkout_payment_evidence p ON p.stripe_event_id=e.stripe_event_id
			WHERE e.stripe_object_id=c.session_id AND e.livemode=$4 AND e.status='processed'
			AND p.amount_minor=c.amount_cents AND p.currency=c.metadata->>'currency'
			AND p.payment_intent_id IS NOT NULL)
		ORDER BY c.metadata->>'app_key',refunded,c.completed_at DESC,c.id DESC`, email, account, s.bundleKey, s.liveMode)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var result HouseholdGrant
		var id, raw, app string
		var paid time.Time
		var refunded bool
		if err = rows.Scan(&app, &id, &paid, &raw, &refunded); err != nil {
			return nil, err
		}
		var features []string
		if err = json.Unmarshal([]byte(raw), &features); err != nil || len(features) == 0 {
			return nil, errors.New("purchase has no saved feature declaration")
		}
		status := "active"
		if refunded {
			status = "refunded"
			features = nil
		}
		result.UpdatesThrough = paid.UTC().AddDate(1, 0, 0).Truncate(time.Second)
		grant := entitlement.AppEntitlement{AppKey: app, BundleKey: s.bundleKey, Status: status, Features: features,
			Limits: []entitlement.Limit{{Key: "updates_through", Value: result.UpdatesThrough.Unix()}}}
		result.Claims = entitlement.Payload{
			UserIdentity: fmt.Sprintf("household:%x", sha256.Sum256([]byte(id))),
			Status:       status, PlanTier: "household", Audience: "vrooli.desktop.household", Resource: app, Scopes: []string{"household-license"},
			AppEntitlements: []entitlement.AppEntitlement{grant},
			// Installed releases stay usable after the year of updates ends.
			NotAfter: time.Date(9999, 12, 31, 23, 59, 59, 0, time.UTC),
		}
		purchases = append(purchases, result)
	}
	return purchases, rows.Err()
}
