package recipe

import (
	"context"
	"errors"
	"time"

	"connectrpc.com/connect"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/recipe"

	internal "nutrition-planner/internal/recipe"
)

func (h *connectHandler) SetRecipeArchived(ctx context.Context, q *connect.Request[v1.SetRecipeArchivedRequest]) (*connect.Response[v1.SetRecipeArchivedResponse], error) {
	w, err := h.scope(ctx, q.Msg.WorkspaceId)
	if err != nil {
		return nil, err
	}
	var draftUpdatedAt *time.Time
	if q.Msg.DraftUpdatedAt != nil {
		if err := q.Msg.DraftUpdatedAt.CheckValid(); err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, err)
		}
		value := q.Msg.DraftUpdatedAt.AsTime()
		draftUpdatedAt = &value
	}
	item, err := h.s.SetArchived(ctx, internal.ArchiveInput{
		WorkspaceID: w, ID: q.Msg.Id, ExpectedRevision: q.Msg.ExpectedRevision,
		Archived: q.Msg.Archived, DraftUpdatedAt: draftUpdatedAt,
	})
	if err != nil {
		return nil, collectionError(err)
	}
	return connect.NewResponse(&v1.SetRecipeArchivedResponse{Recipe: toProto(item)}), nil
}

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
	var revisionConflict internal.ErrConflict
	var draftConflict internal.ErrDraftConflict
	switch {
	case errors.As(err, &invalid):
		return connect.NewError(connect.CodeInvalidArgument, err)
	case errors.As(err, &notFound):
		return connect.NewError(connect.CodeNotFound, err)
	case errors.As(err, &forbidden):
		return connect.NewError(connect.CodePermissionDenied, err)
	case errors.As(err, &revisionConflict), errors.As(err, &draftConflict):
		return connect.NewError(connect.CodeAborted, err)
	case errors.As(err, &conflict):
		return connect.NewError(connect.CodeAlreadyExists, err)
	default:
		return connect.NewError(connect.CodeInternal, err)
	}
}
