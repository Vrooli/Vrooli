// Package limit holds the monthly limit and what agents may spend.
package limit

import (
	"compute-manager/cli/domains/proof"

	"context"
	"errors"
	"fmt"

	"compute-manager/cli/internal/amount"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	accountsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/accounts"
	accountsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/accounts/accounts_v1connect"
)

type handlers struct {
	client accountsconnect.AccountsServiceClient
}

func Register(core *cliapp.ScenarioApp, manifest []byte) (cliapp.SubcommandGroup, error) {
	httpClient, baseURL := proof.NewConnectHTTPClient(core)
	h := &handlers{client: accountsconnect.NewAccountsServiceClient(httpClient, baseURL)}
	return cliapp.LoadFromManifestPrimitives(manifest, "limit", map[string]cliapp.PrimitiveHandler{
		"AccountsService.GetLimit":            cliapp.ProtoOperational(h.show, showReport),
		"AccountsService.SetLimit":            cliapp.ProtoMutation(h.set, setReport),
		"AccountsService.ListAgentAllowances": cliapp.ProtoList(h.agents, agentsReport),
		"AccountsService.SetAgentAllowance":   cliapp.ProtoMutation(h.setAgent, setAgentReport),
	})
}

func (h *handlers) show(cliapp.OperationContext) (*accountsv1.GetLimitResponse, error) {
	response, err := h.client.GetLimit(context.Background(), connect.NewRequest(&accountsv1.GetLimitRequest{}))
	if err != nil {
		return nil, err
	}
	return response.Msg, nil
}

func (h *handlers) set(ctx cliapp.OperationContext) (*accountsv1.SetLimitResponse, error) {
	monthly, err := amount.Parse(ctx.Positional("amount"), currency(ctx))
	if err != nil {
		return nil, err
	}
	response, err := h.client.SetLimit(context.Background(), connect.NewRequest(&accountsv1.SetLimitRequest{Monthly: monthly}))
	if err != nil {
		return nil, err
	}
	return response.Msg, nil
}

func (h *handlers) agents(cliapp.OperationContext) (*accountsv1.ListAgentAllowancesResponse, error) {
	response, err := h.client.ListAgentAllowances(context.Background(), connect.NewRequest(&accountsv1.ListAgentAllowancesRequest{}))
	if err != nil {
		return nil, err
	}
	return response.Msg, nil
}

func (h *handlers) setAgent(ctx cliapp.OperationContext) (*accountsv1.SetAgentAllowanceResponse, error) {
	request := &accountsv1.SetAgentAllowanceRequest{AgentId: ctx.Positional("agent")}
	switch ctx.Flag("spending") {
	case "on":
		request.Enabled = true
	case "off":
	default:
		return nil, errors.New("--spending is on or off")
	}
	var err error
	if request.Weekly, err = amount.Parse(ctx.Flag("weekly"), currency(ctx)); err != nil {
		return nil, err
	}
	if request.AskAbove, err = amount.Parse(ctx.Flag("ask-above"), currency(ctx)); err != nil {
		return nil, err
	}
	response, err := h.client.SetAgentAllowance(context.Background(), connect.NewRequest(request))
	if err != nil {
		return nil, err
	}
	return response.Msg, nil
}

func currency(ctx cliapp.OperationContext) string {
	if c := ctx.Flag("currency"); c != "" {
		return c
	}
	return "USD"
}

func describe(l *accountsv1.SpendingLimit) []string {
	if l.GetMonthly() == nil {
		return []string{"No monthly limit is chosen, so nothing can be rented. Suggested: " + amount.Text(l.GetSuggested()) + "."}
	}
	if l.GetDue() == nil {
		return []string{amount.Text(l.GetMonthly()) + " a month.", "What is due is not known now, because an exchange rate is missing. Nothing new can be rented until it is."}
	}
	out := []string{fmt.Sprintf("%s of %s a month is spent or promised, until %s.", amount.Text(l.GetDue()), amount.Text(l.GetMonthly()), l.GetMonthEndsAt().AsTime().Local().Format("2 January 2006"))}
	if l.GetOverBy() != nil {
		out = append(out, "Over by "+amount.Text(l.GetOverBy())+". Nothing is switched off, and nothing new can be rented.")
	}
	return out
}

func showReport(_ cliapp.OperationContext, response *accountsv1.GetLimitResponse) cliapp.OperationalReport {
	return cliapp.OperationalReport{Status: describe(response.GetLimit())}
}

func setReport(_ cliapp.OperationContext, response *accountsv1.SetLimitResponse) cliapp.MutationReport {
	return cliapp.MutationReport{Result: describe(response.GetLimit())}
}

func allowance(a *accountsv1.AgentAllowance) string {
	name := a.GetName()
	if name == "" {
		name = a.GetAgentId()
	}
	if !a.GetEnabled() {
		return name + " · may not spend"
	}
	return fmt.Sprintf("%s · %s of %s this week · asks above %s", name, amount.Text(a.GetSpentThisWeek()), amount.Text(a.GetWeekly()), amount.Text(a.GetAskAbove()))
}

func agentsReport(_ cliapp.OperationContext, response *accountsv1.ListAgentAllowancesResponse) cliapp.ListReport {
	if reason := response.GetUnavailableReason(); reason != "" {
		return cliapp.ListReport{Summary: []string{reason}}
	}
	var results []string
	for _, a := range response.GetAllowances() {
		results = append(results, allowance(a))
	}
	return cliapp.ListReport{Summary: []string{fmt.Sprintf("%d agent(s).", len(results))}, ResultsHeading: "Agents", Results: results}
}

func setAgentReport(_ cliapp.OperationContext, response *accountsv1.SetAgentAllowanceResponse) cliapp.MutationReport {
	return cliapp.MutationReport{Result: []string{allowance(response.GetAllowance())}}
}
