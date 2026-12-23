// Responsibility: compose the plan-limit continuation offer from its owners and run the route the owner chooses.
//
// When a user's own coding-agent plan is exhausted, Web Console answers one
// question: how can this work keep going with the least friction? Every fact
// comes from its owner — the harness catalog and model policy (which routes a
// harness can reach), the local runtime (whether a local model answers), LPBS
// (sign-in, account, balance, eligible credit models, prices) and the session
// owner (exhaustion evidence, restart). gatherContinuationFacts reads them;
// planContinuation is a pure ranking over those facts so the policy is testable
// and the browser renders a typed offer instead of composing one.
package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os/exec"
	"slices"
	"strings"
	"time"

	"github.com/vrooli/cli-core/agentcatalog/harness"
	"github.com/vrooli/cli-core/cliutil"
	credentialclient "github.com/vrooli/vrooli/packages/credentialclient-go"
	"github.com/vrooli/vrooli/packages/monetization-go/pricing"
	shared "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1/shared"
	"web-console/handlers/modelselection"
	"web-console/internal/sessionstore"
)

//go:embed coding_continuation_policy.json
var continuationPolicyData []byte

type continuationPolicy struct {
	KindRank               []string `json:"kind_rank"`
	ConsentHours           int      `json:"consent_hours"`
	CapCents               []int64  `json:"cap_cents"`
	DefaultCapCents        int64    `json:"default_cap_cents"`
	SufficientBalanceCents int64    `json:"sufficient_balance_cents"`
	AutomaticDefault       bool     `json:"automatic_default"`
	FundingTTLMinutes      int      `json:"funding_ttl_minutes"`
	ProbeTimeoutMS         int      `json:"probe_timeout_ms"`
}

var continuationRules = mustContinuationPolicy(continuationPolicyData)

func mustContinuationPolicy(data []byte) continuationPolicy {
	var policy continuationPolicy
	if err := json.Unmarshal(data, &policy); err != nil {
		panic("coding continuation policy: " + err.Error())
	}
	if err := policy.validate(); err != nil {
		panic("coding continuation policy: " + err.Error())
	}
	return policy
}

func (p continuationPolicy) validate() error {
	if !slices.Contains(p.KindRank, routeWait) || len(p.KindRank) != len(continuationKinds) {
		return errors.New("kind_rank must order every route kind and include wait")
	}
	for _, kind := range continuationKinds {
		if !slices.Contains(p.KindRank, kind) {
			return fmt.Errorf("kind_rank is missing %q", kind)
		}
	}
	if p.ConsentHours <= 0 || p.ConsentHours > 24 {
		return errors.New("consent_hours must be between 1 and 24")
	}
	if len(p.CapCents) == 0 || !slices.Contains(p.CapCents, p.DefaultCapCents) || !slices.IsSorted(p.CapCents) || p.CapCents[0] <= 0 {
		return errors.New("cap_cents must be ascending positive values containing default_cap_cents")
	}
	if p.SufficientBalanceCents <= 0 || p.FundingTTLMinutes <= 0 || p.ProbeTimeoutMS <= 0 {
		return errors.New("balance threshold, funding TTL and probe timeout must be positive")
	}
	return nil
}

func (p continuationPolicy) rank(kind string) int { return slices.Index(p.KindRank, kind) }

// Route kinds. A route is one way to keep working; its kind decides who is
// charged and which owner vouches for it.
const (
	routeLocal        = "local"        // a local runtime the harness can reach; no charge
	routeCredits      = "credits"      // Vrooli credits through LPBS in this harness
	routeHandoff      = "handoff"      // Vrooli credits in another installed harness with a summary
	routeOwnKey       = "own_key"      // a metered provider key the user configured in the harness
	routeHosted       = "hosted"       // another provider subscription the harness can reach
	routeWait         = "wait"         // keep the session; nothing changes
	routeSubscription = "subscription" // return to the user's own plan after a backup
)

var continuationKinds = []string{routeLocal, routeCredits, routeHandoff, routeOwnKey, routeHosted, routeWait}

// Credit funding states, from LPBS facts only.
const (
	fundingReady       = "ready"
	fundingLow         = "low"
	fundingSignedOut   = "signed_out"
	fundingNoAccount   = "no_account"
	fundingUnavailable = "unavailable"
	fundingNotOffered  = "not_offered"
)

type continuationRoute struct {
	ID          string `json:"id"`
	Kind        string `json:"kind"`
	Harness     string `json:"harness"`
	HarnessName string `json:"harness_name"`
	Source      string `json:"source,omitempty"`
	SourceLabel string `json:"source_label,omitempty"`
	Model       string `json:"model,omitempty"`
	ModelLabel  string `json:"model_label,omitempty"`
	// Verified is true only when the route's owner confirmed it can run now.
	// An unverified route is offered on request and never leads.
	Verified bool `json:"verified"`
	// Funding applies to credit routes: ready, low, signed_out, no_account.
	Funding string `json:"funding,omitempty"`
	// Charges names who bills the next session: none, provider or credits.
	Charges string `json:"charges"`
}

type creditCap struct {
	Credits int64   `json:"credits"`
	Display float64 `json:"display"`
	Cents   int64   `json:"cents"`
}

type creditBalance struct {
	Known     bool    `json:"known"`
	Unlimited bool    `json:"unlimited,omitempty"`
	Credits   int64   `json:"credits"`
	Display   float64 `json:"display"`
	// OnHold is paid money LPBS is not letting requests spend yet.
	OnHold int64 `json:"on_hold,omitempty"`
}

type creditPlan struct {
	PriceID        string  `json:"price_id"`
	Name           string  `json:"name"`
	Cents          int64   `json:"cents"`
	Currency       string  `json:"currency"`
	Period         string  `json:"period"`
	MonthlyCredits float64 `json:"monthly_credits"`
}

type creditTerms struct {
	State            string                `json:"state"`
	Account          *businessAccountView  `json:"account,omitempty"`
	Balance          creditBalance         `json:"balance"`
	CreditLabel      string                `json:"credit_label"`
	Caps             []creditCap           `json:"caps"`
	DefaultCap       int64                 `json:"default_cap"`
	ConsentHours     int                   `json:"consent_hours"`
	AutomaticDefault bool                  `json:"automatic_default"`
	TopUps           []pricing.TopUpOption `json:"top_ups"`
	Plans            []creditPlan          `json:"plans"`
	Currency         string                `json:"currency,omitempty"`
}

type fundingView struct {
	RouteID  string `json:"route_id"`
	State    string `json:"state"` // awaiting | credited | held
	Cents    int64  `json:"cents"`
	Currency string `json:"currency"`
}

type continuationOffer struct {
	// State: clear (no confirmed limit), limited, on_credits, revocation_pending.
	State       string                       `json:"state"`
	Harness     string                       `json:"harness"`
	HarnessName string                       `json:"harness_name"`
	Limit       codingLimitView              `json:"limit"`
	Primary     string                       `json:"primary,omitempty"`
	Routes      []continuationRoute          `json:"routes"`
	Credits     *creditTerms                 `json:"credits,omitempty"`
	Consent     *cliutil.CodingBackupConsent `json:"consent,omitempty"`
	Funding     *fundingView                 `json:"funding,omitempty"`
}

func (o continuationOffer) route(id string) (continuationRoute, bool) {
	for _, route := range o.Routes {
		if route.ID == id {
			return route, true
		}
	}
	return continuationRoute{}, false
}

// --- Facts --------------------------------------------------------------------

type sourceFact struct {
	Choice modelselection.Choice
	// LocalModels is the probed model list for a local source; nil when not probed.
	LocalModels []string
}

type harnessFact struct {
	ID, Name string
}

type creditFacts struct {
	State   string
	Account *businessAccountView
	Balance creditBalance
	Bundle  *shared.Bundle
	TopUps  []pricing.TopUpOption
	Plans   []creditPlan
	// Models lists eligible credit models per harness from the LPBS door.
	Models map[string][]codingModel
}

type continuationFacts struct {
	Now               time.Time
	Harness           harnessFact
	Limit             cliutil.CodingLimit
	OnCredits         bool
	RevocationPending bool
	Consent           *cliutil.CodingBackupConsent
	CreditProvider    string
	ExhaustedSource   string
	Sources           []sourceFact
	Handoffs          []harnessFact
	Credits           creditFacts
	Funding           *continuationFunding
}

// --- Pure planning --------------------------------------------------------------

func planContinuation(f continuationFacts, policy continuationPolicy) continuationOffer {
	offer := continuationOffer{State: "clear", Harness: f.Harness.ID, HarnessName: f.Harness.Name, Limit: limitView(f.Limit, f.CreditProvider), Routes: []continuationRoute{}, Consent: f.Consent}
	switch {
	case f.RevocationPending:
		offer.State = "revocation_pending"
	case f.OnCredits:
		offer.State = "on_credits"
		offer.Routes = append(offer.Routes, continuationRoute{ID: routeSubscription, Kind: routeSubscription, Harness: f.Harness.ID, HarnessName: f.Harness.Name, Verified: true, Charges: "none"})
		offer.Primary = routeSubscription
		return offer
	case f.Limit.Exhausted(f.Now):
		offer.State = "limited"
	default:
		return offer
	}
	if offer.State == "revocation_pending" {
		return offer
	}
	terms := creditTermsFor(f.Credits, policy)
	if terms.State != fundingNotOffered {
		offer.Credits = &terms
	}
	offer.Routes = append(offer.Routes, sourceRoutes(f)...)
	offer.Routes = append(offer.Routes, creditRoutes(f, terms.State)...)
	offer.Routes = append(offer.Routes, continuationRoute{ID: routeWait, Kind: routeWait, Harness: f.Harness.ID, HarnessName: f.Harness.Name, Verified: true, Charges: "none"})
	slices.SortStableFunc(offer.Routes, func(a, b continuationRoute) int {
		if a.Verified != b.Verified && a.Kind != routeWait && b.Kind != routeWait {
			if a.Verified {
				return -1
			}
			return 1
		}
		return policy.rank(a.Kind) - policy.rank(b.Kind)
	})
	offer.Primary = routeWait
	for _, route := range offer.Routes {
		if route.Kind != routeWait && canLead(route) {
			offer.Primary = route.ID
			break
		}
	}
	if f.Funding != nil {
		state := "awaiting"
		switch b := f.Credits.Balance; {
		case b.Known && (b.Unlimited || b.Credits > f.Funding.BalanceBefore):
			state = "credited"
		case b.Known && b.OnHold > f.Funding.HoldBefore:
			// Paid, but LPBS holds new funds on young accounts; the door would
			// refuse them too, so say so instead of waiting indefinitely.
			state = "held"
		}
		offer.Funding = &fundingView{RouteID: f.Funding.RouteID, State: state, Cents: f.Funding.Cents, Currency: f.Funding.Currency}
	}
	return offer
}

// canLead: a verified route leads; a credit route may also lead while it needs
// funding or a sign-in, because that one step resolves the limit.
func canLead(route continuationRoute) bool {
	if route.Kind == routeCredits || route.Kind == routeHandoff {
		return route.Verified || route.Funding == fundingLow || route.Funding == fundingSignedOut
	}
	return route.Verified
}

func sourceRoutes(f continuationFacts) []continuationRoute {
	var routes []continuationRoute
	seen := map[string]bool{f.ExhaustedSource: true, f.CreditProvider: true}
	for _, source := range f.Sources {
		choice := source.Choice
		if seen[choice.Source] {
			continue
		}
		route := continuationRoute{Harness: f.Harness.ID, HarnessName: f.Harness.Name, Source: choice.Source, SourceLabel: choice.SourceLabel, Model: choice.Model, ModelLabel: choice.DisplayName}
		switch choice.RouteKind {
		case modelselection.RouteKindLocal:
			if !slices.Contains(source.LocalModels, choice.Model) {
				continue // a local route is offered only when its runtime serves the model
			}
			route.Kind, route.Verified, route.Charges = routeLocal, true, "none"
		case modelselection.RouteKindOwnKey:
			route.Kind, route.Charges = routeOwnKey, "provider"
		case modelselection.RouteKindHosted:
			route.Kind, route.Charges = routeHosted, "provider"
		default:
			continue
		}
		seen[choice.Source] = true
		route.ID = route.Kind + ":" + choice.Source
		routes = append(routes, route)
	}
	return routes
}

func creditRoutes(f continuationFacts, funding string) []continuationRoute {
	route := func(kind string, h harnessFact, model codingModel) continuationRoute {
		return continuationRoute{ID: kind + ":" + h.ID, Kind: kind, Harness: h.ID, HarnessName: h.Name, Source: "vrooli-credits", SourceLabel: "Vrooli credits", Model: model.ID, ModelLabel: firstNonEmpty(model.Name, model.ID), Verified: funding == fundingReady, Funding: funding, Charges: "credits"}
	}
	if f.Consent != nil && f.Consent.Valid(f.Now) {
		// Saved consent is the owner's earlier decision and its device key is
		// already issued; LPBS enforces the cap at launch, so a failed balance
		// read does not withdraw it.
		h := f.Harness
		kind := routeCredits
		if f.Consent.Harness != f.Harness.ID {
			h, kind = harnessFact{ID: f.Consent.Harness, Name: harnessDisplayName(f.Consent.Harness)}, routeHandoff
		}
		r := route(kind, h, codingModel{ID: f.Consent.Model, Name: modelLabel(f.Credits.Models[h.ID], f.Consent.Model)})
		r.Verified, r.Funding = true, fundingReady
		return []continuationRoute{r}
	}
	if funding == fundingNotOffered || funding == fundingUnavailable || funding == fundingNoAccount {
		return nil
	}
	if funding == fundingSignedOut {
		// Eligibility cannot be read before sign-in. Offer the step that reveals
		// it only for a harness that can carry a credit source at all.
		if cliutil.SupportsModelSource(f.Harness.ID) {
			return []continuationRoute{route(routeCredits, f.Harness, codingModel{})}
		}
		for _, h := range f.Handoffs {
			return []continuationRoute{route(routeHandoff, h, codingModel{})}
		}
		return nil
	}
	if models := f.Credits.Models[f.Harness.ID]; len(models) > 0 {
		return []continuationRoute{route(routeCredits, f.Harness, models[0])}
	}
	for _, h := range f.Handoffs {
		if models := f.Credits.Models[h.ID]; len(models) > 0 {
			return []continuationRoute{route(routeHandoff, h, models[0])}
		}
	}
	return nil
}

func creditTermsFor(c creditFacts, policy continuationPolicy) creditTerms {
	terms := creditTerms{State: c.State, Account: c.Account, Balance: c.Balance, ConsentHours: policy.ConsentHours, AutomaticDefault: policy.AutomaticDefault, TopUps: c.TopUps, Plans: c.Plans, Caps: []creditCap{}}
	if terms.TopUps == nil {
		terms.TopUps = []pricing.TopUpOption{}
	}
	if terms.Plans == nil {
		terms.Plans = []creditPlan{}
	}
	if c.Bundle == nil {
		if terms.State == fundingReady || terms.State == fundingLow {
			terms.State = fundingUnavailable
		}
		return terms
	}
	terms.CreditLabel = firstNonEmpty(strings.TrimSpace(c.Bundle.GetDisplayCreditsLabel()), "credits")
	for _, cents := range policy.CapCents {
		credits := creditsForCents(c.Bundle, cents)
		terms.Caps = append(terms.Caps, creditCap{Credits: credits, Display: displayCredits(c.Bundle, credits), Cents: cents})
	}
	terms.DefaultCap = creditsForCents(c.Bundle, policy.DefaultCapCents)
	if len(c.TopUps) > 0 {
		terms.Currency = c.TopUps[0].Currency
	}
	if terms.State == fundingReady && c.Balance.Known && !c.Balance.Unlimited && c.Balance.Credits < creditsForCents(c.Bundle, policy.SufficientBalanceCents) {
		terms.State = fundingLow
	}
	if terms.State == fundingLow && len(c.TopUps) == 0 && len(c.Plans) == 0 {
		terms.State = fundingUnavailable // no way to fund it from here
	}
	return terms
}

// creditsForCents converts money to LPBS credits with the bundle's own rate.
func creditsForCents(bundle *shared.Bundle, cents int64) int64 {
	if bundle == nil || bundle.GetCreditsPerUsd() <= 0 || cents <= 0 {
		return 0
	}
	return bundle.GetCreditsPerUsd() * cents / 100
}

func displayCredits(bundle *shared.Bundle, credits int64) float64 {
	multiplier := bundle.GetDisplayCreditsMultiplier()
	if multiplier <= 0 {
		multiplier = 1
	}
	return float64(credits) * multiplier
}

func modelLabel(models []codingModel, id string) string {
	for _, model := range models {
		if model.ID == id && model.Name != "" {
			return model.Name
		}
	}
	return id
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

func harnessDisplayName(id string) string {
	if descriptor, ok := harness.Active().Lookup(id); ok && descriptor.DisplayName != "" {
		return descriptor.DisplayName
	}
	return id
}

// --- Fact gathering --------------------------------------------------------------

// gatherContinuationFacts reads each owner once. A failing owner removes only
// the routes it vouches for; waiting is always available.
func (s *Server) gatherContinuationFacts(ctx context.Context, row sessionstore.Metadata) continuationFacts {
	id := string(row.AgentType)
	f := continuationFacts{Harness: harnessFact{ID: id, Name: harnessDisplayName(id)}}
	f.OnCredits = sessionOnCredits(row)
	f.Limit, f.CreditProvider = s.sessionCodingLimit(ctx, id, row.ID, f.OnCredits)
	f.Now = time.Now()
	if g := s.savedBackupGrant(ctx, id); g != nil {
		f.RevocationPending = g.RevocationPending
		if !g.RevocationPending {
			consent := g.Consent
			f.Consent = &consent
		}
	}
	if f.Consent == nil {
		f.Consent = s.handoffConsent(ctx, id)
	}
	if f.RevocationPending || f.OnCredits || !f.Limit.Exhausted(f.Now) {
		return f
	}
	choices := s.GetRoleModelChoices(ctx, id, "local", id)
	if f.CreditProvider == "" {
		f.ExhaustedSource = exhaustedSource(choices.Choices, row.LaunchCommand)
	}
	f.Sources = s.probeSources(ctx, choices.Choices)
	f.Handoffs = installedCreditHarnesses(id)
	harnesses := []string{id}
	for _, h := range f.Handoffs {
		harnesses = append(harnesses, h.ID)
	}
	accountHint := ""
	if f.Consent != nil {
		accountHint = f.Consent.Account
	}
	f.Credits = s.readCreditFacts(ctx, harnesses, accountHint)
	f.Funding = s.pendingFunding(codingBackupOwner(ctx), row.ID)
	return f
}

// sessionOnCredits reports whether a session was launched on a credit
// account. The stored business account is the durable record; the live paid
// environment covers a launch whose row has not been rewritten yet.
func sessionOnCredits(row sessionstore.Metadata) bool {
	return row.BusinessAccountID != "" || activePaidCodingSessions.Environment(row.ID) != nil
}

// handoffConsent finds saved consent for another harness that this session's
// limit can hand off to, so an approved handoff stays one tap.
func (s *Server) handoffConsent(ctx context.Context, from string) *cliutil.CodingBackupConsent {
	for _, h := range installedCreditHarnesses(from) {
		if g := s.backupGrant(ctx, h.ID); g != nil {
			consent := g.Consent
			return &consent
		}
	}
	return nil
}

// exhaustedSource is the source this session launched with: the one whose
// launch model appears in the stored command, else the policy default.
func exhaustedSource(choices []modelselection.Choice, command string) string {
	fields := strings.Fields(command)
	for _, choice := range choices {
		for _, field := range fields {
			if field == choice.LaunchModel || strings.HasSuffix(field, "="+choice.LaunchModel) {
				return choice.Source
			}
		}
	}
	for _, choice := range choices {
		if choice.IsDefault {
			return choice.Source
		}
	}
	if len(choices) > 0 {
		return choices[0].Source
	}
	return ""
}

// probeSources asks each declared local runtime which models it serves. Only
// loopback endpoints are probed; nothing leaves this machine.
func (s *Server) probeSources(ctx context.Context, choices []modelselection.Choice) []sourceFact {
	served := map[string][]string{}
	facts := make([]sourceFact, 0, len(choices))
	for _, choice := range choices {
		fact := sourceFact{Choice: choice}
		if choice.RouteKind == modelselection.RouteKindLocal {
			endpoint := choice.SourceEndpoint
			models, ok := served[endpoint]
			if !ok {
				models = probeLocalModels(ctx, endpoint, time.Duration(continuationRules.ProbeTimeoutMS)*time.Millisecond)
				served[endpoint] = models
			}
			fact.LocalModels = models
		}
		facts = append(facts, fact)
	}
	return facts
}

func probeLocalModels(ctx context.Context, endpoint string, timeout time.Duration) []string {
	base, err := url.Parse(strings.TrimRight(endpoint, "/"))
	if err != nil || base.Scheme != "http" && base.Scheme != "https" || base.User != nil {
		return nil
	}
	if !isLoopbackHost(base.Hostname()) {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, base.String()+"/v1/models", nil)
	if err != nil {
		return nil
	}
	response, err := (&http.Client{Timeout: timeout}).Do(request)
	if err != nil {
		return nil
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil
	}
	var listing struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(&listing) != nil {
		return nil
	}
	models := make([]string, 0, len(listing.Data))
	for _, model := range listing.Data {
		models = append(models, model.ID)
	}
	return models
}

// installedCreditHarnesses lists other harnesses that can carry a credit
// source and are installed here: the candidates for a handoff.
var installedCreditHarnesses = func(exclude string) []harnessFact {
	var out []harnessFact
	for _, descriptor := range harness.Active().All() {
		if descriptor.ID == exclude || !cliutil.SupportsModelSource(descriptor.ID) {
			continue
		}
		if _, err := exec.LookPath(descriptor.Binary); err != nil {
			continue
		}
		out = append(out, harnessFact{ID: descriptor.ID, Name: firstNonEmpty(descriptor.DisplayName, descriptor.ID)})
	}
	return out
}

// readCreditFacts asks LPBS, as the signed-in user, everything the credit
// routes need. One short-lived device key reads eligibility and is revoked.
func (s *Server) readCreditFacts(ctx context.Context, harnesses []string, accountHint string) creditFacts {
	facts := creditFacts{State: fundingNotOffered, Models: map[string][]codingModel{}}
	if s == nil || s.subscriptionResolver == nil || strings.TrimSpace(s.subscriptionResolver.LPBSBaseURL) == "" {
		return facts
	}
	if _, err := s.subscriptionResolver.Resolve(ctx); err != nil {
		if errors.Is(err, credentialclient.ErrCredentialAbsent) || errors.Is(err, credentialclient.ErrSubscriptionUnauthorized) {
			facts.State = fundingSignedOut
		} else {
			facts.State = fundingUnavailable
		}
		s.readCreditCatalog(ctx, &facts)
		return facts
	}
	s.readCreditCatalog(ctx, &facts)
	var listing struct {
		Accounts []businessAccountView `json:"accounts"`
	}
	if err := s.getLPBSJSON(ctx, "/api/v1/business-accounts", &listing); err != nil {
		facts.State = fundingUnavailable
		return facts
	}
	if len(listing.Accounts) == 0 {
		facts.State = fundingNoAccount
		return facts
	}
	account := listing.Accounts[0]
	for _, candidate := range listing.Accounts {
		if candidate.ID == accountHint {
			account = candidate
		}
	}
	facts.Account = &account
	facts.Balance = s.readCreditBalance(ctx, account.ID, facts.Bundle)
	if facts.Bundle == nil {
		facts.State = fundingUnavailable
		return facts
	}
	authority, device, err := s.codingAuthorityDevice(ctx, account.ID, creditsForCents(facts.Bundle, continuationRules.DefaultCapCents))
	if err != nil {
		if codingBackupAuthorityErrorCode(err) == "credits_required" {
			facts.State = fundingLow
		} else {
			facts.State = fundingUnavailable
		}
		return facts
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = authority.revoke(cleanup, device.Key, device.ID)
	}()
	facts.State = fundingReady
	for _, h := range harnesses {
		models, _, err := authority.models(ctx, device.Key, h)
		if err != nil {
			continue
		}
		for _, model := range models {
			if safeNativeModelArg.MatchString(model.ID) {
				facts.Models[h] = append(facts.Models[h], model)
			}
		}
	}
	return facts
}

func (s *Server) readCreditCatalog(ctx context.Context, facts *creditFacts) {
	overview, err := s.lpbsPricing(ctx)
	if err != nil {
		return
	}
	facts.Bundle = overview.GetBundle()
	facts.TopUps = pricing.TopUpOptions(overview)
	for _, option := range pricing.Options(subscriptionAppKey, overview) {
		if option.Scope == "app" && option.Period == "month" && option.MonthlyCredits > 0 && option.PriceID != "" {
			facts.Plans = append(facts.Plans, creditPlan{PriceID: option.PriceID, Name: option.Name, Cents: option.Cents, Currency: option.Currency, Period: option.Period, MonthlyCredits: option.MonthlyCredits})
		}
	}
}

// readCreditBalance reads the account's spendable AI credits from LPBS.
func (s *Server) readCreditBalance(ctx context.Context, account string, bundle *shared.Bundle) creditBalance {
	var usage businessAccountUsageView
	if err := s.getLPBSJSON(ctx, "/api/v1/usage/business-account-summary?business_account_id="+url.QueryEscape(account), &usage); err != nil || usage.BusinessAccountID != account {
		return creditBalance{}
	}
	// LPBS admits a request against the wallet's spendable funds, further
	// bounded by the tier's remaining allowance (-1: no tier cap).
	if usage.Wallet == nil {
		return creditBalance{}
	}
	spendable := usage.Wallet.Available
	if remaining, ok := usage.Remaining[creditMeterKey]; ok && remaining >= 0 && remaining < spendable {
		spendable = remaining
	}
	spendable = max(spendable, 0)
	return creditBalance{Known: true, Credits: spendable, Display: displayCredits(bundle, spendable), OnHold: max(usage.Wallet.OnHold, 0)}
}

const creditMeterKey = "ai_credits"

// --- Pending funding -------------------------------------------------------------

// continuationFunding remembers that the owner chose to fund a route for a
// session, so the offer can report when the credits arrive and the browser
// can finish the continuation the owner already asked for.
type continuationFunding struct {
	Owner, SessionID, RouteID string
	BalanceBefore             int64
	HoldBefore                int64
	Cents                     int64
	Currency                  string
	CreatedAt                 time.Time
}

func (s *Server) pendingFunding(owner, sessionID string) *continuationFunding {
	s.codingBackupMu.Lock()
	defer s.codingBackupMu.Unlock()
	pending := s.continuationFundings[owner+"/"+sessionID]
	if pending == nil {
		return nil
	}
	if time.Since(pending.CreatedAt) > time.Duration(continuationRules.FundingTTLMinutes)*time.Minute {
		delete(s.continuationFundings, owner+"/"+sessionID)
		return nil
	}
	copy := *pending
	return &copy
}

func (s *Server) rememberFunding(pending continuationFunding) {
	s.codingBackupMu.Lock()
	defer s.codingBackupMu.Unlock()
	if s.continuationFundings == nil {
		s.continuationFundings = map[string]*continuationFunding{}
	}
	s.continuationFundings[pending.Owner+"/"+pending.SessionID] = &pending
}

func (s *Server) forgetFunding(owner, sessionID string) {
	s.codingBackupMu.Lock()
	defer s.codingBackupMu.Unlock()
	delete(s.continuationFundings, owner+"/"+sessionID)
}
