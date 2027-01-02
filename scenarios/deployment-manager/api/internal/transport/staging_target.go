package transport

import (
	"context"
	"errors"
	"net/http"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/authn"
	releasesv1 "github.com/vrooli/vrooli/packages/proto/gen/go/deployment-manager/v1/releases"
)

type stagingTargetResolver interface {
	ResolveStagingTarget(context.Context, *releasesv1.ResolveStagingTargetRequest) (*releasesv1.ResolveStagingTargetResponse, error)
}

func (h *Handler) WithStagingTargetResolver(resolver stagingTargetResolver) *Handler {
	h.stagingTargetResolver = resolver
	return h
}

func (s releasesService) ResolveStagingTarget(ctx context.Context, req *connect.Request[releasesv1.ResolveStagingTargetRequest]) (*connect.Response[releasesv1.ResolveStagingTargetResponse], error) {
	if err := s.authorizeMethod(ctx, http.MethodPost); err != nil {
		return nil, err
	}
	if principal, err := authn.RequireIndependentHuman(ctx); err != nil || !principal.IsVerified() {
		return nil, connect.NewError(connect.CodePermissionDenied, errors.New("verified human deployment operator required"))
	}
	if s.stagingTargetResolver == nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("staging target reader unavailable"))
	}
	target, err := s.stagingTargetResolver.ResolveStagingTarget(ctx, req.Msg)
	if err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("active staging handoff could not be verified"))
	}
	resp := connect.NewResponse(target)
	resp.Header().Set("Cache-Control", "private, no-store")
	return resp, nil
}
