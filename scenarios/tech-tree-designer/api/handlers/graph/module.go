package graph

import (
	"context"
	"github.com/vrooli/api-core/discovery"
	"net/http"
	"tech-tree-designer/internal/module"

	"github.com/gorilla/mux"

	graphdomain "tech-tree-designer/internal/graph"

	graphconnect "github.com/vrooli/vrooli/packages/proto/gen/go/tech-tree-designer/v1/graph/graph_v1connect"
)

func Module(service *graphdomain.Service) module.Module {
	h := NewHandler(service)
	return module.Module{
		Name: "graph",
		Mount: func(r *mux.Router) {
			path, handler := graphconnect.NewGraphServiceHandler(h)
			r.PathPrefix(path).HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				reach := discovery.DefaultResolver().OwnerUIResolver(req)
				ctx := context.WithValue(req.Context(), browserKey{}, reach)
				handler.ServeHTTP(w, req.WithContext(ctx))
			})
		},
		Endpoints: Endpoints,
	}
}

func Schema() string { return "" }
