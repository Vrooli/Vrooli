package authority

import "testing"

// The shipped policy must keep commissioning as a whole off and name a review
// date, so a mistaken edit that turns it on or drops the review is caught.
func TestShippedPolicyKeepsWholeCommissioningOffWithAReviewDate(t *testing.T) {
	if WholeCommissioningEnabled() {
		t.Fatal("the shipped policy must keep whole commissioning off")
	}
	if WholeCommissioningReviewAfter() == "" {
		t.Fatal("the shipped policy must name a review date")
	}
	if WholeCommissioningReason() == "" {
		t.Fatal("the shipped policy must give the operator's reason")
	}
}

func TestWholeCommissioningFollowsThePolicyDocument(t *testing.T) {
	restore := defaultCommissioningAuthority
	defer func() { defaultCommissioningAuthority = restore }()

	defaultCommissioningAuthority = func() CommissioningAuthority {
		var doc CommissioningAuthority
		doc.ReviewAfter = "2027-08-01"
		doc.WholeCommissioning.Enabled = true
		doc.WholeCommissioning.Reason = "operator delegated it"
		return doc
	}
	if !WholeCommissioningEnabled() || WholeCommissioningReviewAfter() != "2027-08-01" || WholeCommissioningReason() != "operator delegated it" {
		t.Fatalf("policy not honoured: enabled=%v after=%q reason=%q",
			WholeCommissioningEnabled(), WholeCommissioningReviewAfter(), WholeCommissioningReason())
	}
}
