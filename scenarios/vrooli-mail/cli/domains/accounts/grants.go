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
	client, token, err := h.clientFor(ctx)
	if err != nil {
		return nil, err
	}
	req := connect.NewRequest(&accountsv1.GrantDraftRequest{AccountId: ctx.Flag("account"), ExpiresAtUnix: expiry})
	resp, err := client.GrantDraft(context.Background(), applyLocalOwnerToken(req, token))
	if err != nil {
		return nil, cliapp.WrapAPIError("grant draft access", err, nil)
	}
	return resp.Msg, nil
}
func (*handlers) grantDraftReport(ctx cliapp.OperationContext, _ *accountsv1.GrantDraftResponse) cliapp.MutationReport {
	return cliapp.MutationReport{Result: []string{fmt.Sprintf("Granted draft access for yourself on account %s.", ctx.Flag("account"))}}
}
func (h *handlers) revokeDraft(ctx cliapp.OperationContext) (*accountsv1.RevokeDraftResponse, error) {
	client, token, err := h.clientFor(ctx)
	if err != nil {
		return nil, err
	}
	req := connect.NewRequest(&accountsv1.RevokeDraftRequest{AccountId: ctx.Flag("account")})
	resp, err := client.RevokeDraft(context.Background(), applyLocalOwnerToken(req, token))
	if err != nil {
		return nil, cliapp.WrapAPIError("revoke draft access", err, nil)
	}
	return resp.Msg, nil
}
func (*handlers) revokeDraftReport(ctx cliapp.OperationContext, _ *accountsv1.RevokeDraftResponse) cliapp.MutationReport {
	return cliapp.MutationReport{Result: []string{fmt.Sprintf("Revoked draft access for yourself on account %s.", ctx.Flag("account"))}}
}
func (h *handlers) grantSend(ctx cliapp.OperationContext) (*accountsv1.GrantSendResponse, error) {
	expiry, err := deadline(ctx.Flag("expires-at"))
	if err != nil {
		return nil, err
	}
	client, token, err := h.clientFor(ctx)
	if err != nil {
		return nil, err
	}
	req := connect.NewRequest(&accountsv1.GrantSendRequest{AccountId: ctx.Flag("account"), ConfirmedAddress: ctx.Flag("address"), ExpiresAtUnix: expiry})
	resp, err := client.GrantSend(context.Background(), applyLocalOwnerToken(req, token))
	if err != nil {
		return nil, cliapp.WrapAPIError("grant send access", err, nil)
	}
	return resp.Msg, nil
}
func (*handlers) grantSendReport(ctx cliapp.OperationContext, _ *accountsv1.GrantSendResponse) cliapp.MutationReport {
	return cliapp.MutationReport{Result: []string{fmt.Sprintf("Granted send access for yourself on account %s.", ctx.Flag("account"))}}
}
func (h *handlers) revokeSend(ctx cliapp.OperationContext) (*accountsv1.RevokeSendResponse, error) {
	client, token, err := h.clientFor(ctx)
	if err != nil {
		return nil, err
	}
	req := connect.NewRequest(&accountsv1.RevokeSendRequest{AccountId: ctx.Flag("account")})
	resp, err := client.RevokeSend(context.Background(), applyLocalOwnerToken(req, token))
	if err != nil {
		return nil, cliapp.WrapAPIError("revoke send access", err, nil)
	}
	return resp.Msg, nil
}
func (*handlers) revokeSendReport(ctx cliapp.OperationContext, _ *accountsv1.RevokeSendResponse) cliapp.MutationReport {
	return cliapp.MutationReport{Result: []string{fmt.Sprintf("Revoked send access for yourself on account %s.", ctx.Flag("account"))}}
}
