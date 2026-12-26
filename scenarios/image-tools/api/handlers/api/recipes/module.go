package recipes

import (
	"net/http"

	"github.com/gorilla/mux"
	"image-tools/internal/module"
	"image-tools/internal/steps"
)

// The historical recipe contract projects the original submitted revision.
// Editor and recipe requests share every scheduling and recovery decision.
type handler struct{ engine *steps.Engine }

func Module(engine *steps.Engine) module.Module {
	c := handler{engine}
	return module.Module{Name: "recipes", Mount: func(r *mux.Router) {
		r.HandleFunc("/api/v1/recipes", c.create).Methods(http.MethodPost)
		r.HandleFunc("/api/v1/recipes/{id}", c.read).Methods(http.MethodGet)
		r.HandleFunc("/api/v1/recipes/{id}/stages/{stage}/retry", c.retry).Methods(http.MethodPost)
	}, Endpoints: Endpoints}
}
