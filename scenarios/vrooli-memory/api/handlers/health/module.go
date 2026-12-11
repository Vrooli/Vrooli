package health

import (
	"database/sql"
	"net/http"

	"vrooli-memory/internal/database"
	"vrooli-memory/internal/module"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/localhttp"
)

// Module returns the health domain's contribution to the API: the
// /health and /api/v1/health routes plus the descriptor the codegen
// reads. The single handler is mounted at both paths — /health is the
// probe convention infrastructure (LB, Kubernetes) reaches for;
// /api/v1/health is what API clients use so they only have to know
// one base path.
func Module(pinger database.Pinger, service, version string, canopy CanopyReporter, maintenanceDB ...*sql.DB) module.Module {
	var db *sql.DB
	if len(maintenanceDB) > 0 {
		db = maintenanceDB[0]
	}
	shared := NewHandler(Deps{Pinger: pinger, Service: service, Version: version})
	owner := NewHandler(Deps{Pinger: pinger, Service: service, Version: version, MaintenanceDB: db, Canopy: canopy})
	h := func(w http.ResponseWriter, r *http.Request) {
		if localhttp.IsOwner(r.Context()) {
			owner(w, r)
			return
		}
		shared(w, r)
	}
	return module.Module{
		Name: "health",
		Mount: func(r *mux.Router) {
			r.HandleFunc("/health", h).Methods(http.MethodGet)
			r.HandleFunc("/api/v1/health", h).Methods(http.MethodGet)
		},
		Endpoints: Endpoints,
	}
}

// Schema returns "" — health is stateless, no tables to own. The
// modules registry includes this re-export anyway so adding a stateful
// domain later is a uniform "create the file, return the SQL" pattern
// instead of "remember to also add a Schema() function."
func Schema() string { return "" }
