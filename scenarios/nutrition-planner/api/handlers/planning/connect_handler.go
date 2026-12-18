package planning

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/database"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/planning"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/shared"
	eligibilityH "nutrition-planner/handlers/eligibility"
	recipeH "nutrition-planner/handlers/recipe"
	"nutrition-planner/internal/decimalx"
	"nutrition-planner/internal/eligibility"
	feedback "nutrition-planner/internal/feedback"
	"nutrition-planner/internal/inventory"
	"nutrition-planner/internal/nutrition"
	"nutrition-planner/internal/planeligibility"
	internal "nutrition-planner/internal/planning"
	profile "nutrition-planner/internal/profile"
	recipe "nutrition-planner/internal/recipe"
	shopping "nutrition-planner/internal/shopping"
	"nutrition-planner/internal/starter"
	workspace "nutrition-planner/internal/workspace"
)

type connectHandler struct {
	workspaces       workspace.Service
	recipes          recipe.Service
	profiles         profile.Service
	plans            internal.Repository
	shopping         shopping.Repository
	shoppingEvidence shopping.Evidence
	coverage         *nutrition.CoverageService
	feedback         feedback.Repository
	logger           *log.Logger
	planReviews      *eligibilityH.SavedPlanReviews
	planFacts        database.SQLExecutor
}

var errArchivedRecipeAssignment = errors.New("restore the archived recipe before using it in a new meal")

var errPlanRecipeReferenceUnavailable = errors.New("plan references a recipe unavailable at the selected workspace revision")

func NewConnectHandler(workspaces workspace.Service, recipes recipe.Service, profiles profile.Service, plans internal.Repository, shoppingRepo shopping.Repository, feedbackRepo feedback.Repository, logger *log.Logger, evidence ...shopping.Evidence) *connectHandler {
	if logger == nil {
		logger = log.Default()
	}
	h := &connectHandler{workspaces: workspaces, recipes: recipes, profiles: profiles, plans: plans, shopping: shoppingRepo, feedback: feedbackRepo, logger: logger}
	if len(evidence) > 0 {
		h.shoppingEvidence = evidence[0]
	}
	return h
}

func (h *connectHandler) WithSavedPlanReviews(reviews *eligibilityH.SavedPlanReviews) *connectHandler {
	h.planReviews = reviews
	return h
}

func (h *connectHandler) GeneratePlan(ctx context.Context, req *connect.Request[v1.GeneratePlanRequest]) (*connect.Response[v1.GeneratePlanResponse], error) {
	ownerSubject := workspace.LocalOwnerSubject
	if req.Msg.WorkspaceId == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("workspace_id is required"))
	}
	if _, err := h.workspaces.Get(ctx, req.Msg.WorkspaceId, ownerSubject); err != nil {
		var nf workspace.ErrNotFound
		if errors.As(err, &nf) {
			return nil, connect.NewError(connect.CodeNotFound, err)
		}
		var f workspace.ErrForbidden
		if errors.As(err, &f) {
			return nil, connect.NewError(connect.CodePermissionDenied, err)
		}
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	if len(req.Msg.MealSlots) > 0 {
		for _, slot := range req.Msg.MealSlots {
			if slot == nil {
				return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("meal slots must not be nil"))
			}
			if _, err := parseLocalDate(slot.Date); err != nil {
				return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("meal slot date: %w", err))
			}
		}
	} else {
		for _, date := range req.Msg.Dates {
			if _, err := parseLocalDate(date); err != nil {
				return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("date: %w", err))
			}
		}
	}
	items, err := h.recipes.List(ctx, req.Msg.WorkspaceId)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	active := defaultEligibilityProfile()
	profileRevision := int64(0)
	householdServings := int32(1)
	var devices []profile.KitchenDevice
	var temporary *profile.TemporaryPriorities
	weights := internal.ObjectiveWeights{Cost: req.Msg.CostWeight, Effort: req.Msg.EffortWeight, Variety: req.Msg.RepetitionWeight}
	if req.Msg.UseProfilePriorities {
		weights = internal.ObjectiveWeights{Cost: .34, Effort: .33, Variety: .33}
	} else if weights.Cost+weights.Effort+weights.Variety <= 0 {
		weights = internal.ObjectiveWeights{Cost: 1, Effort: 1, Variety: 1}
	}
	if h.profiles != nil {
		if saved, profileErr := h.profiles.Get(ctx, req.Msg.WorkspaceId); profileErr == nil {
			active = eligibilityProfile(saved)
			profileRevision = saved.Revision
			devices = saved.KitchenDevices
			householdServings = saved.HouseholdServings
			if req.Msg.UseProfilePriorities {
				weights = internal.ObjectiveWeights{Cost: saved.CostWeight, Effort: saved.EffortWeight, Variety: saved.VarietyWeight}
				temporary = saved.TemporaryPriorities
			}
		} else {
			var notFound profile.ErrNotFound
			if !errors.As(profileErr, &notFound) {
				return nil, connect.NewError(connect.CodeInternal, profileErr)
			}
		}
	}
	preferences, err := h.preferenceState(ctx, req.Msg.WorkspaceId)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	candidates := make([]internal.Candidate, 0, len(items))
	recipeRevisions := make(map[string]int64, len(items))
	prepRecipes := make(map[internal.RecipeVersion]internal.PrepRecipe, len(items))
	for _, item := range items {
		if item.Revision == 0 || item.Archived {
			continue
		}
		recipeRevisions[item.ID] = item.Revision
		prep := prepRecipe(active, item)
		prepRecipes[internal.RecipeVersion{ID: item.ID, Revision: item.Revision}] = prep
		preference := preferences.Recipes[item.ID]
		candidate := planningCandidate(prep)
		candidate.InputRevision = fmt.Sprint(item.Revision)
		candidate.NotSuggested = preference.Excluded
		candidate.CooldownUntil = preference.CooldownUntil
		candidate.PreferenceRank = recipePreferenceRank(preference)
		candidates = append(candidates, candidate)
	}
	currentRevision, currentPlan, revisionErr := h.plans.Get(ctx, req.Msg.WorkspaceId)
	if revisionErr != nil {
		return nil, connect.NewError(connect.CodeInternal, revisionErr)
	}
	var saved internal.Draft
	if currentPlan != "" {
		if err := json.Unmarshal([]byte(currentPlan), &saved); err != nil {
			return nil, connect.NewError(connect.CodeInternal, err)
		}
	}
	slots := make([]internal.Slot, 0, len(req.Msg.Dates)+len(req.Msg.MealSlots))
	if len(req.Msg.MealSlots) > 0 {
		for _, slot := range req.Msg.MealSlots {
			slots = append(slots, internal.Slot{Date: slot.Date, SlotName: slot.SlotName, Mode: slot.Mode, Quantity: slot.Quantity, Locked: slot.LockedRecipeId != "", RecipeID: slot.LockedRecipeId})
		}
	} else {
		lockedRecipeIDs := make(map[string]string, len(req.Msg.LockedRecipeIds))
		for date, recipeID := range req.Msg.LockedRecipeIds {
			lockedRecipeIDs[date] = recipeID
		}
		openDates := map[string]bool{}
		for _, occurrence := range saved.Occurrences {
			if occurrence.Mode == "open" && containsDate(req.Msg.Dates, occurrence.Date) {
				openDates[occurrence.Date] = true
			}
			if occurrence.Locked && occurrence.RecipeID != "" && containsDate(req.Msg.Dates, occurrence.Date) {
				lockedRecipeIDs[occurrence.Date] = occurrence.RecipeID
			}
		}
		for _, date := range req.Msg.Dates {
			if openDates[date] {
				slots = append(slots, internal.Slot{Date: date, SlotName: "dinner", Mode: "open", Quantity: "1"})
				continue
			}
			recipeID := lockedRecipeIDs[date]
			slots = append(slots, internal.Slot{Date: date, SlotName: "dinner", Mode: "fixed", Quantity: "1", Locked: recipeID != "", RecipeID: recipeID})
		}
	}
	inputReferences := []string{"workspace:" + req.Msg.WorkspaceId, fmt.Sprintf("profile:%d", profileRevision)}
	for _, item := range items {
		if item.Archived {
			continue
		}
		inputReferences = append(inputReferences, fmt.Sprintf("recipe:%s:%d", item.ID, item.Revision))
	}
	if h.preferenceRepository() != nil {
		reference, refErr := mealPreferencesReference(preferences)
		if refErr != nil {
			return nil, connect.NewError(connect.CodeInternal, refErr)
		}
		inputReferences = append(inputReferences, reference)
	}
	retained := savedGenerationSelections(saved, slots)
	for i := range slots {
		slot := &slots[i]
		key := internal.Occurrence{Date: slot.Date, SlotName: slot.SlotName}.Key()
		previous, ok := retained[key]
		if !ok || previous.RecipeRevision <= 0 || previous.RecipeRevision == recipeRevisions[previous.RecipeID] {
			continue
		}
		item, err := h.recipes.GetRevision(ctx, previous.RecipeID, req.Msg.WorkspaceId, previous.RecipeRevision)
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, err)
		}
		prepared := prepRecipe(active, item)
		prepRecipes[previous.RecipeVersion()] = prepared
		eligible := len(prepared.Methods) > 0
		slot.RetainedEligible = &eligible
	}
	now := h.planningNow()
	today := temporary.LocalDate(now)
	priorities := internal.ObjectivePriorities{Default: weights, Temporary: temporarySlots(temporary, slots, today)}
	if usesCost(priorities) {
		reference, err := h.rankPortionCosts(ctx, req.Msg.WorkspaceId, items, candidates, now)
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, err)
		}
		if reference != "" {
			inputReferences = append(inputReferences, reference)
		}
	}
	if earliest := earliestTemporaryDate(priorities.Temporary); earliest != "" {
		inputReferences = append(inputReferences, "temporary-priorities-impact:"+earliest)
	}
	slotFrequencies := internalSlotFrequencies(preferences)
	draft := internal.Generate(internal.GenerateInput{Slots: slots, Candidates: candidates, Seed: req.Msg.Seed, CostWeight: weights.Cost, EffortWeight: weights.Effort, RepetitionWeight: weights.Variety, SlotFrequencies: slotFrequencies, TemporaryPriorities: priorities.Temporary, InputReferences: inputReferences})
	for i := range draft.Occurrences {
		occurrence := &draft.Occurrences[i]
		occurrence.RecipeRevision = recipeRevisions[occurrence.RecipeID]
		if previous, ok := retained[occurrence.Key()]; ok {
			if previous.RecipeRevision > 0 || previous.Locked {
				occurrence.RecipeRevision = previous.RecipeRevision
			}
			occurrence.RecipeName = previous.RecipeName
			occurrence.Quantity = previous.Quantity
			occurrence.HouseholdQuantity = previous.HouseholdQuantity
		} else if err := occurrence.SetHouseholdServings(householdServings); err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, err)
		}
	}
	historical, err := h.retainGenerationHistory(ctx, req.Msg.WorkspaceId, saved, &draft, today)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	retainBatchDependencies(saved, &draft)
	var targetFit []nutrition.PlanDayFit
	if h.coverage != nil {
		choices, err := generationTargetChoices(draft, candidates, recipeRevisions, prepRecipes, devices, historical, priorities, slotFrequencies)
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, err)
		}
		var reference string
		targetFit, reference, err = h.coverage.FitPlan(ctx, req.Msg.WorkspaceId, &draft, choices, today)
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, err)
		}
		draft.InputReferences = append(draft.InputReferences, reference)
		draft.Evaluation = internal.EvaluateGeneratedPlan(draft, candidates, priorities)
	}
	internal.SuggestLeftovers(&draft, internal.MergeOccurrences(saved, draft), prepRecipes)
	if required := req.Msg.RequiredCheckoutBudget; required != nil {
		budget, err := newCheckoutBudget(required.Amount, required.Currency, slots)
		if err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, err)
		}
		review, err := h.assessCheckoutBudget(ctx, req.Msg.WorkspaceId, saved, draft, *budget)
		if err != nil {
			return nil, scopeEvidenceError(err)
		}
		draft.CheckoutBudget = &review
	}
	all := internal.MergeOccurrences(saved, draft)
	prep := internal.BuildPrepWorkload(all, prepRecipes, devices, "", "9999-12-31")
	activeDates := make(map[string]bool, len(draft.Occurrences))
	for _, meal := range draft.Occurrences {
		activeDates[meal.Date] = true
	}
	prep = prep.FilterDays(activeDates)
	raw, err := json.Marshal(draftWithPrep{Draft: draft, Prep: prep, NutritionFit: targetFit})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	unresolved := make([]string, 0, len(draft.Unresolved))
	for _, item := range draft.Unresolved {
		unresolved = append(unresolved, item.Date)
	}
	return connect.NewResponse(&v1.GeneratePlanResponse{RunId: draft.RunID, DraftJson: string(raw), UnresolvedDates: unresolved, InputReferences: draft.InputReferences, CurrentRevision: currentRevision}), nil
}

// ExploreRecipes is the read-only discovery query. It shares the exact eligibility
// evaluator used by planning. Bundled originals remain separate from saved candidates
// until the workspace owner saves a private copy.
func (h *connectHandler) ExploreRecipes(ctx context.Context, req *connect.Request[v1.ExploreRecipesRequest]) (*connect.Response[v1.ExploreRecipesResponse], error) {
	ownerSubject := workspace.LocalOwnerSubject
	if req.Msg.WorkspaceId == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("workspace_id is required"))
	}
	if _, err := h.workspaces.Get(ctx, req.Msg.WorkspaceId, ownerSubject); err != nil {
		return nil, planningWorkspaceError(err)
	}
	items, err := h.recipes.List(ctx, req.Msg.WorkspaceId)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	profileState := defaultEligibilityProfile()
	profileConfigured := false
	profileRevision := int64(0)
	householdServings := int32(1)
	varietyPreference := false
	costPreference := false
	var temporary *profile.TemporaryPriorities
	var kitchenDevices []profile.KitchenDevice
	if h.profiles != nil {
		if saved, profileErr := h.profiles.Get(ctx, req.Msg.WorkspaceId); profileErr == nil {
			profileConfigured = true
			profileRevision = saved.Revision
			profileState = eligibilityProfile(saved)
			householdServings = max(1, saved.HouseholdServings)
			varietyPreference = saved.VarietyWeight > 0
			costPreference = saved.CostWeight > 0
			temporary = saved.TemporaryPriorities
			kitchenDevices = saved.KitchenDevices
		} else {
			var notFound profile.ErrNotFound
			if !errors.As(profileErr, &notFound) {
				return nil, connect.NewError(connect.CodeInternal, profileErr)
			}
		}
	}
	planRevision, savedRaw, err := h.plans.Get(ctx, req.Msg.WorkspaceId)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	preferences, err := h.preferenceState(ctx, req.Msg.WorkspaceId)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	date := req.Msg.RecommendationDate
	if date == "" {
		date = preferences.Today
	} else if _, err := parseLocalDate(date); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	if len(items) > math.MaxInt32 {
		return nil, connect.NewError(connect.CodeInternal, errors.New("saved recipe count is out of range"))
	}
	var kitchenStock inventory.RawStock
	if h.shoppingEvidence.Inventory != nil {
		events, stockErr := h.shoppingEvidence.Inventory.List(ctx, req.Msg.WorkspaceId)
		if stockErr != nil {
			return nil, connect.NewError(connect.CodeInternal, stockErr)
		}
		ingredientIDs := make(map[string]bool)
		for _, item := range items {
			for _, ingredient := range item.Ingredients {
				ingredientIDs[ingredient.ID] = true
			}
		}
		for _, item := range starter.Available(req.Msg.WorkspaceId, items) {
			for _, ingredient := range item.Ingredients {
				ingredientIDs[ingredient.ID] = true
			}
		}
		kitchenStock = inventory.ProjectRawStock(events, ingredientIDs, true)
	}
	response := &v1.ExploreRecipesResponse{PlanRevision: planRevision, ProfileRevision: profileRevision, ProfileConfigured: profileConfigured, Candidates: make([]*v1.ExploreRecipeCandidate, 0, len(items)), BlockingReasons: make([]*v1.ExploreFitReason, 0), SavedRecipeCount: int32(len(items)), // #nosec G115 -- recipe count is range checked above.
		HouseholdServings: &householdServings}
	plannedThisWeek := map[string]bool{}
	if varietyPreference {
		plannedThisWeek = plannedRecipeIDsForWeek(savedRaw, date)
	}
	recipeByIDRevision := make(map[string]recipe.Recipe, len(items))
	blockingReasonSet := make(map[string]bool)
	slotMismatch := make(map[string]bool)
	applyTemporary := req.Msg.RecommendationDate != "" && date >= temporary.LocalDate(h.planningNow()) && temporary.Matches(date, req.Msg.RecommendationSlotName)
	unsaved := starter.Available(req.Msg.WorkspaceId, items)
	visible := make([]*v1.ExploreRecipeCandidate, 0, len(items)+len(unsaved))
	var ranking []internal.Candidate
	for index, item := range append(items, unsaved...) {
		isStarter := index >= len(items)
		if item.Revision == 0 || item.Archived {
			continue
		}
		candidate := eligibility.Candidate{Revision: item.Revision, Groups: item.Groups, AllergenEvidence: mapEvidence(item.AllergenEvidence), Methods: eligibilityMethods(item.Methods)}
		decision := eligibility.Evaluate(profileState, candidate)
		if decision.Status != eligibility.Eligible {
			if isStarter {
				continue
			}
			for _, reason := range decision.Reasons {
				key := string(reason.Code) + "\x00" + reason.Rule + "\x00" + reason.Reference + "\x00" + reason.MethodID
				if blockingReasonSet[key] {
					continue
				}
				blockingReasonSet[key] = true
				response.BlockingReasons = append(response.BlockingReasons, &v1.ExploreFitReason{Code: string(reason.Code), Rule: reason.Rule, Reference: reason.Reference, Message: reason.Message, MethodId: reason.MethodID})
			}
			continue
		}
		fit := internal.AssessMealSlot(item.MealSlots, req.Msg.RecommendationSlotName)
		slotMismatch[item.ID] = fit.Code == "meal_slot_mismatch"
		slotReason := &v1.ExploreFitReason{Code: fit.Code, Rule: "Meal time", Reference: "recipe.meal_slots." + item.ID, Message: fit.Message}
		preference := preferences.Recipes[item.ID]
		if preference.Excluded || preference.CoolingOn(date) {
			code, message := "meal_excluded", item.Name+" is excluded from suggestions."
			if !preference.Excluded {
				code, message = "meal_cooldown", item.Name+" returns to suggestions on "+preference.CooldownUntil+"."
			}
			response.BlockingReasons = append(response.BlockingReasons, &v1.ExploreFitReason{Code: code, Rule: "Meal preferences", Reference: item.ID, Message: message})
			continue
		}
		summary := strings.TrimSpace(item.Notes)
		if summary == "" {
			summary = strings.TrimSpace(item.OriginalText)
		}
		fitReasons := exploreFitReasons(profileState, candidate, profileConfigured, decision)
		if reason := kitchenStockReason(item, kitchenStock); reason != nil {
			fitReasons = append(fitReasons, reason)
		}
		if varietyPreference && len(plannedThisWeek) > 0 && !plannedThisWeek[item.ID] {
			fitReasons = append(fitReasons, &v1.ExploreFitReason{
				Code: "different_from_current_week", Rule: "Saved variety preference",
				Reference: "plan.current_week.recipe_ids",
				Message:   "This recipe is not on your current week's plan, and your saved variety preference is active.",
			})
		}
		if batchReason := exploreBatchReuseReason(item, decision, householdServings); batchReason != nil {
			fitReasons = append(fitReasons, batchReason)
		}
		if fit.Message != "" {
			fitReasons = append([]*v1.ExploreFitReason{slotReason}, fitReasons...)
		}
		preferenceRank := recipePreferenceRank(preference)
		if preferenceRank == internal.RotationPreferenceRank {
			fitReasons = append(fitReasons, &v1.ExploreFitReason{Code: "meal_in_rotation", Rule: "Meal preferences", Reference: item.ID, Message: "You kept this meal in rotation."})
		} else if preferenceRank == internal.ReportedEffortRank {
			fitReasons = append(fitReasons, &v1.ExploreFitReason{Code: "meal_effort_feedback", Rule: "Meal preferences", Reference: item.ID, Message: "Recent effort feedback moves this meal down when suggestions are otherwise tied."})
		} else if preferenceRank == internal.LessOftenRank {
			fitReasons = append(fitReasons, &v1.ExploreFitReason{Code: "meal_less_often", Rule: "Meal preferences", Reference: item.ID, Message: "You asked to see this meal less often. It remains available when you choose it."})
		}
		if applyTemporary {
			ranked := planningCandidate(prepRecipe(profileState, item))
			ranked.PreferenceRank = preferenceRank
			ranking = append(ranking, ranked)
		}
		ingredientNames, ingredientIDs := exploreIngredients(item)
		view := &v1.ExploreRecipeCandidate{RecipeId: item.ID, Name: item.Name, RecipeRevision: item.Revision, FitReasons: fitReasons, Summary: summary, MethodAssessments: exploreMethodAssessments(decision, item, kitchenDevices), Favorite: item.Favorite, IngredientNames: ingredientNames, IngredientIds: ingredientIDs}
		recipeByIDRevision[recipeRevisionKey(item.ID, item.Revision)] = item
		if isStarter {
			view.CuratedSource = recipeH.CuratedSourceMessage(item.CuratedSource)
		}
		visible = append(visible, view)
	}
	if costPreference {
		if err := h.addAffordableExploreReasons(ctx, req.Msg.WorkspaceId, date, savedRaw, householdServings, visible, recipeByIDRevision, h.shoppingEvidence.Costs, h.planningNow()); err != nil {
			return nil, connect.NewError(connect.CodeInternal, err)
		}
	}
	if applyTemporary {
		err := h.rankTemporarySuggestions(ctx, req.Msg.WorkspaceId, date, req.Msg.RecommendationSlotName, internalSlotFrequencies(preferences), savedRaw, temporaryWeights(temporary), append(items, unsaved...), ranking, visible)
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, err)
		}
	} else {
		pairFrequencies := internalSlotFrequencies(preferences)
		penaltyByRecipe := make(map[string]float64, len(recipeByIDRevision))
		for _, item := range recipeByIDRevision {
			penaltyByRecipe[item.ID] = internal.MealSlotMismatchPenalty(item.MealSlots, req.Msg.RecommendationSlotName, pairFrequencies)
		}
		sort.SliceStable(visible, func(i, j int) bool {
			a := preferences.Recipes[visible[i].RecipeId]
			b := preferences.Recipes[visible[j].RecipeId]
			if recipePreferenceRank(a) != recipePreferenceRank(b) {
				return recipePreferenceRank(a) < recipePreferenceRank(b)
			}
			penalty := func(recipeID string) float64 {
				if !slotMismatch[recipeID] {
					return 0
				}
				return penaltyByRecipe[recipeID]
			}
			return penalty(visible[i].RecipeId) < penalty(visible[j].RecipeId)
		})
	}
	for _, item := range visible {
		if item.CuratedSource == nil {
			response.Candidates = append(response.Candidates, item)
		} else {
			response.StarterCandidates = append(response.StarterCandidates, item)
		}
	}
	return connect.NewResponse(response), nil
}

func plannedRecipeIDsForWeek(raw, date string) map[string]bool {
	planned := make(map[string]bool)
	start, end, ok := targetWeekBounds(date)
	if !ok {
		return planned
	}
	var draft internal.Draft
	if err := json.Unmarshal([]byte(raw), &draft); err != nil {
		return planned
	}
	for _, occurrence := range draft.Occurrences {
		if occurrence.RecipeID != "" && occurrence.Date >= start && occurrence.Date <= end {
			planned[occurrence.RecipeID] = true
		}
	}
	return planned
}

// exploreBatchReuseReason only promotes recipes whose eligible, reviewed method
// can make two meals in one run and has an explicit reheat duration.
func exploreBatchReuseReason(item recipe.Recipe, decision eligibility.Decision, householdServings int32) *v1.ExploreFitReason {
	if householdServings < 1 {
		householdServings = 1
	}
	wanted := decimalx.KnownInt(int64(householdServings) * 2)
	viable := make(map[string]bool, len(decision.ViableMethodIDs))
	for _, id := range decision.ViableMethodIDs {
		viable[id] = true
	}
	for _, method := range item.Methods {
		if !viable[method.ID] || !method.Batchable || method.ReheatMinutes == nil || *method.ReheatMinutes < 0 || !method.FitsOneRun(wanted, item.CanonicalYield) {
			continue
		}
		name := method.Name
		if name == "" {
			name = method.ID
		}
		return &v1.ExploreFitReason{
			Code: "batch_reuse_supported", Rule: "Batch and leftovers",
			Reference: "recipe.methods." + method.ID, MethodId: method.ID,
			Message: fmt.Sprintf("%s can make %s servings in one batch and has a %d-minute reheat method, enough for two meals.", name, wanted.String(), *method.ReheatMinutes),
		}
	}
	return nil
}

func exploreFitReasons(profileState eligibility.Profile, candidate eligibility.Candidate, configured bool, decision eligibility.Decision) []*v1.ExploreFitReason {
	if !configured {
		return []*v1.ExploreFitReason{{Code: "setup_unconfigured", Rule: "setup", Reference: "workspace.profile", Message: "No setup rules are saved yet; suggestions use the vegan default until you choose another diet, and recipe evidence is still checked."}}
	}
	var reasons []*v1.ExploreFitReason
	if len(profileState.ExcludedGroups) > 0 {
		reasons = append(reasons, &v1.ExploreFitReason{Code: "excluded_groups_clear", Rule: strings.Join(profileState.ExcludedGroups, ", "), Reference: "recipe.groups", Message: "No excluded food group is declared for this recipe."})
	}
	for _, allergen := range profileState.Allergies {
		if candidate.AllergenEvidence[allergen] == eligibility.DeclaredAbsent {
			reasons = append(reasons, &v1.ExploreFitReason{Code: "allergen_declared_absent", Rule: allergen, Reference: "recipe.allergens." + allergen, Message: "Recipe evidence declares this allergen absent within its stated scope."})
		}
	}
	for _, methodID := range decision.ViableMethodIDs {
		for _, method := range candidate.Methods {
			if method.ID == methodID {
				name := method.Name
				if name == "" {
					name = method.ID
				}
				reasons = append(reasons, &v1.ExploreFitReason{Code: "method_viable", Rule: name, Reference: "recipe.methods." + method.ID, Message: "This complete preparation method meets the recipe rules and your saved kitchen requirements.", MethodId: method.ID})
				break
			}
		}
	}
	if len(reasons) == 0 {
		reasons = append(reasons, &v1.ExploreFitReason{Code: "no_configured_conflicts", Rule: "active setup", Reference: "eligibility-v1", Message: "No conflict was found between the configured food rules and this recipe's declared requirements."})
	}
	return reasons
}

func exploreMethodAssessments(decision eligibility.Decision, item recipe.Recipe, devices []profile.KitchenDevice) []*v1.ExploreMethodAssessment {
	out := make([]*v1.ExploreMethodAssessment, 0, len(decision.Methods))
	for _, method := range decision.Methods {
		reasons := make([]*v1.ExploreFitReason, 0, len(method.Reasons)+1)
		for _, reason := range method.Reasons {
			reasons = append(reasons, &v1.ExploreFitReason{Code: reason.Code, Rule: reason.Rule, Reference: reason.Reference, Message: reason.Message, MethodId: method.MethodID})
		}
		if method.Status == eligibility.Eligible {
			name := method.MethodName
			if name == "" {
				name = method.MethodID
			}
			reasons = append(reasons, &v1.ExploreFitReason{Code: "method_viable", Rule: name, Reference: "recipe.methods." + method.MethodID, Message: "All explicit requirements for this method are available.", MethodId: method.MethodID})
		}
		assessment := &v1.ExploreMethodAssessment{MethodId: method.MethodID, MethodName: method.MethodName, Status: string(method.Status), Reasons: reasons}
		for _, reviewed := range item.Methods {
			if reviewed.ID == method.MethodID {
				assessment.RequiredAppliances = reviewed.RequiredAppliances
				if method.Status == eligibility.Eligible {
					assessment.ActiveMinutes, assessment.ElapsedMinutes = exploreMethodTiming(item, reviewed, devices)
				}
				break
			}
		}
		out = append(out, assessment)
	}
	return out
}

func eligibilityProfile(saved profile.Profile) eligibility.Profile {
	return profile.EligibilityProfile(saved)
}

func defaultEligibilityProfile() eligibility.Profile {
	return profile.EligibilityProfile(profile.Profile{Preset: profile.DefaultPreset, ActiveRules: profile.ExpandPreset(profile.DefaultPreset)})
}

func eligibilityMethods(methods []recipe.Method) []eligibility.Method {
	out := make([]eligibility.Method, 0, len(methods))
	for _, method := range methods {
		out = append(out, eligibility.Method{ID: method.ID, Name: method.Name, PreparationMode: method.PreparationMode, RequiredAppliances: method.RequiredAppliances, RequiredCookware: method.RequiredCookware, RequiredTools: method.RequiredTools, RequiredDeviceFunctions: method.RequiredDeviceFunctions})
	}
	return out
}

func (h *connectHandler) GetPlan(ctx context.Context, req *connect.Request[v1.GetPlanRequest]) (*connect.Response[v1.GetPlanResponse], error) {
	ownerSubject := workspace.LocalOwnerSubject
	if req.Msg.WorkspaceId == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("workspace_id is required"))
	}
	from, fromErr := parseLocalDate(req.Msg.FromDate)
	to, toErr := parseLocalDate(req.Msg.ToDate)
	if fromErr != nil || toErr != nil || to.Before(from) {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("from_date and to_date must be valid ordered YYYY-MM-DD dates"))
	}
	ownerWorkspace, err := h.workspaces.Get(ctx, req.Msg.WorkspaceId, ownerSubject)
	if err != nil {
		return nil, planningWorkspaceError(err)
	}
	plan, err := h.plans.GetSnapshot(ctx, req.Msg.WorkspaceId, req.Msg.FromDate, req.Msg.ToDate)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	revision, raw := plan.Revision, plan.Raw
	draft := internal.Draft{Occurrences: []internal.Occurrence{}, Unresolved: []internal.Unresolved{}}
	if raw != "" {
		if err := json.Unmarshal([]byte(raw), &draft); err != nil {
			return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("decode saved plan: %w", err))
		}
		if err := h.validatePlanWorkspaceReferences(ctx, req.Msg.WorkspaceId, raw); err != nil {
			if errors.Is(err, errPlanRecipeReferenceUnavailable) {
				return nil, connect.NewError(connect.CodeAborted, errors.New("saved plan references unavailable workspace recipes"))
			}
			return nil, connect.NewError(connect.CodeInternal, err)
		}
	}
	items, kitchen, err := h.prepRecipes(ctx, req.Msg.WorkspaceId, draft.Occurrences, req.Msg.FromDate, req.Msg.ToDate)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	prep := internal.BuildPrepWorkload(draft.Occurrences, items, kitchen.KitchenDevices, req.Msg.FromDate, req.Msg.ToDate)
	handoff := savedPrepHandoff(ownerWorkspace, plan, kitchen, prep)
	if handoff != nil {
		// A restore can replace the saved plan and rebase the profile
		// revision. Suppress the handoff if it crossed that boundary.
		latestWorkspace, err := h.workspaces.Get(ctx, ownerWorkspace.ID, ownerSubject)
		if err != nil || latestWorkspace.Revision != ownerWorkspace.Revision {
			handoff = nil
		}
	}
	draft.Occurrences = filterOccurrences(draft.Occurrences, req.Msg.FromDate, req.Msg.ToDate)
	draft.Unresolved = filterUnresolved(draft.Unresolved, req.Msg.FromDate, req.Msg.ToDate)
	var nutritionFit []nutrition.PlanDayFit
	if h.coverage != nil && (len(draft.Occurrences) > 0 || len(draft.Unresolved) > 0) {
		nutritionFit, _, err = h.coverage.FitPlan(ctx, req.Msg.WorkspaceId, &draft, nil, h.planningLocalDate())
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("assess saved-plan nutrition: %w", err))
		}
	}
	encoded, err := json.Marshal(draftWithPrep{Draft: draft, Prep: prep, PrepHandoff: handoff, NutritionFit: nutritionFit})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	hasPlan := len(draft.Occurrences) > 0 || len(draft.Unresolved) > 0
	response := &v1.GetPlanResponse{CurrentRevision: revision, DraftJson: string(encoded), HasPlan: hasPlan}
	if repo, ok := h.plans.(internal.SwapUndoRepository); ok && h.planFacts != nil {
		summary, err := repo.LatestUndo(ctx, req.Msg.WorkspaceId, req.Msg.FromDate, req.Msg.ToDate)
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, err)
		}
		if summary.ID != "" {
			response.LatestSwapUndo = &v1.PlanUndo{Id: summary.ID, AppliedRevision: summary.AppliedRevision}
			for _, slot := range summary.Scope {
				response.LatestSwapUndo.Scope = append(response.LatestSwapUndo.Scope, &v1.PlanSlotRef{Date: slot.Date, SlotName: slot.Slot})
			}
		}
	}
	if h.planReviews != nil && h.profiles != nil && len(draft.Occurrences) > 0 {
		saved, err := h.profiles.Get(ctx, req.Msg.WorkspaceId)
		var missing profile.ErrNotFound
		if err == nil {
			response.SavedMealEligibility = h.planReviews.Assess(ctx, req.Msg.WorkspaceId, revision, draft.Occurrences, nil, planeligibility.ProfileEvidence(saved))
		} else if !errors.As(err, &missing) {
			response.SavedMealEligibility = &sharedv1.SavedPlanAssessment{PlanRevision: revision, Unavailable: true}
		}
	}
	return connect.NewResponse(response), nil
}

func filterOccurrences(in []internal.Occurrence, from, to string) []internal.Occurrence {
	out := make([]internal.Occurrence, 0, len(in))
	for _, occurrence := range in {
		if occurrence.Date >= from && occurrence.Date <= to {
			out = append(out, occurrence)
		}
	}
	return out
}

func filterUnresolved(in []internal.Unresolved, from, to string) []internal.Unresolved {
	out := make([]internal.Unresolved, 0, len(in))
	for _, unresolved := range in {
		if unresolved.Date >= from && unresolved.Date <= to {
			out = append(out, unresolved)
		}
	}
	return out
}

func containsDate(dates []string, target string) bool {
	for _, date := range dates {
		if date == target {
			return true
		}
	}
	return false
}

func mapEvidence(in map[string]string) map[string]eligibility.EvidenceState {
	out := make(map[string]eligibility.EvidenceState, len(in))
	for key, value := range in {
		out[key] = eligibility.EvidenceState(value)
	}
	return out
}

func (h *connectHandler) ApplyPlan(ctx context.Context, req *connect.Request[v1.ApplyPlanRequest]) (*connect.Response[v1.ApplyPlanResponse], error) {
	ownerSubject := workspace.LocalOwnerSubject
	if req.Msg.WorkspaceId == "" || req.Msg.DraftJson == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("workspace_id and draft_json are required"))
	}
	if _, err := h.workspaces.Get(ctx, req.Msg.WorkspaceId, ownerSubject); err != nil {
		var nf workspace.ErrNotFound
		if errors.As(err, &nf) {
			return nil, connect.NewError(connect.CodeNotFound, err)
		}
		var f workspace.ErrForbidden
		if errors.As(err, &f) {
			return nil, connect.NewError(connect.CodePermissionDenied, err)
		}
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	if revision, found, err := h.plans.AppliedRevision(ctx, req.Msg.WorkspaceId, req.Msg.ExpectedRevision, req.Msg.DraftJson); err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	} else if found {
		var undoID string
		if repo, ok := h.plans.(internal.SwapUndoRepository); ok && h.planFacts != nil {
			undoID, err = repo.UndoIDForRevision(ctx, req.Msg.WorkspaceId, revision)
			if err != nil {
				return nil, connect.NewError(connect.CodeInternal, err)
			}
		}
		return appliedPlanResponse(revision, req.Msg.DraftJson, undoID)
	}
	currentRevision, currentRaw, err := h.plans.Get(ctx, req.Msg.WorkspaceId)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	if currentRevision != req.Msg.ExpectedRevision {
		return nil, connect.NewError(connect.CodeAborted, internal.ErrStaleInputs{WorkspaceID: req.Msg.WorkspaceId, Expected: req.Msg.ExpectedRevision, Actual: currentRevision})
	}
	var currentDraft, proposedDraft internal.Draft
	if currentRaw != "" {
		if err := json.Unmarshal([]byte(currentRaw), &currentDraft); err != nil {
			return nil, connect.NewError(connect.CodeInternal, err)
		}
	}
	if err := json.Unmarshal([]byte(req.Msg.DraftJson), &proposedDraft); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	if err := validateDraftDates(proposedDraft); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	if err := internal.ValidateHouseholdQuantities(proposedDraft.Occurrences); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	if err := internal.EnsureLockedOccurrencesRetained(currentDraft, proposedDraft); err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, err)
	}
	if err := h.validateNewBatches(ctx, req.Msg.WorkspaceId, currentDraft, proposedDraft); err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, err)
	}
	if err := h.validateReviewedImpactInputs(ctx, req.Msg.WorkspaceId, currentDraft, proposedDraft); err != nil {
		var stale staleReviewInputError
		if errors.As(err, &stale) {
			return nil, connect.NewError(connect.CodeAborted, err)
		}
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	preferences, err := h.preferenceState(ctx, req.Msg.WorkspaceId)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	if err := validateNewMealPreferences(currentDraft, proposedDraft, preferences); err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, err)
	}
	if err := h.validateGeneratedTargetFit(ctx, req.Msg.WorkspaceId, currentDraft, proposedDraft); err != nil {
		var stale staleNutritionTargets
		var conflict requiredNutritionConflict
		switch {
		case errors.As(err, &stale):
			return nil, connect.NewError(connect.CodeAborted, err)
		case errors.As(err, &conflict):
			return nil, connect.NewError(connect.CodeFailedPrecondition, err)
		default:
			return nil, connect.NewError(connect.CodeInternal, err)
		}
	}
	recipePins, err := mealMoveRecipePins(currentDraft, proposedDraft)
	if err != nil {
		return nil, err
	}
	if err := h.validateDraftInputs(ctx, req.Msg.WorkspaceId, proposedDraft, recipePins); err != nil {
		return nil, connect.NewError(connect.CodeAborted, err)
	}
	lockedSwap, err := h.validateLockedSwapReview(ctx, req.Msg.WorkspaceId, currentRevision, currentDraft, proposedDraft)
	if err != nil {
		return nil, err
	}
	revision, undoID, err := h.applyReviewedSwap(ctx, req.Msg.WorkspaceId, req.Msg.ExpectedRevision, req.Msg.DraftJson, currentDraft, proposedDraft, lockedSwap)
	if err != nil {
		var closed *connect.Error
		if errors.As(err, &closed) {
			return nil, closed
		}
		var stale internal.ErrStaleInputs
		if errors.As(err, &stale) {
			return nil, connect.NewError(connect.CodeAborted, err)
		}
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	return appliedPlanResponse(revision, req.Msg.DraftJson, undoID)
}

func appliedPlanResponse(revision int64, raw, undoID string) (*connect.Response[v1.ApplyPlanResponse], error) {
	var draft internal.Draft
	if err := json.Unmarshal([]byte(raw), &draft); err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	encoded, err := json.Marshal(draft.WithoutImpactReferences())
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	return connect.NewResponse(&v1.ApplyPlanResponse{Revision: revision, PlanJson: string(encoded), UndoId: undoID}), nil
}

func (h *connectHandler) PreviewSwap(ctx context.Context, req *connect.Request[v1.PreviewSwapRequest]) (*connect.Response[v1.PreviewSwapResponse], error) {
	ownerSubject := workspace.LocalOwnerSubject
	if req.Msg.WorkspaceId == "" || req.Msg.Date == "" || req.Msg.SlotName == "" || req.Msg.ReplacementRecipeId == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("workspace_id, date, slot_name, and replacement_recipe_id are required"))
	}
	if _, err := h.workspaces.Get(ctx, req.Msg.WorkspaceId, ownerSubject); err != nil {
		return nil, planningWorkspaceError(err)
	}
	current, raw, err := h.plans.Get(ctx, req.Msg.WorkspaceId)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	if current != req.Msg.ExpectedRevision {
		return nil, connect.NewError(connect.CodeAborted, internal.ErrStaleInputs{WorkspaceID: req.Msg.WorkspaceId, Expected: req.Msg.ExpectedRevision, Actual: current})
	}
	if raw == "" {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("save a meal plan before previewing a swap"))
	}
	var draft internal.Draft
	if err := json.Unmarshal([]byte(raw), &draft); err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	unlockSelected := req.Msg.GetUnlockSelected()
	targetSlot := internal.MealSlotKey{Date: req.Msg.Date, Slot: req.Msg.SlotName}
	if unlockSelected {
		if req.Msg.ReplaceMatchingFuture {
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("unlocking can only replace the selected meal"))
		}
		if err := h.checkLockedSwapHistory(ctx, req.Msg.WorkspaceId, targetSlot); err != nil {
			return nil, err
		}
	}
	replacement, err := h.recipes.Get(ctx, req.Msg.ReplacementRecipeId, req.Msg.WorkspaceId)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	if replacement.Revision == 0 {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("review the draft before using it in a plan"))
	}
	if replacement.Archived {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errArchivedRecipeAssignment)
	}
	active, err := h.activeSwapProfile(ctx, req.Msg.WorkspaceId)
	if err != nil {
		return nil, err
	}
	profileRevision := active.Revision
	if profileRevision != 0 {
		decision := eligibility.Evaluate(active, eligibility.Candidate{Revision: replacement.Revision, Groups: replacement.Groups, AllergenEvidence: mapEvidence(replacement.AllergenEvidence), Methods: eligibilityMethods(replacement.Methods)})
		if decision.Status != eligibility.Eligible {
			return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("replacement recipe does not satisfy active rules"))
		}
	}
	if unlockSelected && profileRevision == 0 {
		profileRevision, err = h.checkLockedSwapReplacement(ctx, req.Msg.WorkspaceId, replacement)
		if err != nil {
			return nil, err
		}
	}
	// A new scoped review checks the replacement against current rules even
	// when an older saved plan was made under a different preference revision.
	if unlockSelected {
		// The other assignments retain their immutable pins. Historical
		// generation inputs are outside the scope of this replacement.
		draft.InputReferences = []string{"workspace:" + req.Msg.WorkspaceId}
	} else {
		draft.InputReferences = slices.DeleteFunc(draft.InputReferences, func(ref string) bool { return strings.HasPrefix(ref, "profile:") })
	}
	appendPlanInputReference(&draft, fmt.Sprintf("profile:%d", profileRevision))
	if err := h.validateDraftInputs(ctx, req.Msg.WorkspaceId, draft, draft.Occurrences); err != nil {
		return nil, connect.NewError(connect.CodeAborted, err)
	}
	preferences, err := h.preferenceState(ctx, req.Msg.WorkspaceId)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	if preferences.Recipes[replacement.ID].Excluded {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("replacement meal is excluded from suggestions in settings"))
	}
	dependent, err := h.resolveDependentChoices(ctx, req.Msg.WorkspaceId, req.Msg.DependentChoices, active, preferences)
	if err != nil {
		return nil, err
	}
	preview, err := internal.PreviewSwap(draft, internal.SwapRequest{Date: req.Msg.Date, SlotName: req.Msg.SlotName, ReplacementID: replacement.ID, ReplacementRevision: replacement.Revision, ReplacementName: replacement.Name, ReplaceMatchingFuture: req.Msg.ReplaceMatchingFuture, UnlockSelected: unlockSelected, DependentChoices: dependent})
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	if err := h.checkLockedFreshCooking(ctx, req.Msg.WorkspaceId, preview, active); err != nil {
		return nil, err
	}
	if unlockSelected {
		for i, item := range draft.Occurrences {
			if item.Key() == targetSlot {
				reference, err := lockedSwapReference(req.Msg.WorkspaceId, current, profileRevision, item, preview.Draft.Occurrences[i])
				if err != nil {
					return nil, connect.NewError(connect.CodeInternal, err)
				}
				appendPlanInputReference(&preview.Draft, reference)
				break
			}
		}
	}
	if err := addPreparedBatchImpacts(ctx, h.shoppingEvidence.Inventory, req.Msg.WorkspaceId, &preview); err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	appendPlanInputReference(&preview.Draft, fmt.Sprintf("recipe:%s:%d", replacement.ID, replacement.Revision))
	for _, choice := range dependent {
		if !choice.LeaveUnresolved {
			appendPlanInputReference(&preview.Draft, fmt.Sprintf("recipe:%s:%d", choice.ReplacementID, choice.ReplacementRevision))
		}
	}
	impacts, err := h.reviewPlanTransition(ctx, req.Msg.WorkspaceId, current, draft, &preview.Draft, len(dependent) > 0)
	if err != nil {
		return nil, err
	}
	encoded, err := json.Marshal(struct {
		internal.SwapPreview
		planTransitionImpacts
	}{SwapPreview: preview, planTransitionImpacts: impacts})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	affected := make([]string, 0, len(preview.Changes))
	for _, change := range preview.Changes {
		if !containsDate(affected, change.Date) {
			affected = append(affected, change.Date)
		}
	}
	for _, change := range preview.LeftoverChanges {
		for _, date := range []string{change.Meal.Date, change.FormerSource.Date} {
			if !containsDate(affected, date) {
				affected = append(affected, date)
			}
		}
	}
	sort.Strings(affected)
	return connect.NewResponse(&v1.PreviewSwapResponse{Revision: current, PreviewJson: string(encoded), AffectedDates: affected}), nil
}

func addPreparedBatchImpacts(ctx context.Context, stock inventory.Repository, workspaceID string, preview *internal.SwapPreview) error {
	sources := make(map[recipeVersion]string)
	for _, change := range preview.Changes {
		sources[recipeVersion{id: change.BeforeID, revision: change.BeforeRevision}] = change.BeforeName
	}
	impacts, err := preparedBatchImpacts(ctx, stock, workspaceID, sources)
	if err != nil {
		return err
	}
	preview.PreparedBatchImpacts = impacts
	return nil
}

type recipeVersion struct {
	id       string
	revision int64
}

type staleReviewInputError struct {
	kind, expected, actual string
}

func (e staleReviewInputError) Error() string {
	return fmt.Sprintf("%s impact input changed: expected %s, actual %s; refresh the review", e.kind, e.expected, e.actual)
}

func (h *connectHandler) shoppingLines(ctx context.Context, workspaceID string, draft internal.Draft) ([]shopping.Line, error) {
	checked := map[string]bool{}
	if h.shopping != nil {
		var err error
		checked, err = h.shopping.Checked(ctx, workspaceID)
		if err != nil {
			return nil, err
		}
	}
	return h.deriveShoppingLines(ctx, workspaceID, draft, checked, "", "")
}

func (h *connectHandler) deriveShoppingLines(ctx context.Context, workspaceID string, draft internal.Draft, checked map[string]bool, fromDate, toDate string) ([]shopping.Line, error) {
	demand, err := shopping.PurchaseDemand(ctx, workspaceID, draft, h.shoppingEvidence.Inventory)
	if err != nil {
		return nil, err
	}
	lines, _, _, err := shopping.ProjectDemand(ctx, h.recipes, workspaceID, demand, checked, fromDate, toDate, h.shoppingEvidence)
	return lines, err
}

func shoppingImpactReference(lines []shopping.Line) (string, error) {
	snapshot := append([]shopping.Line(nil), lines...)
	for index := range snapshot {
		snapshot[index].Checked = false
	}
	return jsonImpactReference("shopping-impact", snapshot)
}

func (h *connectHandler) validateReviewedImpactInputs(ctx context.Context, workspaceID string, before, proposed internal.Draft) error {
	for _, reference := range proposed.InputReferences {
		switch {
		case strings.HasPrefix(reference, preparedAvailabilityImpact+":"):
			if err := h.validatePreparedReference(ctx, workspaceID, before, reference); err != nil {
				return err
			}
		case strings.HasPrefix(reference, "preferences-impact:"):
			preferences, err := h.preferenceState(ctx, workspaceID)
			if err != nil {
				return err
			}
			actual, err := mealPreferencesReference(preferences)
			if err != nil {
				return err
			}
			if actual != reference {
				return staleReviewInputError{kind: "meal preferences", expected: reference, actual: actual}
			}
		case strings.HasPrefix(reference, "shopping-impact:"):
			lines, err := h.shoppingLines(ctx, workspaceID, proposed)
			if err != nil {
				return err
			}
			actual, err := shoppingImpactReference(lines)
			if err != nil {
				return err
			}
			if actual != reference {
				return staleReviewInputError{kind: "shopping", expected: reference, actual: actual}
			}
		case strings.HasPrefix(reference, "batch-impact:"):
			actual, err := batchImpactReference(ctx, h.shoppingEvidence.Inventory, workspaceID, before, proposed)
			if err != nil {
				return err
			}
			if actual != reference {
				return staleReviewInputError{kind: "prepared batch", expected: reference, actual: actual}
			}
		case strings.HasPrefix(reference, "prep-impact:"):
			changes, err := h.prepImpact(ctx, workspaceID, before, proposed)
			if err != nil {
				return err
			}
			actual, err := jsonImpactReference("prep-impact", changes)
			if err != nil {
				return err
			}
			if actual != reference {
				return staleReviewInputError{kind: "prep workload", expected: reference, actual: actual}
			}
		case strings.HasPrefix(reference, "nutrition-impact:"):
			changes, err := h.nutritionImpact(ctx, workspaceID, before, proposed)
			if err != nil {
				return err
			}
			actual, err := jsonImpactReference("nutrition-impact", changes)
			if err != nil {
				return err
			}
			if actual != reference {
				return staleReviewInputError{kind: "nutrition", expected: reference, actual: actual}
			}
		}
	}
	return nil
}

func batchImpactReference(ctx context.Context, stock inventory.Repository, workspaceID string, before, after internal.Draft) (string, error) {
	if _, ok := stock.(inventory.BatchRepository); !ok {
		return "", nil
	}
	bySlot := make(map[string]internal.Occurrence, len(after.Occurrences))
	for _, occurrence := range after.Occurrences {
		bySlot[occurrence.Date+"\x00"+occurrence.SlotName] = occurrence
	}
	sources := make(map[recipeVersion]string)
	for _, original := range before.Occurrences {
		current, exists := bySlot[original.Date+"\x00"+original.SlotName]
		if original.RecipeID == "" || !exists || current.RecipeID != original.RecipeID || current.RecipeRevision != original.RecipeRevision || current.PrepQuantity() != original.PrepQuantity() {
			sources[recipeVersion{id: original.RecipeID, revision: original.RecipeRevision}] = original.RecipeName
		}
	}
	impacts, err := preparedBatchImpacts(ctx, stock, workspaceID, sources)
	if err != nil {
		return "", err
	}
	return jsonImpactReference("batch-impact", impacts)
}

func preparedBatchImpacts(ctx context.Context, stock inventory.Repository, workspaceID string, sources map[recipeVersion]string) ([]internal.PreparedBatchImpact, error) {
	batchRepo, ok := stock.(inventory.BatchRepository)
	if !ok || len(sources) == 0 {
		return []internal.PreparedBatchImpact{}, nil
	}
	batches, err := batchRepo.ListBatches(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	impacts := make([]internal.PreparedBatchImpact, 0)
	for _, batch := range batches {
		name, relevant := sources[recipeVersion{id: batch.RecipeID, revision: batch.RecipeRevision}]
		if !relevant {
			continue
		}
		if !batch.Available.IsUnknown() {
			if comparison, compareErr := decimalx.Compare(batch.Available, decimalx.KnownInt(0)); compareErr != nil || comparison <= 0 {
				continue
			}
		}
		impacts = append(impacts, internal.PreparedBatchImpact{BatchID: batch.ID, RecipeID: batch.RecipeID, RecipeName: name, RecipeRevision: batch.RecipeRevision, Available: batch.Available.String(), Unit: batch.Unit})
	}
	for i := 0; i < len(impacts); i++ {
		for j := i + 1; j < len(impacts); j++ {
			if impacts[j].RecipeID < impacts[i].RecipeID || (impacts[j].RecipeID == impacts[i].RecipeID && (impacts[j].RecipeRevision < impacts[i].RecipeRevision || (impacts[j].RecipeRevision == impacts[i].RecipeRevision && impacts[j].BatchID < impacts[i].BatchID))) {
				impacts[i], impacts[j] = impacts[j], impacts[i]
			}
		}
	}
	return impacts, nil
}

func jsonImpactReference(kind string, value any) (string, error) {
	encoded, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	digest := sha256.Sum256(encoded)
	return kind + ":" + hex.EncodeToString(digest[:]), nil
}

func planningWorkspaceError(err error) error {
	var nf workspace.ErrNotFound
	if errors.As(err, &nf) {
		return connect.NewError(connect.CodeNotFound, err)
	}
	var f workspace.ErrForbidden
	if errors.As(err, &f) {
		return connect.NewError(connect.CodePermissionDenied, err)
	}
	return connect.NewError(connect.CodeInternal, err)
}

func (h *connectHandler) GetShoppingPreview(ctx context.Context, req *connect.Request[v1.GetShoppingPreviewRequest]) (*connect.Response[v1.GetShoppingPreviewResponse], error) {
	ownerSubject := workspace.LocalOwnerSubject
	if req.Msg.WorkspaceId == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("workspace_id is required"))
	}
	if _, err := h.workspaces.Get(ctx, req.Msg.WorkspaceId, ownerSubject); err != nil {
		return nil, planningWorkspaceError(err)
	}
	revision, draft, previous, err := h.plans.ShoppingPlan(ctx, req.Msg.WorkspaceId)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	if req.Msg.ExpectedRevision >= 0 && revision != req.Msg.ExpectedRevision {
		return nil, connect.NewError(connect.CodeAborted, internal.ErrStaleInputs{WorkspaceID: req.Msg.WorkspaceId, Expected: req.Msg.ExpectedRevision, Actual: revision})
	}
	fromDate, toDate := req.Msg.GetFromDate(), req.Msg.GetToDate()
	if (fromDate == "") != (toDate == "") {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("from_date and to_date must be provided together"))
	}
	var spendFrom, spendUntil time.Time
	if fromDate != "" {
		zone := time.UTC
		if name := req.Msg.GetTimeZone(); name != "" {
			zone, err = time.LoadLocation(name)
			if err != nil || name == "Local" {
				return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("time_zone must be an IANA time zone"))
			}
		}
		from, fromErr := time.ParseInLocation(time.DateOnly, fromDate, zone)
		to, toErr := time.ParseInLocation(time.DateOnly, toDate, zone)
		if fromErr != nil || toErr != nil || toDate < fromDate {
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("from_date and to_date must be valid dates with from_date on or before to_date"))
		}
		spendFrom, spendUntil = from, to.AddDate(0, 0, 1)
	}
	checked := map[string]bool{}
	haveThis := map[string]bool{}
	var receipt, requestedReceipt *shopping.RecordedReview
	var manual shopping.ManualList
	var pending []shopping.Pickup
	var spend shopping.PurchaseSpend
	if h.shopping == nil && req.Msg.PurchaseReviewId != "" {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("shopping storage is unavailable"))
	}
	if h.shopping != nil {
		checked, err = h.shopping.Checked(ctx, req.Msg.WorkspaceId)
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, err)
		}
		haveThis, err = h.shopping.HaveThis(ctx, req.Msg.WorkspaceId)
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, err)
		}
		manual, err = h.shopping.ManualList(ctx, req.Msg.WorkspaceId)
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, err)
		}
		pending, err = h.shopping.PendingPickups(ctx, req.Msg.WorkspaceId)
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, err)
		}
		receipt, err = h.shopping.LatestPurchaseReview(ctx, req.Msg.WorkspaceId)
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, err)
		}
		spend, err = h.shopping.PurchaseSpend(ctx, req.Msg.WorkspaceId, spendFrom, spendUntil)
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, err)
		}
		if reviewID := req.Msg.PurchaseReviewId; reviewID != "" {
			requestedReceipt = receipt
			if receipt == nil || receipt.ID != reviewID {
				requestedReceipt, err = h.shopping.PurchaseReview(ctx, req.Msg.WorkspaceId, reviewID)
				if err != nil {
					return nil, connect.NewError(connect.CodeInternal, err)
				}
			}
		}
	}
	actuals := map[string]shopping.PurchaseLine{}
	if receipt != nil {
		for _, line := range receipt.Lines {
			actuals[line.Key] = line
		}
	}
	plans := []internal.Draft{draft}
	if previous != nil {
		plans = append(plans, *previous)
	}
	demands, err := shopping.PurchaseDemands(ctx, req.Msg.WorkspaceId, h.shoppingEvidence.Inventory, plans...)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	lines, demand, recipes, err := shopping.ProjectDemand(ctx, h.recipes, req.Msg.WorkspaceId, demands[0], checked, fromDate, toDate, h.shoppingEvidence)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	out := &v1.GetShoppingPreviewResponse{Revision: revision, LatestPurchaseReview: purchaseReviewMessage(receipt), AisleOrder: manual.Aisles.Order}
	if spend.TotalLines > 0 {
		out.ActualSpend = &v1.ShoppingActualSpend{
			KnownAmount: spend.KnownAmount, PricedLines: spend.PricedLines, TotalLines: spend.TotalLines,
		}
	}
	out.Preparations = shoppingPreparationMessages(shopping.DemandPreparations(draft, demand, recipes))
	if previous != nil {
		priorDemand := shopping.ScopeDemand(demands[1], fromDate, toDate)
		priorRecipes, err := shopping.LoadSelectedRecipes(ctx, h.recipes, req.Msg.WorkspaceId, priorDemand)
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, err)
		}
		priorLines := shopping.Derive(priorDemand, priorRecipes, nil)
		currentLines := shopping.Derive(demand, recipes, nil)
		for _, change := range shopping.PlanDemandChanges(priorLines, currentLines) {
			out.DemandChanges = append(out.DemandChanges, &v1.ShoppingDemandChange{
				LineKey: change.Key, Label: change.Label, Kind: change.Kind,
				BeforeNeed: change.Before.String(), AfterNeed: change.After.String(),
				ChangeAmount: change.Amount.String(), Unit: change.Unit,
			})
		}
		for _, addition := range shopping.AddedQuantities(priorLines, currentLines) {
			out.AddedQuantities = append(out.AddedQuantities, &v1.ShoppingAddedQuantity{
				LineKey: addition.Key, Label: addition.Label, Amount: addition.Amount.String(), Unit: addition.Unit,
			})
		}
	}
	for i := range lines {
		lines[i].HaveThis = haveThis[lines[i].Key]
		if actual, ok := actuals[lines[i].Key]; ok {
			if !actual.Omitted {
				lines[i].ActualQuantity = actual.Amount.String()
			}
			lines[i].ActualUnit, lines[i].ActualPrice, lines[i].PurchaseOmitted = actual.Unit, actual.Price, actual.Omitted
		}
	}
	for _, line := range manual.Active {
		line.Checked = checked[line.Key]
		lines = append(lines, line)
	}
	lines = applyPendingPickups(lines, pending)
	manual.Aisles.Sort(lines)
	if req.Msg.PurchaseReviewId != "" {
		out.PurchaseLookup = &v1.ShoppingPurchaseLookup{Receipt: purchaseReviewMessage(requestedReceipt)}
	}
	for _, line := range lines {
		if actual := spend.ByLine[line.Key]; actual != "" {
			line.ActualSpend = actual
		}
		out.Lines = append(out.Lines, shoppingLineMessage(line))
	}
	for _, line := range manual.History {
		out.ManualHistory = append(out.ManualHistory, shoppingLineMessage(line))
	}
	return connect.NewResponse(out), nil
}

func purchaseReviewMessage(receipt *shopping.RecordedReview) *v1.ShoppingPurchaseReview {
	if receipt == nil {
		return nil
	}
	message := &v1.ShoppingPurchaseReview{ReviewId: receipt.ID, CreatedAt: receipt.CreatedAt, RecoveryAvailable: receipt.RecoveryAvailable,
		RecoveredAt: receipt.RecoveredAt, ReplacementReviewId: receipt.ReplacementReviewID}
	for _, line := range receipt.Lines {
		amount := ""
		if !line.Omitted {
			amount = line.Amount.String()
		}
		message.Lines = append(message.Lines, &v1.ShoppingPurchaseActual{LineKey: line.Key, ItemId: line.ItemID,
			Amount: amount, Unit: line.Unit, Price: line.Price, Omitted: line.Omitted, Label: line.Label, PickupId: line.PickupID, PurchaseOnly: line.PurchaseOnly})
	}
	return message
}

func (h *connectHandler) SetShoppingHaveThis(ctx context.Context, req *connect.Request[v1.SetShoppingHaveThisRequest]) (*connect.Response[v1.SetShoppingHaveThisResponse], error) {
	ownerSubject := workspace.LocalOwnerSubject
	if req.Msg.WorkspaceId == "" || req.Msg.LineKey == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("workspace_id and line_key are required"))
	}
	if _, err := h.workspaces.Get(ctx, req.Msg.WorkspaceId, ownerSubject); err != nil {
		return nil, planningWorkspaceError(err)
	}
	if h.shopping == nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("shopping storage is unavailable"))
	}
	if err := h.shopping.SetHaveThis(ctx, req.Msg.WorkspaceId, req.Msg.LineKey, req.Msg.HaveThis); err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	return connect.NewResponse(&v1.SetShoppingHaveThisResponse{HaveThis: req.Msg.HaveThis}), nil
}

func (h *connectHandler) ConfirmShoppingPurchases(ctx context.Context, req *connect.Request[v1.ConfirmShoppingPurchasesRequest]) (*connect.Response[v1.ConfirmShoppingPurchasesResponse], error) {
	ownerSubject := workspace.LocalOwnerSubject
	if req.Msg.WorkspaceId == "" || req.Msg.ReviewId == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("workspace_id and review_id are required"))
	}
	if _, err := h.workspaces.Get(ctx, req.Msg.WorkspaceId, ownerSubject); err != nil {
		return nil, planningWorkspaceError(err)
	}
	if h.shopping == nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("shopping storage is unavailable"))
	}
	lines, err := parsePurchaseActuals(req.Msg.Lines)
	if err != nil {
		return nil, err
	}
	if err := h.shopping.ConfirmPurchases(ctx, req.Msg.WorkspaceId, req.Msg.ReviewId, lines); err != nil {
		return nil, shoppingPurchaseError(err)
	}
	return connect.NewResponse(&v1.ConfirmShoppingPurchasesResponse{Confirmed: true}), nil
}

func shoppingPurchaseError(err error) error {
	switch {
	case errors.Is(err, shopping.ErrInvalidPurchase), errors.Is(err, shopping.ErrInvalidShoppingItem):
		return connect.NewError(connect.CodeInvalidArgument, err)
	case errors.Is(err, shopping.ErrPurchaseNotFound), errors.Is(err, shopping.ErrShoppingItemMissing):
		return connect.NewError(connect.CodeNotFound, err)
	case errors.Is(err, shopping.ErrPurchaseConflict), errors.Is(err, shopping.ErrShoppingItemChanged), errors.Is(err, shopping.ErrPickupChanged), errors.Is(err, shopping.ErrChecklistPlanChanged):
		return connect.NewError(connect.CodeAborted, err)
	case errors.Is(err, shopping.ErrMissingPurchaseStock), errors.Is(err, shopping.ErrPurchaseStockShortfall), errors.Is(err, shopping.ErrPurchasePreviewChanged), errors.Is(err, shopping.ErrPickupUnit):
		return connect.NewError(connect.CodeFailedPrecondition, err)
	default:
		return connect.NewError(connect.CodeInternal, err)
	}
}

func parsePurchaseActuals(actuals []*v1.ShoppingPurchaseActual) ([]shopping.PurchaseLine, error) {
	lines := make([]shopping.PurchaseLine, 0, len(actuals))
	for _, actual := range actuals {
		if actual == nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("purchase rows cannot be empty"))
		}
		amount := decimalx.Unknown
		if !actual.Omitted {
			var err error
			amount, err = decimalx.Parse(actual.Amount)
			if err != nil {
				return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("purchase amount for %q: %w", actual.LineKey, err))
			}
		}
		lines = append(lines, shopping.PurchaseLine{Key: actual.LineKey, ItemID: actual.ItemId, Amount: amount, Unit: actual.Unit, Price: actual.Price, Omitted: actual.Omitted, PickupID: actual.PickupId, PurchaseOnly: actual.PurchaseOnly})
	}
	return lines, nil
}

func (h *connectHandler) SetShoppingChecked(ctx context.Context, req *connect.Request[v1.SetShoppingCheckedRequest]) (*connect.Response[v1.SetShoppingCheckedResponse], error) {
	ownerSubject := workspace.LocalOwnerSubject
	if req.Msg.WorkspaceId == "" || req.Msg.LineKey == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("workspace_id and line_key are required"))
	}
	if _, err := h.workspaces.Get(ctx, req.Msg.WorkspaceId, ownerSubject); err != nil {
		return nil, planningWorkspaceError(err)
	}
	if h.shopping == nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("shopping checklist is unavailable"))
	}
	var err error
	if req.Msg.ExpectedPlanRevision != nil {
		err = h.shopping.SetCheckedAtRevision(ctx, req.Msg.WorkspaceId, req.Msg.LineKey, req.Msg.Checked, *req.Msg.ExpectedPlanRevision)
	} else {
		err = h.shopping.SetChecked(ctx, req.Msg.WorkspaceId, req.Msg.LineKey, req.Msg.Checked)
	}
	if err != nil {
		return nil, shoppingPurchaseError(err)
	}
	return connect.NewResponse(&v1.SetShoppingCheckedResponse{Checked: req.Msg.Checked}), nil
}

func (h *connectHandler) RecordFeedback(ctx context.Context, req *connect.Request[v1.RecordFeedbackRequest]) (*connect.Response[v1.RecordFeedbackResponse], error) {
	ownerSubject := workspace.LocalOwnerSubject
	if req.Msg.WorkspaceId == "" || req.Msg.Date == "" || req.Msg.RecipeId == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("workspace_id, date, and recipe_id are required"))
	}
	if _, err := h.workspaces.Get(ctx, req.Msg.WorkspaceId, ownerSubject); err != nil {
		return nil, planningWorkspaceError(err)
	}
	revision, raw, err := h.plans.Get(ctx, req.Msg.WorkspaceId)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	if revision != req.Msg.ExpectedRevision {
		return nil, connect.NewError(connect.CodeAborted, internal.ErrStaleInputs{WorkspaceID: req.Msg.WorkspaceId, Expected: req.Msg.ExpectedRevision, Actual: revision})
	}
	var draft internal.Draft
	if err := json.Unmarshal([]byte(raw), &draft); err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	found := false
	for _, occurrence := range draft.Occurrences {
		if occurrence.Date == req.Msg.Date && occurrence.RecipeID == req.Msg.RecipeId {
			found = true
			break
		}
	}
	if !found {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("feedback must reference the planned recipe for that date"))
	}
	if h.feedback == nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("feedback is unavailable"))
	}
	saved, err := h.feedback.Record(ctx, feedback.Feedback{WorkspaceID: req.Msg.WorkspaceId, Date: req.Msg.Date, RecipeID: req.Msg.RecipeId, Portion: req.Msg.Portion, Minutes: int(req.Msg.Minutes)})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	if saved.Minutes < math.MinInt32 || saved.Minutes > math.MaxInt32 {
		return nil, connect.NewError(connect.CodeInternal, errors.New("stored feedback minutes are out of range"))
	}
	return connect.NewResponse(&v1.RecordFeedbackResponse{Date: saved.Date, RecipeId: saved.RecipeID, Portion: saved.Portion, Minutes: int32(saved.Minutes)}), nil // #nosec G115 -- stored feedback minutes are range checked above.
}

func (h *connectHandler) UndoFeedback(ctx context.Context, req *connect.Request[v1.UndoFeedbackRequest]) (*connect.Response[v1.UndoFeedbackResponse], error) {
	ownerSubject := workspace.LocalOwnerSubject
	if req.Msg.WorkspaceId == "" || req.Msg.Date == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("workspace_id and date are required"))
	}
	if _, err := h.workspaces.Get(ctx, req.Msg.WorkspaceId, ownerSubject); err != nil {
		return nil, planningWorkspaceError(err)
	}
	if h.feedback == nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("feedback is unavailable"))
	}
	if err := h.feedback.Undo(ctx, req.Msg.WorkspaceId, req.Msg.Date); err != nil {
		return nil, connect.NewError(connect.CodeNotFound, err)
	}
	return connect.NewResponse(&v1.UndoFeedbackResponse{Undone: true}), nil
}

func (h *connectHandler) validateDraftInputs(ctx context.Context, workspaceID string, draft internal.Draft, savedOccurrences []internal.Occurrence) error {
	now := h.planningNow()
	var saved profile.Profile
	if h.profiles != nil {
		var err error
		saved, err = h.profiles.Get(ctx, workspaceID)
		var nf profile.ErrNotFound
		if err != nil && !errors.As(err, &nf) {
			return err
		}
	}
	for _, ref := range draft.InputReferences {
		if date, ok := strings.CutPrefix(ref, "temporary-priorities-impact:"); ok && date < saved.TemporaryPriorities.LocalDate(now) {
			return errors.New("A meal date covered by temporary priorities has ended. Generate a fresh draft before applying.")
		}
		if h.profiles != nil {
			if revision, ok := strings.CutPrefix(ref, "profile:"); ok {
				expected, parseErr := strconv.ParseInt(revision, 10, 64)
				if parseErr == nil && saved.Revision != expected {
					return fmt.Errorf("profile input changed: expected revision %d, actual %d", expected, saved.Revision)
				}
			}
		}
	}
	items, err := h.recipes.List(ctx, workspaceID)
	if err != nil {
		return err
	}
	actual := make(map[string]int64, len(items))
	archived := make(map[string]bool)
	for _, item := range items {
		actual[item.ID] = item.Revision
		if item.Archived {
			archived[item.ID] = true
		}
	}
	for _, ref := range draft.InputReferences {
		if strings.HasPrefix(ref, planningPriceImpact) {
			active := eligibilityProfile(saved)
			candidates := make([]internal.Candidate, 0, len(items))
			for _, item := range items {
				if item.Revision == 0 || item.Archived {
					continue
				}
				candidates = append(candidates, planningCandidate(prepRecipe(active, item)))
			}
			reference, err := h.rankPortionCosts(ctx, workspaceID, items, candidates, now)
			if err != nil {
				return err
			}
			if reference != ref {
				return errors.New("Available portion-price evidence changed. Generate a fresh draft before applying.")
			}
		}
		parts := strings.Split(ref, ":")
		if len(parts) != 3 || parts[0] != "recipe" {
			continue
		}
		expected, parseErr := strconv.ParseInt(parts[2], 10, 64)
		if parseErr != nil {
			continue
		}
		current, ok := actual[parts[1]]
		if !ok || current != expected {
			return fmt.Errorf("recipe input changed: %s expected revision %d, actual %d", parts[1], expected, current)
		}
	}
	savedBySlot := make(map[internal.MealSlotKey]internal.Occurrence, len(savedOccurrences))
	for _, occurrence := range savedOccurrences {
		savedBySlot[occurrence.Key()] = occurrence
	}
	for _, occurrence := range draft.Occurrences {
		if occurrence.RecipeID == "" {
			continue
		}
		previous := savedBySlot[occurrence.Key()]
		if previous.RecipeID == occurrence.RecipeID && previous.RecipeRevision == occurrence.RecipeRevision {
			continue
		}
		if archived[occurrence.RecipeID] {
			return errArchivedRecipeAssignment
		}
		current, ok := actual[occurrence.RecipeID]
		if !ok {
			return fmt.Errorf("recipe occurrence input changed: %s expected revision %d, actual unavailable", occurrence.RecipeID, occurrence.RecipeRevision)
		}
		if occurrence.RecipeRevision != 0 && current != occurrence.RecipeRevision {
			return fmt.Errorf("recipe occurrence input changed: %s expected revision %d, actual %d", occurrence.RecipeID, occurrence.RecipeRevision, current)
		}
	}
	for _, unresolved := range draft.Unresolved {
		for _, candidateID := range unresolved.CandidateIDs {
			if _, ok := actual[candidateID]; !ok {
				return fmt.Errorf("unresolved candidate recipe input changed: %s", candidateID)
			}
		}
	}
	return nil
}

func parseLocalDate(value string) (time.Time, error) {
	const layout = "2006-01-02"
	parsed, err := time.Parse(layout, value)
	if err != nil {
		return time.Time{}, fmt.Errorf("%q is not a valid local date in %s format: %w", value, layout, err)
	}
	if parsed.Format(layout) != value {
		return time.Time{}, fmt.Errorf("%q is not a valid local date in %s format", value, layout)
	}
	return parsed, nil
}

func validateDraftDates(draft internal.Draft) error {
	for _, occurrence := range draft.Occurrences {
		if _, err := parseLocalDate(occurrence.Date); err != nil {
			return fmt.Errorf("occurrence date: %w", err)
		}
	}
	for _, unresolved := range draft.Unresolved {
		if _, err := parseLocalDate(unresolved.Date); err != nil {
			return fmt.Errorf("unresolved date: %w", err)
		}
	}
	return nil
}

func (h *connectHandler) validatePlanWorkspaceReferences(ctx context.Context, workspaceID, raw string) error {
	var draft internal.Draft
	if err := json.Unmarshal([]byte(raw), &draft); err != nil {
		return err
	}
	for _, occurrence := range draft.Occurrences {
		if occurrence.RecipeID == "" {
			continue
		}
		var err error
		if occurrence.RecipeRevision > 0 {
			_, err = h.recipes.GetRevision(ctx, occurrence.RecipeID, workspaceID, occurrence.RecipeRevision)
		} else {
			var item recipe.Recipe
			item, err = h.recipes.Get(ctx, occurrence.RecipeID, workspaceID)
			if err == nil && item.Revision == 0 {
				return connect.NewError(connect.CodeFailedPrecondition, errors.New("review the draft before using it in a plan"))
			}
		}
		if err != nil {
			return planWorkspaceRecipeReferenceError(err)
		}
	}
	for _, unresolved := range draft.Unresolved {
		for _, candidateID := range unresolved.CandidateIDs {
			if _, err := h.recipes.Get(ctx, candidateID, workspaceID); err != nil {
				return planWorkspaceRecipeReferenceError(err)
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
		if _, err := h.recipes.GetRevision(ctx, parts[1], workspaceID, revision); err != nil {
			return planWorkspaceRecipeReferenceError(err)
		}
	}
	return nil
}

func planWorkspaceRecipeReferenceError(err error) error {
	var notFound recipe.ErrNotFound
	if errors.As(err, &notFound) {
		return errPlanRecipeReferenceUnavailable
	}
	var forbidden recipe.ErrForbidden
	if errors.As(err, &forbidden) {
		return errPlanRecipeReferenceUnavailable
	}
	return err
}

func appendPlanInputReference(draft *internal.Draft, reference string) {
	for _, existing := range draft.InputReferences {
		if existing == reference {
			return
		}
	}
	draft.InputReferences = append(draft.InputReferences, reference)
}
