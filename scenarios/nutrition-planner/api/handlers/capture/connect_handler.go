package capture

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"strings"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/schedule"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/capture"

	cataloghandler "nutrition-planner/handlers/catalog"
	"nutrition-planner/internal/assistance"
	"nutrition-planner/internal/catalog"
	"nutrition-planner/internal/providers"
	"nutrition-planner/internal/workspace"
)

type handler struct {
	workspaces workspace.Service
	catalog    catalog.Repository
	nutrition  providers.NutritionCatalog
	extractor  assistance.Extractor
	extracting chan struct{}
	clock      schedule.Clock
	reviewKey  [32]byte
	imports    *assistance.ImportService
}

func newHandler(ws workspace.Service, repo catalog.Repository, nutrition providers.NutritionCatalog, extractor assistance.Extractor, clock schedule.Clock) *handler {
	return &handler{
		workspaces: ws, catalog: repo, nutrition: nutrition, extractor: extractor, clock: clock,
		reviewKey: newReviewKey(), extracting: make(chan struct{}, 1),
	}
}

func (h *handler) scope(ctx context.Context, id string) error {
	if id == "" {
		return rpcError(connect.CodeInvalidArgument, "Workspace is required.")
	}
	_, err := h.workspaces.Get(ctx, id, workspace.LocalOwnerSubject)
	var missing workspace.ErrNotFound
	var forbidden workspace.ErrForbidden
	switch {
	case errors.As(err, &missing):
		return rpcError(connect.CodeNotFound, "Workspace not found.")
	case errors.As(err, &forbidden):
		return rpcError(connect.CodePermissionDenied, "Workspace is unavailable.")
	case err != nil:
		return rpcError(connect.CodeInternal, "Workspace could not be loaded.")
	default:
		return nil
	}
}

func (h *handler) GetCaptureCapabilities(ctx context.Context, req *connect.Request[v1.GetCaptureCapabilitiesRequest]) (*connect.Response[v1.GetCaptureCapabilitiesResponse], error) {
	if err := h.scope(ctx, req.Msg.GetWorkspaceId()); err != nil {
		return nil, err
	}
	return connect.NewResponse(&v1.GetCaptureCapabilitiesResponse{
		Nutrition:  capability(h.nutrition != nil, "USDA search is unavailable until FoodData Central is configured."),
		Assistance: capability(h.extractor != nil, "Local extraction is unavailable. You can save your notes directly."),
	}), nil
}

func capability(configured bool, reason string) *v1.CaptureCapability {
	if configured {
		return &v1.CaptureCapability{State: "configured"}
	}
	return &v1.CaptureCapability{State: "not_configured", Reason: reason}
}

func (h *handler) SearchFoods(ctx context.Context, req *connect.Request[v1.SearchFoodsRequest]) (*connect.Response[v1.SearchFoodsResponse], error) {
	if err := h.scope(ctx, req.Msg.GetWorkspaceId()); err != nil {
		return nil, err
	}
	query := strings.TrimSpace(req.Msg.GetQuery())
	if len(query) < 2 || len(query) > 160 {
		return nil, rpcError(connect.CodeInvalidArgument, "Enter a food name between 2 and 160 bytes.")
	}
	if h.nutrition == nil {
		return nil, foodProviderError(providers.ErrNotConfigured)
	}
	matches, err := h.nutrition.Search(ctx, providers.NutritionSearchQuery{Query: query})
	if err != nil {
		return nil, foodProviderError(err)
	}
	out := &v1.SearchFoodsResponse{}
	seen := make(map[string]bool)
	for _, match := range matches {
		if !seen[match.SourceID] {
			out.Matches = append(out.Matches, &v1.FoodMatch{SourceId: match.SourceID, Name: match.Name, Brand: match.ProductName, DataType: match.DataType})
			seen[match.SourceID] = true
		}
	}
	return connect.NewResponse(out), nil
}

func (h *handler) ExtractMeal(ctx context.Context, req *connect.Request[v1.ExtractMealRequest]) (*connect.Response[v1.ExtractMealResponse], error) {
	if err := h.scope(ctx, req.Msg.GetWorkspaceId()); err != nil {
		return nil, err
	}
	source := req.Msg.GetSourceText()
	if strings.TrimSpace(source) == "" || len(source) > assistance.MaxSourceBytes {
		return nil, rpcError(connect.CodeInvalidArgument, "Paste non-empty meal notes under 24 KB.")
	}
	if h.extractor == nil {
		return nil, rpcError(connect.CodeFailedPrecondition, "Local extraction is unavailable. You can save your notes directly.")
	}
	// A single local extraction can be in flight. Manual work remains responsive
	// while the optional model is occupied, and repeated clicks never queue jobs.
	select {
	case h.extracting <- struct{}{}:
		defer func() { <-h.extracting }()
	default:
		return nil, rpcError(connect.CodeResourceExhausted, "Local extraction is busy. Try again in a moment, or save your notes directly.")
	}
	proposal, err := h.extractor.Extract(ctx, source)
	if errors.Is(err, assistance.ErrInvalidProposal) {
		return nil, rpcError(connect.CodeDataLoss, "Local extraction returned an invalid proposal. Your notes are still available.")
	}
	if err != nil {
		return nil, rpcError(connect.CodeUnavailable, "Local extraction is unavailable. You can save your notes directly.")
	}
	digest := sha256.Sum256([]byte(source))
	out := &v1.ExtractMealResponse{
		Name: proposal.Name, Questions: proposal.Questions,
		SourceId: fmt.Sprintf("sha256:%x", digest), SchemaVersion: assistance.CurrentSchemaVersion,
	}
	for _, ingredient := range proposal.Ingredients {
		out.Ingredients = append(out.Ingredients, &v1.MealIngredientCandidate{SourceLine: ingredient})
	}
	return connect.NewResponse(out), nil
}

func (h *handler) ReviewFood(ctx context.Context, req *connect.Request[v1.ReviewFoodRequest]) (*connect.Response[v1.ReviewFoodResponse], error) {
	workspaceID := req.Msg.GetWorkspaceId()
	if err := h.scope(ctx, workspaceID); err != nil {
		return nil, err
	}
	if h.nutrition == nil {
		return nil, foodProviderError(providers.ErrNotConfigured)
	}
	source, err := h.nutrition.Detail(ctx, providers.NutritionQuery{FoodID: req.Msg.GetSourceId()})
	if err != nil {
		return nil, foodProviderError(err)
	}
	revision, err := foodRevision(workspaceID, source)
	if err != nil {
		return nil, rpcError(connect.CodeFailedPrecondition, "This food has no supported nutrient evidence to save.")
	}
	token, err := h.signReview(ctx, revision)
	if err != nil {
		return nil, rpcError(connect.CodeInternal, "Food review could not be prepared.")
	}
	warnings := []string{"Missing nutrients and allergen evidence remain unknown."}
	return connect.NewResponse(&v1.ReviewFoodResponse{
		ReviewId: token, Candidate: cataloghandler.ToProto(revision),
		ObservedAt: source.ObservedAt, SourceVersion: source.SourceVersion, DataType: source.DataType, Warnings: warnings,
	}), nil
}

func (h *handler) SaveFood(ctx context.Context, req *connect.Request[v1.SaveFoodRequest]) (*connect.Response[v1.SaveFoodResponse], error) {
	workspaceID := req.Msg.GetWorkspaceId()
	if err := h.scope(ctx, workspaceID); err != nil {
		return nil, err
	}
	saved, err := h.saveReview(ctx, workspaceID, req.Msg.GetReviewId())
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&v1.SaveFoodResponse{Revision: cataloghandler.ToProto(saved)}), nil
}

func rpcError(code connect.Code, message string) error {
	return connect.NewError(code, errors.New(message))
}

func foodProviderError(err error) error {
	switch {
	case errors.Is(err, providers.ErrNotConfigured):
		return rpcError(connect.CodeFailedPrecondition, "USDA search is unavailable until FoodData Central is configured.")
	case errors.Is(err, providers.ErrSourceNotFound):
		return rpcError(connect.CodeNotFound, "This food record could not be found.")
	case errors.Is(err, providers.ErrAccessDenied):
		return rpcError(connect.CodePermissionDenied, "FoodData Central denied access. Check the server configuration.")
	case errors.Is(err, providers.ErrRateLimited):
		return rpcError(connect.CodeResourceExhausted, "FoodData Central is limiting requests. Try again later.")
	default:
		return rpcError(connect.CodeUnavailable, "FoodData Central is temporarily unavailable.")
	}
}
