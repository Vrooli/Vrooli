package capture

import (
	"context"
	"encoding/hex"
	"errors"
	"net/url"
	"strings"

	"connectrpc.com/connect"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/capture"

	"nutrition-planner/internal/assistance"
	"nutrition-planner/internal/jobs"
)

func (h *handler) StageMealImport(ctx context.Context, req *connect.Request[v1.StageMealImportRequest]) (*connect.Response[v1.MealImport], error) {
	workspaceID := req.Msg.GetWorkspaceId()
	if err := h.scope(ctx, workspaceID); err != nil {
		return nil, err
	}
	var source assistance.ImportSource
	var err error
	switch mode := req.Msg.Source.(type) {
	case *v1.StageMealImportRequest_Url:
		address := strings.TrimSpace(mode.Url)
		parsed, parseErr := url.Parse(address)
		if address == "" || len(address) > 2048 || parseErr != nil || parsed.Hostname() == "" {
			return nil, rpcError(connect.CodeInvalidArgument, "Enter a recipe URL under 2,048 bytes.")
		}
		if parsed.User != nil {
			return nil, rpcError(connect.CodeInvalidArgument, "Remove credentials from the source URL before importing.")
		}
		source = assistance.ImportSource{Kind: "url", Name: address}
	case *v1.StageMealImportRequest_Attachment:
		source, err = assistance.AttachmentSource(mode.Attachment.GetFilename(), mode.Attachment.GetContent())
	case *v1.StageMealImportRequest_Notes:
		source, err = assistance.TextSource(mode.Notes)
	default:
		err = assistance.ErrInvalidImportSource
	}
	if errors.Is(err, assistance.ErrInvalidAttachment) {
		return nil, rpcError(connect.CodeInvalidArgument, "Choose a text, Markdown, PNG or JPEG file.")
	}
	if errors.Is(err, assistance.ErrInvalidImage) {
		return nil, rpcError(connect.CodeInvalidArgument, "Choose a readable PNG or JPEG up to 2 MB and 8 megapixels.")
	}
	if err != nil {
		return nil, rpcError(connect.CodeInvalidArgument, "Use non-empty UTF-8 notes under 24 KB.")
	}
	return importResponse(h.imports.Stage(ctx, workspaceID, source))
}

func (h *handler) GetMealImport(ctx context.Context, req *connect.Request[v1.MealImportRequest]) (*connect.Response[v1.MealImport], error) {
	if err := h.importScope(ctx, req.Msg); err != nil {
		return nil, err
	}
	return importResponse(h.imports.Get(ctx, req.Msg.GetWorkspaceId(), req.Msg.GetId()))
}

func (h *handler) RunMealImport(ctx context.Context, req *connect.Request[v1.MealImportRequest]) (*connect.Response[v1.MealImport], error) {
	if err := h.importScope(ctx, req.Msg); err != nil {
		return nil, err
	}
	return importResponse(h.imports.Run(ctx, req.Msg.GetWorkspaceId(), req.Msg.GetId(), int(req.Msg.GetExpectedAttempts())))
}

func (h *handler) CancelMealImport(ctx context.Context, req *connect.Request[v1.MealImportRequest]) (*connect.Response[v1.MealImport], error) {
	if err := h.importScope(ctx, req.Msg); err != nil {
		return nil, err
	}
	return importResponse(h.imports.Cancel(ctx, req.Msg.GetWorkspaceId(), req.Msg.GetId(), int(req.Msg.GetExpectedAttempts())))
}

func (h *handler) importScope(ctx context.Context, req *v1.MealImportRequest) error {
	if err := h.scope(ctx, req.GetWorkspaceId()); err != nil {
		return err
	}
	raw, err := hex.DecodeString(req.GetId())
	if err != nil || len(raw) != 32 || req.GetExpectedAttempts() < 0 {
		return rpcError(connect.CodeInvalidArgument, "Select a valid recipe import.")
	}
	return nil
}

func importResponse(job assistance.ImportJob, err error) (*connect.Response[v1.MealImport], error) {
	switch {
	case errors.Is(err, assistance.ErrImportNotFound):
		return nil, rpcError(connect.CodeNotFound, "This recipe import could not be found.")
	case errors.Is(err, assistance.ErrImportBusy):
		return nil, rpcError(connect.CodeResourceExhausted, "Recipe imports are busy. Try again in a moment.")
	case err != nil:
		return nil, rpcError(connect.CodeInternal, "The recipe import could not be updated.")
	}
	result := job.Result
	out := &v1.MealImport{
		Id: job.ID, State: string(job.State), SourceKind: job.Source.Kind, SourceName: job.Source.Name,
		OriginalText: result.OriginalText, FinalUrl: result.FinalURL, ObservedAt: result.ObservedAt,
		Attempts:  int32(job.Attempts), // #nosec G115 -- import store and worker enforce int32 bounds.
		ErrorCode: job.ErrorCode, SourceDigest: result.SourceDigest,
		Instructions: result.Instructions,
	}
	if out.OriginalText == "" {
		out.OriginalText = job.Source.Text
	}
	if job.State == jobs.WaitingForReview {
		out.Proposal = &v1.ExtractMealResponse{
			Name: result.Proposal.Name, Questions: result.Proposal.Questions,
			SourceId: result.SourceDigest, SchemaVersion: assistance.CurrentSchemaVersion,
		}
		for _, line := range result.Proposal.Ingredients {
			out.Proposal.Ingredients = append(out.Proposal.Ingredients, &v1.MealIngredientCandidate{SourceLine: line})
		}
	}
	return connect.NewResponse(out), nil
}
