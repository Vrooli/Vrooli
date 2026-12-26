package recipe

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	catalogv1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/catalog"
	catalogconnect "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/catalog/catalog_v1connect"
	recipev1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/recipe"
	recipeconnect "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/recipe/recipe_v1connect"
	workspaceconnect "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/workspace/workspace_v1connect"
	"google.golang.org/protobuf/types/known/timestamppb"
	"nutrition-planner/cli/domains/workspace"
)

type handlers struct {
	client          recipeconnect.RecipeServiceClient
	catalogClient   catalogconnect.CatalogServiceClient
	workspaceClient workspaceconnect.WorkspaceServiceClient
}

func newHandlers(core *cliapp.ScenarioApp) *handlers {
	httpClient, baseURL := cliapp.NewConnectHTTPClient(core)
	return &handlers{
		client:          recipeconnect.NewRecipeServiceClient(httpClient, baseURL),
		catalogClient:   catalogconnect.NewCatalogServiceClient(httpClient, baseURL),
		workspaceClient: workspace.NewClient(core),
	}
}

type recipeReview struct {
	recipe *recipev1.Recipe
	foods  map[string]*catalogv1.CatalogRevision
}

func (h *handlers) reviewCall(ctx cliapp.OperationContext) (*recipeReview, error) {
	workspaceID, err := h.localWorkspaceID()
	if err != nil {
		return nil, err
	}
	resp, err := h.client.GetRecipe(context.Background(), connect.NewRequest(&recipev1.GetRecipeRequest{WorkspaceId: workspaceID, Id: ctx.Flag("recipe-id")}))
	if err != nil {
		return nil, cliapp.WrapAPIError("get recipe", err, nil)
	}
	if resp == nil || resp.Msg == nil || resp.Msg.Recipe == nil {
		return nil, fmt.Errorf("server returned no recipe")
	}
	return h.loadFoodEvidence(workspaceID, resp.Msg.Recipe)
}

func (h *handlers) loadFoodEvidence(workspaceID string, recipe *recipev1.Recipe) (*recipeReview, error) {
	review := &recipeReview{recipe: recipe, foods: make(map[string]*catalogv1.CatalogRevision)}
	for _, ingredient := range review.recipe.Ingredients {
		if ingredient == nil || ingredient.CatalogRevisionId == "" || ingredient.CatalogRevision < 1 {
			continue
		}
		key := fmt.Sprintf("%s/%d", ingredient.CatalogRevisionId, ingredient.CatalogRevision)
		if _, ok := review.foods[key]; ok {
			continue
		}
		food, err := h.catalogClient.GetRevision(context.Background(), connect.NewRequest(&catalogv1.GetRevisionRequest{WorkspaceId: workspaceID, Id: ingredient.CatalogRevisionId, Revision: ingredient.CatalogRevision}))
		if err != nil {
			return nil, cliapp.WrapAPIError("get linked food revision", err, nil)
		}
		if food == nil || food.Msg == nil || food.Msg.Revision == nil {
			return nil, fmt.Errorf("server returned no linked food revision %s", key)
		}
		review.foods[key] = food.Msg.Revision
	}
	return review, nil
}

func (h *handlers) reviewReportData(review *recipeReview) cliapp.MutationReport {
	r := review.recipe
	lines := []string{fmt.Sprintf("%s — %s [revision=%d status=%s]", r.Id, r.Name, r.Revision, r.Status)}
	var nextCommands []string
	linked := 0
	for _, ingredient := range r.Ingredients {
		if ingredient == nil {
			continue
		}
		if ingredient.CatalogRevisionId == "" || ingredient.CatalogRevision < 1 {
			lines = append(lines, fmt.Sprintf("Ingredient %s — %s: unlinked", ingredient.Id, ingredient.Name))
			nextCommands = append(nextCommands, fmt.Sprintf("nutrition-planner food search --query %s", shellQuote(ingredient.Name)))
			continue
		}
		linked++
		food := review.foods[fmt.Sprintf("%s/%d", ingredient.CatalogRevisionId, ingredient.CatalogRevision)]
		if food == nil {
			lines = append(lines, fmt.Sprintf("Ingredient %s — %s: linked to %s revision %d; nutrient evidence unavailable", ingredient.Id, ingredient.Name, ingredient.CatalogRevisionId, ingredient.CatalogRevision))
			continue
		}
		evidenceCounts := map[string]int{}
		for _, nutrient := range food.Nutrients {
			if nutrient != nil {
				evidenceCounts[nutrient.Evidence]++
			}
		}
		evidence := make([]string, 0, len(evidenceCounts))
		for kind, count := range evidenceCounts {
			evidence = append(evidence, fmt.Sprintf("%s=%d", kind, count))
		}
		sort.Strings(evidence)
		if len(evidence) == 0 {
			evidence = []string{"none"}
		}
		lines = append(lines, fmt.Sprintf("Ingredient %s — %s: linked to %s revision %d (%s); %d nutrient value(s), evidence %s. Unreported nutrients remain unknown, not zero.", ingredient.Id, ingredient.Name, food.Id, food.Revision, food.Name, len(food.Nutrients), strings.Join(evidence, ", ")))
	}
	lines = append(lines, fmt.Sprintf("Food-record links: %d/%d ingredients. Link coverage does not establish complete nutrient evidence.", linked, len(r.Ingredients)))
	return cliapp.MutationReport{Result: lines, NextCommand: nextCommands}
}

func (h *handlers) linkFoodCall(ctx cliapp.OperationContext) (*recipeReview, error) {
	workspaceID, err := h.localWorkspaceID()
	if err != nil {
		return nil, err
	}
	recipeID := ctx.Flag("recipe-id")
	resp, err := h.client.GetRecipe(context.Background(), connect.NewRequest(&recipev1.GetRecipeRequest{WorkspaceId: workspaceID, Id: recipeID}))
	if err != nil {
		return nil, cliapp.WrapAPIError("get recipe before linking food", err, nil)
	}
	if resp == nil || resp.Msg == nil || resp.Msg.Recipe == nil {
		return nil, fmt.Errorf("server returned no recipe")
	}
	r := resp.Msg.Recipe
	var selected *recipev1.RecipeIngredient
	for _, ingredient := range r.Ingredients {
		if ingredient != nil && ingredient.Id == ctx.Flag("ingredient-id") {
			selected = ingredient
			break
		}
	}
	if selected == nil {
		return nil, fmt.Errorf("ingredient %q was not found in recipe %q; review it with `nutrition-planner recipe get --recipe-id %s`", ctx.Flag("ingredient-id"), recipeID, shellQuote(recipeID))
	}
	foodRevision, err := strconv.ParseInt(ctx.Flag("food-revision"), 10, 64)
	if err != nil || foodRevision < 1 {
		return nil, fmt.Errorf("--food-revision must be a positive revision number")
	}
	foodResp, err := h.catalogClient.GetRevision(context.Background(), connect.NewRequest(&catalogv1.GetRevisionRequest{WorkspaceId: workspaceID, Id: ctx.Flag("food-id"), Revision: foodRevision}))
	if err != nil {
		return nil, cliapp.WrapAPIError("review food revision before linking", err, nil)
	}
	if foodResp == nil || foodResp.Msg == nil || foodResp.Msg.Revision == nil {
		return nil, fmt.Errorf("server returned no food revision")
	}
	food := foodResp.Msg.Revision
	if selected.CatalogRevisionId == food.Id && selected.CatalogRevision == food.Revision {
		return h.loadFoodEvidence(workspaceID, r)
	}
	if selected.CatalogRevisionId != "" && selected.CatalogRevision != 0 {
		return nil, fmt.Errorf("ingredient %q is already linked to %s revision %d; review the recipe and resolve that link before replacing it", selected.Id, selected.CatalogRevisionId, selected.CatalogRevision)
	}
	selected.CatalogRevisionId, selected.CatalogRevision = food.Id, food.Revision
	key, err := idempotencyKey()
	if err != nil {
		return nil, err
	}
	updateRequest := &recipev1.UpdateRecipeRequest{
		WorkspaceId: workspaceID, Id: r.Id, ExpectedRevision: r.Revision, Name: r.Name, Notes: r.Notes,
		SourceUrl: r.SourceUrl, OriginalText: r.OriginalText, SourceType: r.SourceType, IdempotencyKey: key,
		Methods: r.Methods, Groups: r.Groups, RequiredAppliances: r.RequiredAppliances,
		AllergenEvidence: r.AllergenEvidence, CanonicalYield: r.CanonicalYield, ServingUnit: r.ServingUnit,
		Ingredients: r.Ingredients, MealSlots: &recipev1.MealSlotSelection{Values: r.MealSlots},
	}
	if r.Status == "draft" {
		if r.UpdatedAt == nil {
			return nil, fmt.Errorf("draft recipe has no update timestamp; reopen it before linking food")
		}
		updateRequest.DraftUpdatedAt = timestamppb.New(r.UpdatedAt.AsTime())
	}
	update, err := h.client.UpdateRecipe(context.Background(), connect.NewRequest(updateRequest))
	if err != nil {
		return nil, cliapp.WrapAPIError("link food to recipe ingredient", err, nil)
	}
	if update == nil || update.Msg == nil || update.Msg.Recipe == nil {
		return nil, fmt.Errorf("server returned no updated recipe")
	}
	return h.loadFoodEvidence(workspaceID, update.Msg.Recipe)
}

func (h *handlers) localWorkspaceID() (string, error) {
	return workspace.ResolveLocalID(context.Background(), h.workspaceClient)
}

func (h *handlers) listCall(_ cliapp.OperationContext) (*recipev1.ListRecipesResponse, error) {
	workspaceID, err := h.localWorkspaceID()
	if err != nil {
		return nil, err
	}
	resp, err := h.client.ListRecipes(context.Background(), connect.NewRequest(&recipev1.ListRecipesRequest{WorkspaceId: workspaceID}))
	if err != nil {
		return nil, cliapp.WrapAPIError("list recipes", err, nil)
	}
	if resp == nil || resp.Msg == nil {
		return nil, fmt.Errorf("server returned no recipe response")
	}
	return resp.Msg, nil
}

func (h *handlers) listReport(_ cliapp.OperationContext, msg *recipev1.ListRecipesResponse) cliapp.ListReport {
	results := make([]string, 0, len(msg.Recipes))
	for _, item := range msg.Recipes {
		if item != nil {
			results = append(results, fmt.Sprintf("%s — %s [revision=%d status=%s]", item.Id, item.Name, item.Revision, item.Status))
		}
	}
	return cliapp.ListReport{Summary: []string{fmt.Sprintf("Found %d recipe(s).", len(msg.Recipes))}, ResultsHeading: "Recipes", Results: results}
}

func (h *handlers) createCall(ctx cliapp.OperationContext) (*recipev1.CreateRecipeResponse, error) {
	workspaceID, err := h.localWorkspaceID()
	if err != nil {
		return nil, err
	}
	key, err := idempotencyKey()
	if err != nil {
		return nil, err
	}
	ingredients, err := parseIngredients(ctx.Flag("ingredients-json"))
	if err != nil {
		return nil, err
	}
	resp, err := h.client.CreateRecipe(context.Background(), connect.NewRequest(&recipev1.CreateRecipeRequest{Name: ctx.Flag("name"), Notes: ctx.Flag("notes"), SourceUrl: ctx.Flag("source-url"), SourceType: "manual", WorkspaceId: workspaceID, IdempotencyKey: key, Ingredients: ingredients}))
	if err != nil {
		return nil, cliapp.WrapAPIError("create recipe", err, nil)
	}
	if resp == nil || resp.Msg == nil || resp.Msg.Recipe == nil {
		return nil, fmt.Errorf("server returned no recipe")
	}
	return resp.Msg, nil
}

func (h *handlers) createReport(_ cliapp.OperationContext, msg *recipev1.CreateRecipeResponse) cliapp.MutationReport {
	changes := []string{fmt.Sprintf("%s — %s [revision=%d]", msg.Recipe.Id, msg.Recipe.Name, msg.Recipe.Revision)}
	var nextCommands []string
	linked := 0
	for _, ingredient := range msg.Recipe.Ingredients {
		if ingredient != nil && ingredient.CatalogRevisionId != "" && ingredient.CatalogRevision > 0 {
			linked++
		}
	}
	if len(msg.Recipe.Ingredients) > 0 {
		changes = append(changes, fmt.Sprintf("Food-record links: %d/%d ingredients. This reports link coverage; saved food records can still have incomplete nutrient evidence.", linked, len(msg.Recipe.Ingredients)))
	}
	for _, ingredient := range msg.Recipe.Ingredients {
		if ingredient != nil && (ingredient.CatalogRevisionId == "" || ingredient.CatalogRevision < 1) {
			changes = append(changes, fmt.Sprintf("Unlinked ingredient: %s. Review and save a food record, then use recipe get and recipe link-food to select it explicitly.", ingredient.Name))
			nextCommands = append(nextCommands, fmt.Sprintf("nutrition-planner food search --query %s", shellQuote(ingredient.Name)))
		}
	}
	return cliapp.MutationReport{Result: []string{fmt.Sprintf("Created recipe %s.", msg.Recipe.Id)}, Changes: changes, NextCommand: nextCommands}
}

// shellQuote returns a POSIX-shell-safe single-quoted argument, including when
// ingredient names contain apostrophes or other shell metacharacters.
func shellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "'\\''") + "'"
}

func parseIngredients(raw string) ([]*recipev1.RecipeIngredient, error) {
	if raw == "" {
		return nil, nil
	}
	var input []struct {
		ID          string `json:"id"`
		Name        string `json:"name"`
		Amount      string `json:"amount"`
		Unit        string `json:"unit"`
		Discrete    bool   `json:"discrete"`
		Preparation string `json:"preparation"`
	}
	if err := json.Unmarshal([]byte(raw), &input); err != nil {
		return nil, fmt.Errorf("parse --ingredients-json: %w", err)
	}
	items := make([]*recipev1.RecipeIngredient, 0, len(input))
	for _, item := range input {
		items = append(items, &recipev1.RecipeIngredient{Id: item.ID, Name: item.Name, Amount: item.Amount, Unit: item.Unit, Discrete: item.Discrete, Preparation: item.Preparation})
	}
	return items, nil
}

func idempotencyKey() (string, error) {
	var bytes [16]byte
	if _, err := rand.Read(bytes[:]); err != nil {
		return "", fmt.Errorf("generate idempotency key: %w", err)
	}
	return hex.EncodeToString(bytes[:]), nil
}
