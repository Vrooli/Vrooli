package recipe

import (
	"context"
	"errors"

	"connectrpc.com/connect"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/recipe"

	internal "nutrition-planner/internal/recipe"
	"nutrition-planner/internal/starter"
)

type saveStarterRecipe func(context.Context, string, string, int64) (internal.Recipe, error)

func (h *connectHandler) GetStarterRecipe(ctx context.Context, q *connect.Request[v1.GetStarterRecipeRequest]) (*connect.Response[v1.GetStarterRecipeResponse], error) {
	workspaceID, err := h.scope(ctx, q.Msg.WorkspaceId)
	if err != nil {
		return nil, err
	}
	item, err := starter.PreviewRecipe(workspaceID, q.Msg.SourceKey, q.Msg.SourceRevision)
	if err != nil {
		return nil, starterError(err)
	}
	return connect.NewResponse(&v1.GetStarterRecipeResponse{Recipe: toProto(item)}), nil
}

func (h *connectHandler) SaveStarterRecipe(ctx context.Context, q *connect.Request[v1.SaveStarterRecipeRequest]) (*connect.Response[v1.SaveStarterRecipeResponse], error) {
	workspaceID, err := h.scope(ctx, q.Msg.WorkspaceId)
	if err != nil {
		return nil, err
	}
	if h.saveStarter == nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("starter saving is unavailable"))
	}
	item, err := h.saveStarter(ctx, workspaceID, q.Msg.SourceKey, q.Msg.SourceRevision)
	if err != nil {
		return nil, starterError(err)
	}
	return connect.NewResponse(&v1.SaveStarterRecipeResponse{Recipe: toProto(item)}), nil
}

func starterError(err error) error {
	if errors.Is(err, starter.ErrStarterSourceUnavailable) {
		return connect.NewError(connect.CodeNotFound, err)
	}
	return collectionError(err)
}
