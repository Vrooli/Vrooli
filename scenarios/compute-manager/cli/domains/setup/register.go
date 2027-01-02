// Package setup does the whole owner setup for renting in one command: it signs
// in once, chooses the monthly limit when none is chosen (keeps an existing one
// unless --limit is given), connects a provider with rent permission and, when
// given, allows one agent a weekly spend. Because it is one process with one
// proof client, the Vrooli password is asked for exactly once.
package setup

import (
	"compute-manager/cli/domains/proof"

	"context"
	"errors"
	"fmt"
	"strings"

	"compute-manager/cli/internal/amount"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	accountsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/accounts"
	accountsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/accounts/accounts_v1connect"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/shared"
)

// nextCommand is the exact command an agent can run once setup is done. It is a
// read, so the agent may look before it is allowed to rent.
const nextCommand = "compute-manager rental offers"

type handlers struct {
	client accountsconnect.AccountsServiceClient
}

func Register(core *cliapp.ScenarioApp, manifest []byte) (cliapp.SubcommandGroup, error) {
	httpClient, baseURL := proof.NewConnectHTTPClient(core)
	h := &handlers{client: accountsconnect.NewAccountsServiceClient(httpClient, baseURL)}
	return cliapp.LoadFromManifestPrimitives(manifest, "setup", map[string]cliapp.PrimitiveHandler{
		"setup": cliapp.Action(h.setup, setupReport),
	})
}

// send makes one call and unwraps the answer. Every call goes through the same
// proof client the handlers hold, so the in-process token is reused.
func send[Q, A any](call func(context.Context, *connect.Request[Q]) (*connect.Response[A], error), request *Q) (*A, error) {
	response, err := call(context.Background(), connect.NewRequest(request))
	if err != nil {
		return nil, err
	}
	return response.Msg, nil
}

// outcome is what the report renders, kept as plain text so --json is clean.
type outcome struct {
	Monthly    string `json:"monthly_limit"`
	Provider   string `json:"provider"`
	Permission string `json:"provider_permission"`
	KeyPrompt  string `json:"key_prompt_url,omitempty"`
	Agent      string `json:"agent,omitempty"`
	Weekly     string `json:"agent_weekly,omitempty"`
	AskAbove   string `json:"agent_ask_above,omitempty"`
	Next       string `json:"next_command"`
}

func (h *handlers) setup(ctx cliapp.OperationContext) (outcome, error) {
	currency := currency(ctx)
	agent := strings.TrimSpace(ctx.Flag("agent"))

	// Read and check every input before any effect, so a bad --agent does not
	// leave the limit set and the provider connected halfway.
	weekly, askAbove, err := h.allowance(ctx, currency, agent)
	if err != nil {
		return outcome{}, err
	}
	provider, err := h.provider(ctx)
	if err != nil {
		return outcome{}, err
	}
	monthly, choose, err := h.monthly(ctx, currency)
	if err != nil {
		return outcome{}, err
	}
	var chosen *sharedv1.Money
	if choose {
		set, err := send(h.client.SetLimit, &accountsv1.SetLimitRequest{Monthly: monthly})
		if err != nil {
			return outcome{}, cliapp.WrapAPIError("set the monthly limit", err, nil)
		}
		chosen = set.GetLimit().GetMonthly()
	} else {
		chosen = monthly
	}

	connected, err := send(h.client.Connect, &accountsv1.ConnectRequest{
		ProviderId: provider,
		Permission: accountsv1.Permission_PERMISSION_RENT,
	})
	if err != nil {
		return outcome{}, cliapp.WrapAPIError("connect "+provider, err, nil)
	}

	out := outcome{
		Monthly:    amount.Text(chosen),
		Provider:   provider,
		Permission: "look, rent and end",
		KeyPrompt:  connected.GetKeyPromptUrl(),
		Next:       nextCommand,
	}
	if agent == "" {
		return out, nil
	}

	allowed, err := send(h.client.SetAgentAllowance, &accountsv1.SetAgentAllowanceRequest{
		AgentId: agent, Enabled: true, Weekly: weekly, AskAbove: askAbove,
	})
	if err != nil {
		return outcome{}, cliapp.WrapAPIError("allow the agent to spend", err, nil)
	}
	out.Agent = agent
	out.Weekly = amount.Text(allowed.GetAllowance().GetWeekly())
	out.AskAbove = amount.Text(allowed.GetAllowance().GetAskAbove())
	return out, nil
}

// provider is the one to connect: the flag when given, and otherwise the one
// the catalogue recommends. Nothing here names a provider.
func (h *handlers) provider(ctx cliapp.OperationContext) (string, error) {
	if given := strings.TrimSpace(ctx.Flag("provider")); given != "" {
		return given, nil
	}
	list, err := send(h.client.ListAccounts, &accountsv1.ListAccountsRequest{})
	if err != nil {
		return "", cliapp.WrapAPIError("read the providers", err, nil)
	}
	for _, a := range list.GetAccounts() {
		if a.GetRecommended() && a.GetImplemented() {
			return a.GetProviderId(), nil
		}
	}
	for _, a := range list.GetAccounts() {
		if a.GetImplemented() {
			return a.GetProviderId(), nil
		}
	}
	return "", errors.New("no provider can be connected here yet; give one with --provider")
}

// monthly uses the given amount, keeps an existing chosen limit when none was
// given, and only falls back to the amount `limit show` suggests when no limit
// has been chosen yet. It reports whether the caller must set the limit.
func (h *handlers) monthly(ctx cliapp.OperationContext, currency string) (*sharedv1.Money, bool, error) {
	if raw := strings.TrimSpace(ctx.Flag("limit")); raw != "" {
		parsed, err := amount.Parse(raw, currency)
		if err != nil {
			return nil, false, err
		}
		return parsed, true, nil
	}
	current, err := send(h.client.GetLimit, &accountsv1.GetLimitRequest{})
	if err != nil {
		return nil, false, cliapp.WrapAPIError("read the monthly limit", err, nil)
	}
	if existing := current.GetLimit().GetMonthly(); existing != nil {
		return existing, false, nil
	}
	suggested := current.GetLimit().GetSuggested()
	if suggested == nil || suggested.GetMicros() <= 0 {
		return nil, false, errors.New("no monthly limit is suggested here; give one, such as --limit 20")
	}
	return suggested, true, nil
}

// allowance reads the weekly amount and the amount above which a person is
// asked. Both go with --agent. Left out, they come from what the app suggests,
// so a bare `setup --agent <id>` is enough. When no agent was given there is
// nothing to check and both are nil.
func (h *handlers) allowance(ctx cliapp.OperationContext, currency, agent string) (*sharedv1.Money, *sharedv1.Money, error) {
	if agent == "" {
		return nil, nil, nil
	}
	week, err := h.amount(ctx, currency, "weekly")
	if err != nil {
		return nil, nil, err
	}
	if week == nil {
		suggested, err := send(h.client.GetLimit, &accountsv1.GetLimitRequest{})
		if err != nil {
			return nil, nil, cliapp.WrapAPIError("read the suggested weekly amount", err, nil)
		}
		week = suggested.GetLimit().GetSuggestedWeekly()
		if week == nil || week.GetMicros() <= 0 {
			return nil, nil, errors.New("this app suggests no weekly amount; give one, such as --weekly 10")
		}
	}
	above, err := h.amount(ctx, currency, "ask-above")
	if err != nil {
		return nil, nil, err
	}
	if above == nil {
		// Asking above a week's whole allowance means a person is asked before
		// anything bigger than one week is rented.
		above = week
	}
	return week, above, nil
}

// amount reads one money flag, or nil when it was left out.
func (h *handlers) amount(ctx cliapp.OperationContext, currency, name string) (*sharedv1.Money, error) {
	raw := strings.TrimSpace(ctx.Flag(name))
	if raw == "" {
		return nil, nil
	}
	return amount.Parse(raw, currency)
}

func currency(ctx cliapp.OperationContext) string {
	if c := strings.TrimSpace(ctx.Flag("currency")); c != "" {
		return c
	}
	return "USD"
}

func setupReport(_ cliapp.OperationContext, out outcome) cliapp.MutationReport {
	result := []string{
		"The monthly limit is " + out.Monthly + ".",
		out.Provider + " is connected, allowed to " + out.Permission + ".",
	}
	if out.Agent != "" {
		result = append(result, fmt.Sprintf("%s may spend %s a week and asks above %s.", out.Agent, out.Weekly, out.AskAbove))
	}
	var changes []string
	if out.KeyPrompt != "" {
		changes = append(changes, "Enter the provider's key in Compute Manager at "+out.KeyPrompt+". Never type one here.")
	}
	return cliapp.MutationReport{
		Result:      result,
		Changes:     changes,
		NextCommand: []string{out.Next},
	}
}
