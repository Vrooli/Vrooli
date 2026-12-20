package portability

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/schedule"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/portability"
	"nutrition-planner/internal/catalog"
	internalCost "nutrition-planner/internal/cost"
	"nutrition-planner/internal/decimalx"
	"nutrition-planner/internal/inventory"
	internalNutrition "nutrition-planner/internal/nutrition"
	internalPlanning "nutrition-planner/internal/planning"
	"nutrition-planner/internal/portability"
	internalPortability "nutrition-planner/internal/portability"
	internalProfile "nutrition-planner/internal/profile"
	internalRecipe "nutrition-planner/internal/recipe"
	internalShopping "nutrition-planner/internal/shopping"
	internalSupplement "nutrition-planner/internal/supplement"
	internalWorkspace "nutrition-planner/internal/workspace"
)

type connectHandler struct {
	recipes     internalRecipe.Service
	workspaces  internalWorkspace.Service
	plans       internalPlanning.Repository
	shopping    internalShopping.Repository
	targets     internalNutrition.TargetRepository
	profiles    internalProfile.Service
	intakes     internalNutrition.IntakeRepository
	supplements internalSupplement.Repository
	restorer    internalPortability.Restorer
	coverage    *internalNutrition.CoverageService
	costs       internalCost.Repository
	projectPrep preparationProjector
	historyDB   database.SQLTxExecutor
	logger      *log.Logger
}

var errWorkspacePlanRecipeReferenceUnavailable = errors.New("workspace plan references an unavailable recipe")

func NewConnectHandler(recipes internalRecipe.Service, workspaces internalWorkspace.Service, plans internalPlanning.Repository, shoppingRepo internalShopping.Repository, logger *log.Logger) *connectHandler {
	return NewConnectHandlerWithRestorer(recipes, workspaces, plans, shoppingRepo, nil, logger)
}

func NewConnectHandlerWithRestorer(recipes internalRecipe.Service, workspaces internalWorkspace.Service, plans internalPlanning.Repository, shoppingRepo internalShopping.Repository, restorer internalPortability.Restorer, logger *log.Logger) *connectHandler {
	return NewConnectHandlerWithDomains(recipes, workspaces, plans, shoppingRepo, nil, restorer, logger)
}

func NewConnectHandlerWithDomains(recipes internalRecipe.Service, workspaces internalWorkspace.Service, plans internalPlanning.Repository, shoppingRepo internalShopping.Repository, targets internalNutrition.TargetRepository, restorer internalPortability.Restorer, logger *log.Logger) *connectHandler {
	return NewConnectHandlerWithProfile(recipes, workspaces, plans, shoppingRepo, targets, nil, restorer, logger)
}

func NewConnectHandlerWithProfile(recipes internalRecipe.Service, workspaces internalWorkspace.Service, plans internalPlanning.Repository, shoppingRepo internalShopping.Repository, targets internalNutrition.TargetRepository, profiles internalProfile.Service, restorer internalPortability.Restorer, logger *log.Logger) *connectHandler {
	return NewConnectHandlerWithIntake(recipes, workspaces, plans, shoppingRepo, targets, profiles, nil, restorer, logger)
}

func NewConnectHandlerWithIntake(recipes internalRecipe.Service, workspaces internalWorkspace.Service, plans internalPlanning.Repository, shoppingRepo internalShopping.Repository, targets internalNutrition.TargetRepository, profiles internalProfile.Service, intakes internalNutrition.IntakeRepository, restorer internalPortability.Restorer, logger *log.Logger) *connectHandler {
	return NewConnectHandlerWithSchedules(recipes, workspaces, plans, shoppingRepo, targets, profiles, intakes, nil, restorer, logger)
}

func NewConnectHandlerWithSchedules(recipes internalRecipe.Service, workspaces internalWorkspace.Service, plans internalPlanning.Repository, shoppingRepo internalShopping.Repository, targets internalNutrition.TargetRepository, profiles internalProfile.Service, intakes internalNutrition.IntakeRepository, supplements internalSupplement.Repository, restorer internalPortability.Restorer, logger *log.Logger) *connectHandler {
	if logger == nil {
		logger = log.Default()
	}
	return &connectHandler{recipes: recipes, workspaces: workspaces, plans: plans, shopping: shoppingRepo, targets: targets, profiles: profiles, intakes: intakes, supplements: supplements, restorer: restorer, logger: logger}
}

func (h *connectHandler) groceryDemand(ctx context.Context, workspaceID string, draft internalPlanning.Draft) (internalPlanning.Draft, error) {
	var stock inventory.Repository
	if h.historyDB != nil {
		stock = inventory.NewSQLiteRepository(h.historyDB)
	}
	return internalShopping.PurchaseDemand(ctx, workspaceID, draft, stock)
}

func (h *connectHandler) groceryExportLines(ctx context.Context, workspaceID string, demand internalPlanning.Draft, fromDate, toDate string) ([]internalShopping.Line, map[string]bool, error) {
	checked, err := h.shopping.Checked(ctx, workspaceID)
	if err != nil {
		return nil, nil, err
	}
	evidence := internalShopping.Evidence{}
	if h.historyDB != nil && h.costs != nil {
		evidence = internalShopping.Evidence{Inventory: inventory.NewSQLiteRepository(h.historyDB), Costs: h.costs, Now: time.Now}
	}
	lines, _, _, err := internalShopping.ProjectDemand(ctx, h.recipes, workspaceID, demand, checked, fromDate, toDate, evidence)
	return lines, checked, err
}

func (h *connectHandler) ExportGroceriesCSV(ctx context.Context, req *connect.Request[v1.ExportGroceriesCSVRequest]) (*connect.Response[v1.ExportGroceriesCSVResponse], error) {
	ownerSubject := internalWorkspace.LocalOwnerSubject
	if req.Msg.WorkspaceId == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("workspace_id is required"))
	}
	if _, err := h.workspaces.Get(ctx, req.Msg.WorkspaceId, ownerSubject); err != nil {
		var nf internalWorkspace.ErrNotFound
		if errors.As(err, &nf) {
			return nil, connect.NewError(connect.CodeNotFound, err)
		}
		var forbidden internalWorkspace.ErrForbidden
		if errors.As(err, &forbidden) {
			return nil, connect.NewError(connect.CodePermissionDenied, err)
		}
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	revision, raw, err := h.plans.Get(ctx, req.Msg.WorkspaceId)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	if req.Msg.ExpectedRevision >= 0 && req.Msg.ExpectedRevision != revision {
		return nil, connect.NewError(connect.CodeAborted, errors.New("plan revision is stale"))
	}
	var draft internalPlanning.Draft
	if raw != "" {
		if err := json.Unmarshal([]byte(raw), &draft); err != nil {
			return nil, connect.NewError(connect.CodeInternal, err)
		}
	}
	draft, err = h.groceryDemand(ctx, req.Msg.WorkspaceId, draft)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	lines, checked, err := h.groceryExportLines(ctx, req.Msg.WorkspaceId, draft, "", "")
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	manual, err := h.shopping.ManualList(ctx, req.Msg.WorkspaceId)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	lines = append(lines, manual.Active...)
	manual.Aisles.Sort(lines)
	for i := range lines {
		lines[i].Checked = checked[lines[i].Key]
	}
	content, err := internalPortability.GroceriesCSV(lines)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	return connect.NewResponse(&v1.ExportGroceriesCSVResponse{Filename: "daily-groceries.csv", ContentCsv: string(content), Revision: revision}), nil
}

func (h *connectHandler) ExportRecipes(ctx context.Context, req *connect.Request[v1.ExportRecipesRequest]) (*connect.Response[v1.ExportRecipesResponse], error) {
	ownerSubject := internalWorkspace.LocalOwnerSubject
	if req.Msg.WorkspaceId == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("workspace_id is required"))
	}
	if _, err := h.workspaces.Get(ctx, req.Msg.WorkspaceId, ownerSubject); err != nil {
		var nf internalWorkspace.ErrNotFound
		if errors.As(err, &nf) {
			return nil, connect.NewError(connect.CodeNotFound, err)
		}
		var forbidden internalWorkspace.ErrForbidden
		if errors.As(err, &forbidden) {
			return nil, connect.NewError(connect.CodePermissionDenied, err)
		}
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	items, err := h.recipes.List(ctx, req.Msg.WorkspaceId)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	history, err := recipeHistory(ctx, h.recipes, req.Msg.WorkspaceId, items)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	content, err := portability.RecipesWithHistory(items, history)
	if err != nil {
		h.logger.Printf("recipe export: %v", err)
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	return connect.NewResponse(&v1.ExportRecipesResponse{Format: "daily.recipes", SchemaVersion: 2, ContentJson: string(content), Omissions: []string{"nutrition", "cost"}}), nil
}

func (h *connectHandler) ExportWorkspace(ctx context.Context, req *connect.Request[v1.ExportWorkspaceRequest]) (*connect.Response[v1.ExportWorkspaceResponse], error) {
	ownerSubject := internalWorkspace.LocalOwnerSubject
	if req.Msg.WorkspaceId == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("workspace_id is required"))
	}
	owned, err := h.workspaces.Get(ctx, req.Msg.WorkspaceId, ownerSubject)
	if err != nil {
		return nil, workspaceError(err)
	}
	items, err := h.recipes.List(ctx, req.Msg.WorkspaceId)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	history, err := recipeHistory(ctx, h.recipes, req.Msg.WorkspaceId, items)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	planRevision, planJSON, err := h.plans.Get(ctx, req.Msg.WorkspaceId)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	if err := validateWorkspacePlanReferences(ctx, h.recipes, req.Msg.WorkspaceId, planJSON); err != nil {
		if errors.Is(err, errWorkspacePlanRecipeReferenceUnavailable) {
			return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("workspace plan contains unavailable recipe references"))
		}
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	shoppingState := internalShopping.PersistedState{Checks: map[string]bool{}, HaveThis: map[string]bool{}, Reviews: []internalShopping.PersistedReview{}}
	targets := []internalNutrition.Target{}
	intakeEvents := []internalNutrition.IntakeEvent{}
	supplementSchedules := []internalSupplement.Schedule{}
	var supplementIntakes []internalSupplement.Intake
	var catalogRevisions []catalog.Revision
	if h.targets != nil {
		targets, err = h.targets.List(ctx, req.Msg.WorkspaceId)
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, err)
		}
	}
	if h.intakes != nil {
		intakeEvents, err = h.intakes.List(ctx, req.Msg.WorkspaceId)
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, err)
		}
	}
	if h.supplements != nil && h.historyDB == nil {
		current, listErr := h.supplements.List(ctx, req.Msg.WorkspaceId)
		if listErr != nil {
			return nil, connect.NewError(connect.CodeInternal, listErr)
		}
		for _, schedule := range current {
			for revision := int64(1); revision <= schedule.Revision; revision++ {
				version, getErr := h.supplements.Get(ctx, schedule.ID, req.Msg.WorkspaceId, revision)
				if getErr != nil {
					return nil, connect.NewError(connect.CodeInternal, getErr)
				}
				supplementSchedules = append(supplementSchedules, version)
			}
		}
	}
	var stock *internalPortability.StockSnapshot
	var cooking *internalPortability.CookingSnapshot
	if h.historyDB != nil {
		native, historyErr := internalPortability.ReadWorkspaceHistory(ctx, h.historyDB, schedule.System(), owned.ID)
		if historyErr != nil {
			return nil, connect.NewError(connect.CodeInternal, historyErr)
		}
		shoppingState, stock, cooking = native.Shopping, native.Stock, native.Cooking
		supplementSchedules, supplementIntakes, catalogRevisions = native.SupplementSchedules, native.SupplementIntakes, native.CatalogRevisions
	} else if h.shopping != nil {
		portableShopping, ok := h.shopping.(internalShopping.PortableRepository)
		if !ok {
			return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("shopping portability is not configured"))
		}
		shoppingState, err = portableShopping.PersistedState(ctx, req.Msg.WorkspaceId)
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, err)
		}
	}
	var portableProfile *internalProfile.Profile
	if h.profiles != nil {
		item, profileErr := h.profiles.Get(ctx, owned.ID)
		if profileErr == nil {
			portableProfile = &item
		} else {
			var missing internalProfile.ErrNotFound
			if !errors.As(profileErr, &missing) {
				return nil, connect.NewError(connect.CodeInternal, profileErr)
			}
		}
	}
	var mealIntakes []internalNutrition.MealIntake
	var activities []internalNutrition.Activity
	if h.coverage != nil {
		if h.historyDB == nil {
			revisions, listErr := h.coverage.Catalog.List(ctx, owned.ID)
			if listErr != nil {
				return nil, connect.NewError(connect.CodeInternal, listErr)
			}
			catalogRevisions = append([]catalog.Revision{}, revisions...)
		}
		logged, listErr := h.coverage.MealIntakes.List(ctx, owned.ID, "0001-01-01", "9999-12-31")
		if listErr != nil {
			return nil, connect.NewError(connect.CodeInternal, listErr)
		}
		mealIntakes = append([]internalNutrition.MealIntake{}, logged...)
		if h.coverage.Activities != nil {
			activities, listErr = h.coverage.Activities.All(ctx, owned.ID)
			if listErr != nil {
				return nil, connect.NewError(connect.CodeInternal, listErr)
			}
		}
	}
	content, err := internalPortability.Workspace(internalPortability.WorkspaceSnapshot{ID: owned.ID, Name: owned.Name, Revision: owned.Revision, Recipes: items, RecipeHistory: history, PlanRevision: planRevision, PlanJSON: planJSON, Shopping: shoppingState, NutritionTargets: targets, Profile: portableProfile, IntakeEvents: intakeEvents, SupplementSchedules: supplementSchedules, SupplementIntakes: supplementIntakes, CatalogRevisions: catalogRevisions, MealIntakes: mealIntakes, Activities: activities, Stock: stock, Cooking: cooking})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	var envelope internalPortability.Export
	if err := json.Unmarshal(content, &envelope); err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	schemaVersion, err := checkedInt32("schema version", envelope.SchemaVersion)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	return connect.NewResponse(&v1.ExportWorkspaceResponse{Format: envelope.Format, SchemaVersion: schemaVersion, ContentJson: string(content), Omissions: envelope.Manifest.Omissions, PlanRevision: planRevision}), nil
}

func (h *connectHandler) PreviewWorkspaceImport(ctx context.Context, req *connect.Request[v1.PreviewWorkspaceImportRequest]) (*connect.Response[v1.PreviewWorkspaceImportResponse], error) {
	ownerSubject := internalWorkspace.LocalOwnerSubject
	if req.Msg.WorkspaceId == "" || req.Msg.ContentJson == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("workspace_id and content_json are required"))
	}
	if _, err := h.workspaces.Get(ctx, req.Msg.WorkspaceId, ownerSubject); err != nil {
		return nil, workspaceError(err)
	}
	envelope, err := internalPortability.ImportWorkspace([]byte(req.Msg.ContentJson))
	if err != nil {
		return connect.NewResponse(&v1.PreviewWorkspaceImportResponse{Valid: false, Errors: []string{err.Error()}}), nil
	}
	kinds := make([]string, 0, len(envelope.Manifest.RecordKinds))
	kinds = append(kinds, envelope.Manifest.RecordKinds...)
	schemaVersion, err := checkedInt32("schema version", envelope.SchemaVersion)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	recordCount, err := checkedInt32("record count", envelope.Manifest.RecordCount)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	response := &v1.PreviewWorkspaceImportResponse{
		Valid:         true,
		Format:        envelope.Format,
		SchemaVersion: schemaVersion,
		RecordCount:   recordCount,
		RecordKinds:   kinds,
		Omissions:     envelope.Manifest.Omissions,
	}
	if h.restorer != nil {
		review, err := h.restorer.ReviewWorkspace(ctx, req.Msg.WorkspaceId, envelope)
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, err)
		}
		response.CurrentCounts, response.WorkspaceRevision, response.SnapshotToken = review.CurrentCounts, review.Revision, review.SnapshotToken
	}
	return connect.NewResponse(response), nil
}

func (h *connectHandler) ApplyWorkspaceImport(ctx context.Context, req *connect.Request[v1.ApplyWorkspaceImportRequest]) (*connect.Response[v1.ApplyWorkspaceImportResponse], error) {
	ownerSubject := internalWorkspace.LocalOwnerSubject
	if req.Msg.WorkspaceId == "" || req.Msg.ContentJson == "" || req.Msg.IdempotencyKey == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("workspace_id, content_json, and idempotency_key are required"))
	}
	if h.restorer == nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("workspace restore is not configured"))
	}
	if _, err := h.workspaces.Get(ctx, req.Msg.WorkspaceId, ownerSubject); err != nil {
		return nil, workspaceError(err)
	}
	if req.Msg.ExpectedSnapshotToken == "" {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("review the current workspace before applying this restore"))
	}
	envelope, err := internalPortability.ImportWorkspace([]byte(req.Msg.ContentJson))
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	result, err := h.restorer.ApplyReviewedWorkspace(ctx, req.Msg.WorkspaceId, req.Msg.ExpectedWorkspaceRevision, req.Msg.IdempotencyKey, envelope, req.Msg.ExpectedSnapshotToken)
	if err != nil {
		var stale internalPortability.ErrRestoreRevision
		if errors.As(err, &stale) || errors.Is(err, internalPortability.ErrRestoreSnapshotChanged) {
			return nil, connect.NewError(connect.CodeAborted, err)
		}
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	recipesApplied, err := checkedInt32("applied recipe count", result.RecipesApplied)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	return connect.NewResponse(&v1.ApplyWorkspaceImportResponse{WorkspaceRevision: result.WorkspaceRevision, RecipesApplied: recipesApplied, CheckpointId: result.CheckpointID}), nil
}

func (h *connectHandler) GetRestoreCheckpoint(ctx context.Context, req *connect.Request[v1.GetRestoreCheckpointRequest]) (*connect.Response[v1.GetRestoreCheckpointResponse], error) {
	ownerSubject := internalWorkspace.LocalOwnerSubject
	if req.Msg.WorkspaceId == "" || req.Msg.CheckpointId == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("workspace_id and checkpoint_id are required"))
	}
	if h.restorer == nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("workspace recovery is not configured"))
	}
	if _, err := h.workspaces.Get(ctx, req.Msg.WorkspaceId, ownerSubject); err != nil {
		return nil, workspaceError(err)
	}
	checkpoint, err := h.restorer.GetRestoreCheckpoint(ctx, req.Msg.WorkspaceId, req.Msg.CheckpointId)
	if err != nil {
		var missing internalPortability.ErrRestoreCheckpointNotFound
		if errors.As(err, &missing) {
			return nil, connect.NewError(connect.CodeNotFound, missing)
		}
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	recipeCount, err := checkedInt32("checkpoint recipe count", checkpoint.RecipeCount)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	return connect.NewResponse(&v1.GetRestoreCheckpointResponse{CheckpointId: checkpoint.ID, CreatedAt: checkpoint.CreatedAt, RestoreRevision: checkpoint.RestoreRevision, RecipeCount: recipeCount, PlanIncluded: checkpoint.PlanIncluded, Omissions: checkpoint.Omissions, WorkspaceRevision: checkpoint.WorkspaceRevision, SnapshotToken: checkpoint.SnapshotToken}), nil
}

func (h *connectHandler) RecoverRestoreCheckpoint(ctx context.Context, req *connect.Request[v1.RecoverRestoreCheckpointRequest]) (*connect.Response[v1.RecoverRestoreCheckpointResponse], error) {
	ownerSubject := internalWorkspace.LocalOwnerSubject
	if req.Msg.WorkspaceId == "" || req.Msg.CheckpointId == "" || req.Msg.IdempotencyKey == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("workspace_id, checkpoint_id, and idempotency_key are required"))
	}
	if h.restorer == nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("workspace recovery is not configured"))
	}
	if _, err := h.workspaces.Get(ctx, req.Msg.WorkspaceId, ownerSubject); err != nil {
		return nil, workspaceError(err)
	}
	if req.Msg.ExpectedSnapshotToken == "" {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("review the current workspace before applying this restore"))
	}
	result, err := h.restorer.RecoverReviewedCheckpoint(ctx, req.Msg.WorkspaceId, req.Msg.CheckpointId, req.Msg.ExpectedWorkspaceRevision, req.Msg.IdempotencyKey, req.Msg.ExpectedSnapshotToken)
	if err != nil {
		var stale internalPortability.ErrRestoreRevision
		if errors.As(err, &stale) || errors.Is(err, internalPortability.ErrRestoreSnapshotChanged) {
			return nil, connect.NewError(connect.CodeAborted, err)
		}
		var missing internalPortability.ErrRestoreCheckpointNotFound
		if errors.As(err, &missing) {
			return nil, connect.NewError(connect.CodeNotFound, missing)
		}
		if strings.Contains(err.Error(), "idempotency key was reused") {
			return nil, connect.NewError(connect.CodeAlreadyExists, err)
		}
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	recipesRestored, err := checkedInt32("restored recipe count", result.RecipesApplied)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	return connect.NewResponse(&v1.RecoverRestoreCheckpointResponse{WorkspaceRevision: result.WorkspaceRevision, RecipesRestored: recipesRestored, PlanRestored: result.PlanRestored, RecoveryCheckpointId: result.CheckpointID, Omissions: result.Omissions}), nil
}

func (h *connectHandler) PreviewRecipesImport(ctx context.Context, req *connect.Request[v1.PreviewRecipesImportRequest]) (*connect.Response[v1.PreviewRecipesImportResponse], error) {
	ownerSubject := internalWorkspace.LocalOwnerSubject
	if req.Msg.WorkspaceId == "" || req.Msg.ContentJson == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("workspace_id and content_json are required"))
	}
	if h.restorer == nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("recipe import is not configured"))
	}
	if _, err := h.workspaces.Get(ctx, req.Msg.WorkspaceId, ownerSubject); err != nil {
		return nil, workspaceError(err)
	}
	envelope, legacy, err := recipeImportFile(req.Msg.ContentJson, req.Msg.LegacyPrototype)
	if err != nil {
		return connect.NewResponse(&v1.PreviewRecipesImportResponse{Valid: false, Errors: []string{err.Error()}}), nil
	}
	preview, err := h.restorer.PreviewRecipes(ctx, req.Msg.WorkspaceId, envelope)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	schemaVersion, err := checkedInt32("schema version", envelope.SchemaVersion)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	recipeCount, err := checkedInt32("recipe count", preview.RecipeCount)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	duplicateCount, err := checkedInt32("duplicate count", preview.DuplicateCount)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	conflictCount, err := checkedInt32("conflict count", preview.ConflictCount)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	result := &v1.PreviewRecipesImportResponse{Valid: len(preview.Errors) == 0, Format: envelope.Format, SchemaVersion: schemaVersion, RecipeCount: recipeCount, DuplicateCount: duplicateCount, ConflictCount: conflictCount, Errors: preview.Errors}
	if legacy != nil {
		review := &v1.LegacyPrototypeReview{
			Fingerprint: legacy.Fingerprint,
			Warnings:    legacy.Warnings,
			Recipes:     make([]*v1.LegacyRecipeAssertions, 0, len(legacy.Assertions)),
		}
		for _, item := range legacy.Assertions {
			review.Recipes = append(review.Recipes, &v1.LegacyRecipeAssertions{
				Id: item.ID, Name: item.Name, Reviewed: item.Reviewed, Sample: item.Sample,
				Servings: item.Servings, CaloriesPerServing: item.Calories, ProteinPerServing: item.Protein,
				CostPerServing: item.Cost, EffortMinutes: item.Minutes,
			})
		}
		if legacy.Template != nil {
			content, err := json.MarshalIndent(legacy.Template, "", "  ")
			if err != nil {
				return nil, connect.NewError(connect.CodeInternal, err)
			}
			review.WeekTemplateJson = string(content)
		}
		result.Format, result.SchemaVersion, result.LegacyReview = internalPortability.LegacyFormat, 1, review
	}
	return connect.NewResponse(result), nil
}

func (h *connectHandler) ApplyRecipesImport(ctx context.Context, req *connect.Request[v1.ApplyRecipesImportRequest]) (*connect.Response[v1.ApplyRecipesImportResponse], error) {
	ownerSubject := internalWorkspace.LocalOwnerSubject
	if req.Msg.WorkspaceId == "" || req.Msg.ContentJson == "" || req.Msg.IdempotencyKey == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("workspace_id, content_json, and idempotency_key are required"))
	}
	if h.restorer == nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("recipe import is not configured"))
	}
	if _, err := h.workspaces.Get(ctx, req.Msg.WorkspaceId, ownerSubject); err != nil {
		return nil, workspaceError(err)
	}
	envelope, legacy, err := recipeImportFile(req.Msg.ContentJson, req.Msg.LegacyPrototype)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	if legacy != nil {
		if req.Msg.LegacyReviewFingerprint != legacy.Fingerprint {
			return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("review the legacy file before applying it"))
		}
		if len(legacy.Recipes) == 0 {
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("this legacy workspace has no recipes to add"))
		}
		if req.Msg.ConflictPolicy != "" && req.Msg.ConflictPolicy != "copy_incoming" && req.Msg.ConflictPolicy != "keep_existing" {
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("legacy drafts can be copied or skipped"))
		}
	}
	result, err := h.restorer.ApplyRecipes(ctx, req.Msg.WorkspaceId, req.Msg.ExpectedWorkspaceRevision, req.Msg.IdempotencyKey, req.Msg.ConflictPolicy, envelope)
	if err != nil {
		var stale internalPortability.ErrRestoreRevision
		if errors.As(err, &stale) {
			return nil, connect.NewError(connect.CodeAborted, err)
		}
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	recipesApplied, err := checkedInt32("applied recipe count", result.RecipesApplied)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	recipesSkipped, err := checkedInt32("skipped recipe count", result.RecipesSkipped)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	return connect.NewResponse(&v1.ApplyRecipesImportResponse{WorkspaceRevision: result.WorkspaceRevision, RecipesApplied: recipesApplied, RecipesSkipped: recipesSkipped, RemappedIds: result.RemappedIDs}), nil
}

func recipeImportFile(content string, legacyMode bool) (internalPortability.Export, *internalPortability.LegacyImport, error) {
	if !legacyMode {
		envelope, err := internalPortability.ImportRecipes([]byte(content))
		return envelope, nil, err
	}
	legacy, err := internalPortability.ImportLegacy([]byte(content))
	if err != nil {
		return internalPortability.Export{}, nil, err
	}
	envelope, err := internalPortability.ImportRecipesMust(legacy.RecipeEnvelope())
	return envelope, &legacy, err
}

func (h *connectHandler) ExportRecipePDF(ctx context.Context, req *connect.Request[v1.ExportRecipePDFRequest]) (*connect.Response[v1.ExportPDFResponse], error) {
	ownerSubject := internalWorkspace.LocalOwnerSubject
	if req.Msg.WorkspaceId == "" || req.Msg.RecipeId == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("workspace_id and recipe_id are required"))
	}
	if _, err := h.workspaces.Get(ctx, req.Msg.WorkspaceId, ownerSubject); err != nil {
		return nil, workspaceError(err)
	}
	if req.Msg.RecipeRevision < 0 {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("recipe_revision must be positive when provided"))
	}
	var item internalRecipe.Recipe
	var err error
	if req.Msg.RecipeRevision > 0 {
		item, err = h.recipes.GetRevision(ctx, req.Msg.RecipeId, req.Msg.WorkspaceId, req.Msg.RecipeRevision)
	} else {
		item, err = h.recipes.Get(ctx, req.Msg.RecipeId, req.Msg.WorkspaceId)
	}
	if err != nil {
		var missing internalRecipe.ErrNotFound
		var forbidden internalRecipe.ErrForbidden
		switch {
		case errors.As(err, &missing):
			return nil, connect.NewError(connect.CodeNotFound, err)
		case errors.As(err, &forbidden):
			return nil, connect.NewError(connect.CodePermissionDenied, err)
		default:
			return nil, connect.NewError(connect.CodeInternal, err)
		}
	}
	options := internalPortability.RecipePDFOptions{PageSize: req.Msg.PageSize, MethodID: req.Msg.MethodId, DisplayYield: req.Msg.DisplayYield}
	selectedYield := strings.TrimSpace(options.DisplayYield)
	if selectedYield == "" {
		selectedYield = item.CanonicalYield
	}
	if quantity, err := decimalx.Parse(selectedYield); err == nil && !quantity.IsUnknown() {
		if h.coverage != nil {
			if coverage, err := h.coverage.RecipeCoverage(ctx, req.Msg.WorkspaceId, item.ID, item.Revision, quantity); err == nil {
				options.Nutrition = &coverage
			} else {
				h.logger.Printf("recipe PDF nutrition evidence: %v", err)
			}
		}
		if h.costs != nil {
			evidence, err := internalShopping.PriceRecipePortions(ctx, req.Msg.WorkspaceId,
				[]internalShopping.RecipePortion{{Recipe: item, Portions: selectedYield}}, h.costs, time.Now())
			if err != nil {
				h.logger.Printf("recipe PDF cost evidence: %v", err)
			} else {
				options.Cost = evidence[0].AllocatedCost()
			}
		}
	}
	content, err := internalPortability.RecipePDFWithOptions(item, options)
	if err != nil {
		var invalid internalPortability.InvalidRecipePDFOptions
		if errors.As(err, &invalid) {
			return nil, connect.NewError(connect.CodeInvalidArgument, err)
		}
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	filename := fmt.Sprintf("recipe-%s-r%d.pdf", item.ID, item.Revision)
	return connect.NewResponse(&v1.ExportPDFResponse{Filename: filename, Content: content, Revision: item.Revision}), nil
}

func (h *connectHandler) ExportWeeklyPDF(ctx context.Context, req *connect.Request[v1.ExportWeeklyPDFRequest]) (*connect.Response[v1.ExportPDFResponse], error) {
	ownerSubject := internalWorkspace.LocalOwnerSubject
	if req.Msg.WorkspaceId == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("workspace_id is required"))
	}
	if _, err := h.workspaces.Get(ctx, req.Msg.WorkspaceId, ownerSubject); err != nil {
		return nil, workspaceError(err)
	}
	fromDate, toDate := req.Msg.FromDate, req.Msg.ToDate
	scope := "All saved plan dates"
	if fromDate != "" || toDate != "" {
		from, fromErr := time.Parse(time.DateOnly, fromDate)
		to, toErr := time.Parse(time.DateOnly, toDate)
		if fromErr != nil || toErr != nil || from.Year() < 1 || to.Before(from) || to.Sub(from) > 6*24*time.Hour {
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("the PDF date scope requires valid ordered dates spanning up to seven days"))
		}
		scope = fmt.Sprintf("%s through %s", fromDate, toDate)
	}
	revision, raw, err := h.plans.Get(ctx, req.Msg.WorkspaceId)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	if req.Msg.ExpectedRevision >= 0 && req.Msg.ExpectedRevision != revision {
		return nil, connect.NewError(connect.CodeAborted, errors.New("plan revision is stale"))
	}
	if raw == "" {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("save a plan before exporting the weekly PDF"))
	}
	var draft internalPlanning.Draft
	if err := json.Unmarshal([]byte(raw), &draft); err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	groceryDraft, err := h.groceryDemand(ctx, req.Msg.WorkspaceId, draft)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	options := internalPortability.WeeklyPrintOptions{PageSize: req.Msg.PageSize, Scope: scope, AllMeals: draft.Occurrences}
	if h.projectPrep != nil {
		start, end := fromDate, toDate
		if start == "" {
			start, end = "0001-01-01", "9999-12-31"
		}
		options.Prep, err = h.projectPrep(ctx, req.Msg.WorkspaceId, draft.Occurrences, start, end)
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, err)
		}
	}
	if fromDate != "" {
		outsideScope := func(date string) bool { return date < fromDate || date > toDate }
		draft.Occurrences = slices.DeleteFunc(slices.Clone(draft.Occurrences), func(meal internalPlanning.Occurrence) bool { return outsideScope(meal.Date) })
		draft.Unresolved = slices.DeleteFunc(draft.Unresolved, func(item internalPlanning.Unresolved) bool { return outsideScope(item.Date) })
	}
	lines, _, err := h.groceryExportLines(ctx, req.Msg.WorkspaceId, groceryDraft, fromDate, toDate)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	manual, err := h.shopping.ManualList(ctx, req.Msg.WorkspaceId)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	manual.Aisles.Sort(lines)
	content, err := internalPortability.WeeklyPDFWithOptions(draft, lines, options)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	return connect.NewResponse(&v1.ExportPDFResponse{Filename: "weekly-nutrition-plan.pdf", Content: content, Revision: revision}), nil
}

func workspaceError(err error) error {
	var nf internalWorkspace.ErrNotFound
	if errors.As(err, &nf) {
		return connect.NewError(connect.CodeNotFound, err)
	}
	var forbidden internalWorkspace.ErrForbidden
	if errors.As(err, &forbidden) {
		return connect.NewError(connect.CodePermissionDenied, err)
	}
	return connect.NewError(connect.CodeInternal, err)
}

func recipeHistory(ctx context.Context, service internalRecipe.Service, workspaceID string, current []internalRecipe.Recipe) ([]internalRecipe.Recipe, error) {
	var history []internalRecipe.Recipe
	for _, item := range current {
		for revision := int64(1); revision < item.Revision; revision++ {
			prior, err := service.GetRevision(ctx, item.ID, workspaceID, revision)
			if err != nil {
				return nil, err
			}
			history = append(history, prior)
		}
	}
	return history, nil
}

func validateWorkspacePlanReferences(ctx context.Context, service internalRecipe.Service, workspaceID, raw string) error {
	if raw == "" {
		return nil
	}
	var draft internalPlanning.Draft
	if err := json.Unmarshal([]byte(raw), &draft); err != nil {
		return err
	}
	for _, occurrence := range draft.Occurrences {
		if occurrence.RecipeID == "" {
			continue
		}
		if occurrence.RecipeRevision > 0 {
			if _, err := service.GetRevision(ctx, occurrence.RecipeID, workspaceID, occurrence.RecipeRevision); err != nil {
				return workspacePlanRecipeReferenceError(err)
			}
		} else if _, err := service.Get(ctx, occurrence.RecipeID, workspaceID); err != nil {
			return workspacePlanRecipeReferenceError(err)
		}
	}
	for _, unresolved := range draft.Unresolved {
		for _, candidateID := range unresolved.CandidateIDs {
			if _, err := service.Get(ctx, candidateID, workspaceID); err != nil {
				return workspacePlanRecipeReferenceError(err)
			}
		}
	}
	for _, reference := range draft.InputReferences {
		parts := strings.Split(reference, ":")
		if len(parts) != 3 || parts[0] != "recipe" {
			continue
		}
		revision, err := strconv.ParseInt(parts[2], 10, 64)
		if err != nil || revision < 1 {
			continue
		}
		if _, err := service.GetRevision(ctx, parts[1], workspaceID, revision); err != nil {
			return workspacePlanRecipeReferenceError(err)
		}
	}
	return nil
}

func workspacePlanRecipeReferenceError(err error) error {
	var notFound internalRecipe.ErrNotFound
	if errors.As(err, &notFound) {
		return errWorkspacePlanRecipeReferenceUnavailable
	}
	var forbidden internalRecipe.ErrForbidden
	if errors.As(err, &forbidden) {
		return errWorkspacePlanRecipeReferenceUnavailable
	}
	return err
}

func checkedInt32(field string, value int) (int32, error) {
	if value < math.MinInt32 || value > math.MaxInt32 {
		return 0, fmt.Errorf("%s is outside the int32 range", field)
	}
	return int32(value), nil // #nosec G115 -- the value is checked against int32 bounds above.
}
