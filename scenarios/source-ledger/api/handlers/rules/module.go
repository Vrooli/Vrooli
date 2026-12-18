package rules

import (
	"log"
	"source-ledger/internal/access"

	internalfacets "source-ledger/internal/facets"
	"source-ledger/internal/inference"
	"source-ledger/internal/module"
	"source-ledger/internal/policy"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/connectx"
	"github.com/vrooli/api-core/database"
	rulesv1 "github.com/vrooli/vrooli/packages/proto/gen/go/source-ledger/v1/rules"
	rulesconnect "github.com/vrooli/vrooli/packages/proto/gen/go/source-ledger/v1/rules/rules_v1connect"
)

func Module(db *database.RoutedDB, logger *log.Logger, classifiers ...inference.Client) module.Module {
	return ModuleWithRegistry(db, logger, nil, classifiers...)
}

func ModuleWithRegistry(db *database.RoutedDB, logger *log.Logger, registry *policy.Registry, classifiers ...inference.Client) module.Module {
	svc := internalfacets.NewService(internalfacets.NewSQLiteRepository(db), classifiers...)
	path, handler := rulesconnect.NewClassificationRulesServiceHandler(NewConnectHandler(svc, logger, registry), access.ConnectOptions()...)
	return module.Module{Name: "rules", Mount: func(r *mux.Router) { connectx.RegisterServices(r, connectx.ServiceMount{Path: path, Handler: handler}) }, Endpoints: Endpoints}
}

var ProtoFile = rulesv1.File_source_ledger_v1_rules_rules_proto
