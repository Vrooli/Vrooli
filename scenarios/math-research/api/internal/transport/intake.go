package transport

import (
	"context"

	"connectrpc.com/connect"
	researchv1 "github.com/vrooli/vrooli/packages/proto/gen/go/math-research/v1/research"
	"google.golang.org/protobuf/types/known/timestamppb"

	"math-research/internal/research"
)

func (h Handler) PreviewCatalogEntry(ctx context.Context, req *connect.Request[researchv1.PreviewCatalogEntryRequest]) (*connect.Response[researchv1.PreviewCatalogEntryResponse], error) {
	input := req.Msg
	snapshot, err := h.Service.PreviewCatalogEntry(ctx, input.Catalog, input.ExternalId, input.AdditionalDefinitionIds)
	if err != nil {
		return nil, connectError(err)
	}
	return connect.NewResponse(&researchv1.PreviewCatalogEntryResponse{Snapshot: snapshotProto(snapshot)}), nil
}

func (h Handler) ImportCatalogEntry(ctx context.Context, req *connect.Request[researchv1.ImportCatalogEntryRequest]) (*connect.Response[researchv1.ImportCatalogEntryResponse], error) {
	input := req.Msg
	snapshot, err := h.Service.ImportCatalogEntry(ctx, input.Catalog, input.ExternalId, input.AdditionalDefinitionIds, input.ExpectedSha256)
	if err != nil {
		return nil, connectError(err)
	}
	return connect.NewResponse(&researchv1.ImportCatalogEntryResponse{Snapshot: snapshotProto(snapshot)}), nil
}

func (h Handler) GetCatalogSnapshot(ctx context.Context, req *connect.Request[researchv1.GetCatalogSnapshotRequest]) (*connect.Response[researchv1.GetCatalogSnapshotResponse], error) {
	snapshot, err := h.Service.GetCatalogSnapshot(ctx, req.Msg.SnapshotId)
	if err != nil {
		return nil, connectError(err)
	}
	return connect.NewResponse(&researchv1.GetCatalogSnapshotResponse{Snapshot: snapshotProto(snapshot)}), nil
}

func (h Handler) RecordStatementReview(ctx context.Context, req *connect.Request[researchv1.RecordStatementReviewRequest]) (*connect.Response[researchv1.RecordStatementReviewResponse], error) {
	input := req.Msg
	review, err := h.Service.RecordStatementReview(ctx, research.StatementReview{
		ProblemID: input.ProblemId, StatementSHA256: input.StatementSha256, TargetSHA256: input.TargetSha256,
		Reviewer: input.Reviewer, Notes: input.Notes, SourceSnapshotID: input.SourceSnapshotId,
	})
	if err != nil {
		return nil, connectError(err)
	}
	return connect.NewResponse(&researchv1.RecordStatementReviewResponse{Review: reviewProto(&review)}), nil
}

func snapshotProto(snapshot research.CatalogSnapshot) *researchv1.CatalogSnapshot {
	source := snapshot.Source
	definitions := make([]*researchv1.CatalogDefinition, 0, len(source.Definitions))
	for _, definition := range source.Definitions {
		definitions = append(definitions, &researchv1.CatalogDefinition{
			Id: definition.ID, Text: definition.Text, Referenced: definition.Referenced,
		})
	}
	return &researchv1.CatalogSnapshot{
		SnapshotId: snapshot.ID, Sha256: snapshot.SHA256, CapturedAt: timestamppb.New(snapshot.CapturedAt),
		Source: &researchv1.CatalogSource{
			Catalog: source.Catalog, ExternalId: source.ExternalID, PageUrl: source.PageURL, DataUrl: source.DataURL,
			Title: source.Title, Statement: source.Statement, Format: source.Format, Status: source.Status,
			Substatus: source.Substatus, Announced: source.Announced, Collection: source.Collection,
			Reference: source.Reference, UpstreamCommit: source.UpstreamCommit, DefinitionsUrl: source.DefinitionsURL,
			Definitions: definitions,
		},
	}
}

func reviewProto(review *research.StatementReview) *researchv1.StatementReview {
	if review == nil {
		return nil
	}
	return &researchv1.StatementReview{
		ProblemId: review.ProblemID, SourceSnapshotId: review.SourceSnapshotID, SourceSha256: review.SourceSHA256,
		StatementSha256: review.StatementSHA256, TargetSha256: review.TargetSHA256, Reviewer: review.Reviewer,
		Notes: review.Notes, ReviewedAt: timestamppb.New(review.ReviewedAt),
	}
}
