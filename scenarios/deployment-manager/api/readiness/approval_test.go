package readiness

import (
	"testing"
	"time"
)

func TestEvidenceFreshnessIsSharedByVerdictAndApproval(t *testing.T) {
	criterion := validTestItem("artifact", Required, SafetyBlocker, "signed bytes match")
	criterion.Freshness = FreshnessPolicy{Basis: "max_age", MaxAgeSeconds: 60}
	policy := Checklist{Version: ChecklistVersion, Items: []Item{criterion}}
	review := Review{Identity: prepareIdentity()}
	item := passedEvidence(criterion.ID)
	signal := Signal{ItemID: criterion.ID, Status: item.Status, Source: item.Producer, Reference: item.Reference, ObservedAt: item.ObservedAt}
	expiry := item.ObservedAt.Add(time.Minute)
	for _, tc := range []struct {
		now   time.Time
		ready bool
	}{{expiry, true}, {expiry.Add(time.Nanosecond), false}} {
		verdict, err := Aggregate(review.Identity.Scenario, review.Identity.CandidateCommit, policy, []Signal{signal}, tc.now)
		if err != nil || verdict.Approved != tc.ready {
			t.Fatalf("verdict at %v: %+v, %v", tc.now, verdict, err)
		}
		err = ValidateCurrentEvidence(policy, review, []EvidenceItem{item}, nil, nil, tc.now)
		if (err == nil) != tc.ready {
			t.Fatalf("approval at %v: %v", tc.now, err)
		}
	}
}

func TestApprovalRequiresDistinctCurrentPolicyEvidence(t *testing.T) {
	policy := Checklist{Version: ChecklistVersion, Items: []Item{
		validTestItem("first", Required, SafetyBlocker, "first passes"),
		validTestItem("second", Required, SafetyBlocker, "second passes"),
	}}
	review := Review{Identity: prepareIdentity()}
	first, second := passedEvidence("first"), passedEvidence("second")
	checks := approvalChecks(nil, nil, time.Now())
	if err := checks.Validate(policy, review, []EvidenceItem{second, first}); err != nil {
		t.Fatalf("complete evidence failed: %v", err)
	}
	for name, other := range map[string]EvidenceItem{"duplicate": first, "foreign": passedEvidence("third")} {
		if err := checks.Validate(policy, review, []EvidenceItem{first, other}); err == nil {
			t.Errorf("%s evidence passed", name)
		}
	}
	review.Identity.PolicyVersion--
	if err := checks.Validate(policy, review, []EvidenceItem{first, second}); err == nil {
		t.Fatal("obsolete policy passed")
	}
}

func TestScopeConflictsCannotOverrideSignedOrOwnerFacts(t *testing.T) {
	for _, facts := range []map[string]string{
		{"paid_release": "true", "commercial_release": "false"},
		{"subscription_release": "true", "paid_release": "false"},
		{"storefront_release": "true", "customer_facing": "false"},
		{"paid_release": "maybe"},
		{"persistent_storage": "false"},
	} {
		if _, err := mergeScope(facts, map[string]string{"persistent_storage": "true"}); err == nil {
			t.Errorf("accepted conflicting facts %v", facts)
		}
	}
	claims := map[string]string{"existing_cloud_update": "false", "customer_facing": "true"}
	facts, err := mergeScope(claims, nil)
	if err != nil || facts["existing_cloud_update"] != "" || facts["customer_facing"] != "true" || claims["existing_cloud_update"] != "false" {
		t.Fatalf("owner scope or request changed: facts=%v request=%v error=%v", facts, claims, err)
	}
}

func TestExistingCloudPreviewRejectsLegacyFirstReleaseExemptions(t *testing.T) {
	policy := DefaultChecklist()
	items := policy.ByID()
	policy.Items = []Item{items["compatibility-proven"], items["migration-upgrade-proven"], items["existing-cloud-update-preview"]}
	id := prepareIdentity()
	id.CandidateID, id.DestinationRevisionID, id.AuthorizationEpoch = "candidate", "existing-cloud", 1
	review := Review{Identity: id, ComparisonMode: ComparisonFirstRelease}
	evidence := []EvidenceItem{passedEvidence("compatibility-proven"), passedEvidence("migration-upgrade-proven"), passedEvidence("existing-cloud-update-preview")}
	for i := range evidence[:2] {
		evidence[i].Status, evidence[i].Applicability = SignalNotApplicable, "not_applicable"
		evidence[i].ApplicabilityReason = "no deployed predecessor exists"
	}
	checks := approvalChecks(nil, nil, time.Now())
	for _, mode := range []ComparisonMode{ComparisonFirstRelease, ComparisonUnavailable, ComparisonComparable} {
		review.ComparisonMode = mode
		if err := checks.Validate(policy, review, evidence); err == nil {
			t.Errorf("approved an update without a predecessor in mode %s", mode)
		}
	}
}
