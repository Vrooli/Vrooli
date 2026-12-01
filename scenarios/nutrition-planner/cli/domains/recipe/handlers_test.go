package recipe

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliapptest"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/recipe"
	rpc "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/recipe/recipe_v1connect"
)

type recipeServer struct {
	rpc.UnimplementedRecipeServiceHandler
	listed  chan *v1.ListRecipesRequest
	created chan *v1.CreateRecipeRequest
}

func (s recipeServer) ListRecipes(_ context.Context, req *connect.Request[v1.ListRecipesRequest]) (*connect.Response[v1.ListRecipesResponse], error) {
	s.listed <- req.Msg
	if req.Msg.GetWorkspaceId() == "missing" {
		return nil, connect.NewError(connect.CodeNotFound, errors.New("workspace not found"))
	}
	return connect.NewResponse(&v1.ListRecipesResponse{Recipes: []*v1.Recipe{{Id: "lentils-1", Name: "Lemon lentils", Revision: 3, Status: "published"}}}), nil
}

func (s recipeServer) CreateRecipe(_ context.Context, req *connect.Request[v1.CreateRecipeRequest]) (*connect.Response[v1.CreateRecipeResponse], error) {
	s.created <- req.Msg
	if req.Msg.GetName() == "Provider failure" {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("storage temporarily unavailable"))
	}
	if req.Msg.GetName() == "Invalid response" {
		return connect.NewResponse(&v1.CreateRecipeResponse{}), nil
	}
	return connect.NewResponse(&v1.CreateRecipeResponse{Recipe: &v1.Recipe{Id: "meal-2", Name: req.Msg.GetName(), Revision: 1, Status: "draft"}}), nil
}

func TestRegisteredRecipeCommandsScopeAndRenderConnectResponses(t *testing.T) {
	fixture := recipeServer{listed: make(chan *v1.ListRecipesRequest, 3), created: make(chan *v1.CreateRecipeRequest, 5)}
	_, handler := rpc.NewRecipeServiceHandler(fixture)
	core := cliapptest.NewTestApp(t, handler)
	group, err := Register(core, cliapptest.ReadManifest(t))
	if err != nil {
		t.Fatal(err)
	}
	groups := []cliapp.SubcommandGroup{group}
	list := cliapptest.FindCommand(t, groups, "recipe", "list")
	create := cliapptest.FindCommand(t, groups, "recipe", "create")

	out, err := cliapptest.RunCommand(t, list, core, "--workspace-id", "home")
	if err != nil || !strings.Contains(out, "lentils-1 — Lemon lentils [revision=3 status=published]") {
		t.Fatalf("recipe list = %q, %v", out, err)
	}
	if scope := (<-fixture.listed).GetWorkspaceId(); scope != "home" {
		t.Fatalf("list scoped to %q", scope)
	}
	if _, err := cliapptest.RunCommand(t, list, core, "--workspace-id", "missing"); err == nil || !strings.Contains(err.Error(), "workspace not found") {
		t.Fatalf("missing workspace error = %v", err)
	}

	args := []string{"--workspace-id", "home", "--name", "Roast squash", "--notes", "Finish with lemon", "--source-url", "https://example.org/squash"}
	out, err = cliapptest.RunCommand(t, create, core, args...)
	if err != nil || !strings.Contains(out, "meal-2 — Roast squash [revision=1]") {
		t.Fatalf("recipe create = %q, %v", out, err)
	}
	first := <-fixture.created
	if first.GetWorkspaceId() != "home" || first.GetName() != "Roast squash" || first.GetNotes() != "Finish with lemon" || first.GetSourceType() != "manual" || first.GetSourceUrl() != "https://example.org/squash" {
		t.Fatalf("unexpected create request: %v", first)
	}
	out, err = cliapptest.RunCommand(t, create, core, append(args, "--json")...)
	if err != nil || !strings.Contains(out, "\"recipe\"") || !strings.Contains(out, "Roast squash") {
		t.Fatalf("recipe create JSON = %q, %v", out, err)
	}
	second := <-fixture.created
	if !regexp.MustCompile(`^[a-f0-9]{32}$`).MatchString(first.GetIdempotencyKey()) || first.GetIdempotencyKey() == second.GetIdempotencyKey() {
		t.Fatal("independent recipe creates require distinct idempotency keys")
	}
	for _, item := range []struct{ name, want string }{
		{"Provider failure", "storage temporarily unavailable"},
		{"Invalid response", "server returned no recipe"},
	} {
		if _, err := cliapptest.RunCommand(t, create, core, "--workspace-id", "home", "--name", item.name); err == nil || !strings.Contains(err.Error(), item.want) {
			t.Errorf("%s: create error = %v, want %q", item.name, err, item.want)
		}
	}
}
