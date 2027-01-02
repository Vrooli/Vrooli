package recipe

import (
	"context"
	"errors"
	"log"
	"time"

	"connectrpc.com/connect"

	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/recipe"
	"google.golang.org/protobuf/types/known/timestamppb"

	foodcatalog "nutrition-planner/internal/catalog"
	internal "nutrition-planner/internal/recipe"
	workspace "nutrition-planner/internal/workspace"
)

type connectHandler struct {
	s           internal.CollectionService
	ws          workspace.Service
	foods       foodcatalog.Repository
	logger      *log.Logger
	saveStarter saveStarterRecipe
}

func (h *connectHandler) withCatalog(repo foodcatalog.Repository) *connectHandler {
	h.foods = repo
	return h
}

func (h *connectHandler) resolveIngredients(ctx context.Context, workspaceID string, ingredients []internal.Ingredient) ([]internal.Ingredient, error) {
	if h.foods == nil || len(ingredients) == 0 {
		return ingredients, nil
	}
	revisions, err := h.foods.List(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	for i := range ingredients {
		if ingredients[i].CatalogRevisionID != "" || ingredients[i].CatalogRevision > 0 {
			continue
		}
		if match, ok := foodcatalog.MatchIngredient(ingredients[i].Name, ingredients[i].Preparation, revisions); ok {
			ingredients[i].CatalogRevisionID = match.ID
			ingredients[i].CatalogRevision = match.Revision
		}
	}
	return ingredients, nil
}

func NewConnectHandler(s internal.CollectionService, ws workspace.Service, l *log.Logger) *connectHandler {
	if l == nil {
		l = log.Default()
	}
	return &connectHandler{s: s, ws: ws, logger: l}
}

func actor(ctx context.Context) (string, error) {
	ownerSubject := workspace.LocalOwnerSubject
	return ownerSubject, nil
}

func (h *connectHandler) scope(ctx context.Context, workspaceID string) (string, error) {
	owner, e := actor(ctx)
	if e != nil {
		return "", e
	}
	if workspaceID == "" {
		return "", connect.NewError(connect.CodeInvalidArgument, errors.New("workspace_id is required"))
	}
	_, e = h.ws.Get(ctx, workspaceID, owner)
	if e != nil {
		var nf workspace.ErrNotFound
		if errors.As(e, &nf) {
			return "", connect.NewError(connect.CodeNotFound, e)
		}
		var f workspace.ErrForbidden
		if errors.As(e, &f) {
			return "", connect.NewError(connect.CodePermissionDenied, e)
		}
		return "", connect.NewError(connect.CodeInternal, e)
	}
	return workspaceID, nil
}

func (h *connectHandler) ListRecipes(ctx context.Context, q *connect.Request[v1.ListRecipesRequest]) (*connect.Response[v1.ListRecipesResponse], error) {
	w, e := h.scope(ctx, q.Msg.WorkspaceId)
	if e != nil {
		return nil, e
	}
	items, e := h.s.List(ctx, w)
	if e != nil {
		return nil, connect.NewError(connect.CodeInternal, e)
	}
	out := &v1.ListRecipesResponse{Recipes: make([]*v1.Recipe, 0, len(items))}
	for _, r := range items {
		out.Recipes = append(out.Recipes, toProto(r))
	}
	return connect.NewResponse(out), nil
}

func (h *connectHandler) CreateRecipe(ctx context.Context, q *connect.Request[v1.CreateRecipeRequest]) (*connect.Response[v1.CreateRecipeResponse], error) {
	w, e := h.scope(ctx, q.Msg.WorkspaceId)
	if e != nil {
		return nil, e
	}
	ingredients, e := h.resolveIngredients(ctx, w, fromProtoIngredients(q.Msg.Ingredients))
	if e != nil {
		return nil, connect.NewError(connect.CodeInternal, e)
	}
	r, e := h.s.Create(ctx, internal.CreateInput{WorkspaceID: w, Name: q.Msg.Name, Notes: q.Msg.Notes, SourceURL: q.Msg.SourceUrl, SourceType: q.Msg.SourceType, OriginalText: q.Msg.OriginalText, IdempotencyKey: q.Msg.IdempotencyKey, Methods: fromProtoMethods(q.Msg.Methods), Groups: q.Msg.Groups, RequiredAppliances: q.Msg.RequiredAppliances, AllergenEvidence: q.Msg.AllergenEvidence, CanonicalYield: q.Msg.CanonicalYield, ServingUnit: q.Msg.ServingUnit, Ingredients: ingredients, MealSlots: q.Msg.MealSlots, SaveDraft: q.Msg.SaveDraft, Composition: fromProtoComposition(q.Msg.Composition)})
	if e != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, e)
	}
	return connect.NewResponse(&v1.CreateRecipeResponse{Recipe: toProto(r)}), nil
}

func (h *connectHandler) GetRecipe(ctx context.Context, q *connect.Request[v1.GetRecipeRequest]) (*connect.Response[v1.GetRecipeResponse], error) {
	w, e := h.scope(ctx, q.Msg.WorkspaceId)
	if e != nil {
		return nil, e
	}
	r, e := h.s.Get(ctx, q.Msg.Id, w)
	if e != nil {
		var nf internal.ErrNotFound
		if errors.As(e, &nf) {
			return nil, connect.NewError(connect.CodeNotFound, e)
		}
		var f internal.ErrForbidden
		if errors.As(e, &f) {
			return nil, connect.NewError(connect.CodePermissionDenied, e)
		}
		return nil, connect.NewError(connect.CodeInternal, e)
	}
	return connect.NewResponse(&v1.GetRecipeResponse{Recipe: toProto(r)}), nil
}

func (h *connectHandler) GetRecipeRevision(ctx context.Context, q *connect.Request[v1.GetRecipeRevisionRequest]) (*connect.Response[v1.GetRecipeRevisionResponse], error) {
	w, e := h.scope(ctx, q.Msg.WorkspaceId)
	if e != nil {
		return nil, e
	}
	if q.Msg.Revision < 1 {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("revision must be positive"))
	}
	r, e := h.s.GetRevision(ctx, q.Msg.Id, w, q.Msg.Revision)
	if e != nil {
		var nf internal.ErrNotFound
		if errors.As(e, &nf) {
			return nil, connect.NewError(connect.CodeNotFound, e)
		}
		var f internal.ErrForbidden
		if errors.As(e, &f) {
			return nil, connect.NewError(connect.CodePermissionDenied, e)
		}
		return nil, connect.NewError(connect.CodeInternal, e)
	}
	return connect.NewResponse(&v1.GetRecipeRevisionResponse{Recipe: toProto(r)}), nil
}

func (h *connectHandler) UpdateRecipe(ctx context.Context, q *connect.Request[v1.UpdateRecipeRequest]) (*connect.Response[v1.UpdateRecipeResponse], error) {
	w, e := h.scope(ctx, q.Msg.WorkspaceId)
	if e != nil {
		return nil, e
	}
	var mealSlots []string
	if q.Msg.MealSlots != nil {
		mealSlots = append([]string{}, q.Msg.MealSlots.Values...)
	}
	var draftUpdatedAt *time.Time
	if q.Msg.DraftUpdatedAt != nil {
		if err := q.Msg.DraftUpdatedAt.CheckValid(); err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, err)
		}
		value := q.Msg.DraftUpdatedAt.AsTime()
		draftUpdatedAt = &value
	}
	ingredients, e := h.resolveIngredients(ctx, w, fromProtoIngredients(q.Msg.Ingredients))
	if e != nil {
		return nil, connect.NewError(connect.CodeInternal, e)
	}
	r, e := h.s.Update(ctx, internal.UpdateInput{WorkspaceID: w, ID: q.Msg.Id, ExpectedRevision: q.Msg.ExpectedRevision, Name: q.Msg.Name, Notes: q.Msg.Notes, SourceURL: q.Msg.SourceUrl, SourceType: q.Msg.SourceType, OriginalText: q.Msg.OriginalText, IdempotencyKey: q.Msg.IdempotencyKey, Methods: fromProtoMethods(q.Msg.Methods), Groups: q.Msg.Groups, RequiredAppliances: q.Msg.RequiredAppliances, AllergenEvidence: q.Msg.AllergenEvidence, CanonicalYield: q.Msg.CanonicalYield, ServingUnit: q.Msg.ServingUnit, Ingredients: ingredients, MealSlots: mealSlots, DraftUpdatedAt: draftUpdatedAt, PublishDraft: q.Msg.PublishDraft})
	if e != nil {
		var c internal.ErrConflict
		var draftConflict internal.ErrDraftConflict
		if errors.As(e, &c) || errors.As(e, &draftConflict) {
			return nil, connect.NewError(connect.CodeAborted, e)
		}
		return nil, connect.NewError(connect.CodeInvalidArgument, e)
	}
	return connect.NewResponse(&v1.UpdateRecipeResponse{Recipe: toProto(r)}), nil
}

func CuratedSourceMessage(source *internal.CuratedSource) *v1.CuratedRecipeSource {
	if source == nil {
		return nil
	}
	return &v1.CuratedRecipeSource{Key: source.Key, Revision: source.Revision, Attribution: source.Attribution, Rights: source.Rights}
}

func toProto(r internal.Recipe) *v1.Recipe {
	var origin *v1.RecipeOrigin
	if r.AdaptedFrom.RecipeID != "" {
		origin = &v1.RecipeOrigin{RecipeId: r.AdaptedFrom.RecipeID, Revision: r.AdaptedFrom.Revision}
	}
	return &v1.Recipe{Favorite: r.Favorite, Archived: r.Archived, AdaptedFrom: origin, CuratedSource: CuratedSourceMessage(r.CuratedSource), Id: r.ID, Revision: r.Revision, Name: r.Name, Notes: r.Notes, SourceUrl: r.SourceURL, SourceType: r.SourceType, OriginalText: r.OriginalText, Status: r.Status, CreatedAt: timestamppb.New(r.CreatedAt), UpdatedAt: timestamppb.New(r.UpdatedAt), Methods: toProtoMethods(r.Methods), Groups: r.Groups, RequiredAppliances: r.RequiredAppliances, AllergenEvidence: r.AllergenEvidence, CanonicalYield: r.CanonicalYield, ServingUnit: r.ServingUnit, Ingredients: toProtoIngredients(r.Ingredients), MealSlots: r.MealSlots}
}

func fromProtoIngredients(items []*v1.RecipeIngredient) []internal.Ingredient {
	out := make([]internal.Ingredient, 0, len(items))
	for _, item := range items {
		if item != nil {
			out = append(out, internal.Ingredient{ID: item.Id, Name: item.Name, Amount: item.Amount, Unit: item.Unit, Discrete: item.Discrete, Preparation: item.Preparation, CatalogRevisionID: item.CatalogRevisionId, CatalogRevision: item.CatalogRevision})
		}
	}
	return out
}

func toProtoIngredients(items []internal.Ingredient) []*v1.RecipeIngredient {
	out := make([]*v1.RecipeIngredient, 0, len(items))
	for _, item := range items {
		out = append(out, &v1.RecipeIngredient{Id: item.ID, Name: item.Name, Amount: item.Amount, Unit: item.Unit, Discrete: item.Discrete, Preparation: item.Preparation, CatalogRevisionId: item.CatalogRevisionID, CatalogRevision: item.CatalogRevision})
	}
	return out
}

func fromProtoMethods(methods []*v1.RecipeMethod) []internal.Method {
	out := make([]internal.Method, 0, len(methods))
	for _, method := range methods {
		if method == nil {
			continue
		}
		m := internal.Method{
			ID: method.Id, Name: method.Name, PreparationMode: method.PreparationMode,
			RequiredAppliances: method.RequiredAppliances, RequiredCookware: method.RequiredCookware,
			RequiredTools: method.RequiredTools, RequiredDeviceFunctions: method.RequiredDeviceFunctions,
			Batchable: method.Batchable, ReheatMinutes: method.ReheatMinutes, MaxBatchServings: method.MaxBatchServings,
			Steps: make([]internal.MethodStep, 0, len(method.Steps)),
		}
		for _, step := range method.Steps {
			if step != nil {
				converted := internal.MethodStep{ID: step.Id, Instruction: step.Instruction, DependsOn: step.DependsOn, Inputs: step.Inputs, Outputs: step.Outputs, Equipment: step.Equipment, Settings: step.Settings, Title: step.Title, ActiveMinutes: step.ActiveMinutes, PassiveMinutes: step.PassiveMinutes}
				for _, allocation := range step.Allocations {
					if allocation != nil {
						converted.Allocations = append(converted.Allocations, internal.IngredientAllocation{IngredientID: allocation.IngredientId, Amount: allocation.Amount})
					}
				}
				m.Steps = append(m.Steps, converted)
			}
		}
		out = append(out, m)
	}
	return out
}

func toProtoMethods(methods []internal.Method) []*v1.RecipeMethod {
	out := make([]*v1.RecipeMethod, 0, len(methods))
	for _, method := range methods {
		m := &v1.RecipeMethod{
			Id: method.ID, Name: method.Name, PreparationMode: method.PreparationMode,
			RequiredAppliances: method.RequiredAppliances, RequiredCookware: method.RequiredCookware,
			RequiredTools: method.RequiredTools, RequiredDeviceFunctions: method.RequiredDeviceFunctions,
			Batchable: method.Batchable, ReheatMinutes: method.ReheatMinutes, MaxBatchServings: method.MaxBatchServings,
			Composition: toProtoComposition(method.Composition),
			Steps:       make([]*v1.RecipeStep, 0, len(method.Steps)),
		}
		for _, step := range method.Steps {
			converted := &v1.RecipeStep{Id: step.ID, Instruction: step.Instruction, DependsOn: step.DependsOn, Inputs: step.Inputs, Outputs: step.Outputs, Equipment: step.Equipment, Settings: step.Settings, Title: step.Title, ActiveMinutes: step.ActiveMinutes, PassiveMinutes: step.PassiveMinutes}
			for _, allocation := range step.Allocations {
				converted.Allocations = append(converted.Allocations, &v1.RecipeIngredientAllocation{IngredientId: allocation.IngredientID, Amount: allocation.Amount})
			}
			m.Steps = append(m.Steps, converted)
		}
		out = append(out, m)
	}
	return out
}

func fromProtoComposition(input *v1.MealComposition) *internal.MealComposition {
	if input == nil {
		return nil
	}
	out := &internal.MealComposition{Family: input.Family, AssemblyInstruction: input.AssemblyInstruction}
	for _, choice := range input.Choices {
		source := choice.GetSource()
		out.Choices = append(out.Choices, internal.ComponentChoice{
			Slot: choice.GetSlot(), MethodID: choice.GetMethodId(), Servings: choice.GetServings(),
			Source: internal.Origin{RecipeID: source.GetRecipeId(), Revision: source.GetRevision()},
		})
	}
	return out
}

func toProtoComposition(input *internal.MealComposition) *v1.MealComposition {
	if input == nil {
		return nil
	}
	out := &v1.MealComposition{Family: input.Family, AssemblyInstruction: input.AssemblyInstruction}
	for _, choice := range input.Choices {
		out.Choices = append(out.Choices, &v1.ComponentChoice{
			Slot: choice.Slot, MethodId: choice.MethodID, Servings: choice.Servings, SourceName: choice.SourceName,
			Source: &v1.RecipeOrigin{RecipeId: choice.Source.RecipeID, Revision: choice.Source.Revision},
		})
	}
	return out
}
