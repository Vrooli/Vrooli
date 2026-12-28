package accounts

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
	rentalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental"
)

type handlers struct {
	client accountsconnect.AccountsServiceClient
}

func Register(core *cliapp.ScenarioApp, manifest []byte) (cliapp.SubcommandGroup, error) {
	httpClient, baseURL := proof.NewConnectHTTPClient(core)
	h := &handlers{client: accountsconnect.NewAccountsServiceClient(httpClient, baseURL)}
	return cliapp.LoadFromManifestPrimitives(manifest, "accounts", map[string]cliapp.PrimitiveHandler{
		"AccountsService.ListAccounts":     cliapp.ProtoList(h.list, listReport),
		"AccountsService.Connect":          cliapp.ProtoMutation(h.connect, connectReport),
		"AccountsService.CheckAccount":     cliapp.ProtoOperational(h.check, checkReport),
		"AccountsService.ReviewDisconnect": cliapp.ProtoOperational(h.review, reviewReport),
		"AccountsService.Disconnect":       cliapp.ProtoMutation(h.disconnect, disconnectReport),
	})
}

// send makes one call and unwraps the answer.
func send[Q, A any](call func(context.Context, *connect.Request[Q]) (*connect.Response[A], error), request *Q) (*A, error) {
	response, err := call(context.Background(), connect.NewRequest(request))
	if err != nil {
		return nil, err
	}
	return response.Msg, nil
}

func (h *handlers) list(cliapp.OperationContext) (*accountsv1.ListAccountsResponse, error) {
	return send(h.client.ListAccounts, &accountsv1.ListAccountsRequest{})
}

func (h *handlers) connect(ctx cliapp.OperationContext) (*accountsv1.ConnectResponse, error) {
	permission := accountsv1.Permission_PERMISSION_LOOK
	switch ctx.Flag("allow") {
	case "", "look":
	case "rent":
		permission = accountsv1.Permission_PERMISSION_RENT
	default:
		return nil, errors.New("--allow is look or rent")
	}
	return send(h.client.Connect, &accountsv1.ConnectRequest{ProviderId: ctx.Positional("provider"), Permission: permission})
}

func (h *handlers) check(ctx cliapp.OperationContext) (*accountsv1.CheckAccountResponse, error) {
	return send(h.client.CheckAccount, &accountsv1.CheckAccountRequest{ProviderId: ctx.Positional("provider")})
}

func (h *handlers) review(ctx cliapp.OperationContext) (*accountsv1.ReviewDisconnectResponse, error) {
	return send(h.client.ReviewDisconnect, &accountsv1.ReviewDisconnectRequest{ProviderId: ctx.Positional("provider")})
}

func (h *handlers) disconnect(ctx cliapp.OperationContext) (*accountsv1.DisconnectResponse, error) {
	provider := ctx.Positional("provider")
	if ctx.Flag("confirm") != provider {
		return nil, fmt.Errorf("repeat the provider with --confirm %s. See first what keeps charging: accounts review-disconnect %s", provider, provider)
	}
	return send(h.client.Disconnect, &accountsv1.DisconnectRequest{ProviderId: provider})
}

func permission(p accountsv1.Permission) string {
	switch p {
	case accountsv1.Permission_PERMISSION_LOOK:
		return "only look"
	case accountsv1.Permission_PERMISSION_RENT:
		return "look, rent and end"
	}
	return "not connected"
}

func line(a *accountsv1.Account) string {
	parts := []string{a.GetProviderId(), permission(a.GetPermission())}
	if a.GetPermission() >= accountsv1.Permission_PERMISSION_LOOK {
		state := a.GetKeyState()
		if state == "" {
			state = "not tried"
		}
		parts = append(parts, "key "+state, fmt.Sprintf("%d computer(s)", a.GetComputers()))
		if a.GetMonthSoFar() != nil {
			parts = append(parts, amount.Text(a.GetMonthSoFar())+" this month")
		}
	}
	for _, note := range []string{a.GetProblem(), a.GetUnproven()} {
		if note != "" {
			parts = append(parts, note)
		}
	}
	return strings.Join(parts, " · ")
}

func listReport(_ cliapp.OperationContext, response *accountsv1.ListAccountsResponse) cliapp.ListReport {
	var results []string
	for _, a := range response.GetAccounts() {
		results = append(results, line(a))
	}
	return cliapp.ListReport{Summary: []string{fmt.Sprintf("%d provider(s).", len(results))}, ResultsHeading: "Accounts", Results: results}
}

func connectReport(_ cliapp.OperationContext, response *accountsv1.ConnectResponse) cliapp.MutationReport {
	out := []string{line(response.GetAccount())}
	for _, step := range response.GetAccount().GetSteps() {
		if step.GetState() != "done" {
			out = append(out, strings.TrimSpace(step.GetTitle()+". "+step.GetInstructions()+" "+step.GetUrl()))
		}
	}
	return cliapp.MutationReport{Result: append(out, "Keys are entered in Compute Manager at "+response.GetKeyPromptUrl()+". Never type one here.")}
}

func checkReport(_ cliapp.OperationContext, response *accountsv1.CheckAccountResponse) cliapp.OperationalReport {
	out := []string{line(response.GetAccount())}
	for _, f := range response.GetFound() {
		text := fmt.Sprintf("%s · %s · %s a month", f.GetName(), f.GetSummary(), amount.Text(f.GetMonthly()))
		if f.GetAlreadyListed() {
			text += " · already listed"
		}
		out = append(out, text)
	}
	return cliapp.OperationalReport{Status: out}
}

func reviewReport(_ cliapp.OperationContext, response *accountsv1.ReviewDisconnectResponse) cliapp.OperationalReport {
	if response.GetBlockedReason() != "" {
		return cliapp.OperationalReport{Status: []string{response.GetBlockedReason()}}
	}
	if len(response.GetConsequences()) == 0 {
		return cliapp.OperationalReport{Status: []string{"Nothing there keeps charging."}}
	}
	var charging, hidden []string
	for _, c := range response.GetConsequences() {
		if c.GetKind() == "keeps_charging" {
			charging = append(charging, fmt.Sprintf("%s · %s a month", c.GetSubject(), amount.Text(c.GetMonthly())))
		} else {
			hidden = append(hidden, alsoHidden(c))
		}
	}
	var out []string
	if len(charging) > 0 {
		out = append([]string{"These go on charging, out of sight here:"}, charging...)
	}
	return cliapp.OperationalReport{Status: append(out, hidden...)}
}

// alsoHidden says what else goes out of sight with a provider.
func alsoHidden(c *rentalv1.Consequence) string {
	switch c.GetKind() {
	case "task_unseen":
		return fmt.Sprintf("Out of sight too: the task %s on %s", c.GetSubject(), c.GetDestination())
	case "rounds_stop":
		return fmt.Sprintf("Gets no more rented computers there: %s", c.GetSubject())
	case "watcher_lost":
		return "One of them keeps watch over your rentals. Pick another watcher."
	case "tasks_unknown":
		return "Not everything that runs there is known."
	}
	return strings.TrimSpace(strings.ReplaceAll(c.GetKind(), "_", " ") + " " + c.GetSubject())
}

func disconnectReport(_ cliapp.OperationContext, response *accountsv1.DisconnectResponse) cliapp.MutationReport {
	return cliapp.MutationReport{Result: []string{line(response.GetAccount()), "Past costs stay. Connecting again brings everything back."}}
}
