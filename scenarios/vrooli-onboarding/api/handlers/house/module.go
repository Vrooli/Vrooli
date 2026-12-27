// Package house serves how the house looks.
package house

import (
	"context"
	"errors"
	"net/http"

	"connectrpc.com/connect"
	housev1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/house"
	houseconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/house/housev1connect"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/authz"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/house"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/module"
)

const thisComputer = "local"

// Module mounts HouseService.
func Module(store *house.Store, targetInterceptors ...connect.Interceptor) module.Module {
	interceptors := append([]connect.Interceptor{authz.MutationInterceptor()}, targetInterceptors...)
	path, handler := houseconnect.NewHouseServiceHandler(&connectHandler{store: store}, connect.WithInterceptors(interceptors...))
	return module.Connect("house", path, handler, Endpoints)
}

// Endpoints describes every route of this module.
var Endpoints = []module.EndpointDescriptor{
	{ID: "house_get", Path: houseconnect.HouseServiceGetHouseProcedure, Method: http.MethodPost, Summary: "Read the house", Description: "The chosen world, the size of the house, and the name of this product.", Category: "house"},
	{ID: "house_set_world", Path: houseconnect.HouseServiceSetWorldProcedure, Method: http.MethodPost, Summary: "Choose a world", Description: "Stores a house, a place and a light. A tried world goes home by itself in the morning.", Category: "house"},
}

type connectHandler struct{ store *house.Store }

var lights = map[string]housev1.Light{"night": housev1.Light_LIGHT_NIGHT, "dusk": housev1.Light_LIGHT_DUSK, "day": housev1.Light_LIGHT_DAY}

func (h *connectHandler) GetHouse(ctx context.Context, _ *connect.Request[housev1.GetHouseRequest]) (*connect.Response[housev1.GetHouseResponse], error) {
	view, err := h.store.Get(ctx)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	return connect.NewResponse(&housev1.GetHouseResponse{
		Target: thisComputer, World: WireWorld(&view.World), Trying: WireWorld(view.Trying), WentHome: WireWorld(view.WentHome), ProductName: house.ProductName,
		Columns: int32(view.Size.Columns), Floors: int32(view.Size.Floors),
	}), nil
}

func (h *connectHandler) SetWorld(ctx context.Context, request *connect.Request[housev1.SetWorldRequest]) (*connect.Response[housev1.SetWorldResponse], error) {
	wanted := house.World{House: request.Msg.GetWorld().GetHouse(), Place: request.Msg.GetWorld().GetPlace()}
	for name, light := range lights {
		if light == request.Msg.GetWorld().GetLight() {
			wanted.Light = name
		}
	}
	view, err := h.store.SetWorld(ctx, wanted, request.Msg.GetOnlyTry())
	if errors.Is(err, house.ErrWorld) {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	return connect.NewResponse(&housev1.SetWorldResponse{Target: thisComputer, World: WireWorld(&view.World), Trying: WireWorld(view.Trying)}), nil
}

// WireWorld is a world as every answer says it.
func WireWorld(world *house.World) *housev1.World {
	if world == nil {
		return nil
	}
	return &housev1.World{House: world.House, Place: world.Place, Light: lights[world.Light]}
}
