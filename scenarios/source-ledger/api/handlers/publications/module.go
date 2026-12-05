package publications

import (
	"log"
	"time"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/connectx"
	"github.com/vrooli/api-core/database"
	publicationsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/source-ledger/v1/publications"
	publicationsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/source-ledger/v1/publications/publications_v1connect"

	"source-ledger/internal/access"
	"source-ledger/internal/journal"
	"source-ledger/internal/module"
	"source-ledger/internal/publications"
)

func Module(db *database.RoutedDB, logger *log.Logger) module.Module {
	if logger == nil {
		logger = log.Default()
	}
	entries := journal.NewPublicationReader(db.Reader())
	service := publications.NewService(publications.NewSQLiteRepository(db), entries, time.Now)
	options := append(access.ConnectOptions(), connect.WithReadMaxBytes(32<<10))
	path, handler := publicationsconnect.NewPublicationsServiceHandler(&handler{service: service, logger: logger}, options...)
	return module.Module{
		Name: "publications",
		Mount: func(router *mux.Router) {
			connectx.RegisterServices(router, connectx.ServiceMount{Path: path, Handler: handler})
		},
		Endpoints: Endpoints,
	}
}

var ProtoFile = publicationsv1.File_source_ledger_v1_publications_publications_proto

var Endpoints = []module.EndpointDescriptor{
	{ID: "publication_publish", Path: publicationsconnect.PublicationsServicePublishProcedure, Method: "POST", Summary: "Publish an exact journal artifact under explicit reuse terms", Category: "publications"},
	{ID: "publication_current", Path: publicationsconnect.PublicationsServiceGetCurrentProcedure, Method: "POST", Summary: "Resolve the current shared artifact or withdrawal status", Category: "publications"},
	{ID: "publication_withdraw", Path: publicationsconnect.PublicationsServiceWithdrawProcedure, Method: "POST", Summary: "Withdraw a publication from future delivery", Category: "publications"},
}
