package readiness

import (
	"context"
	"fmt"
	"maps"
)

// ScopeResolver reads declarations for an exact release. These only decide
// which checks apply. They never provide the checks' results.
type ScopeResolver interface {
	ReleaseFacts(context.Context, ReviewIdentity) (map[string]string, error)
}

func (p *Preparer) ReleaseFacts(ctx context.Context, identity ReviewIdentity) (map[string]string, error) {
	if p.Scope == nil || identity.CandidateID == "" {
		return nil, nil
	}
	return p.Scope.ReleaseFacts(ctx, identity)
}

func scopeFact(rule string) bool {
	switch rule {
	case "commercial_release", "paid_release", "subscription_release", "customer_facing", "storefront_release",
		"declared_meters", "declared_enforcement", "declared_features", "persistent_storage", "packaged_platform":
		return true
	}
	return false
}

// EvaluatedFacts projects the recorded applicability for this evaluation. In
// particular, a missing observation does not erase a known release declaration.
// Historical rows without a recorded reason are not operator declarations.
func EvaluatedFacts(policy Checklist, evidence []EvidenceItem) map[string]string {
	rules := make(map[string]string)
	for _, criterion := range policy.Items {
		if scopeFact(criterion.Applicability) {
			rules[criterion.ID] = criterion.Applicability
		}
	}
	facts := map[string]string{}
	for _, item := range evidence {
		key := rules[item.CriterionID]
		if key == "" || item.ApplicabilityReason == "" {
			continue
		}
		switch item.Applicability {
		case "applicable":
			facts[key] = "true"
		case "not_applicable":
			facts[key] = "false"
		}
	}
	return facts
}

func mergeScope(declared, resolved map[string]string) (map[string]string, error) {
	facts := make(map[string]string, len(declared)+len(resolved))
	maps.Copy(facts, declared)
	// Destination, scenario and predecessor applicability always belong to
	// the owner. No caller-supplied false may suppress the preview producer.
	delete(facts, "existing_cloud_update")
	for key, value := range resolved {
		if claimed, ok := facts[key]; ok && value != claimed {
			return nil, fmt.Errorf("release fact %s conflicts with the signed candidate. Reload the release details", key)
		}
		facts[key] = value
	}
	if err := validateScope(facts); err != nil {
		return nil, err
	}
	return facts, nil
}

func validateScope(facts map[string]string) error {
	for key, value := range facts {
		if scopeFact(key) && value != "true" && value != "false" {
			return fmt.Errorf("release fact %s must be true or false", key)
		}
	}
	for _, dependency := range []struct{ fact, requires string }{
		{"paid_release", "commercial_release"},
		{"subscription_release", "paid_release"},
		{"storefront_release", "customer_facing"},
	} {
		if facts[dependency.fact] == "true" && facts[dependency.requires] == "false" {
			return fmt.Errorf("release declarations conflict. Check audience and payment model")
		}
	}
	return nil
}
