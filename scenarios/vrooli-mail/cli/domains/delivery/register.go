// Package delivery exposes Mail's approved submission and read-only recovery.
package delivery

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliutil"
	pb "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-mail/v1/proposals"
	proposalsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-mail/v1/proposals/proposals_v1connect"
)

func Register(core *cliapp.ScenarioApp, manifest []byte) (cliapp.SubcommandGroup, error) {
	client, base := cliapp.NewConnectHTTPClient(core)
	h := &handlers{client: proposalsconnect.NewProposalsServiceClient(client, base)}
	service := proposalsconnect.ProposalsServiceName + "."
	return cliapp.LoadFromManifestPrimitives(manifest, "delivery", map[string]cliapp.PrimitiveHandler{
		service + "SendApproved":    cliapp.ProtoMutation(h.send, h.sendReport),
		service + "ReconcileSend":   cliapp.ProtoList(h.reconcile, h.reconcileReport),
		service + "GetFollowUp":     cliapp.ProtoList(h.followUp, h.followUpReport),
		service + "ListFollowUps":   cliapp.ProtoList(h.followUps, h.followUpsReport),
		service + "CreateReplyWait": cliapp.ProtoMutation(h.createWait, h.createWaitReport),
		service + "GetReplyWait":    cliapp.ProtoList(h.waitStatus, h.waitStatusReport),
		"await-reply": cliapp.Action(h.awaitReply, func(_ cliapp.OperationContext, result awaitResult) cliapp.MutationReport {
			return cliapp.MutationReport{Result: []string{result.Message}}
		}),
	})
}

var parkForAwait = cliutil.ParkForAwait

type awaitResult struct {
	Message string `json:"message"`
}

func (h *handlers) awaitReply(ctx cliapp.OperationContext) (awaitResult, error) {
	status, err := h.waitStatus(ctx)
	if err != nil {
		return awaitResult{}, err
	}
	if status.PossibleReplyCount > 0 {
		return awaitResult{Message: fmt.Sprintf("Mail captured %d possible reply/replies; header matches are unverified. Inspect the thread and follow-up plan.", status.PossibleReplyCount)}, nil
	}
	deadline := time.Unix(status.ExpiresAtUnix, 0)
	if !deadline.After(time.Now()) {
		return awaitResult{}, fmt.Errorf("reply wait has expired")
	}
	result, handled, err := parkForAwait(cliutil.ParkRequest{Producer: "vrooli-mail-reply", Key: ctx.Flag("handle"), Deadline: deadline})
	if err != nil {
		return awaitResult{}, fmt.Errorf("could not park reply wait: %w", err)
	}
	if !handled || result == nil {
		return awaitResult{}, fmt.Errorf("parking is unavailable in this session; use reply-wait-status to check the wait")
	}
	return awaitResult{Message: result.Message}, nil
}

func (h *handlers) createWait(ctx cliapp.OperationContext) (*pb.CreateReplyWaitResponse, error) {
	expires, err := time.Parse(time.RFC3339, ctx.Flag("expires-at"))
	if err != nil || !expires.After(time.Now()) {
		return nil, fmt.Errorf("expires-at must be a future RFC3339 time")
	}
	resp, err := h.client.CreateReplyWait(context.Background(), connect.NewRequest(&pb.CreateReplyWaitRequest{AccountId: ctx.Flag("account"), CommandId: ctx.Flag("command"), RequestId: ctx.Flag("request"), ExpiresAtUnix: expires.Unix()}))
	if err != nil {
		return nil, fmt.Errorf("retain the same request ID and expiry when retrying: %w", cliapp.WrapAPIError("create reply wait", err, nil))
	}
	if resp == nil || resp.Msg == nil || len(resp.Msg.Handle) != 64 {
		return nil, fmt.Errorf("reply wait receipt missing; retain the same request ID and expiry")
	}
	return resp.Msg, nil
}
func (*handlers) createWaitReport(_ cliapp.OperationContext, msg *pb.CreateReplyWaitResponse) cliapp.MutationReport {
	return cliapp.MutationReport{Result: []string{fmt.Sprintf("Handle: %s\nExpires: %s\nThe agent has not been parked.", msg.Handle, time.Unix(msg.ExpiresAtUnix, 0).UTC().Format(time.RFC3339))}}
}
func (h *handlers) waitStatus(ctx cliapp.OperationContext) (*pb.GetReplyWaitResponse, error) {
	resp, err := h.client.GetReplyWait(context.Background(), connect.NewRequest(&pb.GetReplyWaitRequest{Handle: ctx.Flag("handle")}))
	if err != nil {
		return nil, cliapp.WrapAPIError("get reply wait", err, nil)
	}
	if resp == nil || resp.Msg == nil {
		return nil, fmt.Errorf("reply wait status unavailable")
	}
	return resp.Msg, nil
}
func (*handlers) waitStatusReport(_ cliapp.OperationContext, msg *pb.GetReplyWaitResponse) cliapp.ListReport {
	return cliapp.ListReport{Summary: []string{fmt.Sprintf("Possible replies captured: %d (unverified; capture coverage unknown).", msg.PossibleReplyCount)}, Results: []string{fmt.Sprintf("Expires: %s", time.Unix(msg.ExpiresAtUnix, 0).UTC().Format(time.RFC3339))}}
}

func (h *handlers) followUps(ctx cliapp.OperationContext) (*pb.ListFollowUpsResponse, error) {
	limit, err := strconv.Atoi(ctx.Flag("limit"))
	if err != nil || limit < 1 || limit > 100 {
		return nil, fmt.Errorf("limit must be between 1 and 100")
	}
	resp, err := h.client.ListFollowUps(context.Background(), connect.NewRequest(&pb.ListFollowUpsRequest{AccountId: ctx.Flag("account"), Limit: int32(limit), AfterCommandId: ctx.Flag("after"), AssignedToMe: ctx.BoolFlag("mine")}))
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
			item := fmt.Sprintf("Command: %s; thread: %s; owner: %s\nOn reply: %s\nOn silence: %s", strconv.QuoteToASCII(e.CommandId), strconv.QuoteToASCII(e.FollowUp.ProviderThreadId), strconv.QuoteToASCII(e.FollowUp.Owner), strconv.QuoteToASCII(e.FollowUp.OnReply), strconv.QuoteToASCII(e.FollowUp.OnSilence))
			if e.ReplyEvidenceAvailable {
				item += fmt.Sprintf("\nPossible replies captured: %d (capture coverage unknown)", e.PossibleReplyCount)
			}
			if e.FollowUp.FollowUpAgentRunId != "" {
				item += "\nFollow-up agent run: " + strconv.QuoteToASCII(e.FollowUp.FollowUpAgentRunId)
			}
			items = append(items, item)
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
	result := fmt.Sprintf("Proposal: %s\nMessage: %s\nThread: %s\nInternet Message-ID: %s\nOwner: %s\nOn reply: %s\nOn silence: %s", strconv.QuoteToASCII(msg.ProposalId), strconv.QuoteToASCII(msg.ProviderMessageId), strconv.QuoteToASCII(msg.ProviderThreadId), strconv.QuoteToASCII(msg.InternetMessageId), strconv.QuoteToASCII(msg.Owner), strconv.QuoteToASCII(msg.OnReply), strconv.QuoteToASCII(msg.OnSilence))
	if msg.FollowUpAgentRunId != "" {
		result += "\nFollow-up agent run: " + strconv.QuoteToASCII(msg.FollowUpAgentRunId)
	}
	return cliapp.ListReport{Summary: []string{"Follow-up plan for a verified sent command."}, Results: []string{result}}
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
