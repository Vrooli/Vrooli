// Package review mounts the same revision and receipt contract for all clients.
package review

import (
	"connectrpc.com/connect"
	"context"
	"errors"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/authn"
	pb "github.com/vrooli/vrooli/packages/proto/gen/go/tech-tree-designer/v1/review"
	rpc "github.com/vrooli/vrooli/packages/proto/gen/go/tech-tree-designer/v1/review/review_v1connect"
	"os"
	"tech-tree-designer/internal/module"
	"tech-tree-designer/internal/review"
)

func Schema() string { return review.Schema() }

func Module(service *review.Service) module.Module {
	return module.Module{Name: "review", Endpoints: Endpoints, Mount: func(router *mux.Router) {
		path, handler := rpc.NewReviewServiceHandler(Handler{service}, connect.WithReadMaxBytes(65<<20), connect.WithSendMaxBytes(1<<20))
		policy, err := authn.FromEnvironment(os.Getenv)
		if err != nil {
			panic("review identity configuration unavailable")
		}
		router.PathPrefix(path).Handler(authn.Middleware(policy.WithOwnerSignIn("tech-tree-designer"))(handler))
	}}
}

type Handler struct{ service *review.Service }

func respond[T any](out *T, err error) (*connect.Response[T], error) {
	if err != nil {
		var failure *connect.Error
		if errors.As(err, &failure) || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return nil, err
		}
		return nil, connect.NewError(connect.CodeInternal, errors.New("review storage unavailable"))
	}
	return connect.NewResponse(out), nil
}

func (h Handler) ListProposals(ctx context.Context, r *connect.Request[pb.ListProposalsRequest]) (*connect.Response[pb.ListProposalsResponse], error) {
	return respond(h.service.ListProposals(ctx, r.Msg))
}

func (h Handler) GetProposal(ctx context.Context, r *connect.Request[pb.GetProposalRequest]) (*connect.Response[pb.Proposal], error) {
	return respond(h.service.GetProposal(ctx, r.Msg))
}

func (h Handler) ReadContent(ctx context.Context, r *connect.Request[pb.ReadContentRequest]) (*connect.Response[pb.ReadContentResponse], error) {
	return respond(h.service.ReadContent(ctx, r.Msg))
}

func (h Handler) ReviseProposal(ctx context.Context, r *connect.Request[pb.ReviseProposalRequest]) (*connect.Response[pb.Proposal], error) {
	return respond(h.service.ReviseProposal(ctx, r.Msg))
}

func (h Handler) ReviewSelection(ctx context.Context, r *connect.Request[pb.ReviewSelectionRequest]) (*connect.Response[pb.Proposal], error) {
	return respond(h.service.ReviewSelection(ctx, r.Msg))
}

func (h Handler) ApplySelection(ctx context.Context, r *connect.Request[pb.ApplySelectionRequest]) (*connect.Response[pb.Proposal], error) {
	return respond(h.service.ApplySelection(ctx, r.Msg))
}

var Endpoints = []module.EndpointDescriptor{
	{ID: "review-list", Path: rpc.ReviewServiceListProposalsProcedure, Method: "POST", Category: "review", Summary: "List proposal revisions in a world.", Description: "List proposal revisions in a world.", Request: &module.Schema{Type: "ListProposalsRequest"}, Response: &module.Schema{Type: "ListProposalsResponse"}},
	{ID: "review-get", Path: rpc.ReviewServiceGetProposalProcedure, Method: "POST", Category: "review", Summary: "Inspect a proposal, its exact selection and owner receipts.", Description: "Inspect a proposal, its exact selection and owner receipts.", Request: &module.Schema{Type: "GetProposalRequest"}, Response: &module.Schema{Type: "Proposal"}},
	{ID: "review-read", Path: rpc.ReviewServiceReadContentProcedure, Method: "POST", Category: "review", Summary: "Read a repository base or a pinned entry by revision.", Description: "Read a repository base or a pinned entry by revision.", Request: &module.Schema{Type: "ReadContentRequest"}, Response: &module.Schema{Type: "ReadContentResponse"}},
	{ID: "review-revise", Path: rpc.ReviewServiceReviseProposalProcedure, Method: "POST", Category: "review", Summary: "Save a proposal or amendment from a ReviseProposalRequest JSON file.", Description: "Save a proposal or amendment from a ReviseProposalRequest JSON file.", Request: &module.Schema{Type: "ReviseProposalRequest"}, Response: &module.Schema{Type: "Proposal"}},
	{ID: "review-select", Path: rpc.ReviewServiceReviewSelectionProcedure, Method: "POST", Category: "review", Summary: "Review exact entries using a ReviewSelectionRequest JSON file.", Description: "Review exact entries using a ReviewSelectionRequest JSON file.", Request: &module.Schema{Type: "ReviewSelectionRequest"}, Response: &module.Schema{Type: "Proposal"}},
	{ID: "review-apply", Path: rpc.ReviewServiceApplySelectionProcedure, Method: "POST", Category: "review", Summary: "Accept local edits, request qualified dispatch or reconcile receipts using ApplySelectionRequest JSON.", Description: "Accept local edits, request qualified dispatch or reconcile receipts using ApplySelectionRequest JSON.", Request: &module.Schema{Type: "ApplySelectionRequest"}, Response: &module.Schema{Type: "Proposal"}},
}
