// Package atlas mounts the workspace service on the scenario's Connect router.
package atlas

import (
	"context"
	"errors"
	"log"
	"net/http"

	domain "tech-tree-designer/internal/atlas"
	"tech-tree-designer/internal/module"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	pb "github.com/vrooli/vrooli/packages/proto/gen/go/tech-tree-designer/v1/atlas"
	rpc "github.com/vrooli/vrooli/packages/proto/gen/go/tech-tree-designer/v1/atlas/atlas_v1connect"
)

type handler struct{ service *domain.Service }

func Schema() string { return domain.Schema() }

func Module(service *domain.Service) module.Module {
	return module.Module{Name: "atlas", Endpoints: Endpoints, Mount: func(r *mux.Router) {
		path, h := rpc.NewAtlasServiceHandler(&handler{service}, connect.WithReadMaxBytes(domain.MaxRequestBytes), connect.WithSendMaxBytes(1<<20))
		r.PathPrefix(path).Handler(bounded(h))
	}}
}

// Reserve admission before reading request bodies. Full queues return a
// typed, retryable refusal instead of retaining unbounded blocked writers.
func bounded(h http.Handler) http.Handler {
	slots := make(chan struct{}, 16)
	writer := connect.NewErrorWriter()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case slots <- struct{}{}:
			defer func() { <-slots }()
			h.ServeHTTP(w, r)
		default:
			_ = writer.Write(w, r, connect.NewError(connect.CodeResourceExhausted, errors.New("workspace queue full. Retry with the same request ID")))
		}
	})
}

func respond[T any](msg *T, err error) (*connect.Response[T], error) {
	if err == nil {
		return connect.NewResponse(msg), nil
	}
	var code connect.Code
	switch {
	case errors.Is(err, domain.ErrInvalid):
		code = connect.CodeInvalidArgument
	case errors.Is(err, domain.ErrConflict):
		code = connect.CodeAborted
	case errors.Is(err, domain.ErrMissing):
		code = connect.CodeNotFound
	case errors.Is(err, domain.ErrLimit):
		code = connect.CodeResourceExhausted
	case errors.Is(err, context.Canceled):
		code = connect.CodeCanceled
	case errors.Is(err, context.DeadlineExceeded):
		code = connect.CodeDeadlineExceeded
	default:
		log.Printf("Atlas workspace: %v", err)
		code = connect.CodeInternal
		err = errors.New("workspace storage error. Reload history before retrying")
	}
	return nil, connect.NewError(code, err)
}

func (h *handler) ListWorlds(ctx context.Context, r *connect.Request[pb.ListWorldsRequest]) (*connect.Response[pb.ListWorldsResponse], error) {
	return respond(h.service.ListWorlds(ctx, r.Msg))
}

func (h *handler) CreateWorld(ctx context.Context, r *connect.Request[pb.CreateWorldRequest]) (*connect.Response[pb.CreateWorldResponse], error) {
	return respond(h.service.CreateWorld(ctx, r.Msg))
}

func (h *handler) LoadWorld(ctx context.Context, r *connect.Request[pb.LoadWorldRequest]) (*connect.Response[pb.LoadWorldResponse], error) {
	return respond(h.service.LoadWorld(ctx, r.Msg))
}

func (h *handler) CommitWorld(ctx context.Context, r *connect.Request[pb.CommitWorldRequest]) (*connect.Response[pb.CommitWorldResponse], error) {
	return respond(h.service.CommitWorld(ctx, r.Msg))
}

func (h *handler) ListHistory(ctx context.Context, r *connect.Request[pb.ListHistoryRequest]) (*connect.Response[pb.ListHistoryResponse], error) {
	return respond(h.service.ListHistory(ctx, r.Msg))
}

func endpoint(id, path, name, summary, description string) module.EndpointDescriptor {
	return module.EndpointDescriptor{ID: "atlas-" + id, Path: path, Method: "POST", Category: "atlas", Summary: summary, Description: description,
		Request: &module.Schema{Type: name + "Request"}, Response: &module.Schema{Type: name + "Response"}}
}

var Endpoints = []module.EndpointDescriptor{
	endpoint("list", rpc.AtlasServiceListWorldsProcedure, "ListWorlds", "List design worlds", "Return a consistent page of world heads and their exact fork sources."),
	endpoint("create", rpc.AtlasServiceCreateWorldProcedure, "CreateWorld", "Create or fork a world", "Start empty, capture the local ontology, or fork one exact revision with a replayable request ID."),
	endpoint("load", rpc.AtlasServiceLoadWorldProcedure, "LoadWorld", "Load a world revision", "Read a pinned page of authored documents, optionally filtered by identity, parent, target or text."),
	endpoint("commit", rpc.AtlasServiceCommitWorldProcedure, "CommitWorld", "Commit related changes together", "Validate a single atomic revision against the expected head. Retry identical requests using the same ID."),
	endpoint("history", rpc.AtlasServiceListHistoryProcedure, "ListHistory", "Read world history", "Inspect a revision log, optionally narrowed to one document including removal."),
}
