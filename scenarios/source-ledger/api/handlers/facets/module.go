package facets

import (
	"log"
	"source-ledger/internal/access"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/connectx"
	"github.com/vrooli/api-core/database"
	facetsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/source-ledger/v1/facets"
	facetsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/source-ledger/v1/facets/facets_v1connect"

	internalfacets "source-ledger/internal/facets"
	"source-ledger/internal/module"
	"source-ledger/internal/policy"
)

func Module(db *database.RoutedDB, logger *log.Logger, registries ...*policy.Registry) module.Module {
	svc := internalfacets.NewService(internalfacets.NewSQLiteRepository(db))
	path, handler := facetsconnect.NewFacetsServiceHandler(NewConnectHandler(svc, logger, registries...), access.ConnectOptions()...)
	return module.Module{Name: "facets", Mount: func(r *mux.Router) { connectx.RegisterServices(r, connectx.ServiceMount{Path: path, Handler: handler}) }, Endpoints: Endpoints}
}

var ProtoFile = facetsv1.File_source_ledger_v1_facets_facets_proto
