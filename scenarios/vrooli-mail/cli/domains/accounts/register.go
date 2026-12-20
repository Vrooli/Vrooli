package accounts

import (
	"context"
	"fmt"
	"github.com/vrooli/api-core/authn"
	"net"
	"net/http"
	"net/url"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliutil"
	accountsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-mail/v1/accounts"
	accountsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-mail/v1/accounts/accounts_v1connect"
)

func Register(core *cliapp.ScenarioApp, manifest []byte) (cliapp.SubcommandGroup, error) {
	httpClient, baseURL := cliapp.NewConnectHTTPClient(core)
	h := &handlers{baseURL: baseURL, client: accountsconnect.NewAccountsServiceClient(httpClient, baseURL)}
	service := accountsconnect.AccountsServiceName + "."
	group, err := cliapp.LoadFromManifestPrimitives(manifest, "accounts", map[string]cliapp.PrimitiveHandler{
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
	if err != nil {
		return cliapp.SubcommandGroup{}, err
	}
	group.Subcommands = append(group.Subcommands, cliapp.Command{
		Name: "review-read", Description: "Request one hour of read access for an agent session from an independent owner terminal",
		Args: cliapp.ArgSchema{Flags: []cliapp.Flag{
			{Name: "local-owner", Bool: true, Description: "Verify the owner on this machine"},
			{Name: "session", Required: true, Description: "Exact live Vrooli agent session"},
			{Name: "account", Description: "Exact local account ID or mailbox address when several are registered"},
		}},
		Architecture: cliapp.CommandArchitecture{Exception: cliapp.ExceptionExternalDelegation, ExceptionReason: "Select owner recovery metadata and delegate human approval to Agent Manager"},
		RunCtx:       h.reviewRead,
	})
	return group, nil
}

// clientFor returns the request client and, for --local-owner, the one-request
// local owner token. Local owner access is limited to an independent terminal
// on loopback and never enables a configured default token to stand in for it.
func (h *handlers) clientFor(ctx cliapp.OperationContext) (accountsconnect.AccountsServiceClient, string, error) {
	if !ctx.FlagDeclared("local-owner") || !ctx.BoolFlag("local-owner") {
		return h.client, "", nil
	}
	u, err := url.Parse(h.baseURL)
	if err != nil || u.User != nil || u.Scheme != "http" || (!net.ParseIP(u.Hostname()).IsLoopback() && u.Hostname() != "localhost") || u.Port() == "" || u.RawQuery != "" || u.Fragment != "" {
		return nil, "", fmt.Errorf("--local-owner requires local Mail on loopback")
	}
	if cliutil.IsAgentControlledContext() || cliutil.IsLikelyAgentContext() {
		return nil, "", fmt.Errorf("--local-owner requires an independent owner terminal")
	}
	c, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	base, err := cliutil.ResolveScenarioAPIBaseURL(c, cliutil.ScenarioAPIBaseOptions{Target: "vrooli-mail"})
	discovered, parseErr := url.Parse(base)
	if err != nil || parseErr != nil || discovered.Port() != u.Port() {
		return nil, "", fmt.Errorf("--local-owner requires the discovered local Mail port")
	}
	if err := cliutil.ConfirmLocalOwnerEligible(c); err != nil {
		return nil, "", fmt.Errorf("local owner unavailable: %w", err)
	}
	login, err := authn.ExchangeLocalMachinePrincipalForResource(c, "vrooli-mail")
	if err != nil || login.GetTokens().GetAudience() != "scenario-authenticator:vrooli-mail" || login.GetTokens().GetAccessToken() == "" {
		return nil, "", fmt.Errorf("Mail owner exchange unavailable. Check the machine binding and registered vrooli-mail audience")
	}
	client := accountsconnect.NewAccountsServiceClient(&http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, "http://127.0.0.1:"+u.Port())
	return client, login.GetTokens().GetAccessToken(), nil
}

func applyLocalOwnerToken[T any](req *connect.Request[T], token string) *connect.Request[T] {
	if token != "" {
		req.Header().Set("Authorization", "Bearer "+token)
	}
	return req
}

func (h *handlers) listRecovery(ctx cliapp.OperationContext) (*accountsv1.ListRecoveryAccountsResponse, error) {
	req := connect.NewRequest(&accountsv1.ListRecoveryAccountsRequest{Limit: 50})
	if ctx.FlagDeclared("after") {
		req.Msg.AfterAccountId = ctx.Flag("after")
	}
	client, token, err := h.clientFor(ctx)
	if err != nil {
		return nil, err
	}
	resp, err := client.ListRecoveryAccounts(context.Background(), applyLocalOwnerToken(req, token))
	if err != nil {
		if token != "" {
			return nil, cliapp.WrapAPIError("list owner recovery metadata", err, nil)
		}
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
	client, token, err := h.clientFor(ctx)
	if err != nil {
		return nil, err
	}
	req := connect.NewRequest(&accountsv1.RenewReadGrantRequest{AccountId: ctx.Flag("account"), ExpiresAtUnix: expiry})
	resp, err := client.RenewReadGrant(context.Background(), applyLocalOwnerToken(req, token))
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
	client, token, err := h.clientFor(ctx)
	if err != nil {
		return nil, err
	}
	req := connect.NewRequest(&accountsv1.RegisterAccountRequest{ConnectionId: ctx.Flag("connection"), ReadGrantExpiresAtUnix: expiry})
	resp, err := client.RegisterAccount(context.Background(), applyLocalOwnerToken(req, token))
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
	client, token, err := h.clientFor(ctx)
	if err != nil {
		return nil, err
	}
	req := connect.NewRequest(&accountsv1.RebindAccountRequest{AccountId: ctx.Flag("account"), ConnectionId: ctx.Flag("connection"), ExpectedBindingId: ctx.Flag("expected-binding"), ReadGrantExpiresAtUnix: expiry})
	resp, err := client.RebindAccount(context.Background(), applyLocalOwnerToken(req, token))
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
	baseURL string
	client  accountsconnect.AccountsServiceClient
}

const agentReadHint = `Have the owner run vrooli-mail accounts review-read --local-owner --session SESSION in a separate terminal. Alternatively ask for the local account ID from vrooli-mail accounts recovery-list --local-owner. To request owner approval for that account, replace ACCOUNT_ID and run vrooli agent authorize "$VROOLI_AGENT_SESSION" --policy mail-reading --target vrooli-mail:account/ACCOUNT_ID --expires-in 1h --reason "Read the selected Mail account"`

func accountReadError(action string, err error) error {
	switch connect.CodeOf(err) {
	case connect.CodeUnauthenticated, connect.CodePermissionDenied:
		hint := "Use a verified Mail owner session with vrooli-mail:read"
		if cliutil.IsAgentControlledContext() {
			hint = agentReadHint
		}
		return fmt.Errorf("%s: %w (%s)", action, err, hint)
	}
	return fmt.Errorf("%s: %w", action, err)
}

func (h *handlers) list(ctx cliapp.OperationContext) (*accountsv1.ListAccountsResponse, error) {
	client, token, err := h.clientFor(ctx)
	if err != nil {
		return nil, err
	}
	resp, err := client.ListAccounts(context.Background(), applyLocalOwnerToken(connect.NewRequest(&accountsv1.ListAccountsRequest{}), token))
	if err != nil {
		return nil, accountReadError("list accounts", err)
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
	if len(items) == 0 && !msg.Incomplete && cliutil.IsAgentControlledContext() {
		summary = append(summary, agentReadHint)
	}
	if msg.Incomplete {
		summary = append(summary, "Some permitted accounts could not be checked; the list may be incomplete.")
	}
	return cliapp.ListReport{Summary: summary, ResultsHeading: "Accounts", Results: items}
}
func (h *handlers) get(ctx cliapp.OperationContext) (*accountsv1.GetAccountResponse, error) {
	client, token, err := h.clientFor(ctx)
	if err != nil {
		return nil, err
	}
	resp, err := client.GetAccount(context.Background(), applyLocalOwnerToken(connect.NewRequest(&accountsv1.GetAccountRequest{AccountId: ctx.Positional("id")}), token))
	if err != nil {
		return nil, accountReadError("get account", err)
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
