package companion

import (
	"context"
	"errors"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/connectx"
	"github.com/vrooli/platform-go/managedservice"
	companionv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/companion"
	companionconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/companion/companionv1connect"
	"vrooli-bridge/internal/auth"
	internal "vrooli-bridge/internal/companion"
	"vrooli-bridge/internal/module"
)

func Module(manager *internal.Manager, stopLogin func(string)) module.Module {
	path, handler := companionconnect.NewCompanionServiceHandler(&connectHandler{manager: manager, stopLogin: stopLogin})
	return module.Module{Name: "companion", Mount: func(r *mux.Router) { connectx.RegisterServices(r, connectx.ServiceMount{Path: path, Handler: handler}) }, Endpoints: Endpoints}
}

type connectHandler struct {
	companionconnect.UnimplementedCompanionServiceHandler
	manager   *internal.Manager
	stopLogin func(string)
}

func (h *connectHandler) Install(ctx context.Context, req *connect.Request[companionv1.InstallRequest]) (*connect.Response[companionv1.CompanionOperation], error) {
	m := req.Msg
	return h.do(ctx, placed(internal.Request{Node: m.GetNodeId(), Service: m.GetServiceId(), Kind: companionv1.CompanionOperationKind_COMPANION_OPERATION_KIND_INSTALL, Version: m.GetVersion(), Display: m.GetDisplayId()}, m))
}

func (h *connectHandler) Inspect(ctx context.Context, req *connect.Request[companionv1.InspectRequest]) (*connect.Response[companionv1.CompanionOperation], error) {
	return h.do(ctx, internal.Request{Node: req.Msg.GetNodeId(), Service: req.Msg.GetServiceId(), Kind: companionv1.CompanionOperationKind_COMPANION_OPERATION_KIND_INSPECT})
}

func (h *connectHandler) Upgrade(ctx context.Context, req *connect.Request[companionv1.UpgradeRequest]) (*connect.Response[companionv1.CompanionOperation], error) {
	m := req.Msg
	return h.do(ctx, placed(internal.Request{Node: m.GetNodeId(), Service: m.GetServiceId(), Kind: companionv1.CompanionOperationKind_COMPANION_OPERATION_KIND_UPGRADE, Version: m.GetVersion()}, m))
}

func (h *connectHandler) Revoke(ctx context.Context, req *connect.Request[companionv1.RevokeRequest]) (*connect.Response[companionv1.CompanionOperation], error) {
	return h.do(ctx, internal.Request{Node: req.Msg.GetNodeId(), Service: req.Msg.GetServiceId(), Kind: companionv1.CompanionOperationKind_COMPANION_OPERATION_KIND_REVOKE, Reason: req.Msg.GetReason()})
}

func (h *connectHandler) Remove(ctx context.Context, req *connect.Request[companionv1.RemoveRequest]) (*connect.Response[companionv1.CompanionOperation], error) {
	return h.do(ctx, internal.Request{Node: req.Msg.GetNodeId(), Service: req.Msg.GetServiceId(), Kind: companionv1.CompanionOperationKind_COMPANION_OPERATION_KIND_REMOVE})
}

// placed adds where the program comes from. The desktop companion travels
// through the artifacts domain, every other one straight from Bridge.
func placed(r internal.Request, from interface {
	GetArtifactSourceRef() string
	GetArtifactName() string
	GetArtifactDestinationPath() string
}) internal.Request {
	source, name, destination := from.GetArtifactSourceRef(), from.GetArtifactName(), from.GetArtifactDestinationPath()
	if row, ok := managedservice.Get(r.Service); ok && row.ID != managedservice.Desktop && name == "" && destination == "" {
		r.Source = source
	} else if source != "" || name != "" || destination != "" {
		r.Artifact = &internal.ArtifactRequest{NodeID: r.Node, SourceRef: source, Name: name, DestinationPath: destination}
	}
	return r
}

func (h *connectHandler) do(ctx context.Context, r internal.Request) (*connect.Response[companionv1.CompanionOperation], error) {
	if err := owner(ctx); err != nil {
		return nil, err
	}
	row, ok := managedservice.Get(r.Service)
	ending := r.Kind == companionv1.CompanionOperationKind_COMPANION_OPERATION_KIND_REVOKE || r.Kind == companionv1.CompanionOperationKind_COMPANION_OPERATION_KIND_REMOVE
	if ok && row.ID == managedservice.Desktop && ending && h.stopLogin != nil {
		h.stopLogin(r.Node)
	}
	return result(h.manager.Do(ctx, r))
}

func owner(ctx context.Context) error {
	if _, err := auth.RequireOwner(ctx); err != nil {
		return auth.ToConnectError(err)
	}
	return nil
}
func result(out *companionv1.CompanionOperation, err error) (*connect.Response[companionv1.CompanionOperation], error) {
	if err != nil {
		if errors.Is(err, internal.ErrTargetUnavailable) {
			return nil, connect.NewError(connect.CodeFailedPrecondition, err)
		}
		if errors.Is(err, internal.ErrInvalid) {
			return nil, connect.NewError(connect.CodeInvalidArgument, err)
		}
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	return connect.NewResponse(out), nil
}
