// Package kept is the API of kept copies.
package kept

import (
	"log"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/connectx"

	keptconnect "github.com/vrooli/vrooli/packages/proto/gen/go/data-backup-manager/v1/kept/kept_v1connect"

	internalkept "data-backup-manager/internal/kept"
	"data-backup-manager/internal/modulecontract"
)

// Module mounts the service that main.go built.
func Module(svc *internalkept.Service, logger *log.Logger) modulecontract.Module {
	path, handler := keptconnect.NewKeptServiceHandler(NewConnectHandler(svc, logger))
	return modulecontract.Module{
		Name: "kept",
		Mount: func(r *mux.Router) {
			connectx.RegisterServices(r, connectx.ServiceMount{Path: path, Handler: handler})
		},
		Endpoints: Endpoints,
	}
}

// Schema re-exports the domain's tables for the module catalogue.
func Schema() string { return internalkept.Schema() }
