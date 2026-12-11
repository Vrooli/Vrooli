package transport

import (
	"context"
	"fmt"

	"connectrpc.com/connect"
	researchv1 "github.com/vrooli/vrooli/packages/proto/gen/go/math-research/v1/research"
	"google.golang.org/protobuf/types/known/timestamppb"

	"math-research/internal/research"
)

func (h Handler) PreviewCatalogEntry(ctx context.Context, req *connect.Request[researchv1.PreviewCatalogEntryRequest]) (*connect.Response[researchv1.PreviewCatalogEntryResponse], error) {
	input := req.Msg
	if input.GetSkipPriority() {
		if len(input.GetAdditionalPriorityQueries()) != 0 {
			return nil, connectError(fmt.Errorf("%w: priority queries require the priority preview", research.ErrInvalid))
		}
		snapshot, err := h.Service.PreviewCatalogEntry(ctx, input.Catalog, input.ExternalId, input.AdditionalDefinitionIds)
		if err != nil {
			return nil, connectError(err)
		}
		return connect.NewResponse(&researchv1.PreviewCatalogEntryResponse{Snapshot: snapshotProto(snapshot)}), nil
	}
	snapshot, priority, err := h.Service.PreviewCatalogEntryWithPriority(ctx, input.Catalog, input.ExternalId, input.AdditionalDefinitionIds, input.AdditionalPriorityQueries)
	if err != nil {
		return nil, connectError(err)
	}
	response := snapshotProto(snapshot)
	response.PriorityCheck = priorityCheckProto(priority.Palomar)
	response.GithubPriorityCheck = priorityCheckProto(priority.GitHub)
	return connect.NewResponse(&researchv1.PreviewCatalogEntryResponse{Snapshot: response}), nil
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

func (h Handler) SearchCatalogPriority(ctx context.Context, req *connect.Request[researchv1.SearchCatalogPriorityRequest]) (*connect.Response[researchv1.SearchCatalogPriorityResponse], error) {
	snapshot, priority, err := h.Service.SearchCatalogPriority(ctx, req.Msg.GetSnapshotId(), req.Msg.GetPublicQueries())
	if err != nil {
		return nil, connectError(err)
	}
	response := snapshotProto(snapshot)
	response.PriorityCheck = priorityCheckProto(priority.Palomar)
	response.GithubPriorityCheck = priorityCheckProto(priority.GitHub)
	return connect.NewResponse(&researchv1.SearchCatalogPriorityResponse{Snapshot: response}), nil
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
	var verification *researchv1.CatalogVerification
	if value := source.Verification; value != nil {
		verification = &researchv1.CatalogVerification{
			Tier: value.Tier, Adapter: value.Adapter, Criteria: value.Criteria, Metric: value.Metric, Verifier: value.Verifier,
		}
	}
	references := make([]*researchv1.CatalogReference, 0, len(source.References))
	for _, value := range source.References {
		references = append(references, &researchv1.CatalogReference{Label: value.Label, Url: value.URL})
	}
	related := make([]*researchv1.CatalogRelatedRecord, 0, len(source.RelatedRecords))
	for _, value := range source.RelatedRecords {
		related = append(related, &researchv1.CatalogRelatedRecord{
			Id: value.ID, Relationship: value.Relationship, Title: value.Title, Description: value.Description,
			Status: value.Status, RecordUrl: value.RecordURL, ReportSha256: value.ReportSHA256,
		})
	}
	return &researchv1.CatalogSnapshot{
		SnapshotId: snapshot.ID, Sha256: snapshot.SHA256, CapturedAt: timestamppb.New(snapshot.CapturedAt),
		Source: &researchv1.CatalogSource{
			Catalog: source.Catalog, ExternalId: source.ExternalID, PageUrl: source.PageURL, DataUrl: source.DataURL,
			Title: source.Title, Statement: source.Statement, Format: source.Format, Status: source.Status,
			Substatus: source.Substatus, Announced: source.Announced, Collection: source.Collection,
			Reference: source.Reference, UpstreamCommit: source.UpstreamCommit, DefinitionsUrl: source.DefinitionsURL,
			Definitions: definitions, Verification: verification, References: references, RelatedRecords: related,
		},
	}
}

func priorityCheckProto(check research.CatalogPriorityCheck) *researchv1.CatalogPriorityCheck {
	queries := make([]*researchv1.CatalogPriorityQuery, 0, len(check.Queries))
	for _, query := range check.Queries {
		queries = append(queries, &researchv1.CatalogPriorityQuery{
			Text: query.Text, Revision: query.Revision, Complete: query.Complete, Issue: query.Issue, Kind: query.Kind,
		})
	}
	candidates := make([]*researchv1.CatalogPriorityCandidate, 0, len(check.Candidates))
	for _, hit := range check.Candidates {
		candidates = append(candidates, &researchv1.CatalogPriorityCandidate{
			Id: hit.ID, RecordUrl: hit.RecordURL, Title: hit.Title, Abstract: hit.Abstract,
			RegistryStatus: hit.RegistryStatus, PublishedAt: hit.PublishedAt,
			TheoremNames: hit.TheoremNames, MatchedQueries: hit.MatchedQueries, Kind: hit.Kind,
			Version: hit.Version, PublicationStatus: hit.PublicationStatus,
		})
	}
	return &researchv1.CatalogPriorityCheck{
		Status: check.Status, Complete: check.Complete, CheckedAt: timestamppb.New(check.CheckedAt),
		SearchUrl: check.SearchURL, Queries: queries, Candidates: candidates,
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
