package main

import (
	"testing"
	"time"

	"github.com/vrooli/cli-core/cliutil"
	"github.com/vrooli/vrooli/packages/monetization-go/pricing"
	lpbsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1"
	shared "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1/shared"
	"web-console/handlers/modelselection"
)

// The bundle mirrors LPBS production units: one million raw credits per
// dollar, shown as one thousand display credits.
var testBundle = &shared.Bundle{CreditsPerUsd: 1_000_000, DisplayCreditsMultiplier: 0.001, DisplayCreditsLabel: "credits"}

type factsOption func(*continuationFacts)

func limitedFacts(opts ...factsOption) continuationFacts {
	now := time.Now()
	f := continuationFacts{
		Now:             now,
		Harness:         harnessFact{ID: "opencode", Name: "OpenCode"},
		Limit:           cliutil.CodingLimit{Harness: "opencode", Kind: "provider_limit", ObservedAt: now},
		ExhaustedSource: "opencode-go",
		Credits:         creditFacts{State: fundingNotOffered, Models: map[string][]codingModel{}},
	}
	for _, opt := range opts {
		opt(&f)
	}
	return f
}

func withSource(kind modelselection.RouteKind, source, model string, served ...string) factsOption {
	return func(f *continuationFacts) {
		f.Sources = append(f.Sources, sourceFact{Choice: modelselection.Choice{Source: source, SourceLabel: source, Model: model, RouteKind: kind}, LocalModels: served})
	}
}

func withCredits(state string, balanceCredits int64) factsOption {
	return func(f *continuationFacts) {
		f.Credits = creditFacts{
			State: state, Account: &businessAccountView{ID: "acct", DisplayName: "Personal"},
			Balance: creditBalance{Known: true, Credits: balanceCredits, Display: float64(balanceCredits) / 1000},
			Bundle:  testBundle,
			TopUps:  []pricing.TopUpOption{{PriceID: "custom", Currency: "USD", Cents: 2500, Variable: &pricing.AmountRange{MinCents: 500, MaxCents: 50000, StepCents: 100, DefaultCents: 2500}}},
			Models:  map[string][]codingModel{"opencode": {{ID: "vrooli/coder", Name: "Vrooli Coder"}}},
		}
	}
}

func routeIDs(offer continuationOffer) []string {
	ids := make([]string, 0, len(offer.Routes))
	for _, r := range offer.Routes {
		ids = append(ids, r.ID)
	}
	return ids
}

func TestContinuationPlanRanksRoutesByOwnerEvidence(t *testing.T) {
	cases := []struct {
		name    string
		facts   continuationFacts
		primary string
		routes  []string
	}{
		{
			name:    "no plan-limit evidence offers nothing",
			facts:   continuationFacts{Now: time.Now(), Harness: harnessFact{ID: "codex", Name: "Codex"}},
			primary: "", routes: []string{},
		},
		{
			name:    "a served local model leads over funded credits",
			facts:   limitedFacts(withSource(modelselection.RouteKindLocal, "ollama", "gemma4:12b", "gemma4:12b"), withCredits(fundingReady, 9_000_000)),
			primary: "local:ollama", routes: []string{"local:ollama", "credits:opencode", "wait"},
		},
		{
			name:    "a local runtime that does not serve the model is not offered",
			facts:   limitedFacts(withSource(modelselection.RouteKindLocal, "ollama", "gemma4:12b", "llama3"), withCredits(fundingReady, 9_000_000)),
			primary: "credits:opencode", routes: []string{"credits:opencode", "wait"},
		},
		{
			name:    "unverified own-key routes are offered but never lead",
			facts:   limitedFacts(withSource(modelselection.RouteKindOwnKey, "openrouter", "x/model")),
			primary: "wait", routes: []string{"own_key:openrouter", "wait"},
		},
		{
			name:    "the exhausted source is never offered back",
			facts:   limitedFacts(withSource(modelselection.RouteKindHosted, "opencode-go", "go/model")),
			primary: "wait", routes: []string{"wait"},
		},
		{
			name:    "a low balance still leads because one payment resolves the limit",
			facts:   limitedFacts(withCredits(fundingReady, 10_000)),
			primary: "credits:opencode", routes: []string{"credits:opencode", "wait"},
		},
		{
			name: "saved consent stays one tap when LPBS cannot be read",
			facts: limitedFacts(func(f *continuationFacts) {
				f.Credits.State = fundingUnavailable
				f.Consent = &cliutil.CodingBackupConsent{Harness: "opencode", Account: "acct", Model: "vrooli/coder", MaxCredits: 5_000_000, ExpiresAt: time.Now().Add(time.Hour)}
			}),
			primary: "credits:opencode", routes: []string{"credits:opencode", "wait"},
		},
		{
			name: "a credit session only offers the switch back",
			facts: limitedFacts(withCredits(fundingReady, 9_000_000), func(f *continuationFacts) {
				f.OnCredits = true
			}),
			primary: routeSubscription, routes: []string{routeSubscription},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			offer := planContinuation(tc.facts, continuationRules)
			if offer.Primary != tc.primary {
				t.Fatalf("primary = %q, want %q (routes %v)", offer.Primary, tc.primary, routeIDs(offer))
			}
			got := routeIDs(offer)
			if len(got) != len(tc.routes) {
				t.Fatalf("routes = %v, want %v", got, tc.routes)
			}
			for i := range got {
				if got[i] != tc.routes[i] {
					t.Fatalf("routes = %v, want %v", got, tc.routes)
				}
			}
		})
	}
}

func TestContinuationCreditTermsUseTheBundleRate(t *testing.T) {
	terms := creditTermsFor(limitedFacts(withCredits(fundingReady, 1_500_000)).Credits, continuationRules)
	if terms.State != fundingLow {
		t.Fatalf("$1.50 balance under a $%d threshold should be low, got %q", continuationRules.SufficientBalanceCents/100, terms.State)
	}
	if len(terms.Caps) != len(continuationRules.CapCents) {
		t.Fatalf("caps = %+v", terms.Caps)
	}
	for i, cents := range continuationRules.CapCents {
		if terms.Caps[i].Credits != cents*10_000 || terms.Caps[i].Display != float64(cents)*10 {
			t.Fatalf("cap %d cents converted to %+v", cents, terms.Caps[i])
		}
	}
	if terms.DefaultCap != continuationRules.DefaultCapCents*10_000 {
		t.Fatalf("default cap = %d", terms.DefaultCap)
	}

	unfundable := limitedFacts(withCredits(fundingReady, 1)).Credits
	unfundable.TopUps = nil
	if got := creditTermsFor(unfundable, continuationRules).State; got != fundingUnavailable {
		t.Fatalf("a low balance with nothing to buy must not lead, got %q", got)
	}
	noCatalog := limitedFacts(withCredits(fundingReady, 9_000_000)).Credits
	noCatalog.Bundle = nil
	if got := creditTermsFor(noCatalog, continuationRules).State; got != fundingUnavailable {
		t.Fatalf("without the LPBS bundle credits cannot be priced, got %q", got)
	}
}

func TestContinuationReportsFundingOnceCreditsLand(t *testing.T) {
	funding := &continuationFunding{RouteID: "credits:opencode", BalanceBefore: 10_000, Cents: 2500, Currency: "USD"}
	awaiting := planContinuation(limitedFacts(withCredits(fundingReady, 10_000), func(f *continuationFacts) { f.Funding = funding }), continuationRules)
	if awaiting.Funding == nil || awaiting.Funding.State != "awaiting" {
		t.Fatalf("funding = %+v", awaiting.Funding)
	}
	credited := planContinuation(limitedFacts(withCredits(fundingReady, 25_010_000), func(f *continuationFacts) { f.Funding = funding }), continuationRules)
	if credited.Funding == nil || credited.Funding.State != "credited" {
		t.Fatalf("funding = %+v", credited.Funding)
	}
	held := planContinuation(limitedFacts(withCredits(fundingReady, 10_000), func(f *continuationFacts) {
		f.Funding = funding
		f.Credits.Balance.OnHold = 25_000_000
	}), continuationRules)
	if held.Funding == nil || held.Funding.State != "held" {
		t.Fatalf("a top-up on safety hold must not look pending forever: %+v", held.Funding)
	}
	route, ok := credited.route(credited.Funding.RouteID)
	if !ok || route.Funding != fundingReady {
		t.Fatalf("credited route must be ready to continue: %+v", route)
	}
}

func TestFundingSelectionAcceptsOnlyCatalogChoices(t *testing.T) {
	terms := creditTermsFor(limitedFacts(withCredits(fundingLow, 0)).Credits, continuationRules)
	terms.TopUps = append(terms.TopUps, pricing.TopUpOption{PriceID: "pack-10", Currency: "USD", Cents: 1000})
	terms.Plans = []creditPlan{{PriceID: "plus", Cents: 1000, Currency: "USD", Period: "month"}}

	cases := []struct {
		price    string
		amount   int64
		want     fundingChoice
		rejected bool
		gone     bool
	}{
		{price: "custom", amount: 4000, want: fundingChoice{Kind: lpbsv1.SessionKind_SESSION_KIND_CREDITS_TOPUP, Cents: 4000, Currency: "USD", Variable: true}},
		{price: "custom", amount: 4050, rejected: true},
		{price: "custom", amount: 100, rejected: true},
		{price: "pack-10", want: fundingChoice{Kind: lpbsv1.SessionKind_SESSION_KIND_CREDITS_TOPUP, Cents: 1000, Currency: "USD"}},
		{price: "pack-10", amount: 999, rejected: true},
		{price: "plus", want: fundingChoice{Kind: lpbsv1.SessionKind_SESSION_KIND_SUBSCRIPTION, Cents: 1000, Currency: "USD"}},
		{price: "unknown", rejected: true, gone: true},
	}
	for _, tc := range cases {
		got, err := fundingSelection(terms, tc.price, tc.amount)
		if tc.rejected {
			if err == nil || (err == errOfferGone) != tc.gone {
				t.Fatalf("%s/%d: err = %v", tc.price, tc.amount, err)
			}
			continue
		}
		if err != nil || got != tc.want {
			t.Fatalf("%s/%d: got %+v, %v; want %+v", tc.price, tc.amount, got, err, tc.want)
		}
	}
}

func TestContinuationPolicyRejectsIncompleteRankings(t *testing.T) {
	broken := continuationRules
	broken.KindRank = []string{routeCredits, routeWait}
	if broken.validate() == nil {
		t.Fatal("a ranking that omits route kinds must be rejected")
	}
	broken = continuationRules
	broken.DefaultCapCents = 123
	if broken.validate() == nil {
		t.Fatal("a default cap outside the offered caps must be rejected")
	}
}

func TestExhaustedSourceFollowsTheLaunchCommand(t *testing.T) {
	choices := []modelselection.Choice{
		{Source: "opencode-go", LaunchModel: "opencode-go/kimi", IsDefault: true},
		{Source: "openrouter", LaunchModel: "openrouter/qwen"},
	}
	if got := exhaustedSource(choices, "opencode --model openrouter/qwen"); got != "openrouter" {
		t.Fatalf("got %q", got)
	}
	if got := exhaustedSource(choices, "opencode --model=openrouter/qwen"); got != "openrouter" {
		t.Fatalf("got %q", got)
	}
	if got := exhaustedSource(choices, "opencode"); got != "opencode-go" {
		t.Fatalf("default source expected, got %q", got)
	}
}

func TestContinuationProviderCreditShortfall(t *testing.T) {
	f := limitedFacts(withSource(modelselection.RouteKindOwnKey, "openrouter", "blocked"), withSource(modelselection.RouteKindHosted, "opencode-go", "other"))
	f.CreditProvider = "openrouter"
	f.ExhaustedSource = ""
	offer := planContinuation(f, continuationRules)
	if offer.State != "limited" || offer.Limit.Kind != "provider_credit_shortfall" || offer.Limit.Provider != "openrouter" || offer.Limit.BillingURL != "https://openrouter.ai/settings/credits" || offer.Credits != nil || offer.Funding != nil {
		t.Fatalf("unexpected provider offer %+v", offer)
	}
	if len(offer.Routes) != 2 || offer.Routes[0].Source != "opencode-go" || offer.Routes[1].Kind != routeWait {
		t.Fatalf("routes %+v", offer.Routes)
	}
	if limitView(f.Limit, "openrouter.example").BillingURL != "" || limitView(f.Limit, "").Kind != "provider_limit" {
		t.Fatal("unknown or ordinary limit exposed provider billing")
	}
}
