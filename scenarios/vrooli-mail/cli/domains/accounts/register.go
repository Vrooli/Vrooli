package accounts

import (
	"context"
	"fmt"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	accountsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-mail/v1/accounts"
	accountsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-mail/v1/accounts/accounts_v1connect"
)

func Register(core *cliapp.ScenarioApp, manifest []byte) (cliapp.SubcommandGroup, error) {
	httpClient, baseURL := cliapp.NewConnectHTTPClient(core)
	h := &handlers{client: accountsconnect.NewAccountsServiceClient(httpClient, baseURL)}
	service := accountsconnect.AccountsServiceName + "."
	return cliapp.LoadFromManifestPrimitives(manifest, "accounts", map[string]cliapp.PrimitiveHandler{
		service + "ListAccounts":         cliapp.ProtoList(h.list, h.listReport),
		service + "GetAccount":           cliapp.ProtoList(h.get, h.getReport),
		service + "GetAccessSettings":    cliapp.ProtoList(h.getAccessSettings, h.accessSettingsReport),
		service + "UpdateAccessSettings": cliapp.ProtoMutation(h.updateAccessSettings, h.updateAccessSettingsReport),
		service + "RegisterAccount":      cliapp.ProtoMutation(h.registerAccount, h.registerReport),
		service + "RebindAccount":        cliapp.ProtoMutation(h.rebindAccount, h.rebindReport),
		service + "RenewReadGrant":       cliapp.ProtoMutation(h.renewRead, h.renewReadReport),
		service + "ListRecoveryAccounts": cliapp.ProtoList(h.listRecovery, h.listRecoveryReport),
		service + "StartSync":            cliapp.ProtoMutation(h.startSync, h.syncMutationReport),
		service + "AdvanceSync":          cliapp.ProtoMutation(h.advanceSync, h.syncMutationReport),
		service + "GetSyncStatus":        cliapp.ProtoList(h.syncStatus, h.syncStatusReport),
		service + "GrantBackground":      cliapp.ProtoMutation(h.grantBackground, h.backgroundGrantReport),
		service + "RevokeBackground":     cliapp.ProtoMutation(h.revokeBackground, h.backgroundRevokeReport),
		service + "GrantDraft":           cliapp.ProtoMutation(h.grantDraft, h.grantDraftReport),
		service + "RevokeDraft":          cliapp.ProtoMutation(h.revokeDraft, h.revokeDraftReport),
		service + "GrantSend":            cliapp.ProtoMutation(h.grantSend, h.grantSendReport),
		service + "RevokeSend":           cliapp.ProtoMutation(h.revokeSend, h.revokeSendReport),
	})
}

func (h *handlers) listRecovery(ctx cliapp.OperationContext) (*accountsv1.ListRecoveryAccountsResponse, error) {
	resp, err := h.client.ListRecoveryAccounts(context.Background(), connect.NewRequest(&accountsv1.ListRecoveryAccountsRequest{AfterAccountId: ctx.Flag("after"), Limit: 50}))
	if err != nil {
		return nil, cliapp.WrapAPIError("list account recovery metadata", err, nil)
	}
	if resp == nil || resp.Msg == nil {
		return nil, fmt.Errorf("server returned no recovery list")
	}
	return resp.Msg, nil
}
func (*handlers) listRecoveryReport(_ cliapp.OperationContext, msg *accountsv1.ListRecoveryAccountsResponse) cliapp.ListReport {
	items := make([]string, 0, len(msg.Accounts))
	for _, a := range msg.Accounts {
		if a != nil {
			items = append(items, fmt.Sprintf("%s — %s [%s] connection: %s binding: %s", a.AccountId, a.Address, a.Provider, a.ConnectionId, a.BindingId))
		}
	}
	summary := []string{"Local recovery metadata; bindings may no longer be active."}
	if msg.NextAccountId != "" {
		summary = append(summary, "Next page: --after "+msg.NextAccountId)
	}
	return cliapp.ListReport{Summary: summary, ResultsHeading: "Accounts", Results: items}
}

func (h *handlers) renewRead(ctx cliapp.OperationContext) (*accountsv1.RenewReadGrantResponse, error) {
	expiry, err := deadline(ctx.Flag("expires-at"))
	if err != nil {
		return nil, err
	}
	resp, err := h.client.RenewReadGrant(context.Background(), connect.NewRequest(&accountsv1.RenewReadGrantRequest{AccountId: ctx.Flag("account"), ExpiresAtUnix: expiry}))
	if err != nil {
		return nil, cliapp.WrapAPIError("renew read access", err, nil)
	}
	if resp == nil || resp.Msg == nil {
		return nil, fmt.Errorf("server returned no renewal receipt")
	}
	return resp.Msg, nil
}
func (*handlers) renewReadReport(ctx cliapp.OperationContext, msg *accountsv1.RenewReadGrantResponse) cliapp.MutationReport {
	return cliapp.MutationReport{Result: []string{fmt.Sprintf("Read access for %s expires at %s.", ctx.Flag("account"), time.Unix(msg.ExpiresAtUnix, 0).UTC().Format(time.RFC3339))}}
}

func (h *handlers) registerAccount(ctx cliapp.OperationContext) (*accountsv1.RegisterAccountResponse, error) {
	expiry, err := deadline(ctx.Flag("expires-at"))
	if err != nil {
		return nil, err
	}
	resp, err := h.client.RegisterAccount(context.Background(), connect.NewRequest(&accountsv1.RegisterAccountRequest{ConnectionId: ctx.Flag("connection"), ReadGrantExpiresAtUnix: expiry}))
	if err != nil {
		return nil, cliapp.WrapAPIError("register account", err, nil)
	}
	if resp == nil || resp.Msg == nil || resp.Msg.Account == nil {
		return nil, fmt.Errorf("server returned no registered account")
	}
	return resp.Msg, nil
}
func (*handlers) registerReport(_ cliapp.OperationContext, msg *accountsv1.RegisterAccountResponse) cliapp.MutationReport {
	return cliapp.MutationReport{Result: []string{"Registered " + formatAccount(msg.Account), "A repeated registration does not extend an existing read grant. Draft and send access require separate grants."}}
}
func (h *handlers) rebindAccount(ctx cliapp.OperationContext) (*accountsv1.RebindAccountResponse, error) {
	expiry, err := deadline(ctx.Flag("expires-at"))
	if err != nil {
		return nil, err
	}
	resp, err := h.client.RebindAccount(context.Background(), connect.NewRequest(&accountsv1.RebindAccountRequest{AccountId: ctx.Flag("account"), ConnectionId: ctx.Flag("connection"), ExpectedBindingId: ctx.Flag("expected-binding"), ReadGrantExpiresAtUnix: expiry}))
	if err != nil {
		return nil, cliapp.WrapAPIError("rebind account", err, nil)
	}
	if resp == nil || resp.Msg == nil || resp.Msg.Account == nil {
		return nil, fmt.Errorf("server returned no rebound account")
	}
	return resp.Msg, nil
}
func (*handlers) rebindReport(_ cliapp.OperationContext, msg *accountsv1.RebindAccountResponse) cliapp.MutationReport {
	return cliapp.MutationReport{Result: []string{"Rebound " + formatAccount(msg.Account), "Previous draft and send grants were removed; grant them again if needed."}}
}

type handlers struct {
	client accountsconnect.AccountsServiceClient
}

func (h *handlers) list(_ cliapp.OperationContext) (*accountsv1.ListAccountsResponse, error) {
	resp, err := h.client.ListAccounts(context.Background(), connect.NewRequest(&accountsv1.ListAccountsRequest{}))
	if err != nil {
		return nil, cliapp.WrapAPIError("list accounts", err, nil)
	}
	if resp == nil || resp.Msg == nil {
		return nil, fmt.Errorf("server returned no account list")
	}
	return resp.Msg, nil
}
func (h *handlers) listReport(_ cliapp.OperationContext, msg *accountsv1.ListAccountsResponse) cliapp.ListReport {
	items := make([]string, 0, len(msg.Accounts))
	for _, a := range msg.Accounts {
		items = append(items, formatAccount(a))
	}
	summary := []string{fmt.Sprintf("Found %d permitted account(s).", len(items))}
	if msg.Incomplete {
		summary = append(summary, "Some permitted accounts could not be checked; the list may be incomplete.")
	}
	return cliapp.ListReport{Summary: summary, ResultsHeading: "Accounts", Results: items}
}
func (h *handlers) get(ctx cliapp.OperationContext) (*accountsv1.GetAccountResponse, error) {
	resp, err := h.client.GetAccount(context.Background(), connect.NewRequest(&accountsv1.GetAccountRequest{AccountId: ctx.Positional("id")}))
	if err != nil {
		return nil, cliapp.WrapAPIError("get account", err, nil)
	}
	if resp == nil || resp.Msg == nil || resp.Msg.Account == nil {
		return nil, fmt.Errorf("server returned no account")
	}
	return resp.Msg, nil
}
func (h *handlers) getReport(_ cliapp.OperationContext, msg *accountsv1.GetAccountResponse) cliapp.ListReport {
	return cliapp.ListReport{Summary: []string{"Account retrieved."}, ResultsHeading: "Account", Results: []string{formatAccount(msg.Account)}}
}
func formatAccount(a *accountsv1.Account) string {
	if a == nil {
		return "(unknown account)"
	}
	return fmt.Sprintf("%s — %s <%s> [%s] binding: %s", a.Id, a.DisplayName, a.Address, a.Provider, a.BindingId)
}
