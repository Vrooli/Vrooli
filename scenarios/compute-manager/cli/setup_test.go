package main

import (
	"context"
	"testing"

	"connectrpc.com/connect"
	accountsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/accounts"
	accountsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/accounts/accounts_v1connect"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/shared"
)

// revealed remembers every owner setup call it was asked, so the test can prove
// one run did all of them.
type revealed struct {
	accountsconnect.UnimplementedAccountsServiceHandler
	existing *sharedv1.Money
	limit    *accountsv1.SetLimitRequest
	connect  *accountsv1.ConnectRequest
	agent    *accountsv1.SetAgentAllowanceRequest
	// accounts is what ListAccounts answers, when a test wants its own list.
	accounts []*accountsv1.Account
}

// dollars is a whole-dollar USD amount, matching how a person types it.
func dollars(units int64) *sharedv1.Money {
	return &sharedv1.Money{Currency: "USD", Micros: units * 1_000_000}
}

// GetLimit answers as limit show does: an already chosen monthly amount when
// set, and the suggested amount when none is chosen yet.
func (r *revealed) GetLimit(context.Context, *connect.Request[accountsv1.GetLimitRequest]) (*connect.Response[accountsv1.GetLimitResponse], error) {
	return connect.NewResponse(&accountsv1.GetLimitResponse{Limit: &accountsv1.SpendingLimit{Monthly: r.existing, Suggested: dollars(50), SuggestedWeekly: dollars(10)}}), nil
}

func (r *revealed) SetLimit(_ context.Context, req *connect.Request[accountsv1.SetLimitRequest]) (*connect.Response[accountsv1.SetLimitResponse], error) {
	r.limit = req.Msg
	return connect.NewResponse(&accountsv1.SetLimitResponse{Limit: &accountsv1.SpendingLimit{Monthly: req.Msg.GetMonthly()}}), nil
}

func (r *revealed) Connect(_ context.Context, req *connect.Request[accountsv1.ConnectRequest]) (*connect.Response[accountsv1.ConnectResponse], error) {
	r.connect = req.Msg
	return connect.NewResponse(&accountsv1.ConnectResponse{
		Account:      &accountsv1.Account{ProviderId: req.Msg.GetProviderId(), Permission: req.Msg.GetPermission()},
		KeyPromptUrl: "https://onboarding.example/keys",
	}), nil
}

func (r *revealed) SetAgentAllowance(_ context.Context, req *connect.Request[accountsv1.SetAgentAllowanceRequest]) (*connect.Response[accountsv1.SetAgentAllowanceResponse], error) {
	r.agent = req.Msg
	return connect.NewResponse(&accountsv1.SetAgentAllowanceResponse{Allowance: &accountsv1.AgentAllowance{
		AgentId: req.Msg.GetAgentId(), Enabled: req.Msg.GetEnabled(), Weekly: req.Msg.GetWeekly(), AskAbove: req.Msg.GetAskAbove(),
	}}), nil
}

// ListAccounts answers as the app does: every provider the catalogue lists,
// with the ones that have no adapter marked so. A bare setup reads this to
// choose a provider, so nothing here names one.
func (r *revealed) ListAccounts(context.Context, *connect.Request[accountsv1.ListAccountsRequest]) (*connect.Response[accountsv1.ListAccountsResponse], error) {
	if r.accounts != nil {
		return connect.NewResponse(&accountsv1.ListAccountsResponse{Accounts: r.accounts}), nil
	}
	return connect.NewResponse(&accountsv1.ListAccountsResponse{Accounts: []*accountsv1.Account{
		{ProviderId: "digitalocean", ProviderName: "DigitalOcean", Implemented: true, Recommended: true},
		{ProviderId: "hetzner", ProviderName: "Hetzner", Implemented: true},
		{ProviderId: "aws", ProviderName: "Amazon Web Services", Unproven: "Declared for groundwork."},
	}}), nil
}

// A bare setup never connects a provider that has no adapter yet, even when the
// catalogue recommends it.
func TestSetupNeverPicksAProviderWithoutAnAdapter(t *testing.T) {
	server := &revealed{accounts: []*accountsv1.Account{
		{ProviderId: "aws", ProviderName: "Amazon Web Services", Recommended: true},
		{ProviderId: "hetzner", ProviderName: "Hetzner", Implemented: true},
	}}
	c := serve(accountsconnect.NewAccountsServiceHandler(server))(t)
	c.says([]string{"setup"}, "hetzner is connected, allowed to look, rent and end.")
	if server.connect == nil || server.connect.GetProviderId() != "hetzner" {
		t.Fatalf("connect asked %v", server.connect)
	}
}

// TestSetupDoesTheWholeOwnerSetupInOneRun proves one command sets the limit,
// connects the provider for renting and allows the agent, and ends with the
// exact command the agent can run.
func TestSetupDoesTheWholeOwnerSetupInOneRun(t *testing.T) {
	server := &revealed{}
	c := serve(accountsconnect.NewAccountsServiceHandler(server))(t)
	out := c.says([]string{"setup", "--provider", "hetzner", "--limit", "20", "--agent", "agent-7", "--weekly", "10", "--ask-above", "5"},
		"The monthly limit is 20.00 USD.", "hetzner is connected, allowed to look, rent and end.",
		"agent-7 may spend 10.00 USD a week and asks above 5.00 USD.",
		"https://onboarding.example/keys", "compute-manager rental offers")
	if server.limit == nil || server.limit.GetMonthly().GetMicros() != 20_000_000 || server.limit.GetMonthly().GetCurrency() != "USD" {
		t.Fatalf("limit asked %v", server.limit)
	}
	if server.connect == nil || server.connect.GetProviderId() != "hetzner" || server.connect.GetPermission() != accountsv1.Permission_PERMISSION_RENT {
		t.Fatalf("connect asked %v", server.connect)
	}
	if server.agent == nil || server.agent.GetAgentId() != "agent-7" || !server.agent.GetEnabled() ||
		server.agent.GetWeekly().GetMicros() != 10_000_000 || server.agent.GetAskAbove().GetMicros() != 5_000_000 {
		t.Fatalf("allowance asked %v", server.agent)
	}
	if out == "" {
		t.Fatal("no output")
	}
}

// TestSetupDefaultsToTheSuggestedLimitAndDigitalOcean proves a bare setup can be
// pasted: it takes the monthly amount `limit show` suggests and connects
// digitalocean, asking nothing else.
func TestSetupDefaultsToTheSuggestedLimitAndDigitalOcean(t *testing.T) {
	server := &revealed{}
	c := serve(accountsconnect.NewAccountsServiceHandler(server))(t)
	c.says([]string{"setup"}, "The monthly limit is 50.00 USD.", "digitalocean is connected, allowed to look, rent and end.")
	if server.limit == nil || server.limit.GetMonthly().GetMicros() != 50_000_000 {
		t.Fatalf("limit asked %v", server.limit)
	}
	if server.connect == nil || server.connect.GetProviderId() != "digitalocean" || server.connect.GetPermission() != accountsv1.Permission_PERMISSION_RENT {
		t.Fatalf("connect asked %v", server.connect)
	}
	if server.agent != nil {
		t.Fatalf("no allowance was asked for, got %v", server.agent)
	}
}

// TestSetupKeepsAnExistingMonthlyLimit proves a bare setup or an agent-only
// setup never overwrites a monthly limit the person already chose. The old
// setup replaced it with the suggested amount every time it ran.
func TestSetupKeepsAnExistingMonthlyLimit(t *testing.T) {
	server := &revealed{existing: dollars(20)}
	c := serve(accountsconnect.NewAccountsServiceHandler(server))(t)
	c.says([]string{"setup", "--agent", "agent-7", "--weekly", "10", "--ask-above", "5"},
		"The monthly limit is 20.00 USD.", "digitalocean is connected, allowed to look, rent and end.",
		"agent-7 may spend 10.00 USD a week and asks above 5.00 USD.")
	if server.limit != nil {
		t.Fatalf("setup overwrote the existing limit: %v", server.limit)
	}
	if server.connect == nil || server.connect.GetProviderId() != "digitalocean" {
		t.Fatalf("connect asked %v", server.connect)
	}
	if server.agent == nil || server.agent.GetWeekly().GetMicros() != 10_000_000 || server.agent.GetAskAbove().GetMicros() != 5_000_000 {
		t.Fatalf("allowance asked %v", server.agent)
	}
}

// TestSetupKeepsAnExistingMonthlyLimitOnABareRun pins the exact incident: an
// owner set 20, then a later bare `setup` (no --limit, no --agent) replaced it
// with the suggested 50. A bare re-apply over an existing limit must be a
// no-op: no SetLimit call, and the report names the amount the owner kept.
func TestSetupKeepsAnExistingMonthlyLimitOnABareRun(t *testing.T) {
	server := &revealed{existing: dollars(20)}
	c := serve(accountsconnect.NewAccountsServiceHandler(server))(t)
	c.says([]string{"setup"},
		"The monthly limit is 20.00 USD.", "digitalocean is connected, allowed to look, rent and end.")
	if server.limit != nil {
		t.Fatalf("a bare setup overwrote the existing limit: %v", server.limit)
	}
	if server.connect == nil || server.connect.GetProviderId() != "digitalocean" {
		t.Fatalf("connect asked %v", server.connect)
	}
	if server.agent != nil {
		t.Fatalf("no allowance was asked for, got %v", server.agent)
	}
}

// TestSetupReplacesAnExistingLimitWhenGiven proves an explicit --limit still
// changes an existing limit.
func TestSetupReplacesAnExistingLimitWhenGiven(t *testing.T) {
	server := &revealed{existing: dollars(20)}
	c := serve(accountsconnect.NewAccountsServiceHandler(server))(t)
	c.says([]string{"setup", "--limit", "30"}, "The monthly limit is 30.00 USD.")
	if server.limit == nil || server.limit.GetMonthly().GetMicros() != 30_000_000 {
		t.Fatalf("limit asked %v", server.limit)
	}
}

// TestSetupAllowsAnAgentWithTheSuggestedWeekly proves `setup --agent <id>` is
// enough: the weekly amount and the amount a person is asked above come from
// what the app suggests, so an owner never has to invent a number.
func TestSetupAllowsAnAgentWithTheSuggestedWeekly(t *testing.T) {
	server := &revealed{}
	c := serve(accountsconnect.NewAccountsServiceHandler(server))(t)
	c.says([]string{"setup", "--agent", "agent-7"},
		"agent-7 may spend 10.00 USD a week and asks above 10.00 USD.")
	if server.agent == nil || server.agent.GetAgentId() != "agent-7" || !server.agent.GetEnabled() {
		t.Fatalf("allowance asked %v", server.agent)
	}
	if server.agent.GetWeekly().GetMicros() != 10_000_000 || server.agent.GetAskAbove().GetMicros() != 10_000_000 {
		t.Fatalf("allowance asked %v", server.agent)
	}
}
