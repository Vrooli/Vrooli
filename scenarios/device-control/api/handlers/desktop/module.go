package desktop

import (
	"context"
	"errors"
	"net/http"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/connectx"
	"github.com/vrooli/platform-go/desktopowner"
	desktopv1 "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/desktop"
	desktopconnect "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/desktop/desktopv1connect"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/desktopwebrtc"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/module"
)

const ServicePrefix = "/" + desktopconnect.DesktopSessionServiceName + "/"

// WorkspaceHandler is mounted only on the authenticated Web Console IPC
// listener. TCP and personal-browser admission are wired independently.
func WorkspaceHandler(m module.Module) http.Handler {
	r := mux.NewRouter()
	m.Mount(r)
	return r
}

// Module exposes the browser-operated desktop session contract. The manager
// owns all lease, controller, and epoch decisions; this adapter only maps
// Connect requests to that policy boundary.
func Module(manager *desktopwebrtc.Manager) module.Module {
	h := &handler{manager: manager}
	return module.Module{
		Name: "desktop-session",
		Mount: func(r *mux.Router) {
			path, service := desktopconnect.NewDesktopSessionServiceHandler(h, connect.WithReadMaxBytes(128*1024))
			connectx.RegisterServices(r, connectx.ServiceMount{Path: path, Handler: service})
		},
	}
}

type handler struct {
	desktopconnect.UnimplementedDesktopSessionServiceHandler
	manager *desktopwebrtc.Manager
}

func (h *handler) GetReadiness(ctx context.Context, req *connect.Request[desktopv1.GetReadinessRequest]) (*connect.Response[desktopv1.DesktopReadiness], error) {
	if req == nil || req.Msg == nil || req.Msg.GetSurface() == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, desktopwebrtc.ErrInvalidCall)
	}
	readiness, err := h.manager.Readiness(ctx, req.Msg.GetSurface(), req.Msg.GetDisplayId())
	if err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(readiness), nil
}

func (h *handler) OpenSession(ctx context.Context, req *connect.Request[desktopv1.OpenSessionRequest]) (*connect.Response[desktopv1.DesktopSession], error) {
	if req == nil || req.Msg == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, desktopwebrtc.ErrInvalidCall)
	}
	session, err := h.manager.Open(ctx, req.Msg)
	if err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(session), nil
}

func (h *handler) AttachViewer(ctx context.Context, req *connect.Request[desktopv1.AttachViewerRequest]) (*connect.Response[desktopv1.DesktopSession], error) {
	if req == nil || req.Msg == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, desktopwebrtc.ErrInvalidCall)
	}
	session, err := h.manager.AttachViewer(ctx, req.Msg)
	if err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(session), nil
}

func (h *handler) TakeControl(ctx context.Context, req *connect.Request[desktopv1.TakeControlRequest]) (*connect.Response[desktopv1.DesktopSession], error) {
	if req == nil || req.Msg == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, desktopwebrtc.ErrInvalidCall)
	}
	session, err := h.manager.TakeControl(ctx, req.Msg)
	if err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(session), nil
}

func (h *handler) ReleaseControl(ctx context.Context, req *connect.Request[desktopv1.ReleaseControlRequest]) (*connect.Response[desktopv1.DesktopSession], error) {
	if req == nil || req.Msg == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, desktopwebrtc.ErrInvalidCall)
	}
	session, err := h.manager.ReleaseControl(ctx, req.Msg)
	if err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(session), nil
}

func (h *handler) Signal(ctx context.Context, req *connect.Request[desktopv1.DesktopSignalRequest]) (*connect.Response[desktopv1.DesktopSignalResponse], error) {
	if req == nil || req.Msg == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, desktopwebrtc.ErrInvalidCall)
	}
	response, err := h.manager.Signal(ctx, req.Msg)
	if err != nil {
		return connect.NewResponse(response), mapError(err)
	}
	return connect.NewResponse(response), nil
}

func (h *handler) ReadFrame(ctx context.Context, req *connect.Request[desktopv1.ReadFrameRequest]) (*connect.Response[desktopv1.ReadFrameResponse], error) {
	if req == nil || req.Msg == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, desktopwebrtc.ErrInvalidCall)
	}
	frame, err := h.manager.ReadFrame(ctx, req.Msg)
	if err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(frame), nil
}

func (h *handler) Input(ctx context.Context, req *connect.Request[desktopv1.InputRequest]) (*connect.Response[desktopv1.InputReceipt], error) {
	if req == nil || req.Msg == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, desktopwebrtc.ErrInvalidCall)
	}
	receipt, err := h.manager.Input(ctx, req.Msg)
	if err != nil {
		return connect.NewResponse(receipt), mapError(err)
	}
	return connect.NewResponse(receipt), nil
}

func (h *handler) Clipboard(ctx context.Context, req *connect.Request[desktopv1.ClipboardRequest]) (*connect.Response[desktopv1.ClipboardReceipt], error) {
	if req == nil || req.Msg == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, desktopwebrtc.ErrInvalidCall)
	}
	receipt, err := h.manager.Clipboard(ctx, req.Msg)
	if err != nil {
		return connect.NewResponse(receipt), mapError(err)
	}
	return connect.NewResponse(receipt), nil
}

func (h *handler) CloseSession(ctx context.Context, req *connect.Request[desktopv1.CloseSessionRequest]) (*connect.Response[desktopv1.CloseSessionResponse], error) {
	if req == nil || req.Msg == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, desktopwebrtc.ErrInvalidCall)
	}
	closed, err := h.manager.Close(ctx, req.Msg)
	if err != nil {
		return nil, mapCloseSessionError(err)
	}
	return connect.NewResponse(closed), nil
}

func (h *handler) RevokeSession(ctx context.Context, req *connect.Request[desktopv1.RevokeSessionRequest]) (*connect.Response[desktopv1.CloseSessionResponse], error) {
	if req == nil {
		return nil, mapError(desktopwebrtc.ErrInvalidCall)
	}
	closed, err := h.manager.RevokeLease(ctx, req.Msg)
	if err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(closed), nil
}

func (h *handler) SetPreviewPrivacy(_ context.Context, req *connect.Request[desktopv1.SetPreviewPrivacyRequest]) (*connect.Response[desktopv1.SetPreviewPrivacyResponse], error) {
	if req == nil {
		return nil, mapError(desktopwebrtc.ErrInvalidCall)
	}
	privacy, err := h.manager.SetPreviewPrivacy(req.Msg)
	if err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(privacy), nil
}

func mapError(err error) error {
	code := connect.CodeFailedPrecondition
	switch {
	case errors.Is(err, desktopwebrtc.ErrFrameBusy):
		code = connect.CodeResourceExhausted
	case errors.Is(err, desktopwebrtc.ErrInvalidCall):
		code = connect.CodeInvalidArgument
	case errors.Is(err, desktopwebrtc.ErrNoSession):
		code = connect.CodeNotFound
	case errors.Is(err, desktopwebrtc.ErrSharingTimeout):
		code = connect.CodeDeadlineExceeded
	case errors.Is(err, desktopwebrtc.ErrSharingDeclined), errors.Is(err, desktopwebrtc.ErrSharingViewOnly), errors.Is(err, desktopwebrtc.ErrNotControl), errors.Is(err, desktopwebrtc.ErrClipboard):
		code = connect.CodePermissionDenied
	case errors.Is(err, desktopwebrtc.ErrRevoked), errors.Is(err, desktopwebrtc.ErrStaleEpoch):
		code = connect.CodeFailedPrecondition
	}
	return connect.NewError(code, err)
}

func mapCloseSessionError(err error) error {
	mapped := mapError(err)
	connectErr, ok := mapped.(*connect.Error)
	if !ok {
		return mapped
	}
	if semanticCode := desktopowner.CloseSessionErrorCode(connectErr.Code().String(), connectErr.Message()); semanticCode != "" {
		connectErr.Meta().Set(desktopowner.ErrorCodeHeader, semanticCode)
	}
	return connectErr
}
