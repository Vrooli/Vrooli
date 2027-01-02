package health

import (
	"net/http"

	"treasury/internal/database"
	"treasury/internal/module"

	"github.com/gorilla/mux"
)

// Module returns the health domain's contribution to the API: the
// /health and /api/v1/health routes plus the descriptor the codegen
// reads. The single handler is mounted at both paths — /health is the
// probe convention infrastructure (LB, Kubernetes) reaches for;
// /api/v1/health is what API clients use so they only have to know
// one base path.
func Module(pinger database.Pinger, service, version string) module.Module {
	return ModuleWithRails(pinger, service, version, nil)
}

// ModuleWithRails advertises optional adapters separately from the health
// payload. Registration is neither spending authorization nor wallet health.
func ModuleWithRails(pinger database.Pinger, service, version string, has func(string) bool) module.Module {
	h := NewHandler(Deps{Pinger: pinger, Service: service, Version: version})
	if has != nil {
		base := h
		h = func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "no-store")
			for _, name := range []string{"tempo-mpp", "openrouter-tempo"} {
				state := "disabled"
				if has(name) {
					state = "registered"
				}
				w.Header().Set("Vrooli-Rail-"+name, state)
			}
			base(w, r)
		}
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
