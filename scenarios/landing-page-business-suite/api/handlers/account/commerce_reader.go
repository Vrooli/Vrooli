package account

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	entitlement "github.com/vrooli/vrooli/packages/entitlementclient-go"
	lpbsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1"
	shared "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1/shared"
	"google.golang.org/protobuf/types/known/timestamppb"
	"landing-page-business-suite-api/internal/commerce"
)

// CommerceSource is the narrow commerce seam consumed by AccountService
// transport. Keeping this adapter beside the handler prevents the API root
// from becoming a second account domain.
type CommerceSource interface {
	HouseholdLicenses(context.Context, string, string) ([]commerce.HouseholdGrant, error)
	GetSubscriptionForBusinessAccountContext(context.Context, string, string) (*shared.SubscriptionStatus, error)
	GetCreditsForBusinessAccountContext(context.Context, string, string) (*commerce.CreditsEnvelope, error)
	GetEntitlementsForBusinessAccountContext(context.Context, string, string) (*commerce.EntitlementPayload, error)
}

type LeaseSigner func(entitlement.Payload) (string, error)

type commerceReader struct {
	sign    LeaseSigner
	service CommerceSource
	resolve func(context.Context, string) (string, error)
}

// NewCommerceReader projects commerce DTOs into AccountService transport DTOs.
func NewCommerceReader(service CommerceSource, resolve func(context.Context, string) (string, error), sign LeaseSigner) Reader {
	return commerceReader{service: service, resolve: resolve, sign: sign}
}

func (r commerceReader) account(ctx context.Context, user string) (string, error) {
	if r.resolve == nil {
		return "", commerce.ErrBusinessAccountRequired
	}
	account, err := r.resolve(ctx, user)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(account) == "" {
		return "", commerce.ErrBusinessAccountRequired
	}
	return account, nil
}

func (r commerceReader) GetSubscriptionContext(ctx context.Context, user string) (*shared.SubscriptionStatus, error) {
	account, err := r.account(ctx, user)
	if err != nil {
		return nil, err
	}
	return r.service.GetSubscriptionForBusinessAccountContext(ctx, user, account)
}

func (r commerceReader) GetCreditsContext(ctx context.Context, user string) (*Credits, error) {
	account, err := r.account(ctx, user)
	if err != nil {
		return nil, err
	}
	credits, err := r.service.GetCreditsForBusinessAccountContext(ctx, user, account)
	if err != nil {
		return nil, err
	}
	if credits == nil {
		return nil, fmt.Errorf("credits source returned no payload")
	}
	return &Credits{Balance: credits.Balance, DisplayCreditsLabel: credits.DisplayCreditsLabel, DisplayCreditsMultiplier: credits.DisplayCreditsMultiplier}, nil
}

func (r commerceReader) GetEntitlementsContext(ctx context.Context, user string) (*Entitlements, error) {
	account, err := r.account(ctx, user)
	if err != nil {
		return nil, err
	}
	entitlements, err := r.service.GetEntitlementsForBusinessAccountContext(ctx, user, account)
	if err != nil {
		return nil, err
	}
	if entitlements == nil {
		return nil, fmt.Errorf("entitlements source returned no payload")
	}
	appAccess := make([]*lpbsv1.AccountAppAccess, 0, len(entitlements.AppEntitlements))
	for _, grant := range entitlements.AppEntitlements {
		appAccess = append(appAccess, &lpbsv1.AccountAppAccess{AppKey: grant.AppKey, BundleKey: grant.BundleKey, Status: grant.Status})
	}
	licenses, err := r.service.HouseholdLicenses(ctx, user, account)
	if err != nil {
		return nil, err
	}
	var purchases []*lpbsv1.AccountAppAccess
	for _, l := range licenses {
		app := l.Claims.AppEntitlements[0]
		purchases = append(purchases, &lpbsv1.AccountAppAccess{AppKey: app.AppKey, BundleKey: app.BundleKey, Status: app.Status})
	}
	return &Entitlements{HouseholdLicenses: purchases, Status: entitlements.Status, PlanTier: entitlements.PlanTier, PriceID: entitlements.PriceID, Features: entitlements.Features, BillingCycleStart: entitlements.BillingCycleStart, Credits: entitlements.Credits, Subscription: entitlements.Subscription, AppAccess: appAccess, BillingSources: entitlements.BillingSources}, nil
}

func (r commerceReader) GetCommercialContext(ctx context.Context, user, placement, capabilityID string) (*CommercialContext, error) {
	// Eligibility is evaluated here, on the commercial owner. Integrations is
	// intentionally allow-listed and capability-scoped; arbitrary placements
	// never receive promotional content.
	account, err := r.account(ctx, user)
	if err != nil {
		return nil, err
	}
	entitlements, err := r.service.GetEntitlementsForBusinessAccountContext(ctx, user, account)
	if err != nil {
		return nil, err
	}
	if entitlements == nil {
		return nil, fmt.Errorf("entitlements source returned no payload")
	}
	now := time.Now().UTC()
	result := &CommercialContext{
		SubscriptionStatus: entitlements.Status,
		PlanTier:           entitlements.PlanTier,
		EntitlementIDs:     append([]string(nil), entitlements.Features...),
		EvaluatedAt:        now.Format(time.RFC3339),
		GeneratedAt:        now.Format(time.RFC3339),
		StaleAfter:         now.Add(5 * time.Minute).Format(time.RFC3339),
		Source:             "landing-page-business-suite",
	}
	if entitlements.Credits != nil {
		result.CreditBalance = entitlements.Credits.GetBalanceCredits()
	}
	// A commercial message must be relevant to a requested capability and the
	// supported placement. Never emit a generic settings advertisement.
	if placement == "integrations" && capabilityID != "" && (strings.TrimSpace(entitlements.PlanTier) == "" || strings.EqualFold(entitlements.PlanTier, "free")) {
		result.Content = []*lpbsv1.CommercialContent{{
			ContentId:      "integrations-capability-account-" + capabilityID,
			Placement:      placement,
			Title:          "Connect an account",
			Description:    "Connect a provider account to enable this capability.",
			Priority:       "contextual",
			Eligible:       true,
			CtaLabel:       "Manage account",
			CtaDestination: "/account",
			ExpiresAt:      now.Add(5 * time.Minute).Format(time.RFC3339),
			Dismissible:    true,
		}}
	}
	return result, nil
}

var (
	_ Reader         = commerceReader{}
	_ CommerceSource = (*commerce.Service)(nil)
)

func (r commerceReader) GetHouseholdLicenseContext(ctx context.Context, user, app string) (*lpbsv1.GetHouseholdLicenseResponse, error) {
	account, err := r.account(ctx, user)
	if err != nil {
		return nil, err
	}
	grants, err := r.service.HouseholdLicenses(ctx, user, account)
	if err != nil {
		return nil, err
	}
	for _, grant := range grants {
		if grant.Claims.Resource != app {
			continue
		}
		if r.sign == nil {
			return nil, fmt.Errorf("license signing unavailable")
		}
		token, err := r.sign(grant.Claims)
		if err != nil {
			return nil, err
		}
		return &lpbsv1.GetHouseholdLicenseResponse{SignedLease: token, Status: grant.Claims.Status, UpdatesThrough: timestamppb.New(grant.UpdatesThrough)}, nil
	}
	return nil, sql.ErrNoRows
}
