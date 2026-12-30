package commerce

import (
	"path/filepath"
	"testing"

	shared "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1/shared"
)

// The every-app suite bundle is the natural first real dollar because it needs
// no account at all: a stranger can pay for a suite plan on Stripe's hosted page
// without signing in, and Stripe collects the email during checkout. That only
// holds while suite subscription plans grant zero included credits. The moment a
// suite plan starts granting included credits, the account-less guard
// (ErrIncludedCreditsRequireAccount) begins refusing it and a sign-in wall
// silently reappears — the exact regression the first-dollar path cannot afford.
//
// App-specific plans are exempt: they may grant included credits (which is why
// Aquila Plus requires an account). This test pins the shipped catalog so the
// account-less bundle promise is a checked invariant, not a coincidence.
func TestBundleSuitePlansRemainAccountlessCheckoutable(t *testing.T) {
	store := NewPlanStoreWithOptions(PlanStoreOptions{
		PlansPath:  filepath.Join("..", "..", "..", ".vrooli", "plans.json"),
		BundleKey:  "business_suite",
		DisplayEnv: "test",
	})
	if err := store.LoadAll(); err != nil {
		t.Fatalf("load catalog: %v", err)
	}
	checked := 0
	for _, plan := range store.GetPlans() {
		if plan.GetKind() != shared.PlanKind_PLAN_KIND_SUBSCRIPTION {
			continue
		}
		if singleOfferApp(plan) != "" {
			continue // app-specific; may grant included credits and require an account
		}
		checked++
		if credits := plan.GetMonthlyIncludedCredits(); credits != 0 {
			t.Errorf("suite plan %q grants %d included credits; its account-less checkout would now be refused with ErrIncludedCreditsRequireAccount", plan.GetPlanName(), credits)
		}
	}
	if checked == 0 {
		t.Fatal("catalog has no suite subscription plans to check")
	}
}
