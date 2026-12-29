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
}

// dollars is a whole-dollar USD amount, matching how a person types it.
func dollars(units int64) *sharedv1.Money {
	return &sharedv1.Money{Currency: "USD", Micros: units * 1_000_000}
}

// GetLimit answers as limit show does: an already chosen monthly amount when
// set, and the suggested amount when none is chosen yet.
func (r *revealed) GetLimit(context.Context, *connect.Request[accountsv1.GetLimitRequest]) (*connect.Response[accountsv1.GetLimitResponse], error) {
	return connect.NewResponse(&accountsv1.GetLimitResponse{Limit: &accountsv1.SpendingLimit{Monthly: r.existing, Suggested: dollars(50)}}), nil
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

// TestSetupRefusesAnAgentWithoutAmountsBeforeAnyEffect proves a bad --agent does
// not leave the limit set and the provider connected halfway.
func TestSetupRefusesAnAgentWithoutAmountsBeforeAnyEffect(t *testing.T) {
	server := &revealed{}
	c := serve(accountsconnect.NewAccountsServiceHandler(server))(t)
	c.refuses("setup", "--agent", "agent-7")
	if server.limit != nil || server.connect != nil || server.agent != nil {
		t.Fatalf("acted before refusing: %v %v %v", server.limit, server.connect, server.agent)
	}
}
