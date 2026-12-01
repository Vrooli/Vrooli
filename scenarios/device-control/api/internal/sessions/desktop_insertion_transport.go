package sessions

import (
	"context"
	"errors"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	desktopv1 "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/desktop"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func (s *desktopRPC) SelectFocusedInsertion(ctx context.Context, request *connect.Request[desktopv1.SelectFocusedInsertionRequest]) (*connect.Response[desktopv1.FocusedInsertionTarget], error) {
	lease, err := leaseFromWire(request.Msg.GetLease())
	if err != nil {
		return nil, desktopRPCError(err)
	}
	target, err := s.controller.SelectFocusedInsertion(ctx, lease)
	if err != nil {
		return nil, desktopRPCError(err)
	}
	return connect.NewResponse(&desktopv1.FocusedInsertionTarget{
		SelectionId: target.ID.String(), Application: target.Application, Field: target.Field, ExpiresAt: timestamppb.New(target.ExpiresAt),
	}), nil
}

func (s *desktopRPC) InsertFocusedText(ctx context.Context, request *connect.Request[desktopv1.InsertFocusedTextRequest]) (*connect.Response[desktopv1.InsertFocusedTextResponse], error) {
	lease, err := leaseFromWire(request.Msg.GetLease())
	if err != nil {
		return nil, desktopRPCError(err)
	}
	id, err := uuid.Parse(request.Msg.GetSelectionId())
	if err != nil || id == uuid.Nil || request.Msg.GetSelectionId() != id.String() {
		return nil, desktopRPCError(ErrDesktopAdmission)
	}
	if err := s.controller.InsertFocusedText(ctx, lease, id, request.Msg.GetText()); err != nil {
		if errors.Is(err, ErrDesktopInsertionUnknown) {
			return nil, connect.NewError(connect.CodeUnknown, ErrDesktopInsertionUnknown)
		}
		return nil, desktopRPCError(err)
	}
	return connect.NewResponse(&desktopv1.InsertFocusedTextResponse{}), nil
}
