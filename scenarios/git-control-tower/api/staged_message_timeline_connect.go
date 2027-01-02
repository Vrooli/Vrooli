package main

import (
	"context"
	"errors"
	"strings"

	"connectrpc.com/connect"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/git-control-tower/v1/advisory"
)

func (h advisoryConnectServer) GetWorktreeSelectionTimeline(ctx context.Context, req *connect.Request[v1.GetWorktreeSelectionTimelineRequest]) (*connect.Response[v1.WorktreeSelectionTimeline], error) {
	id := strings.TrimSpace(req.Msg.GetSelectionId())
	if id == "" || len(id) > 200 {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("bounded selection id is required"))
	}
	repo, err := h.stagedRepo(ctx, req.Msg.GetRepositoryId())
	if err != nil {
		return nil, err
	}
	receipt, err := h.server.stagedMessages.ReadWorktreeSelectionTimeline(ctx, repositoryIDFor(repo), id)
	if err != nil {
		return nil, stagedMessageError(err)
	}
	return connect.NewResponse(receipt), nil
}
