package landing

import (
	"strings"

	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	shared "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1/shared"
	"google.golang.org/protobuf/types/known/timestamppb"
	"landing-page-business-suite-api/internal/commerce"
)

// sanitizePresentationPricing projects commerce facts and the explicitly
// curated plan display fields, never arbitrary metadata or hidden plans, into
// the public presentation. App entitlement keys identify coverage without
// exposing grant features or limits. The owner remains unchanged for admin/checkout.
func sanitizePresentationPricing(pricing *commerce.PricingOverview) *commerce.PricingOverview {
	if pricing == nil {
		return nil
	}
	result := &commerce.PricingOverview{
		Monthly:      publicPresentationPlans(pricing.Monthly),
		Yearly:       publicPresentationPlans(pricing.Yearly),
		CreditTopups: publicPresentationPlans(pricing.CreditTopups),
	}
	if bundle := pricing.Bundle; bundle != nil {
		result.Bundle = &commerce.BundleProduct{
			BundleKey: bundle.BundleKey, Name: bundle.Name, StripeProductId: bundle.StripeProductId,
			CreditsPerUsd: bundle.CreditsPerUsd, DisplayCreditsMultiplier: bundle.DisplayCreditsMultiplier,
			DisplayCreditsLabel: bundle.DisplayCreditsLabel, Environment: bundle.Environment,
		}
	}
	if pricing.UpdatedAt != nil {
		result.UpdatedAt = &timestamppb.Timestamp{Seconds: pricing.UpdatedAt.Seconds, Nanos: pricing.UpdatedAt.Nanos}
	}
	return result
}

func publicPresentationPlans(plans []*commerce.PlanOption) []*commerce.PlanOption {
	result := make([]*commerce.PlanOption, 0, len(plans))
	for _, plan := range plans {
		if plan == nil || !plan.DisplayEnabled {
			continue
		}
		copyPlan := &commerce.PlanOption{
			PlanName: plan.PlanName, PlanTier: plan.PlanTier, BillingInterval: plan.BillingInterval,
			AmountCents: plan.AmountCents, Currency: plan.Currency, IntroEnabled: plan.IntroEnabled,
			IntroType: plan.IntroType, IntroPeriods: plan.IntroPeriods, IntroPriceLookupKey: plan.IntroPriceLookupKey,
			StripePriceId: plan.StripePriceId, MonthlyIncludedCredits: plan.MonthlyIncludedCredits,
			OneTimeBonusCredits: plan.OneTimeBonusCredits, PlanRank: plan.PlanRank, BonusType: plan.BonusType,
			Kind: plan.Kind, IsVariableAmount: plan.IsVariableAmount, DisplayEnabled: true,
			BundleKey: plan.BundleKey, DisplayWeight: plan.DisplayWeight,
			Metadata: publicPlanDisplayMetadata(plan.Metadata),
		}
		if plan.IntroAmountCents != nil {
			amount := *plan.IntroAmountCents
			copyPlan.IntroAmountCents = &amount
		}
		if r := plan.GetVariableAmount(); r != nil {
			copyPlan.VariableAmount = &shared.AmountRange{MinCents: r.MinCents, MaxCents: r.MaxCents, StepCents: r.StepCents, DefaultCents: r.DefaultCents}
		}
		result = append(result, copyPlan)
	}
	return result
}

func publicPlanDisplayMetadata(metadata map[string]*commonv1.JsonValue) map[string]*commonv1.JsonValue {
	if len(metadata) == 0 {
		return nil
	}
	result := make(map[string]*commonv1.JsonValue)
	for _, key := range []string{"subtitle", "badge", "cta_label"} {
		if value, ok := metadata[key].GetKind().(*commonv1.JsonValue_StringValue); ok {
			text := strings.TrimSpace(value.StringValue)
			if text != "" {
				text = limitPublicDisplayText(text)
				result[key] = &commonv1.JsonValue{Kind: &commonv1.JsonValue_StringValue{StringValue: text}}
			}
		}
	}
	if value, ok := metadata["highlight"].GetKind().(*commonv1.JsonValue_BoolValue); ok && value.BoolValue {
		result["highlight"] = &commonv1.JsonValue{Kind: &commonv1.JsonValue_BoolValue{BoolValue: true}}
	}
	if value, ok := metadata["features"].GetKind().(*commonv1.JsonValue_ListValue); ok && value.ListValue != nil {
		features := make([]*commonv1.JsonValue, 0, min(len(value.ListValue.Values), 8))
		for _, item := range value.ListValue.Values {
			text, ok := item.GetKind().(*commonv1.JsonValue_StringValue)
			if !ok {
				continue
			}
			feature := strings.TrimSpace(text.StringValue)
			if feature == "" {
				continue
			}
			feature = limitPublicDisplayText(feature)
			features = append(features, &commonv1.JsonValue{Kind: &commonv1.JsonValue_StringValue{StringValue: feature}})
			if len(features) == 8 {
				break
			}
		}
		if len(features) > 0 {
			result["features"] = &commonv1.JsonValue{Kind: &commonv1.JsonValue_ListValue{ListValue: &commonv1.JsonList{Values: features}}}
		}
	}
	if value, ok := metadata["app_entitlements"].GetKind().(*commonv1.JsonValue_ObjectValue); ok && value.ObjectValue != nil {
		apps := make(map[string]*commonv1.JsonValue)
		for key := range value.ObjectValue.Fields {
			appKey := strings.TrimSpace(key)
			if appKey == "" || len(appKey) > 100 {
				continue
			}
			apps[appKey] = &commonv1.JsonValue{Kind: &commonv1.JsonValue_ObjectValue{ObjectValue: &commonv1.JsonObject{Fields: map[string]*commonv1.JsonValue{}}}}
		}
		if len(apps) > 0 {
			result["app_entitlements"] = &commonv1.JsonValue{Kind: &commonv1.JsonValue_ObjectValue{ObjectValue: &commonv1.JsonObject{Fields: apps}}}
		}
	}
	if len(result) == 0 {
		return nil
	}
	return result
}

func limitPublicDisplayText(text string) string {
	runes := []rune(text)
	if len(runes) > 120 {
		return string(runes[:120])
	}
	return text
}
