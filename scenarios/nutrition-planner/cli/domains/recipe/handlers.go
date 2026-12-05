package recipe

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	recipev1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/recipe"
	recipeconnect "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/recipe/recipe_v1connect"
	workspaceconnect "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/workspace/workspace_v1connect"
	"nutrition-planner/cli/domains/workspace"
)

type handlers struct {
	client          recipeconnect.RecipeServiceClient
	workspaceClient workspaceconnect.WorkspaceServiceClient
}

func newHandlers(core *cliapp.ScenarioApp) *handlers {
	httpClient, baseURL := cliapp.NewConnectHTTPClient(core)
	return &handlers{
		client:          recipeconnect.NewRecipeServiceClient(httpClient, baseURL),
		workspaceClient: workspace.NewClient(core),
	}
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
	resp, err := h.client.CreateRecipe(context.Background(), connect.NewRequest(&recipev1.CreateRecipeRequest{Name: ctx.Flag("name"), Notes: ctx.Flag("notes"), SourceUrl: ctx.Flag("source-url"), SourceType: "manual", WorkspaceId: workspaceID, IdempotencyKey: key}))
	if err != nil {
		return nil, cliapp.WrapAPIError("create recipe", err, nil)
	}
	if resp == nil || resp.Msg == nil || resp.Msg.Recipe == nil {
		return nil, fmt.Errorf("server returned no recipe")
	}
	return resp.Msg, nil
}

func (h *handlers) createReport(_ cliapp.OperationContext, msg *recipev1.CreateRecipeResponse) cliapp.MutationReport {
	return cliapp.MutationReport{Result: []string{fmt.Sprintf("Created recipe %s.", msg.Recipe.Id)}, Changes: []string{fmt.Sprintf("%s — %s [revision=%d]", msg.Recipe.Id, msg.Recipe.Name, msg.Recipe.Revision)}}
}

func idempotencyKey() (string, error) {
	var bytes [16]byte
	if _, err := rand.Read(bytes[:]); err != nil {
		return "", fmt.Errorf("generate idempotency key: %w", err)
	}
	return hex.EncodeToString(bytes[:]), nil
}
