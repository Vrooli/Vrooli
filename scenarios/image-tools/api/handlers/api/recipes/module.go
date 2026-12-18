package recipes

import (
	"net/http"

	"github.com/gorilla/mux"
	aihandler "image-tools/handlers/ai"
	"image-tools/internal/module"
	internalrecipes "image-tools/internal/recipes"
)

func Module(db RecipeDatabase, jobs JobManager, submitAI SubmitStoredAI, submitPrint SubmitPrintPrep) module.Module {
	return ModuleWithCoordinator(NewCoordinator(db, jobs, submitAI, submitPrint))
}

func NewCoordinator(db RecipeDatabase, jobs JobManager, submitAI SubmitStoredAI, submitPrint SubmitPrintPrep) *Coordinator {
	return &Coordinator{Coordinator: internalrecipes.NewCoordinator(db, jobs, submitAI, submitPrint, aihandler.ExpandPresetRequest)}
}

// ModuleWithCoordinator separates route registration from lifecycle recovery.
// The owner calls Coordinator.Reconcile after the native job manager recovers.
func ModuleWithCoordinator(c *Coordinator) module.Module {
	return module.Module{Name: "recipes", Mount: func(r *mux.Router) {
		r.HandleFunc("/api/v1/recipes", c.create).Methods(http.MethodPost)
		r.HandleFunc("/api/v1/recipes/{id}", c.read).Methods(http.MethodGet)
		r.HandleFunc("/api/v1/recipes/{id}/stages/{stage}/retry", c.retry).Methods(http.MethodPost)
	}, Endpoints: Endpoints}
}
