package recipe

import (
	"context"
	"errors"

	"connectrpc.com/connect"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/recipe"

	internal "nutrition-planner/internal/recipe"
)

func (h *connectHandler) SetRecipeFavorite(ctx context.Context, q *connect.Request[v1.SetRecipeFavoriteRequest]) (*connect.Response[v1.SetRecipeFavoriteResponse], error) {
	w, err := h.scope(ctx, q.Msg.WorkspaceId)
	if err != nil {
		return nil, err
	}
	if err := h.s.SetFavorite(ctx, w, q.Msg.Id, q.Msg.Favorite); err != nil {
		return nil, collectionError(err)
	}
	return connect.NewResponse(&v1.SetRecipeFavoriteResponse{Favorite: q.Msg.Favorite}), nil
}

func (h *connectHandler) ForkRecipeDraft(ctx context.Context, q *connect.Request[v1.ForkRecipeDraftRequest]) (*connect.Response[v1.ForkRecipeDraftResponse], error) {
	w, err := h.scope(ctx, q.Msg.WorkspaceId)
	if err != nil {
		return nil, err
	}
	item, err := h.s.ForkDraft(ctx, w, internal.Origin{RecipeID: q.Msg.SourceId, Revision: q.Msg.SourceRevision}, q.Msg.Name, q.Msg.IdempotencyKey)
	if err != nil {
		return nil, collectionError(err)
	}
	return connect.NewResponse(&v1.ForkRecipeDraftResponse{Recipe: toProto(item)}), nil
}

func collectionError(err error) error {
	var invalid internal.ErrInvalid
	var notFound internal.ErrNotFound
	var forbidden internal.ErrForbidden
	var conflict internal.ErrIdempotencyConflict
	switch {
	case errors.As(err, &invalid):
		return connect.NewError(connect.CodeInvalidArgument, err)
	case errors.As(err, &notFound):
		return connect.NewError(connect.CodeNotFound, err)
	case errors.As(err, &forbidden):
		return connect.NewError(connect.CodePermissionDenied, err)
	case errors.As(err, &conflict):
		return connect.NewError(connect.CodeAlreadyExists, err)
	default:
		return connect.NewError(connect.CodeInternal, err)
	}
}
