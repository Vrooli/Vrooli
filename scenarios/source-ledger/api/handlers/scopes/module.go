package scopes

import (
	"log"
	"source-ledger/internal/access"

	internaljournal "source-ledger/internal/journal"
	"source-ledger/internal/module"
	internalpolicy "source-ledger/internal/policy"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/connectx"
	"github.com/vrooli/api-core/database"
	scopesv1 "github.com/vrooli/vrooli/packages/proto/gen/go/source-ledger/v1/scopes"
	scopesconnect "github.com/vrooli/vrooli/packages/proto/gen/go/source-ledger/v1/scopes/scopesv1connect"
)

func Module(db *database.RoutedDB, registry *internalpolicy.Registry, logger *log.Logger, liveness ...livenessProvider) module.Module {
	service := NewConnectHandler(registry, logger, liveness...)
	service.enrichment = internaljournal.NewSQLiteRepository(db, db.Reader())
	path, handler := scopesconnect.NewScopesServiceHandler(service, access.ConnectOptions()...)
	return module.Module{Name: "scopes", Mount: func(r *mux.Router) { connectx.RegisterServices(r, connectx.ServiceMount{Path: path, Handler: handler}) }, Endpoints: Endpoints}
}

var ProtoFile = scopesv1.File_source_ledger_v1_scopes_scopes_proto
