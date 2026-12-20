package accounts

import (
	"context"
	"fmt"
	"strconv"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	pb "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-mail/v1/accounts"
)

func (h *handlers) getAccessSettings(ctx cliapp.OperationContext) (*pb.AccessSettings, error) {
	client, token, err := h.clientFor(ctx)
	if err != nil {
		return nil, err
	}
	resp, err := client.GetAccessSettings(context.Background(), applyLocalOwnerToken(connect.NewRequest(&pb.GetAccessSettingsRequest{}), token))
	if err != nil {
		return nil, cliapp.WrapAPIError("get access settings", err, nil)
	}
	if resp == nil || resp.Msg == nil {
		return nil, fmt.Errorf("settings unavailable")
	}
	return resp.Msg, nil
}
func (*handlers) accessSettingsReport(_ cliapp.OperationContext, p *pb.AccessSettings) cliapp.ListReport {
	return cliapp.ListReport{Summary: []string{fmt.Sprintf("Revision %d", p.Revision)}, ResultsHeading: "Agent access", Results: []string{fmt.Sprintf("Read: %t", p.AllowOwnerAgentsRead), fmt.Sprintf("Draft: %t", p.AllowOwnerAgentsDraft)}}
}
func (h *handlers) updateAccessSettings(ctx cliapp.OperationContext) (*pb.AccessSettings, error) {
	rev, err := strconv.ParseInt(ctx.Flag("revision"), 10, 64)
	if err != nil || rev < 1 {
		return nil, fmt.Errorf("revision must be a positive integer")
	}
	read, draft := ctx.Flag("read"), ctx.Flag("draft")
	if (read != "true" && read != "false") || (draft != "true" && draft != "false") {
		return nil, fmt.Errorf("read and draft must each be true or false")
	}
	client, token, err := h.clientFor(ctx)
	if err != nil {
		return nil, err
	}
	req := connect.NewRequest(&pb.UpdateAccessSettingsRequest{ExpectedRevision: rev, AllowOwnerAgentsRead: read == "true", AllowOwnerAgentsDraft: draft == "true"})
	resp, err := client.UpdateAccessSettings(context.Background(), applyLocalOwnerToken(req, token))
	if err != nil {
		return nil, cliapp.WrapAPIError("update access settings", err, nil)
	}
	if resp == nil || resp.Msg == nil {
		return nil, fmt.Errorf("settings unavailable")
	}
	return resp.Msg, nil
}
func (*handlers) updateAccessSettingsReport(_ cliapp.OperationContext, p *pb.AccessSettings) cliapp.MutationReport {
	return cliapp.MutationReport{Result: []string{fmt.Sprintf("Updated agent access: read %t, draft %t (revision %d).", p.AllowOwnerAgentsRead, p.AllowOwnerAgentsDraft, p.Revision)}}
}
