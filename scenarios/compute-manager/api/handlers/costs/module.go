// Package costs serves the month and the ways to pay less.
package costs

import (
	"context"
	"errors"

	"compute-manager/internal/costs"
	"compute-manager/internal/module"
	"compute-manager/internal/ownership"
	"compute-manager/internal/plain"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	costsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/costs"
	costsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/costs/costs_v1connect"
)

type service struct {
	costsconnect.UnimplementedCostsServiceHandler
	costs *costs.Service
}

// NewModule serves CostsService. Reading needs no sign-in in the home
// network.
func NewModule(figures *costs.Service) module.Module {
	path, handler := costsconnect.NewCostsServiceHandler(&service{costs: figures}, ownership.Looking(costsconnect.CostsServiceGetMonthProcedure))
	return module.Module{Name: "costs", Mount: func(r *mux.Router) { r.PathPrefix(path).Handler(ownership.AtHome(handler)) }, Endpoints: Endpoints}
}

func (s *service) GetMonth(ctx context.Context, req *connect.Request[costsv1.GetMonthRequest]) (*connect.Response[costsv1.GetMonthResponse], error) {
	month, err := s.costs.Month(ctx, req.Msg.GetMonth())
	if errors.Is(err, costs.ErrInput) {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	if err != nil {
		return nil, plain.Failed(err)
	}
	return connect.NewResponse(month), nil
}
