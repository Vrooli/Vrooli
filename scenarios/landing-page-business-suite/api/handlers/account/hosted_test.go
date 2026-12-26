package account

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	shared "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1/shared"
	"landing-page-business-suite-api/internal/commerce"
)

type hostedCommerce struct {
	CommerceSource
	reads   []string
	balance *shared.CreditsBalance
}

func (c *hostedCommerce) GetSubscriptionForBusinessAccountContext(_ context.Context, email, id string) (*shared.SubscriptionStatus, error) {
	c.reads = append(c.reads, email+"/"+id)
	plan, price := "pro", "private-price"
	return &shared.SubscriptionStatus{UserIdentity: email, PlanTier: &plan, StripePriceId: &price, State: shared.SubscriptionState_SUBSCRIPTION_STATE_ACTIVE}, nil
}
func (c *hostedCommerce) GetCreditsForBusinessAccountContext(_ context.Context, email, id string) (*commerce.CreditsEnvelope, error) {
	c.reads = append(c.reads, email+"/"+id)
	return &commerce.CreditsEnvelope{Balance: c.balance, DisplayCreditsMultiplier: 0.001, DisplayCreditsLabel: "credits"}, nil
}

type hostedSupporterCommerce struct {
	*hostedCommerce
	supporter bool
	err       error
}

func (c *hostedSupporterCommerce) HasCompletedSupporterContribution(context.Context, string) (bool, error) {
	return c.supporter, c.err
}

func TestHostedSummaryProjectsSupporterReceiptOnly(t *testing.T) {
	ctx := context.Background()
	const email = "owner@example.test"
	base := &hostedCommerce{balance: &shared.CreditsBalance{CustomerEmail: email}}
	summary, err := HostedSummary(ctx, &hostedSupporterCommerce{hostedCommerce: base, supporter: true}, email, "business")
	if err != nil || !summary.Supporter {
		t.Fatalf("supporter receipt = %+v, %v; want true", summary, err)
	}
	summary, err = HostedSummary(ctx, &hostedSupporterCommerce{hostedCommerce: base}, email, "business")
	if err != nil || summary.Supporter {
		t.Fatalf("missing supporter receipt = %+v, %v; want false", summary, err)
	}
	if _, err := HostedSummary(ctx, &hostedSupporterCommerce{hostedCommerce: base, err: errors.New("unavailable")}, email, "business"); err == nil {
		t.Fatal("supporter receipt lookup error was accepted")
	}
}

func TestHostedSummary(t *testing.T) {
	ctx := context.Background()
	const email = "owner@example.test"
	c := &hostedCommerce{balance: &shared.CreditsBalance{CustomerEmail: email, BalanceCredits: 9007199254740993}}
	if _, err := HostedSummary(ctx, c, email, ""); err == nil {
		t.Fatal("accepted missing membership")
	}
	summary, err := HostedSummary(ctx, c, email, "business")
	if err != nil {
		t.Fatal(err)
	}
	if len(c.reads) != 2 || c.reads[0] != email+"/business" || c.reads[1] != c.reads[0] {
		t.Fatal("inconsistent membership")
	}
	raw, err := json.Marshal(summary)
	if err != nil || strings.Contains(string(raw), email) || strings.Contains(string(raw), "private-price") || !strings.Contains(string(raw), `"9007199254740993"`) || summary.PlanTier != "pro" || summary.SubscriptionState != "SUBSCRIPTION_STATE_ACTIVE" || summary.DisplayCreditsMultiplier != 0.001 || summary.DisplayCreditsLabel != "credits" {
		t.Fatal("incorrect or excessive projection")
	}
	c.balance = &shared.CreditsBalance{}
	if result, err := HostedSummary(ctx, c, email, "business"); err != nil || result.BalanceCredits != 0 {
		t.Fatal("zero is valid")
	}
	c.balance = nil
	if result, err := HostedSummary(ctx, c, email, "business"); err == nil || result != nil {
		t.Fatal("missing credits shown as zero")
	}
}
