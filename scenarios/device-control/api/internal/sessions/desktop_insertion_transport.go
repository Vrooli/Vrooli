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
		return nil, DesktopRPCError(err)
	}
	target, err := s.controller.SelectFocusedInsertion(ctx, lease)
	if err != nil {
		return nil, DesktopRPCError(err)
	}
	return connect.NewResponse(&desktopv1.FocusedInsertionTarget{
		SelectionId: target.ID.String(), Application: target.Application, Field: target.Field, ExpiresAt: timestamppb.New(target.ExpiresAt),
	}), nil
}

func (s *desktopRPC) focusedEdit(ctx context.Context, wire *desktopv1.Lease, selected string, edit DesktopFocusedEdit) error {
	lease, err := leaseFromWire(wire)
	if err != nil {
		return DesktopRPCError(err)
	}
	edit.SelectionID, err = uuid.Parse(selected)
	if err != nil || selected != edit.SelectionID.String() {
		return DesktopRPCError(ErrDesktopAdmission)
	}
	if err := s.controller.ApplyFocusedEdit(ctx, lease, edit); err != nil {
		if errors.Is(err, ErrDesktopInsertionUnknown) {
			return connect.NewError(connect.CodeUnknown, ErrDesktopInsertionUnknown)
		}
		return DesktopRPCError(err)
	}
	return nil
}

func (s *desktopRPC) InsertFocusedText(ctx context.Context, request *connect.Request[desktopv1.InsertFocusedTextRequest]) (*connect.Response[desktopv1.InsertFocusedTextResponse], error) {
	if err := s.focusedEdit(ctx, request.Msg.GetLease(), request.Msg.GetSelectionId(), DesktopFocusedEdit{Text: request.Msg.GetText()}); err != nil {
		return nil, err
	}
	return connect.NewResponse(&desktopv1.InsertFocusedTextResponse{}), nil
}

func (s *desktopRPC) UndoFocusedInsertion(ctx context.Context, request *connect.Request[desktopv1.UndoFocusedInsertionRequest]) (*connect.Response[desktopv1.UndoFocusedInsertionResponse], error) {
	undo, err := uuid.Parse(request.Msg.GetInsertionId())
	if err != nil || undo == uuid.Nil || request.Msg.GetInsertionId() != undo.String() {
		return nil, DesktopRPCError(ErrDesktopAdmission)
	}
	if err := s.focusedEdit(ctx, request.Msg.GetLease(), request.Msg.GetSelectionId(), DesktopFocusedEdit{UndoID: undo}); err != nil {
		return nil, err
	}
	return connect.NewResponse(&desktopv1.UndoFocusedInsertionResponse{}), nil
}
