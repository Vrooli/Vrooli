//go:build lpbs_qualification

package journeytest

import (
	"strings"
	"testing"

	shared "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1/shared"
	"landing-page-business-suite-api/internal/commerce"
)

// The same owner can switch between two businesses. A subscription belongs
// to the paying business even when the login and billing email are identical.
func TestSuiteAccountSwitch(t *testing.T) {
	suitePrices(t, func(t *testing.T, name string, cents int64, interval shared.BillingInterval) {
		c, plan, _ := subscriptionCheckout(t, name, cents, 0, interval)
		const email = "actor@example.invalid"
		if _, err := c.s.db.Exec(`INSERT INTO business_accounts(id,display_name,billing_email) VALUES('second','Second','actor@example.invalid');
 INSERT INTO business_account_members(business_account_id,user_id,role) VALUES('second','actor','owner')`); err != nil {
			t.Fatal(err)
		}
		service := commerce.NewService(c.s.db, c.plans, commerce.Runtime{})
		for _, account := range []string{"account", "second", "account"} {
			got, err := service.GetEntitlementsForBusinessAccountContext(t.Context(), email, account)
			if err != nil {
				t.Fatal(err)
			}
			active := 0
			for _, app := range got.AppEntitlements {
				if app.Status == "active" {
					active++
				}
			}
			if account == "second" {
				if active != 0 || got.PriceID == plan.StripePriceId || got.Status == "active" {
					t.Fatalf("unpaid account inherited plan %q or %d active grants", got.PlanTier, active)
				}
			} else if got.Status != "active" || got.PlanTier != strings.ToLower(name) || got.PriceID != plan.StripePriceId || active < 2 {
				t.Fatalf("paid account lost access: %s, %d grants", got.Status, active)
			}
			if c.lots(t) != 0 {
				t.Fatal("switching accounts created spendable credit")
			}
			t.Logf("%s: %d active app grants", account, active)
		}
	})
}
