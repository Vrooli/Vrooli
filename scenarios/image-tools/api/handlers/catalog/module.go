// Package catalog publishes the shared media-operation contract, serves tool
// cards and dispatches typed calls to the existing execution handlers.
package catalog

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/connectx"

	"image-tools/internal/capability"
	"image-tools/internal/httpx"
	"image-tools/internal/module"
	"image-tools/internal/steps"

	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	catalogv1 "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/catalog"
	catalogconnect "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/catalog/catalog_v1connect"
)

// Module returns the catalog domain's contribution.
func Module(store blobs, engine *steps.Engine) module.Module {
	path, handler := catalogconnect.NewCatalogServiceHandler(&Handler{})
	return module.Module{
		Name: "catalog",
		Mount: func(r *mux.Router) {
			tpath, thandler := catalogconnect.NewToolServiceHandler(&runner{store: store, routes: r, engine: engine})
			connectx.RegisterServices(r, connectx.ServiceMount{Path: path, Handler: handler}, connectx.ServiceMount{Path: tpath, Handler: httpx.SyncBudget(thandler)})
			cards, _ := json.Marshal(capability.Default().Catalog())
			r.HandleFunc("/api/v1/tools", func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write(cards)
			}).Methods(http.MethodGet)
		},
		Endpoints: Endpoints,
	}
}

// Handler serves the published catalog.
type Handler struct{}

// GetOperationCatalog projects the capability manifest set onto the shared
// contract. An unknown family filter is rejected rather than silently returning
// an empty catalog, which a builder would read as "this scenario offers nothing".
func (h *Handler) GetOperationCatalog(_ context.Context, req *connect.Request[catalogv1.GetOperationCatalogRequest]) (*connect.Response[commonv1.MediaOperationCatalog], error) {
	family := req.Msg.GetFamily()
	if family != "" && !capability.ValidFamily(family) {
		return nil, connect.NewError(connect.CodeInvalidArgument,
			fmt.Errorf("unknown family %q; expected generate|edit|enhance|restore|extract|compose", family))
	}
	return connect.NewResponse(&commonv1.MediaOperationCatalog{
		ContractVersion: capability.ContractVersion,
		Scenario:        capability.ScenarioSlug,
		Operations:      capability.Published(family),
	}), nil
}
