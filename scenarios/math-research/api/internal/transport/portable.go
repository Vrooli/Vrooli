package transport

import (
	"context"

	"connectrpc.com/connect"
	researchv1 "github.com/vrooli/vrooli/packages/proto/gen/go/math-research/v1/research"
	"google.golang.org/protobuf/types/known/timestamppb"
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
	return connect.NewResponse(&researchv1.RecordProofProvenanceResponse{Event: &researchv1.ProofProvenanceEvent{
		ProblemId: event.ProblemID, ReceiptId: event.ReceiptID, Destination: event.Destination,
		State: event.State, Evidence: event.Evidence, RecordedAt: timestamppb.New(event.RecordedAt),
	}}), nil
}
