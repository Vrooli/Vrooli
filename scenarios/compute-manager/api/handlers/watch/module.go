// Package watch serves the choice of the computer that ends rentals on time
// while this one is off.
package watch

import (
	"context"
	"errors"

	"compute-manager/internal/module"
	"compute-manager/internal/ownership"
	"compute-manager/internal/plain"
	"compute-manager/internal/watch"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	watchv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/watch"
	watchconnect "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/watch/watch_v1connect"
)

type service struct{ watch *watch.Service }

// NewModule serves WatchService. Reading is open in the home network. Choosing
// puts a provider key on another computer, so it needs the owner's proof.
func NewModule(w *watch.Service) module.Module {
	path, handler := watchconnect.NewWatchServiceHandler(service{w}, ownership.Looking(watchconnect.WatchServiceGetWatcherProcedure, watchconnect.WatchServiceListCandidatesProcedure))
	return module.Module{Name: "watch", Mount: func(r *mux.Router) { r.PathPrefix(path).Handler(handler) }, Endpoints: Endpoints}
}

func (s service) GetWatcher(ctx context.Context, _ *connect.Request[watchv1.GetWatcherRequest]) (*connect.Response[watchv1.GetWatcherResponse], error) {
	watcher, err := s.watch.Watcher(ctx)
	if err != nil {
		return nil, plain.Failed(err)
	}
	return connect.NewResponse(&watchv1.GetWatcherResponse{Watcher: watcher}), nil
}

func (s service) ListCandidates(ctx context.Context, _ *connect.Request[watchv1.ListCandidatesRequest]) (*connect.Response[watchv1.ListCandidatesResponse], error) {
	candidates, err := s.watch.Candidates(ctx)
	if err != nil {
		return nil, connect.NewError(connect.CodeUnavailable, plain.New(plain.Of(err, plain.Fault)))
	}
	return connect.NewResponse(&watchv1.ListCandidatesResponse{Candidates: candidates}), nil
}

func (s service) ChooseWatcher(ctx context.Context, req *connect.Request[watchv1.ChooseWatcherRequest]) (*connect.Response[watchv1.ChooseWatcherResponse], error) {
	watcher, err := s.watch.Choose(ctx, req.Msg.GetComputerId())
	if errors.Is(err, watch.ErrCannotWatch) {
		return nil, connect.NewError(connect.CodeFailedPrecondition, err)
	}
	if err != nil {
		return nil, connect.NewError(connect.CodeUnavailable, plain.New(plain.Of(err, plain.Fault)))
	}
	return connect.NewResponse(&watchv1.ChooseWatcherResponse{Watcher: watcher}), nil
}
