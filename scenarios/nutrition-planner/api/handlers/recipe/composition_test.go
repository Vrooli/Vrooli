package recipe

import (
	"context"
	"database/sql"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/schedule"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/recipe"
	"github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/recipe/recipe_v1connect"
	"google.golang.org/protobuf/proto"

	"nutrition-planner/internal/catalog"
	"nutrition-planner/internal/cost"
	"nutrition-planner/internal/decimalx"
	"nutrition-planner/internal/money"
	"nutrition-planner/internal/nutrition"
	"nutrition-planner/internal/portability"
	internal "nutrition-planner/internal/recipe"
	"nutrition-planner/internal/shopping"
	"nutrition-planner/internal/workspace"
)

// [REQ:REV-003] [REQ:REV-004]
func TestComposedMealKeepsSharedComponentAndRevisionPinsThroughTransfer(t *testing.T) {
	ctx := context.Background()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	for _, schema := range []string{workspace.Schema(), internal.Schema(), catalog.Schema(), cost.Schema(), portability.Schema()} {
		if _, err := db.Exec(schema); err != nil {
			t.Fatal(err)
		}
	}
	clock := schedule.System()
	workspaces := workspace.NewService(workspace.NewSQLiteRepository(db, clock))
	owner := func(name string) workspace.Workspace {
		t.Helper()
		w, err := workspaces.Create(ctx, workspace.CreateInput{Name: name, OwnerSubject: workspace.LocalOwnerSubject})
		if err != nil {
			t.Fatal(err)
		}
		return w
	}
	original, copyWorkspace := owner("Original"), owner("Transfer")
	recipes := internal.NewService(internal.NewSQLiteRepository(db, clock))
	_, handler := recipe_v1connect.NewRecipeServiceHandler(NewConnectHandler(recipes, workspaces, nil))
	server := httptest.NewServer(handler)
	defer server.Close()
	client := recipe_v1connect.NewRecipeServiceClient(server.Client(), server.URL)
	foods := catalog.NewSQLiteRepository(db, clock)
	prices := cost.NewSQLiteRepository(db)
	now := time.Now().UTC()
	dollars, _ := money.New(100, "USD", 2)

	save := func(input *v1.CreateRecipeRequest) *v1.Recipe {
		t.Helper()
		input.WorkspaceId = original.ID
		response, err := client.CreateRecipe(ctx, connect.NewRequest(input))
		if err != nil {
			t.Fatal(err)
		}
		return response.Msg.Recipe
	}
	leaf := func(name, amount string) *v1.Recipe {
		t.Helper()
		id := name + "-ingredient"
		food, err := foods.Create(ctx, catalog.Revision{
			WorkspaceID: original.ID, ConceptID: id, Name: name,
			ServingQuantity: decimalx.KnownInt(100), ServingUnit: "g",
			Nutrients: []catalog.NutrientValue{{NutrientID: "protein", Amount: decimalx.KnownInt(10), Unit: "g", Basis: decimalx.KnownInt(100), BasisUnit: "g", Evidence: catalog.EvidenceUser}},
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := prices.Create(ctx, cost.Observation{WorkspaceID: original.ID, ItemID: id, PackageAmount: decimalx.KnownInt(100), PackageUnit: "g", Price: dollars, ObservedAt: now, Available: true, Source: "fixture"}); err != nil {
			t.Fatal(err)
		}
		return save(&v1.CreateRecipeRequest{
			Name: name, CanonicalYield: "2",
			Ingredients: []*v1.RecipeIngredient{{Id: id, Name: name, Amount: amount, Unit: "g", CatalogRevisionId: food.ID, CatalogRevision: food.Revision}},
			Methods: []*v1.RecipeMethod{{Id: "prep", Name: name, PreparationMode: "assembly", Steps: []*v1.RecipeStep{
				{Id: "first", Instruction: "Prepare " + name, Inputs: []string{id}},
				{Id: "second", Instruction: "Set aside " + name, DependsOn: []string{"first"}, Inputs: []string{id}},
			}}},
		})
	}
	pin := func(slot string, source *v1.Recipe) *v1.ComponentChoice {
		return &v1.ComponentChoice{Slot: slot, Source: &v1.RecipeOrigin{RecipeId: source.Id, Revision: source.Revision}, MethodId: source.Methods[0].Id, Servings: "1"}
	}
	compose := func(name, family string, choices ...*v1.ComponentChoice) *v1.CreateRecipeRequest {
		return &v1.CreateRecipeRequest{Name: name, IdempotencyKey: name, CanonicalYield: "1",
			Composition: &v1.MealComposition{Family: family, Choices: choices, AssemblyInstruction: "Combine the parts."}}
	}

	sauce := leaf("Sauce", "20")
	tofu := leaf("Tofu", "80")
	rice := leaf("Rice", "120")
	kale := leaf("Kale", "60")
	withTofu := save(compose("Saucy tofu", "component", pin("base", tofu), pin("addition", sauce)))
	withRice := save(compose("Saucy rice", "component", pin("base", rice), pin("addition", sauce)))
	input := compose("Grain bowl", "grain_bowl", pin("protein", withTofu), pin("grain", withRice), pin("vegetable", kale))
	bowl := save(input)
	if replay := save(input); replay.Id != bowl.Id || bowl.Status != "ready" || bowl.Revision != 1 {
		t.Fatalf("composition replay: %v", replay)
	}
	if pins := bowl.Methods[0].Composition.Choices; pins[0].Source.RecipeId != withTofu.Id || pins[1].Source.RecipeId != withRice.Id || pins[2].Source.Revision != 1 {
		t.Fatalf("incorrect top-level pins: %v", pins)
	}
	if len(bowl.Ingredients) != 4 {
		t.Fatalf("ingredient uses: %v", bowl.Ingredients)
	}
	sauceAmount := ""
	for _, ingredient := range bowl.Ingredients {
		if ingredient.Name == "Sauce" {
			sauceAmount = ingredient.Amount
		}
	}
	if sauceAmount != "10" {
		t.Fatalf("shared sauce measured %q g, want 10", sauceAmount)
	}
	prepareSauce := 0
	for _, step := range bowl.Methods[0].Steps {
		if step.Instruction == "Prepare Sauce" {
			prepareSauce++
		}
	}
	if prepareSauce != 1 {
		t.Fatalf("shared sauce has %d preparation steps of the same kind", prepareSauce)
	}

	changed := proto.CloneOf(sauce.Ingredients[0])
	changed.Amount = "2000"
	if _, err := client.UpdateRecipe(ctx, connect.NewRequest(&v1.UpdateRecipeRequest{
		WorkspaceId: original.ID, Id: sauce.Id, ExpectedRevision: sauce.Revision, Name: "Changed sauce",
		CanonicalYield: sauce.CanonicalYield, Methods: sauce.Methods, Ingredients: []*v1.RecipeIngredient{changed},
	})); err != nil {
		t.Fatal(err)
	}
	materialized, err := recipes.GetRevision(ctx, bowl.Id, original.ID, bowl.Revision)
	if err != nil {
		t.Fatal(err)
	}
	coverage := nutrition.CoverageService{Recipes: recipes, Catalog: foods}
	nutrients, err := coverage.RecipeCoverage(ctx, original.ID, bowl.Id, bowl.Revision, decimalx.KnownInt(1))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(nutrients.Nutrients, func(value nutrition.CoverageNutrient) bool {
		return value.NutrientID == "protein" && value.Known == "14" && value.Complete
	}) {
		t.Fatalf("pinned recipe nutrient totals: %v", nutrients)
	}
	priced, err := shopping.PriceRecipePortions(ctx, original.ID, []shopping.RecipePortion{{Recipe: materialized, Portions: "1"}}, prices, now)
	if err != nil || len(priced) != 1 || priced[0].AllocatedCost() != "1.4 USD" {
		t.Fatalf("pinned recipe cost: %+v (%v)", priced, err)
	}

	if _, err := client.CreateRecipe(ctx, connect.NewRequest(&v1.CreateRecipeRequest{
		WorkspaceId: copyWorkspace.ID, Name: "Foreign", CanonicalYield: "1", IdempotencyKey: "foreign", Composition: input.Composition,
	})); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("foreign component: %v", err)
	}
	items, err := recipes.List(ctx, original.ID)
	if err != nil {
		t.Fatal(err)
	}
	priorSauce, err := recipes.GetRevision(ctx, sauce.Id, original.ID, 1)
	if err != nil {
		t.Fatal(err)
	}
	payload, err := portability.RecipesWithHistory(items, []internal.Recipe{priorSauce})
	if err != nil {
		t.Fatal(err)
	}
	envelope, err := portability.ImportRecipes(payload)
	if err != nil {
		t.Fatal(err)
	}
	restorer := portability.NewSQLiteRestorer(db, clock)
	transfer, err := restorer.ApplyRecipes(ctx, copyWorkspace.ID, copyWorkspace.Revision, "transfer", "copy_incoming", envelope)
	if err != nil || transfer.RecipesApplied != len(items) {
		t.Fatalf("transfer %v (%v)", transfer, err)
	}
	copies, err := recipes.List(ctx, copyWorkspace.ID)
	if err != nil {
		t.Fatal(err)
	}
	bowlIndex := slices.IndexFunc(copies, func(item internal.Recipe) bool { return item.Name == bowl.Name })
	if bowlIndex < 0 {
		t.Fatalf("the imported library has no bowl: %v", copies)
	}
	imported := copies[bowlIndex]
	choice := imported.Methods[0].Composition.Choices[0]
	if choice.Source.RecipeID == withTofu.Id || choice.Source.Revision != 1 {
		t.Fatalf("copied meal points at the wrong workspace/revision: %v", choice)
	}
	importedTofu, err := recipes.GetRevision(ctx, choice.Source.RecipeID, copyWorkspace.ID, 1)
	if err != nil {
		t.Fatal(err)
	}
	copiedSauce := importedTofu.Methods[0].Composition.Choices[1].Source
	oldCopy, err := recipes.GetRevision(ctx, copiedSauce.RecipeID, copyWorkspace.ID, copiedSauce.Revision)
	if err != nil || copiedSauce.Revision != 1 || oldCopy.Ingredients[0].Amount != "20" {
		t.Fatalf("copied recipe lost transitive historical pin: %v (%v)", oldCopy, err)
	}
}
