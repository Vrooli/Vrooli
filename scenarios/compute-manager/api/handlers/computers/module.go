// Package computers serves the list of every computer.
package computers

import (
	"context"
	"errors"
	"net/http"

	"compute-manager/internal/computers"
	"compute-manager/internal/module"
	"compute-manager/internal/ownership"
	"compute-manager/internal/plain"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/discovery"
	computersv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/computers"
	computersconnect "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/computers/computers_v1connect"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type handler struct {
	computersconnect.UnimplementedComputersServiceHandler
	service *computers.Service
}

// Module mounts ComputersService.
func Module(service *computers.Service) module.Module {
	path, served := computersconnect.NewComputersServiceHandler(&handler{service: service})
	served = discovery.ExternalHostMiddleware(served)
	return module.Module{Name: "computers", Mount: func(r *mux.Router) { r.PathPrefix(path).Handler(served) }, Endpoints: Endpoints}
}

// looker checks who looks, and keeps their proof for the apps asked on their
// behalf.
func looker(ctx context.Context, header http.Header) (context.Context, computers.Viewer, error) {
	owner, err := ownership.Reader(ctx)
	// The owner sees every rental, as someone at home does.
	if ownership.Owns(ctx) {
		owner = ""
	}
	return computers.WithProof(ctx, authn.SignedInBearer(header)), computers.Viewer{Owner: owner, Looking: true, Commands: ownership.SeesCommands(ctx)}, err
}

// changer is looker for a change, which only the owner makes.
func changer(ctx context.Context, header http.Header) (context.Context, computers.Viewer, error) {
	_, err := ownership.Owner(ctx, header)
	return computers.WithProof(ctx, authn.SignedInBearer(header)), computers.Viewer{Commands: true}, err
}

func (h *handler) ListComputers(ctx context.Context, req *connect.Request[computersv1.ListComputersRequest]) (*connect.Response[computersv1.ListComputersResponse], error) {
	ctx, who, err := looker(ctx, req.Header())
	if err != nil {
		return nil, err
	}
	view, err := h.service.List(ctx, who)
	if err != nil {
		return nil, failure(err)
	}
	return connect.NewResponse(&computersv1.ListComputersResponse{
		Computers: view.Computers, Problems: problems(view.Problems), MonthSoFar: view.MonthSoFar,
		EndedCount: int32(view.Ended), ObservedAt: timestamppb.New(view.ObservedAt),
		JoinUrl: view.JoinURL,
	}), nil
}

func (h *handler) GetComputer(ctx context.Context, req *connect.Request[computersv1.GetComputerRequest]) (*connect.Response[computersv1.GetComputerResponse], error) {
	ctx, who, err := looker(ctx, req.Header())
	if err != nil {
		return nil, err
	}
	computer, history, problem, err := h.service.Get(ctx, who, req.Msg.GetId())
	if err != nil {
		return nil, failure(err)
	}
	return connect.NewResponse(&computersv1.GetComputerResponse{Computer: computer, History: history, Problems: problems(problem)}), nil
}

func (h *handler) UpdateComputer(ctx context.Context, req *connect.Request[computersv1.UpdateComputerRequest]) (*connect.Response[computersv1.UpdateComputerResponse], error) {
	ctx, who, err := changer(ctx, req.Header())
	if err != nil {
		return nil, err
	}
	m := req.Msg
	updated, err := h.service.Update(ctx, who, m.GetId(), computers.Change{
		Name: m.Name, NeverSuggest: m.NeverSuggest, NeverRunTasks: m.NeverRunTasks,
		AgentsAllowed: m.AgentsAllowed, RemoveAfterTasks: m.RemoveAfterTasks,
	})
	if err != nil {
		return nil, failure(err)
	}
	return connect.NewResponse(&computersv1.UpdateComputerResponse{Computer: updated}), nil
}

func (h *handler) SetUpComputer(ctx context.Context, req *connect.Request[computersv1.SetUpComputerRequest]) (*connect.Response[computersv1.SetUpComputerResponse], error) {
	ctx, who, err := changer(ctx, req.Header())
	if err != nil {
		return nil, err
	}
	updated, err := h.service.SetUp(ctx, who, req.Msg.GetId(), req.Msg.GetWhat())
	if err != nil {
		return nil, failure(err)
	}
	return connect.NewResponse(&computersv1.SetUpComputerResponse{Computer: updated}), nil
}

func (h *handler) RemoveComputer(ctx context.Context, req *connect.Request[computersv1.RemoveComputerRequest]) (*connect.Response[computersv1.RemoveComputerResponse], error) {
	ctx, who, err := changer(ctx, req.Header())
	if err != nil {
		return nil, err
	}
	if err := h.service.Remove(ctx, who, req.Msg.GetId()); err != nil {
		return nil, failure(err)
	}
	return connect.NewResponse(&computersv1.RemoveComputerResponse{}), nil
}

func problems(list []computers.Problem) []*computersv1.SourceProblem {
	out := make([]*computersv1.SourceProblem, 0, len(list))
	for _, p := range list {
		item := &computersv1.SourceProblem{Source: p.Source, Reason: p.Reason}
		if !p.LastGoodAt.IsZero() {
			item.LastGoodAt = timestamppb.New(p.LastGoodAt)
		}
		out = append(out, item)
	}
	return out
}

func failure(err error) error {
	var code connect.Code
	var busy computers.Busy
	var unready computers.Unready
	switch {
	case errors.Is(err, computers.ErrNotFound):
		code = connect.CodeNotFound
	case errors.Is(err, computers.ErrInvalid), errors.Is(err, computers.ErrUnknownSetup):
		code = connect.CodeInvalidArgument
	case errors.Is(err, computers.ErrNotOwned), errors.Is(err, computers.ErrThisOne), errors.As(err, &busy), errors.As(err, &unready):
		code = connect.CodeFailedPrecondition
	default:
		return plain.Failed(err)
	}
	return connect.NewError(code, err)
}
