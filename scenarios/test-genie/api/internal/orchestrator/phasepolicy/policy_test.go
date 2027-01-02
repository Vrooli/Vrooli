package phasepolicy

import "testing"

func TestPolicyValidation(t *testing.T) {
	tests := []struct {
		name string
		in   Policy
		want string
	}{
		{
			name: "zero policy is invalid for new descriptors",
			in:   Policy{},
			want: "invalid_selection_policy",
		},
		{
			name: "valid required provider policy",
			in:   RequiredProviderPolicy(),
		},
		{
			name: "invalid selection",
			in: Policy{
				Selection:         "sometimes",
				ProviderReadiness: ProviderReadinessRequiredWhenApplicable,
				ProviderLifecycle: ProviderLifecycleStartIfNeeded,
				Freshness:         FreshnessRequireLiveContract,
				ResultGating:      ResultGatingGating,
				Unavailable:       UnavailableFail,
			},
			want: "invalid_selection_policy",
		},
		{
			name: "provider lifecycle without provider readiness",
			in: Policy{
				Selection:         SelectionDefaultWhenApplicable,
				ProviderReadiness: ProviderReadinessNone,
				ProviderLifecycle: ProviderLifecycleStartIfNeeded,
				Freshness:         FreshnessNone,
				ResultGating:      ResultGatingGating,
				Unavailable:       UnavailableFail,
			},
			want: "unsafe_policy",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := tc.in.Validate()
			if tc.want == "" && len(got) != 0 {
				t.Fatalf("Validate returned errors: %#v", got)
			}
			if tc.want != "" && !hasCode(got, tc.want) {
				t.Fatalf("Validate errors = %#v, want %s", got, tc.want)
			}
		})
	}
}

func TestPolicyDisposition(t *testing.T) {
	unknownReadiness := RequiredProviderPolicy()
	unknownReadiness.ProviderReadiness = "future_readiness"
	unknownLifecycle := RequiredProviderPolicy()
	unknownLifecycle.ProviderLifecycle = "future_lifecycle"
	unknownFreshness := RequiredProviderPolicy()
	unknownFreshness.Freshness = "future_freshness"
	unknownGating := RequiredProviderPolicy()
	unknownGating.ResultGating = "future_gating"
	unknownUnavailable := RequiredProviderPolicy()
	unknownUnavailable.Unavailable = "future_unavailable"
	unsafeLifecycle := RequiredProviderPolicy()
	unsafeLifecycle.ProviderReadiness = ProviderReadinessNone
	unsafeLifecycle.ProviderLifecycle = ProviderLifecycleStartIfNeeded
	unsafeLifecycle.Freshness = FreshnessNone
	tests := []struct {
		name     string
		policy   Policy
		known    bool
		required bool
	}{
		{name: "zero policy is unknown but keeps legacy required default", policy: Policy{}, required: true},
		{name: "valid required policy", policy: RequiredProviderPolicy(), known: true, required: true},
		{name: "valid optional policy", policy: BestEffortProviderPolicy(), known: true},
		{name: "valid advisory policy", policy: AdvisoryProviderPolicy(), known: true},
		{name: "unknown selection", policy: withSelection(RequiredProviderPolicy(), "future_selection")},
		{name: "unknown provider readiness", policy: unknownReadiness},
		{name: "unknown provider lifecycle", policy: unknownLifecycle},
		{name: "unknown freshness", policy: unknownFreshness},
		{name: "unknown result gating", policy: unknownGating},
		{name: "unknown unavailable behavior", policy: unknownUnavailable},
		{name: "partial policy", policy: Policy{Selection: SelectionExplicitOnly}},
		{name: "unsafe lifecycle", policy: unsafeLifecycle},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.policy.IsKnown(); got != tc.known {
				t.Fatalf("IsKnown() = %t, want %t", got, tc.known)
			}
			if got := tc.policy.RequiredByDefault(); got != tc.required {
				t.Fatalf("RequiredByDefault() = %t, want %t", got, tc.required)
			}
		})
	}
}

func withSelection(policy Policy, selection SelectionPolicy) Policy {
	policy.Selection = selection
	return policy
}

func TestSuiteVerdictForExecution(t *testing.T) {
	tests := []struct {
		name    string
		results []ExecutionInput
		want    string
	}{
		{
			name: "required unavailable provider fails",
			results: []ExecutionInput{{
				Phase:  "structure",
				Status: StatusProviderUnavailable,
				Policy: RequiredProviderPolicy(),
			}},
			want: SuiteVerdictFail,
		},
		{
			name: "not evaluated never passes",
			results: []ExecutionInput{{
				Phase:  "experience",
				Status: StatusNotEvaluated,
				Policy: RequiredProviderPolicy(),
			}},
			want: SuiteVerdictNotEvaluated,
		},
		{
			name: "unknown status fails closed",
			results: []ExecutionInput{{
				Phase:  "experience",
				Status: "future_verdict",
				Policy: RequiredProviderPolicy(),
			}},
			want: SuiteVerdictFail,
		},
		{
			name: "unknown status fails closed for advisory phase",
			results: []ExecutionInput{{
				Phase:  "experience",
				Status: "future_verdict",
				Policy: BestEffortProviderPolicy(),
			}},
			want: SuiteVerdictFail,
		},
		{
			name: "unknown status fails closed beside a pass",
			results: []ExecutionInput{
				{Phase: "structure", Status: StatusPassed, Policy: RequiredProviderPolicy()},
				{Phase: "experience", Status: "future_verdict", Policy: RequiredProviderPolicy()},
			},
			want: SuiteVerdictFail,
		},
		{
			name: "real defect dominates not evaluated",
			results: []ExecutionInput{
				{Phase: "experience", Status: StatusNotEvaluated, Policy: RequiredProviderPolicy()},
				{Phase: "unit", Status: StatusFailed, Policy: RequiredProviderPolicy()},
			},
			want: SuiteVerdictFail,
		},
		{
			name: "not evaluated dominates partial unavailable provider",
			results: []ExecutionInput{
				{Phase: "experience", Status: StatusNotEvaluated, Policy: RequiredProviderPolicy()},
				{Phase: "docs", Status: StatusProviderUnavailable, Policy: withUnavailable(RequiredProviderPolicy(), UnavailablePartial)},
			},
			want: SuiteVerdictNotEvaluated,
		},
		{
			name: "not evaluated dominates partial in reverse order",
			results: []ExecutionInput{
				{Phase: "docs", Status: StatusProviderUnavailable, Policy: withUnavailable(RequiredProviderPolicy(), UnavailablePartial)},
				{Phase: "experience", Status: StatusNotEvaluated, Policy: RequiredProviderPolicy()},
			},
			want: SuiteVerdictNotEvaluated,
		},
		{
			name: "best effort unavailable provider passes",
			results: []ExecutionInput{{
				Phase:  "performance",
				Status: StatusProviderUnavailable,
				Policy: BestEffortProviderPolicy(),
			}},
			want: SuiteVerdictPass,
		},
		{
			name: "partial unavailable provider produces partial suite",
			results: []ExecutionInput{{
				Phase:  "docs",
				Status: StatusProviderUnavailable,
				Policy: withUnavailable(RequiredProviderPolicy(), UnavailablePartial),
			}},
			want: SuiteVerdictPartial,
		},
		{
			name: "non-applicable phase does not affect verdict",
			results: []ExecutionInput{{
				Phase:  "search",
				Status: StatusNotApplicable,
				Policy: RequiredProviderPolicy(),
			}},
			want: SuiteVerdictPass,
		},
		{
			name: "advisory failed result does not fail suite",
			results: []ExecutionInput{{
				Phase:  "measures",
				Status: StatusFailed,
				Policy: AdvisoryProviderPolicy(),
			}},
			want: SuiteVerdictPass,
		},
		{
			name: "high confidence gating result fails once provider marks failed",
			results: []ExecutionInput{{
				Phase:  "architecture",
				Status: StatusFailed,
				Policy: HighConfidenceProviderPolicy(),
			}},
			want: SuiteVerdictFail,
		},
		{
			name: "legacy required skip remains partial",
			results: []ExecutionInput{{
				Phase:  "unit",
				Status: StatusSkipped,
				Policy: FromLegacyCatalog(false, false),
			}},
			want: SuiteVerdictPartial,
		},
		{
			name: "legacy optional skip remains pass",
			results: []ExecutionInput{{
				Phase:  "performance",
				Status: StatusSkipped,
				Policy: FromLegacyCatalog(true, false),
			}},
			want: SuiteVerdictPass,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := SuiteVerdictForExecution(tc.results); got != tc.want {
				t.Fatalf("SuiteVerdictForExecution = %q, want %q", got, tc.want)
			}
		})
	}
}

func withUnavailable(policy Policy, unavailable UnavailablePolicy) Policy {
	policy.Unavailable = unavailable
	return policy
}

func hasCode(errors []ValidationError, code string) bool {
	for _, err := range errors {
		if err.Code == code {
			return true
		}
	}
	return false
}
