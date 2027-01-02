package server

import (
	"net/http"

	"deployment-manager/handlers/agent"
	"deployment-manager/handlers/builds"
	"deployment-manager/handlers/planner"
	"deployment-manager/shared"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/authn"
)

// Mount on the authenticated Street router. Each owner checks the additional
// permission needed to change a draft, start work, or approve a release.
func registerDeploymentRoutes(street *mux.Router, db shared.DBTX, auth authn.Config, runs *builds.Handler, setup *agent.Setup) {
	street.HandleFunc("/api/v1/planner/{app}", planner.Handler(db)).Methods(http.MethodGet)
	runs.RegisterRoutes(street)
	agent.RegisterRoutes(street, auth, setup)
}
