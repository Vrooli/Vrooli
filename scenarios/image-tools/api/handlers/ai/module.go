package ai

import (
	"log"
	"net/http"

	internalai "image-tools/internal/ai"
	internaljobs "image-tools/internal/jobs"
	"image-tools/internal/models"
	"image-tools/internal/module"
	"image-tools/internal/safety"
	"image-tools/internal/storage"
	"image-tools/internal/verdicts"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/connectx"

	aiconnect "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/ai/ai_v1connect"
)

// Module returns the ai domain's contribution: the AIService discovery handler
// and stored-input admission handler (Connect-RPC), plus multipart uploads.
// Execution is asynchronous on the durable job Manager's serialized local
// queue. Both submission transports enforce the same Responsible-Use deployment
// gate.
func Module(engine *internalai.Engine, previewer *models.Previewer, verdictSvc *verdicts.Service, store *storage.Store, jobs *internaljobs.Manager, gate *safety.Gate, logger *log.Logger) module.Module {
	return ModuleWithDeps(previewer, verdictSvc, NewRESTDeps(engine, store, jobs, gate, logger))
}

// NewRESTDeps constructs the shared AI submission owner for native HTTP and
// other in-process capabilities that must preserve the same admission checks.
func NewRESTDeps(engine *internalai.Engine, store *storage.Store, jobs *internaljobs.Manager, gate *safety.Gate, logger *log.Logger) *Deps {
	if logger == nil {
		logger = log.Default()
	}
	return &Deps{
		Engine: engine,
		Store:  store,
		Jobs:   jobs,
		Guard:  storage.DefaultGuard(),
		Gate:   gate,
		Logger: logger,
	}
}

// ModuleWithDeps lets workflow owners reuse the exact AI admission instance
// they call for child stages.
func ModuleWithDeps(previewer *models.Previewer, verdictSvc *verdicts.Service, rest *Deps) module.Module {
	if rest == nil {
		panic("ai: ModuleWithDeps requires dependencies")
	}
	connectPath, connectHandler := aiconnect.NewAIServiceHandler(NewConnectHandler(previewer, verdictSvc, rest))
	return module.Module{
		Name: "ai",
		Mount: func(r *mux.Router) {
			connectx.RegisterServices(r, connectx.ServiceMount{Path: connectPath, Handler: connectHandler})
			r.HandleFunc(spendingEndpoint().Path, rest.spending).Methods(http.MethodGet)
			r.HandleFunc("/api/v1/ai/{operation}", rest.submitHandler).Methods(http.MethodPost)
			r.HandleFunc("/api/v1/ai/operations/{operation_id}", rest.operationHandler).Methods(http.MethodGet)
		},
		Endpoints: Endpoints,
	}
}

// Schema returns "" — the ai domain owns no tables; submitted jobs live in the
// jobs domain's schema.
func Schema() string { return "" }
