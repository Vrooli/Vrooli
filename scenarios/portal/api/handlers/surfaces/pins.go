package surfaces

import (
	"context"
	"errors"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/connectx"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/module"
	"github.com/vrooli/api-core/schedule"
	wire "github.com/vrooli/vrooli/packages/proto/gen/go/portal/v1/surfaces"
	rpc "github.com/vrooli/vrooli/packages/proto/gen/go/portal/v1/surfaces/surfacesv1connect"
	"portal/internal/chat"
	"portal/internal/chatauth"
	"portal/internal/pins"
)

var ApplicationPinEndpoints = []module.EndpointDescriptor{
	{ID: "application_pins_list", Path: rpc.ApplicationPinServiceListPinnedApplicationsProcedure, Method: "POST", Summary: "List pinned applications", Description: "Read the caller's durable Portal-owned application pins.", Category: "surfaces"},
	{ID: "application_pins_set", Path: rpc.ApplicationPinServiceSetPinnedApplicationProcedure, Method: "POST", Summary: "Update a pinned application", Description: "Set or clear a caller-owned Portal application pin without changing the app itself.", Category: "surfaces"},
}

type applicationPinsHandler struct{ service *pins.Service }

func ApplicationPinsModule(db *database.RoutedDB, clk schedule.Clock) module.Module {
	service := pins.NewService(pins.NewSQLiteRepository(db), clk.Now)
	path, handler := rpc.NewApplicationPinServiceHandler(&applicationPinsHandler{service: service},
		connect.WithReadMaxBytes(16<<10), connect.WithInterceptors(chatauth.FromEnvironment(clk)))
	return module.Module{Name: "application-pins", Endpoints: ApplicationPinEndpoints, Mount: func(r *mux.Router) {
		connectx.RegisterServices(r, connectx.ServiceMount{Path: path, Handler: handler})
	}}
}

func (h *applicationPinsHandler) ListPinnedApplications(ctx context.Context, _ *connect.Request[wire.ListPinnedApplicationsRequest]) (*connect.Response[wire.ListPinnedApplicationsResponse], error) {
	owner := pinOwner(ctx)
	if owner == "" {
		return nil, connect.NewError(connect.CodeUnauthenticated, errors.New("account authentication required"))
	}
	items, err := h.service.List(ctx, owner)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.New("application pins unavailable"))
	}
	return connect.NewResponse(&wire.ListPinnedApplicationsResponse{Applications: projectPins(items)}), nil
}

func (h *applicationPinsHandler) SetPinnedApplication(ctx context.Context, req *connect.Request[wire.SetPinnedApplicationRequest]) (*connect.Response[wire.SetPinnedApplicationResponse], error) {
	owner := pinOwner(ctx)
	if owner == "" {
		return nil, connect.NewError(connect.CodeUnauthenticated, errors.New("account authentication required"))
	}
	items, err := h.service.Set(ctx, owner, req.Msg.GetScenario(), req.Msg.GetPinned())
	if errors.Is(err, pins.ErrInvalidPin) {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("invalid application pin"))
	}
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.New("application pin update failed"))
	}
	return connect.NewResponse(&wire.SetPinnedApplicationResponse{Applications: projectPins(items)}), nil
}

func pinOwner(ctx context.Context) string {
	return chat.RequestOwner(ctx)
}

func projectPins(items []string) []*wire.PinnedApplication {
	result := make([]*wire.PinnedApplication, 0, len(items))
	for _, scenario := range items {
		result = append(result, &wire.PinnedApplication{Scenario: scenario})
	}
	return result
}

func ApplicationPinsSchema() string { return pins.Schema() }
