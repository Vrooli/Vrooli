package transport

import (
	"context"

	"connectrpc.com/connect"
	researchv1 "github.com/vrooli/vrooli/packages/proto/gen/go/math-research/v1/research"
	"google.golang.org/protobuf/types/known/timestamppb"

	"math-research/internal/research"
)

func (h Handler) ExportProof(ctx context.Context, req *connect.Request[researchv1.ExportProofRequest]) (*connect.Response[researchv1.ExportProofResponse], error) {
	input := req.Msg
	bundle, hash, err := h.Service.ExportProof(ctx, input.ProblemId, input.ReceiptId, input.ReviewNote)
	if err != nil {
		return nil, connectError(err)
	}
	return connect.NewResponse(&researchv1.ExportProofResponse{Bundle: bundle, Sha256: hash}), nil
}

func (h Handler) ReplayExport(ctx context.Context, req *connect.Request[researchv1.ReplayExportRequest]) (*connect.Response[researchv1.ReplayExportResponse], error) {
	receipt, err := h.Service.ReplayExport(ctx, req.Msg.Bundle)
	if err != nil {
		return nil, connectError(err)
	}
	return connect.NewResponse(&researchv1.ReplayExportResponse{Receipt: receiptProto(receipt)}), nil
}

func (h Handler) RecordProofProvenance(ctx context.Context, req *connect.Request[researchv1.RecordProofProvenanceRequest]) (*connect.Response[researchv1.RecordProofProvenanceResponse], error) {
	input := req.Msg
	event, err := h.Service.RecordProofProvenance(ctx, input.ProblemId, input.ReceiptId, input.Destination, input.State, input.Evidence)
	if err != nil {
		return nil, connectError(err)
	}
	return connect.NewResponse(&researchv1.RecordProofProvenanceResponse{Event: provenanceProto(event)}), nil
}

func (h Handler) GetProofStatus(ctx context.Context, req *connect.Request[researchv1.GetProofStatusRequest]) (*connect.Response[researchv1.GetProofStatusResponse], error) {
	status, err := h.Service.GetProofStatus(ctx, req.Msg.ProblemId, req.Msg.ReceiptId)
	if err != nil {
		return nil, connectError(err)
	}
	events := make([]*researchv1.ProofProvenanceEvent, 0, len(status.External))
	for _, event := range status.External {
		events = append(events, provenanceProto(event))
	}
	return connect.NewResponse(&researchv1.GetProofStatusResponse{
		Receipt: receiptProto(status.Receipt), StatementReview: reviewProto(status.Review), ExternalProvenance: events,
	}), nil
}

func provenanceProto(event research.ProofProvenanceEvent) *researchv1.ProofProvenanceEvent {
	return &researchv1.ProofProvenanceEvent{
		ProblemId: event.ProblemID, ReceiptId: event.ReceiptID, Destination: event.Destination,
		State: event.State, Evidence: event.Evidence, RecordedAt: timestamppb.New(event.RecordedAt),
	}
}
