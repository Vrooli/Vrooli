// Package delivery exposes Mail's approved submission and read-only recovery.
package delivery

import (
	"context"
	"fmt"
	"strconv"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	pb "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-mail/v1/proposals"
	proposalsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-mail/v1/proposals/proposals_v1connect"
)

func Register(core *cliapp.ScenarioApp, manifest []byte) (cliapp.SubcommandGroup, error) {
	client, base := cliapp.NewConnectHTTPClient(core)
	h := &handlers{client: proposalsconnect.NewProposalsServiceClient(client, base)}
	service := proposalsconnect.ProposalsServiceName + "."
	return cliapp.LoadFromManifestPrimitives(manifest, "delivery", map[string]cliapp.PrimitiveHandler{
		service + "SendApproved":  cliapp.ProtoMutation(h.send, h.sendReport),
		service + "ReconcileSend": cliapp.ProtoList(h.reconcile, h.reconcileReport),
		service + "GetFollowUp":   cliapp.ProtoList(h.followUp, h.followUpReport),
		service + "ListFollowUps": cliapp.ProtoList(h.followUps, h.followUpsReport),
	})
}

func (h *handlers) followUps(ctx cliapp.OperationContext) (*pb.ListFollowUpsResponse, error) {
	limit, err := strconv.Atoi(ctx.Flag("limit"))
	if err != nil || limit < 1 || limit > 100 {
		return nil, fmt.Errorf("limit must be between 1 and 100")
	}
	resp, err := h.client.ListFollowUps(context.Background(), connect.NewRequest(&pb.ListFollowUpsRequest{AccountId: ctx.Flag("account"), Limit: int32(limit), AfterCommandId: ctx.Flag("after")}))
	if err != nil {
		return nil, cliapp.WrapAPIError("list follow-up plans", err, nil)
	}
	if resp == nil || resp.Msg == nil {
		return nil, fmt.Errorf("follow-up list unavailable")
	}
	return resp.Msg, nil
}
func (*handlers) followUpsReport(_ cliapp.OperationContext, msg *pb.ListFollowUpsResponse) cliapp.ListReport {
	items := make([]string, 0, len(msg.Entries))
	for _, e := range msg.Entries {
		if e != nil && e.FollowUp != nil {
			items = append(items, fmt.Sprintf("Command: %s; thread: %s; owner: %s\nOn reply: %s\nOn silence: %s", strconv.QuoteToASCII(e.CommandId), strconv.QuoteToASCII(e.FollowUp.ProviderThreadId), strconv.QuoteToASCII(e.FollowUp.Owner), strconv.QuoteToASCII(e.FollowUp.OnReply), strconv.QuoteToASCII(e.FollowUp.OnSilence)))
		}
	}
	hints := []string{}
	if msg.NextCommandId != "" {
		hints = append(hints, fmt.Sprintf("Next command ID: %s. Pass it as --after.", strconv.QuoteToASCII(msg.NextCommandId)))
	}
	return cliapp.ListReport{Summary: []string{fmt.Sprintf("%d verified sent follow-up plan(s).", len(items))}, Results: items, RetrievalHints: hints}
}

func (h *handlers) followUp(ctx cliapp.OperationContext) (*pb.GetFollowUpResponse, error) {
	resp, err := h.client.GetFollowUp(context.Background(), connect.NewRequest(&pb.GetFollowUpRequest{AccountId: ctx.Flag("account"), CommandId: ctx.Flag("command")}))
	if err != nil {
		return nil, cliapp.WrapAPIError("get follow-up context", err, nil)
	}
	if resp == nil || resp.Msg == nil || resp.Msg.ProviderThreadId == "" {
		return nil, fmt.Errorf("follow-up context unavailable")
	}
	return resp.Msg, nil
}
func (*handlers) followUpReport(_ cliapp.OperationContext, msg *pb.GetFollowUpResponse) cliapp.ListReport {
	return cliapp.ListReport{Summary: []string{"Follow-up plan for a verified sent command."}, Results: []string{fmt.Sprintf("Proposal: %s\nMessage: %s\nThread: %s\nInternet Message-ID: %s\nOwner: %s\nOn reply: %s\nOn silence: %s", strconv.QuoteToASCII(msg.ProposalId), strconv.QuoteToASCII(msg.ProviderMessageId), strconv.QuoteToASCII(msg.ProviderThreadId), strconv.QuoteToASCII(msg.InternetMessageId), strconv.QuoteToASCII(msg.Owner), strconv.QuoteToASCII(msg.OnReply), strconv.QuoteToASCII(msg.OnSilence))}}
}

type handlers struct {
	client proposalsconnect.ProposalsServiceClient
}

func (h *handlers) send(ctx cliapp.OperationContext) (*pb.SendApprovedResponse, error) {
	request := &pb.SendApprovedRequest{AccountId: ctx.Flag("account"), ProposalId: ctx.Flag("proposal"), CommandId: ctx.Flag("command")}
	resp, err := h.client.SendApproved(context.Background(), connect.NewRequest(request))
	if err != nil {
		return nil, fmt.Errorf("send failed or outcome is uncertain; retain command ID %q and reconcile before any retry: %w", request.CommandId, cliapp.WrapAPIError("send approved draft", err, nil))
	}
	if resp == nil || resp.Msg == nil || resp.Msg.ProviderMessageId == "" {
		return nil, fmt.Errorf("send receipt missing; retain command ID %q and reconcile before any retry", request.CommandId)
	}
	return resp.Msg, nil
}
func (*handlers) sendReport(_ cliapp.OperationContext, msg *pb.SendApprovedResponse) cliapp.MutationReport {
	return cliapp.MutationReport{Result: []string{fmt.Sprintf("Provider message: %s; thread: %s", msg.ProviderMessageId, msg.ProviderThreadId)}}
}
func (h *handlers) reconcile(ctx cliapp.OperationContext) (*pb.ReconcileSendResponse, error) {
	resp, err := h.client.ReconcileSend(context.Background(), connect.NewRequest(&pb.ReconcileSendRequest{AccountId: ctx.Flag("account"), CommandId: ctx.Flag("command")}))
	if err != nil {
		return nil, fmt.Errorf("delivery outcome remains unresolved; do not retry automatically: %w", cliapp.WrapAPIError("reconcile delivery", err, nil))
	}
	if resp == nil || resp.Msg == nil || resp.Msg.ProviderMessageId == "" {
		return nil, fmt.Errorf("delivery outcome remains unresolved; do not retry automatically")
	}
	return resp.Msg, nil
}
func (*handlers) reconcileReport(_ cliapp.OperationContext, msg *pb.ReconcileSendResponse) cliapp.ListReport {
	return cliapp.ListReport{Summary: []string{"Provider delivery receipt found."}, Results: []string{fmt.Sprintf("Message: %s; thread: %s", msg.ProviderMessageId, msg.ProviderThreadId)}}
}
