package accounts

import (
	"context"
	"fmt"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	accountsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-mail/v1/accounts"
)

func deadline(raw string) (int64, error) {
	t, err := time.Parse(time.RFC3339, raw)
	if err != nil || !t.After(time.Now()) {
		return 0, fmt.Errorf("expires-at must be a future RFC3339 timestamp")
	}
	return t.Unix(), nil
}
func (h *handlers) grantDraft(ctx cliapp.OperationContext) (*accountsv1.GrantDraftResponse, error) {
	expiry, err := deadline(ctx.Flag("expires-at"))
	if err != nil {
		return nil, err
	}
	resp, err := h.client.GrantDraft(context.Background(), connect.NewRequest(&accountsv1.GrantDraftRequest{AccountId: ctx.Flag("account"), AgentRunId: ctx.Flag("run"), ExpiresAtUnix: expiry}))
	if err != nil {
		return nil, cliapp.WrapAPIError("grant draft access", err, nil)
	}
	return resp.Msg, nil
}
func (*handlers) grantDraftReport(ctx cliapp.OperationContext, _ *accountsv1.GrantDraftResponse) cliapp.MutationReport {
	return grantReport("Granted draft access", ctx)
}
func (h *handlers) revokeDraft(ctx cliapp.OperationContext) (*accountsv1.RevokeDraftResponse, error) {
	resp, err := h.client.RevokeDraft(context.Background(), connect.NewRequest(&accountsv1.RevokeDraftRequest{AccountId: ctx.Flag("account"), AgentRunId: ctx.Flag("run")}))
	if err != nil {
		return nil, cliapp.WrapAPIError("revoke draft access", err, nil)
	}
	return resp.Msg, nil
}
func (*handlers) revokeDraftReport(ctx cliapp.OperationContext, _ *accountsv1.RevokeDraftResponse) cliapp.MutationReport {
	return grantReport("Revoked draft access", ctx)
}
func (h *handlers) grantSend(ctx cliapp.OperationContext) (*accountsv1.GrantSendResponse, error) {
	expiry, err := deadline(ctx.Flag("expires-at"))
	if err != nil {
		return nil, err
	}
	resp, err := h.client.GrantSend(context.Background(), connect.NewRequest(&accountsv1.GrantSendRequest{AccountId: ctx.Flag("account"), ConfirmedAddress: ctx.Flag("address"), AgentRunId: ctx.Flag("run"), ExpiresAtUnix: expiry}))
	if err != nil {
		return nil, cliapp.WrapAPIError("grant send access", err, nil)
	}
	return resp.Msg, nil
}
func (*handlers) grantSendReport(ctx cliapp.OperationContext, _ *accountsv1.GrantSendResponse) cliapp.MutationReport {
	return grantReport("Granted send access", ctx)
}
func (h *handlers) revokeSend(ctx cliapp.OperationContext) (*accountsv1.RevokeSendResponse, error) {
	resp, err := h.client.RevokeSend(context.Background(), connect.NewRequest(&accountsv1.RevokeSendRequest{AccountId: ctx.Flag("account"), AgentRunId: ctx.Flag("run")}))
	if err != nil {
		return nil, cliapp.WrapAPIError("revoke send access", err, nil)
	}
	return resp.Msg, nil
}
func (*handlers) revokeSendReport(ctx cliapp.OperationContext, _ *accountsv1.RevokeSendResponse) cliapp.MutationReport {
	return grantReport("Revoked send access", ctx)
}
func grantReport(action string, ctx cliapp.OperationContext) cliapp.MutationReport {
	actor := "yourself"
	if ctx.Flag("run") != "" {
		actor = "run " + ctx.Flag("run")
	}
	return cliapp.MutationReport{Result: []string{fmt.Sprintf("%s for %s on account %s.", action, actor, ctx.Flag("account"))}}
}
