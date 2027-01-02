package authority

import (
	"testing"
	"time"
)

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

func TestApprovalWindow(t *testing.T) {
	end := time.Now().UTC()
	required := true
	d := CommissioningAuthority{SchemaVersion: 1, AgentApprovals: map[string]AgentApproval{"research.launch": {Required: &required, OptionalUntil: &end}}}
	if !d.AllowsBaseline("research.launch", end.Add(-time.Second)) || d.AllowsBaseline("research.launch", end) || d.AllowsBaseline("research.control", end.Add(-time.Second)) {
		t.Fatal("invalid window or operation")
	}
}

func TestDeskWindowIsBounded(t *testing.T) {
	end := time.Date(2027, 1, 4, 18, 2, 0, 0, time.UTC)
	d := defaultCommissioningAuthority()
	for _, op := range []string{"research.launch", "research.control"} {
		if until, ok := d.DeskWindow(op, end.Add(-time.Second)); !ok || !until.Equal(end) {
			t.Fatalf("missing window for %s", op)
		}
		if _, ok := d.DeskWindow(op, end); ok || d.AllowsBaseline(op, end) {
			t.Fatalf("%s survived expiry", op)
		}
		rule := d.AgentApprovals[op]
		rule.OptionalUntil = nil
		d.AgentApprovals[op] = rule
		if _, ok := d.DeskWindow(op, end); ok {
			t.Fatal("unbounded")
		}
	}
	if _, ok := d.DeskWindow("research.closeout", end.Add(-time.Hour)); ok {
		t.Fatal("closeout")
	}
}
