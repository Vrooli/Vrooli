package recipe

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliapptest"
	catalogv1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/catalog"
	catalogrpc "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/catalog/catalog_v1connect"
	recipev1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/recipe"
	reciperpc "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/recipe/recipe_v1connect"
	workspacev1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/workspace"
	workspacerpc "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/workspace/workspace_v1connect"
	"google.golang.org/protobuf/proto"
)

type foodLinkServer struct {
	reciperpc.UnimplementedRecipeServiceHandler
	catalogrpc.UnimplementedCatalogServiceHandler
	workspacerpc.UnimplementedWorkspaceServiceHandler
	recipe  *recipev1.Recipe
	updates []*recipev1.UpdateRecipeRequest
}

func (s *foodLinkServer) ListWorkspaces(context.Context, *connect.Request[workspacev1.ListWorkspacesRequest]) (*connect.Response[workspacev1.ListWorkspacesResponse], error) {
	return connect.NewResponse(&workspacev1.ListWorkspacesResponse{Workspaces: []*workspacev1.Workspace{{Id: "local-dataset", Name: "Local"}}}), nil
}

func (s *foodLinkServer) GetRecipe(_ context.Context, req *connect.Request[recipev1.GetRecipeRequest]) (*connect.Response[recipev1.GetRecipeResponse], error) {
	if req.Msg.Id != s.recipe.Id {
		return nil, connect.NewError(connect.CodeNotFound, errors.New("recipe not found"))
	}
	return connect.NewResponse(&recipev1.GetRecipeResponse{Recipe: proto.Clone(s.recipe).(*recipev1.Recipe)}), nil
}

func (s *foodLinkServer) UpdateRecipe(_ context.Context, req *connect.Request[recipev1.UpdateRecipeRequest]) (*connect.Response[recipev1.UpdateRecipeResponse], error) {
	s.updates = append(s.updates, proto.Clone(req.Msg).(*recipev1.UpdateRecipeRequest))
	if req.Msg.ExpectedRevision != s.recipe.Revision {
		return nil, connect.NewError(connect.CodeAborted, errors.New("recipe revision conflict"))
	}
	s.recipe = &recipev1.Recipe{Id: s.recipe.Id, Revision: s.recipe.Revision + 1, Name: req.Msg.Name, Status: s.recipe.Status, Ingredients: req.Msg.Ingredients, Methods: req.Msg.Methods, MealSlots: req.Msg.MealSlots.Values}
	return connect.NewResponse(&recipev1.UpdateRecipeResponse{Recipe: proto.Clone(s.recipe).(*recipev1.Recipe)}), nil
}

func (*foodLinkServer) GetRevision(_ context.Context, req *connect.Request[catalogv1.GetRevisionRequest]) (*connect.Response[catalogv1.GetRevisionResponse], error) {
	if req.Msg.Id != "food-1" || req.Msg.Revision != 1 {
		return nil, connect.NewError(connect.CodeNotFound, errors.New("food revision not found"))
	}
	return connect.NewResponse(&catalogv1.GetRevisionResponse{Revision: &catalogv1.CatalogRevision{Id: "food-1", Revision: 1, Name: "Cooked lentils", Nutrients: []*catalogv1.NutrientValue{{NutrientId: "protein", Amount: "9", Unit: "g", Evidence: "source"}}}}), nil
}

func TestRecipeLinkFoodCreatesOneRevisionAndIsIdempotent(t *testing.T) {
	fixture := &foodLinkServer{recipe: &recipev1.Recipe{Id: "recipe-1", Revision: 4, Name: "Lentils", Status: "published", Ingredients: []*recipev1.RecipeIngredient{{Id: "ingredient-1", Name: "Cooked lentils", Amount: "200", Unit: "g"}, {Id: "ingredient-2", Name: "Lemon", Amount: "1", Unit: "each"}}}}
	_, recipeHandler := reciperpc.NewRecipeServiceHandler(fixture)
	_, catalogHandler := catalogrpc.NewCatalogServiceHandler(fixture)
	_, workspaceHandler := workspacerpc.NewWorkspaceServiceHandler(fixture)
	core := cliapptest.NewTestApp(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.Contains(r.URL.Path, "WorkspaceService"):
			workspaceHandler.ServeHTTP(w, r)
		case strings.Contains(r.URL.Path, "CatalogService"):
			catalogHandler.ServeHTTP(w, r)
		default:
			recipeHandler.ServeHTTP(w, r)
		}
	}))
	group, err := Register(core, cliapptest.ReadManifest(t))
	if err != nil {
		t.Fatal(err)
	}
	groups := []cliapp.SubcommandGroup{group}
	link := cliapptest.FindCommand(t, groups, "recipe", "link-food")
	args := []string{"--recipe-id", "recipe-1", "--ingredient-id", "ingredient-1", "--food-id", "food-1", "--food-revision", "1"}
	out, err := cliapptest.RunCommand(t, link, core, args...)
	if err != nil || !strings.Contains(out, "Food-record links: 1/2 ingredients") || !strings.Contains(strings.ToLower(out), "unreported nutrients remain unknown") {
		t.Fatalf("recipe link-food = %q, %v", out, err)
	}
	if len(fixture.updates) != 1 || fixture.updates[0].ExpectedRevision != 4 || fixture.updates[0].Ingredients[0].CatalogRevisionId != "food-1" || fixture.updates[0].Ingredients[1].CatalogRevisionId != "" {
		t.Fatalf("unexpected link update: %#v", fixture.updates)
	}
	get := cliapptest.FindCommand(t, groups, "recipe", "get")
	out, err = cliapptest.RunCommand(t, get, core, "--recipe-id", "recipe-1")
	if err != nil || !strings.Contains(out, "linked to food-1 revision 1 (Cooked lentils); 1 nutrient value(s), evidence source=1") || !strings.Contains(out, "Unreported nutrients remain unknown, not zero") || !strings.Contains(out, "Ingredient ingredient-2 — Lemon: unlinked") || !strings.Contains(out, "Food-record links: 1/2 ingredients") {
		t.Fatalf("recipe get nutrient coverage = %q, %v", out, err)
	}
	out, err = cliapptest.RunCommand(t, link, core, args...)
	if err != nil || !strings.Contains(out, "linked to food-1 revision 1") || len(fixture.updates) != 1 {
		t.Fatalf("idempotent link = %q, %v, updates=%d", out, err, len(fixture.updates))
	}
}

func TestRecipeLinkFoodRejectsMissingIngredientAndDifferentExistingLink(t *testing.T) {
	for _, tc := range []struct {
		name, ingredientID, linkedID, foodID, foodRevision, want string
	}{
		{name: "missing ingredient", ingredientID: "absent", foodID: "food-1", foodRevision: "1", want: "was not found"},
		{name: "different existing link", ingredientID: "ingredient-1", linkedID: "other-food", foodID: "food-1", foodRevision: "1", want: "already linked"},
		{name: "invalid food revision", ingredientID: "ingredient-1", foodID: "food-1", foodRevision: "0", want: "positive revision"},
		{name: "missing saved food", ingredientID: "ingredient-1", foodID: "missing", foodRevision: "1", want: "food revision not found"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fixture := &foodLinkServer{recipe: &recipev1.Recipe{Id: "recipe-1", Revision: 2, Name: "Lentils", Status: "published", Ingredients: []*recipev1.RecipeIngredient{{Id: "ingredient-1", Name: "Cooked lentils", CatalogRevisionId: tc.linkedID, CatalogRevision: 1}}}}
			_, recipeHandler := reciperpc.NewRecipeServiceHandler(fixture)
			_, catalogHandler := catalogrpc.NewCatalogServiceHandler(fixture)
			_, workspaceHandler := workspacerpc.NewWorkspaceServiceHandler(fixture)
			core := cliapptest.NewTestApp(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch {
				case strings.Contains(r.URL.Path, "WorkspaceService"):
					workspaceHandler.ServeHTTP(w, r)
				case strings.Contains(r.URL.Path, "CatalogService"):
					catalogHandler.ServeHTTP(w, r)
				default:
					recipeHandler.ServeHTTP(w, r)
				}
			}))
			group, err := Register(core, cliapptest.ReadManifest(t))
			if err != nil {
				t.Fatal(err)
			}
			link := cliapptest.FindCommand(t, []cliapp.SubcommandGroup{group}, "recipe", "link-food")
			_, err = cliapptest.RunCommand(t, link, core, "--recipe-id", "recipe-1", "--ingredient-id", tc.ingredientID, "--food-id", tc.foodID, "--food-revision", tc.foodRevision)
			if err == nil || !strings.Contains(err.Error(), tc.want) || len(fixture.updates) != 0 {
				t.Fatalf("link error = %v, updates=%d; want %q", err, len(fixture.updates), tc.want)
			}
		})
	}
}
