package accounts

import (
	"context"
	"fmt"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	accountsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-mail/v1/accounts"
)

func (h *handlers) grantBackground(ctx cliapp.OperationContext) (*accountsv1.GrantBackgroundResponse, error) {
	expiry, err := deadline(ctx.Flag("expires-at"))
	if err != nil {
		return nil, err
	}
	operations := ctx.Flag("operations")
	if operations != "sync" && operations != "notice" && operations != "both" {
		return nil, fmt.Errorf("operations must be sync, notice or both")
	}
	client, token, err := h.clientFor(ctx)
	if err != nil {
		return nil, err
	}
	req := connect.NewRequest(&accountsv1.GrantBackgroundRequest{AccountId: ctx.Flag("account"), GrantId: ctx.Flag("grant"), AllowSync: operations == "sync" || operations == "both", AllowNotice: operations == "notice" || operations == "both", ExpiresAtUnix: expiry})
	response, err := client.GrantBackground(context.Background(), applyLocalOwnerToken(req, token))
	if err != nil {
		return nil, cliapp.WrapAPIError("grant background access", err, nil)
	}
	if response == nil || response.Msg == nil || response.Msg.GrantId != ctx.Flag("grant") {
		return nil, fmt.Errorf("background grant receipt unavailable")
	}
	return response.Msg, nil
}
func (*handlers) backgroundGrantReport(_ cliapp.OperationContext, msg *accountsv1.GrantBackgroundResponse) cliapp.MutationReport {
	return cliapp.MutationReport{Result: []string{fmt.Sprintf("Recorded background grant %s. Background work requires an issued service credential; sync also requires an existing sync.", msg.GrantId)}}
}
func (h *handlers) revokeBackground(ctx cliapp.OperationContext) (*accountsv1.RevokeBackgroundResponse, error) {
	client, token, err := h.clientFor(ctx)
	if err != nil {
		return nil, err
	}
	req := connect.NewRequest(&accountsv1.RevokeBackgroundRequest{AccountId: ctx.Flag("account")})
	response, err := client.RevokeBackground(context.Background(), applyLocalOwnerToken(req, token))
	if err != nil {
		return nil, cliapp.WrapAPIError("revoke background access", err, nil)
	}
	if response == nil || response.Msg == nil {
		return nil, fmt.Errorf("background revocation receipt unavailable")
	}
	return response.Msg, nil
}
func (*handlers) backgroundRevokeReport(_ cliapp.OperationContext, _ *accountsv1.RevokeBackgroundResponse) cliapp.MutationReport {
	return cliapp.MutationReport{Result: []string{"Revoked background grants for this account."}}
}
