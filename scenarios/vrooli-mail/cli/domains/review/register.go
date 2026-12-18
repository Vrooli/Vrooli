// Package review exposes Mail's saved-draft review operations to agents.
package review

import (
	"context"
	"fmt"
	"strings"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	proposals "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-mail/v1/proposals"
	proposalsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-mail/v1/proposals/proposals_v1connect"
	"vrooli-mail/cli/internal/requestfile"
)

func Register(core *cliapp.ScenarioApp, manifest []byte) (cliapp.SubcommandGroup, error) {
	client, base := cliapp.NewConnectHTTPClient(core)
	h := &handlers{client: proposalsconnect.NewProposalsServiceClient(client, base)}
	service := proposalsconnect.ProposalsServiceName + "."
	return cliapp.LoadFromManifestPrimitives(manifest, "review", map[string]cliapp.PrimitiveHandler{
		service + "RequestReview":   cliapp.ProtoMutation(h.request, h.requestReport),
		service + "ReconcileReview": cliapp.ProtoList(h.reconcile, h.reconcileReport),
	})
}

type handlers struct {
	client proposalsconnect.ProposalsServiceClient
}

func readRequest(path string) (*proposals.RequestReviewRequest, error) {
	request := &proposals.RequestReviewRequest{}
	if err := requestfile.Read(path, request); err != nil {
		return nil, err
	}
	if strings.TrimSpace(request.AccountId) == "" || strings.TrimSpace(request.DraftId) == "" || request.DraftRevision < 1 || strings.TrimSpace(request.ProposalId) == "" {
		return nil, fmt.Errorf("accountId, draftId, positive draftRevision and stable proposalId are required")
	}
	return request, nil
}

func (h *handlers) request(ctx cliapp.OperationContext) (*proposals.RequestReviewResponse, error) {
	request, err := readRequest(ctx.Flag("request-file"))
	if err != nil {
		return nil, err
	}
	resp, err := h.client.RequestReview(context.Background(), connect.NewRequest(request))
	if err != nil {
		return nil, fmt.Errorf("review request failed; retain the same proposal ID and terms when recovering: %w", cliapp.WrapAPIError("request review", err, nil))
	}
	if resp == nil || resp.Msg == nil {
		return nil, fmt.Errorf("review response missing; retain the same proposal ID and terms when recovering")
	}
	return resp.Msg, nil
}
func (*handlers) requestReport(_ cliapp.OperationContext, msg *proposals.RequestReviewResponse) cliapp.MutationReport {
	return cliapp.MutationReport{Result: []string{fmt.Sprintf("Hub request: %s (usable: %t). A decision is still required; no email was sent.", msg.AskId, msg.Usable)}}
}
func (h *handlers) reconcile(ctx cliapp.OperationContext) (*proposals.RequestReviewResponse, error) {
	resp, err := h.client.ReconcileReview(context.Background(), connect.NewRequest(&proposals.ReconcileReviewRequest{AccountId: ctx.Flag("account"), ProposalId: ctx.Flag("proposal")}))
	if err != nil {
		return nil, cliapp.WrapAPIError("reconcile review", err, nil)
	}
	if resp == nil || resp.Msg == nil {
		return nil, fmt.Errorf("review response missing")
	}
	return resp.Msg, nil
}
func (*handlers) reconcileReport(_ cliapp.OperationContext, msg *proposals.RequestReviewResponse) cliapp.ListReport {
	return cliapp.ListReport{Summary: []string{"Review receipt retrieved; this does not establish approval."}, Results: []string{fmt.Sprintf("Hub request: %s (usable: %t)", msg.AskId, msg.Usable)}}
}
