package commerce

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	entitlementclient "github.com/vrooli/vrooli/packages/entitlementclient-go"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	shared "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1/shared"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// Store is the context-aware persistence contract for subscription and
// credit lookups. It is satisfied by both *sql.DB and database.RoutedDB.
//
// seam: Store keeps account persistence independent of a concrete pool
// and allows HTTP requests to select Test Genie's lease-owned database.
type Store interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

// Service exposes subscription, credits, and entitlement helpers.
// PlanCatalog supplies immutable bundle and plan metadata to account policy.
type PlanCatalog interface {
	BundleKey() string
	GetPricingOverview() (*shared.PricingOverview, error)
	GetPlanByPriceID(string) (*shared.PlanOption, error)
}

// Runtime carries root-owned infrastructure policy into the account domain.
type Runtime struct {
	LiveMode       bool
	CacheTTL       time.Duration
	LeaseTTL       time.Duration
	LimitsService  LimitsServicer
	NormalizeEmail func(string) string
	Log            func(string, map[string]interface{})
}

const defaultCacheTTL = 60 * time.Second

type Service struct {
	invoiceAccess  bool
	liveMode       bool
	db             Store
	planService    PlanCatalog
	bundleKey      string
	cacheTTL       time.Duration
	leaseTTL       time.Duration
	limitsSvc      LimitsServicer
	normalizeEmail func(string) string
	logf           func(string, map[string]interface{})
	cacheMutex     sync.RWMutex
	cache          map[string]subscriptionCacheEntry
}

type subscriptionCacheEntry struct {
	status    *shared.SubscriptionStatus
	expiresAt time.Time
}

type subscriptionRecord struct {
	receiptDeadline        sql.NullInt64
	billingCycleStart      int
	id                     string
	status                 string
	source                 string
	externalSubscriptionID string
	planTier               string
	priceID                string
	bundleKey              string
	canceledAt             sql.NullTime
	updatedAt              time.Time
}

func NewService(db Store, planService PlanCatalog, runtime Runtime) *Service {
	if runtime.NormalizeEmail == nil {
		runtime.NormalizeEmail = normalizeEmail
	}
	if runtime.Log == nil {
		runtime.Log = func(string, map[string]interface{}) {}
	}
	if runtime.CacheTTL <= 0 {
		runtime.CacheTTL = defaultCacheTTL
	}
	if runtime.LeaseTTL <= 0 {
		runtime.LeaseTTL = 7 * 24 * time.Hour
	}
	var invoiceAccess bool
	if plans, ok := planService.(interface {
		GetBundleProduct() (*BundleProduct, error)
	}); ok {
		bundle, _ := plans.GetBundleProduct()
		invoiceAccess = bundle.GetMetadata()["subscription_credits"].GetBoolValue()
	}
	return &Service{
		invoiceAccess: invoiceAccess,
		db:            db, liveMode: runtime.LiveMode, planService: planService, bundleKey: planService.BundleKey(),
		cacheTTL: runtime.CacheTTL, leaseTTL: runtime.LeaseTTL, limitsSvc: runtime.LimitsService, cache: make(map[string]subscriptionCacheEntry),
		normalizeEmail: runtime.NormalizeEmail, logf: runtime.Log,
	}
}

func normalizeEmail(value string) string { return strings.ToLower(strings.TrimSpace(value)) }

// GetSubscriptionContext reads subscription state using the caller's context.
func (s *Service) GetSubscriptionContext(ctx context.Context, userIdentity string) (*shared.SubscriptionStatus, error) {
	user := s.normalizeEmail(userIdentity)
	return s.getSubscriptionContext(ctx, user, "")
}

// GetSubscriptionForBusinessAccountContext resolves only the selected LPBS
// account. The email is retained as a provider lookup hint, never as the
// commercial isolation key.
func (s *Service) GetSubscriptionForBusinessAccountContext(ctx context.Context, userIdentity, businessAccountID string) (*shared.SubscriptionStatus, error) {
	return s.getSubscriptionContext(ctx, s.normalizeEmail(userIdentity), strings.TrimSpace(businessAccountID))
}

func (s *Service) getSubscriptionContext(ctx context.Context, user, businessAccountID string) (*shared.SubscriptionStatus, error) {
	if user == "" {
		return &shared.SubscriptionStatus{
			State:        shared.SubscriptionState_SUBSCRIPTION_STATE_INACTIVE,
			UserIdentity: "",
			Message:      proto.String("user not provided"),
		}, nil
	}

	cacheKey := user
	if businessAccountID != "" {
		cacheKey = businessAccountID + "\x00" + user
	}
	if cached, ok := s.getCachedSubscription(cacheKey); ok {
		return cached, nil
	}

	snapshot, err := s.subscriptions(ctx, user, businessAccountID)
	record := snapshot.primary
	if err != nil {
		return nil, err
	}
	if record == nil {
		return &shared.SubscriptionStatus{State: shared.SubscriptionState_SUBSCRIPTION_STATE_INACTIVE, UserIdentity: user}, nil
	}
	s.reconcileSubscriptionPlan(ctx, record)
	result := subscriptionStatusFromRecord(user, record)
	if !record.receiptDeadline.Valid && !s.invoiceAccess {
		s.cacheSubscription(cacheKey, result)
	}
	return result, nil
}

// One database snapshot supplies the displayed plan, cycle, grants and
// cutoff. A concurrent renewal must never mix one period's features with
// another period's deadline. Keep the newest inactive row only as fallback.
type subscriptionSnapshot struct {
	primary *subscriptionRecord
	active  []*subscriptionRecord
}

func (s *Service) subscriptions(ctx context.Context, user, account string) (subscriptionSnapshot, error) {
	var snapshot subscriptionSnapshot
	if user == "" {
		return snapshot, nil
	}
	source, args := s.effectiveSubscriptions(user, strings.TrimSpace(account), time.Now().UnixMilli())
	rows, err := s.db.QueryContext(ctx, `
 WITH eligible AS (
 SELECT subscription_id,status,source,external_subscription_id,plan_tier,price_id,bundle_key,
 canceled_at,updated_at,receipt_expires_ms,COALESCE(billing_cycle_start,0) AS cycle,
 status IN ('active','trialing','past_due') AS usable,
 ROW_NUMBER() OVER (ORDER BY updated_at DESC,subscription_id) AS recency
 FROM `+source+` WHERE (customer_email=$1 OR customer_id=$1)
 AND ($2='' OR business_account_id=$2)
 AND (source NOT IN ('apple','google') OR receipt_expires_ms>$3)
 )
 SELECT subscription_id,status,source,external_subscription_id,plan_tier,price_id,bundle_key,
 canceled_at,updated_at,receipt_expires_ms,cycle,usable FROM eligible
 WHERE usable OR recency=1 ORDER BY usable DESC,recency`, args...)
	if err != nil {
		return snapshot, err
	}
	defer rows.Close()
	for rows.Next() {
		var record subscriptionRecord
		var source, external, plan, price, bundle sql.NullString
		var usable bool
		if err := rows.Scan(&record.id, &record.status, &source, &external, &plan, &price, &bundle, &record.canceledAt, &record.updatedAt, &record.receiptDeadline, &record.billingCycleStart, &usable); err != nil {
			return snapshot, err
		}
		record.source, record.externalSubscriptionID = source.String, external.String
		record.planTier, record.priceID, record.bundleKey = plan.String, price.String, bundle.String
		if snapshot.primary == nil {
			snapshot.primary = &record
		}
		if usable {
			snapshot.active = append(snapshot.active, &record)
		}
	}
	return snapshot, rows.Err()
}

func (s *Service) reconcileSubscriptionPlan(ctx context.Context, record *subscriptionRecord) {
	storedPlanTier, storedBundleKey := record.planTier, record.bundleKey
	if record.planTier == "" && record.priceID != "" {
		if plan, err := s.planService.GetPlanByPriceID(record.priceID); err == nil {
			record.planTier = plan.PlanTier
			if record.bundleKey == "" {
				record.bundleKey = plan.BundleKey
			}
		}
	}
	if record.planTier == "" {
		return
	}
	if _, err := NormalizePlanTier(record.planTier); err != nil {
		s.logf("subscription_plan_tier_invalid", map[string]interface{}{
			"level":     "warn",
			"plan_tier": record.planTier,
			"price_id":  record.priceID,
		})
		record.planTier = ""
		return
	}
	if storedPlanTier != "" && storedBundleKey != "" {
		return
	}
	_, _ = s.db.ExecContext(ctx, `
		UPDATE subscriptions
		SET plan_tier = COALESCE(NULLIF($1,''), plan_tier),
			bundle_key = COALESCE(NULLIF($2,''), bundle_key),
			updated_at = NOW()
		WHERE subscription_id = $3
	`, record.planTier, record.bundleKey, record.id)
}

func subscriptionStatusFromRecord(user string, record *subscriptionRecord) *shared.SubscriptionStatus {
	if record == nil {
		return &shared.SubscriptionStatus{State: shared.SubscriptionState_SUBSCRIPTION_STATE_INACTIVE, UserIdentity: user}
	}
	result := &shared.SubscriptionStatus{
		State:          MapSubscriptionState(record.status),
		SubscriptionId: proto.String(record.id),
		UserIdentity:   user,
		CachedAt:       timestamppb.New(record.updatedAt),
		CacheAgeMs:     time.Since(record.updatedAt).Milliseconds(),
	}
	if record.planTier != "" {
		result.PlanTier = proto.String(record.planTier)
	}
	if record.priceID != "" {
		result.StripePriceId = proto.String(record.priceID)
	}
	if record.bundleKey != "" {
		result.BundleKey = proto.String(record.bundleKey)
	}
	if record.canceledAt.Valid {
		result.CanceledAt = timestamppb.New(record.canceledAt.Time)
	}
	return result
}

// GetCreditsForBusinessAccountContext reports only attributed account lots.
// Cached wallet balances are not funding provenance, and this path never
// falls back to the person-email wallet for a selected business account.
func (s *Service) GetCreditsForBusinessAccountContext(ctx context.Context, userIdentity, businessAccountID string) (*CreditsEnvelope, error) {
	userIdentity = s.normalizeEmail(userIdentity)
	businessAccountID = strings.TrimSpace(businessAccountID)
	if userIdentity == "" || businessAccountID == "" {
		return nil, ErrBusinessAccountRequired
	}
	balance, err := accountAvailableCredits(ctx, s.db, businessAccountID, userIdentity, s.liveMode, time.Now().UTC())
	if err != nil {
		return nil, err
	}
	credits := &shared.CreditsBalance{CustomerEmail: userIdentity, BalanceCredits: balance}
	return s.decorateCredits(credits, time.Time{}), nil
}

func (s *Service) decorateCredits(balance *shared.CreditsBalance, updatedAt time.Time) *CreditsEnvelope {
	label := "credits"
	multiplier := 1.0
	if pOverview, err := s.planService.GetPricingOverview(); err == nil && pOverview != nil && pOverview.Bundle != nil {
		label = pOverview.Bundle.DisplayCreditsLabel
		multiplier = pOverview.Bundle.DisplayCreditsMultiplier
		balance.BundleKey = pOverview.Bundle.BundleKey
	} else {
		balance.BundleKey = s.bundleKey
	}
	if updatedAt.IsZero() {
		balance.UpdatedAt = timestamppb.Now()
	} else {
		balance.UpdatedAt = timestamppb.New(updatedAt)
	}
	return &CreditsEnvelope{Balance: balance, DisplayCreditsLabel: label, DisplayCreditsMultiplier: multiplier}
}

// GetEntitlementStatus is the narrow delivery-facing entitlement seam. It
// avoids leaking the commerce payload into download authorization.
func (s *Service) GetEntitlementStatus(ctx context.Context, userIdentity string) (string, error) {
	entitlements, err := s.GetEntitlementsContext(ctx, userIdentity)
	if err != nil {
		return "", err
	}
	if entitlements == nil {
		return "", nil
	}
	return entitlements.Status, nil
}

// HasCompletedSupporterContribution reports whether the normalized account
// identity has at least one completed one-time supporter checkout receipt.
// Contributions never grant credits or a subscription plan.
func (s *Service) HasCompletedSupporterContribution(ctx context.Context, userIdentity string) (bool, error) {
	identity := s.normalizeEmail(userIdentity)
	if identity == "" {
		return false, nil
	}
	var exists bool
	err := s.db.QueryRowContext(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM checkout_sessions
			WHERE status = 'complete'
			  AND session_type = 'supporter_contribution'
			  AND COALESCE(metadata->>'refunded', '') <> 'true'
			  AND (customer_email = $1 OR customer_id = $1)
		)
	`, identity).Scan(&exists)
	if err != nil {
		return false, err
	}
	return exists, nil
}

// supporterStanding says how an account supports Vrooli: a one-time support
// payment that was not given back, otherwise a paid plan that is running.
func (s *Service) supporterStanding(ctx context.Context, userIdentity, status string, planRank int32) (string, error) {
	supported, err := s.HasCompletedSupporterContribution(ctx, userIdentity)
	if err != nil {
		return "", fmt.Errorf("read supporter contribution: %w", err)
	}
	switch {
	case supported:
		return entitlementclient.SupporterBySupport, nil
	case planRank > PlanRankForTier("free") && (status == "active" || status == "trialing" || status == "past_due"):
		return entitlementclient.SupporterByPlan, nil
	}
	return "", nil
}

// GetEntitlementsContext resolves subscription and credit state using the
// caller's context for all account persistence.
func (s *Service) GetEntitlementsContext(ctx context.Context, userIdentity string) (*EntitlementPayload, error) {
	userIdentity = s.normalizeEmail(userIdentity)
	return s.getEntitlementsContext(ctx, userIdentity, "")
}

// GetEntitlementsForBusinessAccountContext keeps desktop entitlement issuance
// bound to the selected LPBS account all the way through the commerce read.
func (s *Service) GetEntitlementsForBusinessAccountContext(ctx context.Context, userIdentity, businessAccountID string) (*EntitlementPayload, error) {
	return s.getEntitlementsContext(ctx, s.normalizeEmail(userIdentity), strings.TrimSpace(businessAccountID))
}

func (s *Service) getEntitlementsContext(ctx context.Context, userIdentity, businessAccountID string) (*EntitlementPayload, error) {
	snapshot, err := s.subscriptions(ctx, userIdentity, businessAccountID)
	if err != nil {
		return nil, err
	}
	record := snapshot.primary
	if record != nil {
		s.reconcileSubscriptionPlan(ctx, record)
	}
	subscription := subscriptionStatusFromRecord(userIdentity, record)

	// Subscription-only callers do not obtain credit authority without an
	// authenticated account selection. Their subscription entitlements remain.
	credits := s.decorateCredits(&shared.CreditsBalance{CustomerEmail: userIdentity}, time.Time{})
	if businessAccountID != "" {
		credits, err = s.GetCreditsForBusinessAccountContext(ctx, userIdentity, businessAccountID)
		if err != nil {
			return nil, err
		}
	}

	payload := &EntitlementPayload{
		UserIdentity: userIdentity,
		Status:       SubscriptionStateLabel(subscription.State),
		PlanTier:     subscription.GetPlanTier(),
		PlanRank:     PlanRankForTier(subscription.GetPlanTier()),
		PriceID:      subscription.GetStripePriceId(),
		NotAfter:     time.Now().UTC().Add(s.leaseTTL),

		Credits:      flattenCredits(credits),
		Subscription: subscription,
	}
	if record != nil {
		payload.BillingCycleStart = record.billingCycleStart
	}
	for _, grant := range snapshot.active {
		switch grant.source {
		case "stripe", "apple", "google":
			payload.BillingSources = append(payload.BillingSources, grant.source)
		default:
			payload.BillingSources = append(payload.BillingSources, "unknown")
		}
		if grant.receiptDeadline.Valid {
			if end := time.UnixMilli(grant.receiptDeadline.Int64).UTC(); end.Before(payload.NotAfter) {
				payload.NotAfter = end
			}
		}
	}
	payload.BillingSources = uniqueSortedStrings(payload.BillingSources)
	if s.limitsSvc != nil && payload.PlanTier != "" {
		if configured, err := s.limitsSvc.GetTierLimits(ctx, payload.PlanTier); err == nil {
			for _, limit := range configured {
				if limit.AppBundleKey != nil && *limit.AppBundleKey != s.bundleKey {
					continue
				}
				payload.Limits = append(payload.Limits, entitlementclient.Limit{Key: limit.LimitKey, Value: limit.LimitValue, BundleKey: s.bundleKey})
			}
		} else {
			s.logf("entitlement_limits_unavailable", map[string]interface{}{"level": "warn", "plan_tier": payload.PlanTier, "error": err.Error()})
		}
	}

	appEntitlements, scoped, err := s.deriveAppEntitlements(ctx, snapshot.active)
	if err != nil {
		return nil, fmt.Errorf("derive effective app entitlements: %w", err)
	}
	if scoped {
		payload.AppEntitlements = appEntitlements
		payload.Features = nil
		payload.Limits = nil
		// These legacy summary fields remain for account display. Authorization
		// in relying apps uses each signed app record when scoped records exist.
		for _, grant := range appEntitlements {
			payload.Features = append(payload.Features, grant.Features...)
			payload.Limits = append(payload.Limits, grant.Limits...)
		}
		payload.Features = uniqueSortedStrings(payload.Features)
		payload.Limits = mergeUniqueLimits(payload.Limits)
		payload.Status, payload.PlanRank = summarizeEffectiveAppGrants(appEntitlements)
		if tier := planTierForRank(payload.PlanRank); tier != "" {
			payload.PlanTier = tier
		}
	}

	if record != nil && !strings.EqualFold(strings.TrimSpace(record.source), "stripe") {
		if resolver, ok := s.planService.(interface {
			GetPlanByExternalProductID(string) (*shared.PlanOption, error)
		}); ok && strings.TrimSpace(record.externalSubscriptionID) != "" {
			if plan, err := resolver.GetPlanByExternalProductID(strings.TrimSpace(record.externalSubscriptionID)); err == nil {
				payload.Features = extractFeatureFlags(plan.Metadata)
			}
		}
	}
	if len(payload.Features) == 0 && subscription.GetStripePriceId() != "" {
		if plan, err := s.planService.GetPlanByPriceID(subscription.GetStripePriceId()); err == nil {
			payload.Features = extractFeatureFlags(plan.Metadata)
		}
	} else if payload.PlanTier != "" {
		// Store-issued subscriptions may not have a Stripe price. Resolve the
		// canonical feature flags by tier so non-Stripe subscribers do not fail
		// closed merely because the Stripe identifier is absent.
		if overview, err := s.planService.GetPricingOverview(); err == nil {
			plans := append(append([]*shared.PlanOption{}, overview.GetMonthly()...), overview.GetYearly()...)
			for _, plan := range plans {
				if strings.EqualFold(plan.GetPlanTier(), payload.PlanTier) {
					payload.Features = extractFeatureFlags(plan.Metadata)
					break
				}
			}
		}
	}

	payload.Supporter, err = s.supporterStanding(ctx, userIdentity, payload.Status, payload.PlanRank)
	if err != nil {
		return nil, err
	}

	return payload, nil
}

func summarizeEffectiveAppGrants(grants []entitlementclient.AppEntitlement) (string, int32) {
	status := "inactive"
	statusPriority := entitlementStatusPriority(status)
	var rank int32
	for _, grant := range grants {
		if grant.PlanRank > rank {
			rank = grant.PlanRank
		}
		if priority := entitlementStatusPriority(grant.Status); priority > statusPriority {
			status = grant.Status
			statusPriority = priority
		}
	}
	return status, rank
}

func planTierForRank(rank int32) string {
	for tier, candidate := range allowedPlanTiers {
		if candidate == rank {
			return tier
		}
	}
	return ""
}

type appEntitlementDeclaration struct {
	features []string
	limits   []entitlementclient.Limit
}

// deriveAppEntitlements computes the signed effective grant set from every
// currently usable subscription on the selected account. If any active plan
// is scoped while another cannot be resolved to a scope declaration, refuse
// to issue a partial scoped lease.
func (s *Service) deriveAppEntitlements(ctx context.Context, active []*subscriptionRecord) ([]entitlementclient.AppEntitlement, bool, error) {
	// App keys are scenario identifiers, but the signed grant is also scoped
	// to the purchased bundle. Keep those scopes separate when an account owns
	// plans from more than one bundle; merging by app key would let one bundle's
	// features/limits ride on the other bundle's grant.
	type appBundleKey struct{ app, bundle string }
	merged := make(map[appBundleKey]entitlementclient.AppEntitlement)
	unscopedPlans := 0
	scopedPlans := 0
	for _, record := range active {
		plan, err := s.resolvePlanForSubscription(record.priceID, record.source, record.externalSubscriptionID)
		if err != nil {
			return nil, false, err
		}
		if plan == nil {
			unscopedPlans++
			continue
		}
		declarations, declared, err := parseAppEntitlementDeclarations(plan.Metadata)
		if err != nil {
			return nil, false, fmt.Errorf("plan %s app entitlement metadata: %w", record.priceID, err)
		}
		if !declared {
			unscopedPlans++
			continue
		}
		scopedPlans++
		planTierValue := strings.TrimSpace(record.planTier)
		if planTierValue == "" {
			planTierValue = plan.GetPlanTier()
		}
		planRank := plan.GetPlanRank()
		if planRank == 0 && planTierValue != "" {
			planRank = PlanRankForTier(planTierValue)
		}
		for appKey, declaration := range declarations {
			grant := entitlementclient.AppEntitlement{
				AppKey: appKey, BundleKey: strings.TrimSpace(record.bundleKey), Status: strings.ToLower(strings.TrimSpace(record.status)),
				PlanRank: planRank, Features: append([]string(nil), declaration.features...), Limits: append([]entitlementclient.Limit(nil), declaration.limits...),
			}
			if s.limitsSvc != nil && planTierValue != "" {
				configured, err := s.limitsSvc.GetTierLimits(ctx, planTierValue)
				if err != nil {
					return nil, false, fmt.Errorf("load limits for plan %s: %w", planTierValue, err)
				}
				for _, limit := range configured {
					if limit.AppBundleKey != nil && *limit.AppBundleKey != s.bundleKey {
						continue
					}
					grant.Limits = append(grant.Limits, entitlementclient.Limit{Key: limit.LimitKey, Value: limit.LimitValue, BundleKey: s.bundleKey})
				}
			}
			grant.Limits = mergeUniqueLimits(grant.Limits)
			key := appBundleKey{app: appKey, bundle: grant.BundleKey}
			merged[key] = mergeAppEntitlement(merged[key], grant)
		}
	}
	if scopedPlans == 0 {
		return nil, false, nil
	}
	if unscopedPlans > 0 {
		return nil, false, fmt.Errorf("%d active subscription plan(s) lack app entitlement declarations", unscopedPlans)
	}
	keys := make([]appBundleKey, 0, len(merged))
	for key := range merged {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].app != keys[j].app {
			return keys[i].app < keys[j].app
		}
		return keys[i].bundle < keys[j].bundle
	})
	result := make([]entitlementclient.AppEntitlement, 0, len(keys))
	for _, key := range keys {
		grant := merged[key]
		grant.Limits = mergeUniqueLimits(grant.Limits)
		grant.Features = uniqueSortedStrings(grant.Features)
		result = append(result, grant)
	}
	return result, true, nil
}

func (s *Service) resolvePlanForSubscription(priceID, source, externalID string) (*shared.PlanOption, error) {
	if strings.TrimSpace(priceID) != "" {
		plan, err := s.planService.GetPlanByPriceID(strings.TrimSpace(priceID))
		if err != nil {
			return nil, nil
		}
		if plan != nil {
			return plan, nil
		}
	}
	if strings.ToLower(strings.TrimSpace(source)) != "stripe" && strings.TrimSpace(externalID) != "" {
		resolver, ok := s.planService.(interface {
			GetPlanByExternalProductID(string) (*shared.PlanOption, error)
		})
		if ok {
			plan, err := resolver.GetPlanByExternalProductID(strings.TrimSpace(externalID))
			if err == nil {
				return plan, err
			}
		}
	}
	return nil, nil
}

func mergeAppEntitlement(existing, next entitlementclient.AppEntitlement) entitlementclient.AppEntitlement {
	if existing.AppKey == "" {
		return next
	}
	if next.PlanRank > existing.PlanRank {
		existing.PlanRank = next.PlanRank
	}
	if entitlementStatusPriority(next.Status) > entitlementStatusPriority(existing.Status) {
		existing.Status = next.Status
	}
	existing.Features = append(existing.Features, next.Features...)
	existing.Limits = append(existing.Limits, next.Limits...)
	if existing.BundleKey == "" {
		existing.BundleKey = next.BundleKey
	}
	return existing
}

func entitlementStatusPriority(status string) int {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "active":
		return 3
	case "trialing":
		return 2
	case "past_due":
		return 1
	default:
		return 0
	}
}

func mergeUniqueLimits(limits []entitlementclient.Limit) []entitlementclient.Limit {
	merged := make(map[string]entitlementclient.Limit, len(limits))
	for _, limit := range limits {
		key := strings.TrimSpace(limit.Key)
		if key == "" {
			continue
		}
		limit.Key = key
		current, ok := merged[key]
		if !ok || (limit.Value == -1 && current.Value != -1) || (limit.Value != -1 && current.Value != -1 && limit.Value > current.Value) {
			merged[key] = limit
		}
	}
	keys := make([]string, 0, len(merged))
	for key := range merged {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	result := make([]entitlementclient.Limit, 0, len(keys))
	for _, key := range keys {
		result = append(result, merged[key])
	}
	return result
}

func uniqueSortedStrings(values []string) []string {
	seen := make(map[string]struct{}, len(values))
	result := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	sort.Strings(result)
	return result
}

func parseAppEntitlementDeclarations(metadata map[string]*commonv1.JsonValue) (map[string]appEntitlementDeclaration, bool, error) {
	value := metadata["app_entitlements"]
	if value == nil {
		return nil, false, nil
	}
	object, ok := jsonValueToAny(value).(map[string]any)
	if !ok {
		return nil, true, fmt.Errorf("app_entitlements must be an object keyed by app_key")
	}
	declarations := make(map[string]appEntitlementDeclaration, len(object))
	for rawAppKey, rawValue := range object {
		appKey := strings.TrimSpace(rawAppKey)
		if appKey == "" || appKey != rawAppKey {
			return nil, true, fmt.Errorf("app key must be canonical and nonempty")
		}
		entry, ok := rawValue.(map[string]any)
		if !ok {
			return nil, true, fmt.Errorf("app %s declaration must be an object", appKey)
		}
		declaration := appEntitlementDeclaration{}
		if featureValue, exists := entry["features"]; exists {
			list, ok := featureValue.([]any)
			if !ok {
				return nil, true, fmt.Errorf("app %s features must be a list", appKey)
			}
			for _, item := range list {
				text, ok := item.(string)
				if !ok || strings.TrimSpace(text) == "" || strings.TrimSpace(text) != text {
					return nil, true, fmt.Errorf("app %s feature must be a canonical nonempty string", appKey)
				}
				declaration.features = append(declaration.features, text)
			}
		}
		if limitsValue, exists := entry["limits"]; exists {
			limits, ok := limitsValue.(map[string]any)
			if !ok {
				return nil, true, fmt.Errorf("app %s limits must be an object", appKey)
			}
			for key, amount := range limits {
				if strings.TrimSpace(key) == "" || strings.TrimSpace(key) != key {
					return nil, true, fmt.Errorf("app %s limit key must be canonical and nonempty", appKey)
				}
				var value int64
				switch number := amount.(type) {
				case int64:
					value = number
				case float64:
					if number != float64(int64(number)) {
						return nil, true, fmt.Errorf("app %s limit %s must be an integer", appKey, key)
					}
					value = int64(number)
				default:
					return nil, true, fmt.Errorf("app %s limit %s must be an integer", appKey, key)
				}
				if value < -1 {
					return nil, true, fmt.Errorf("app %s limit %s must be -1 (unlimited) or nonnegative", appKey, key)
				}
				declaration.limits = append(declaration.limits, entitlementclient.Limit{Key: key, Value: value})
			}
		}
		declaration.features = uniqueSortedStrings(declaration.features)
		declarations[appKey] = declaration
	}
	if len(declarations) == 0 {
		return nil, true, fmt.Errorf("app_entitlements must declare at least one app")
	}
	return declarations, true, nil
}

func (s *Service) getCachedSubscription(user string) (*shared.SubscriptionStatus, bool) {
	s.cacheMutex.RLock()
	entry, ok := s.cache[user]
	if !ok {
		s.cacheMutex.RUnlock()
		return nil, false
	}

	if time.Now().After(entry.expiresAt) {
		s.cacheMutex.RUnlock()
		s.cacheMutex.Lock()
		delete(s.cache, user)
		s.cacheMutex.Unlock()
		return nil, false
	}

	cached := proto.Clone(entry.status).(*shared.SubscriptionStatus)
	s.cacheMutex.RUnlock()
	return cached, true
}

// SetCacheTTL updates cache behavior for tests and controlled runtime tuning.
func (s *Service) SetCacheTTL(ttl time.Duration) {
	s.cacheMutex.Lock()
	defer s.cacheMutex.Unlock()
	s.cacheTTL = ttl
	s.cache = make(map[string]subscriptionCacheEntry)
}

// BundleKey reports the configured commercial bundle.
func (s *Service) BundleKey() string { return s.bundleKey }

func (s *Service) cacheSubscription(user string, status *shared.SubscriptionStatus) {
	if status == nil || s.cacheTTL <= 0 {
		return
	}

	entry := subscriptionCacheEntry{
		status:    &shared.SubscriptionStatus{},
		expiresAt: time.Now().Add(s.cacheTTL),
	}
	entry.status = proto.Clone(status).(*shared.SubscriptionStatus)

	s.cacheMutex.Lock()
	s.cache[user] = entry
	s.cacheMutex.Unlock()
}

func MapSubscriptionState(state string) shared.SubscriptionState {
	switch strings.ToLower(strings.TrimSpace(state)) {
	case "active":
		return shared.SubscriptionState_SUBSCRIPTION_STATE_ACTIVE
	case "trialing":
		return shared.SubscriptionState_SUBSCRIPTION_STATE_TRIALING
	case "past_due", "past-due":
		return shared.SubscriptionState_SUBSCRIPTION_STATE_PAST_DUE
	case "canceled", "cancelled":
		return shared.SubscriptionState_SUBSCRIPTION_STATE_CANCELED
	default:
		return shared.SubscriptionState_SUBSCRIPTION_STATE_INACTIVE
	}
}

func extractFeatureFlags(metadata map[string]*commonv1.JsonValue) []string {
	if metadata == nil {
		return nil
	}

	value, ok := metadata["features"]
	if !ok || value == nil || value.Kind == nil {
		return nil
	}

	listVal, ok := value.Kind.(*commonv1.JsonValue_ListValue)
	if !ok || listVal.ListValue == nil {
		return nil
	}

	var features []string
	for _, v := range listVal.ListValue.Values {
		if strVal, ok := v.Kind.(*commonv1.JsonValue_StringValue); ok && strVal.StringValue != "" {
			features = append(features, strVal.StringValue)
		}
	}
	return features
}

func flattenCredits(resp *CreditsEnvelope) *shared.CreditsBalance {
	if resp == nil {
		return nil
	}
	return resp.Balance
}

// SubscriptionStateLabel returns the stable persistence label for a typed
// subscription state. Stripe reconciliation and account reads share this
// commerce-owned mapping.
func SubscriptionStateLabel(state shared.SubscriptionState) string {
	switch state {
	case shared.SubscriptionState_SUBSCRIPTION_STATE_ACTIVE:
		return "active"
	case shared.SubscriptionState_SUBSCRIPTION_STATE_TRIALING:
		return "trialing"
	case shared.SubscriptionState_SUBSCRIPTION_STATE_PAST_DUE:
		return "past_due"
	case shared.SubscriptionState_SUBSCRIPTION_STATE_CANCELED:
		return "canceled"
	default:
		return "inactive"
	}
}

// Both subscription reads take three filters. Mode is bound separately for
// catalogs that use the Stripe funding ledger.
func (s *Service) effectiveSubscriptions(a, b, c any) (string, []any) {
	args := []any{a, b, c}
	// For catalogs with invoice-backed grants the latest paid period owns
	// access. A full reversal blocks a fresh lease even if Stripe still calls
	// the subscription active. Refunding an older period must not close a renewal.
	if !s.invoiceAccess {
		return "subscriptions", args
	}
	return `(
 SELECT s.subscription_id,s.source,s.external_subscription_id,s.plan_tier,s.price_id,s.bundle_key,
 s.created_at,s.canceled_at,s.updated_at,s.receipt_expires_ms,s.billing_cycle_start,s.customer_email,s.customer_id,s.business_account_id,
 CASE WHEN s.source='stripe' AND (
 SELECT p.refunded_minor=l.paid_amount_minor AND l.paid_amount_minor>0
 FROM business_account_credit_transactions t JOIN credit_funding_lots l ON l.id=t.lot_id
 LEFT JOIN funding_payment_states p ON p.lot_id=l.id
 WHERE t.business_account_id=s.business_account_id AND t.source='stripe'
 AND t.metadata->>'subscription_id'=s.subscription_id AND l.source_kind='subscription'
 AND l.provider='stripe' AND l.livemode=$4
 ORDER BY split_part(l.external_event_id,':',4)::bigint DESC NULLS LAST LIMIT 1
 ) THEN 'canceled' ELSE s.status END AS status
 FROM subscriptions s
 ) projected`, append(args, s.liveMode)
}
