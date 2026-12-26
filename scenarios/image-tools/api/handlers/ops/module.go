package ops

import (
	"image-tools/internal/fetch"
	"log"
	"net/http"

	sharedcapacity "github.com/vrooli/vrooli/packages/capacity"
	"image-tools/internal/capability"
	"image-tools/internal/httpx"
	internaljobs "image-tools/internal/jobs"
	"image-tools/internal/module"
	"image-tools/internal/storage"
	videoEngine "image-tools/internal/video"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/connectx"

	opsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/ops/ops_v1connect"
)

// Module returns the ops domain's discovery handler, synchronous multipart
// execution edge, retained print-preparation submission, and result-blob serve.
func Module(store *storage.Store, jobs *internaljobs.Manager, disk sharedcapacity.DiskJobAdmitter, logger *log.Logger, modeled ...*ModeledClips) module.Module {
	if logger == nil {
		logger = log.Default()
	}
	rest := &Deps{
		Store:  store,
		Jobs:   jobs,
		Guard:  storage.DefaultGuard(),
		Logger: logger,
	}
	connectPath, connectHandler := opsconnect.NewOpsServiceHandler(NewConnectHandler())
	return module.Module{
		Name: "ops",
		Mount: func(r *mux.Router) {
			connectx.RegisterServices(r, connectx.ServiceMount{Path: connectPath, Handler: connectHandler})
			r.Handle("/api/v1/ops/{operation}", httpx.SyncBudgetFunc(rest.runHandler)).Methods(http.MethodPost)
			r.HandleFunc("/api/v1/ops/print_prep/jobs", rest.submitStoredPrintPrep).Methods(http.MethodPost)
			video := videoJobs{store: store, disk: disk, logger: logger}
			if len(modeled) != 0 && modeled[0] != nil {
				video.modeled, video.gate = modeled[0], modeled[0].Gate
			}
			for _, m := range capability.ByEngine(capability.EngineVideo) {
				var submit http.HandlerFunc
				if m.ID == videoEngine.GenerateOperation {
					submit = video.submitGeneration(jobs)
				} else {
					submit = video.submit(jobs, m.ID)
				}
				r.HandleFunc("/api/v1/video/"+m.CLI.Verb, submit).Methods(http.MethodPost)
			}
			r.HandleFunc("/api/v1/blobs/{key:.*}", rest.blobHandler).Methods(http.MethodGet)
			r.Handle("/api/v1/import/link", importLinkHandler(store, fetch.RemoteImage{}, storage.DefaultGuard(), disk, store.ImportReservationRoot)).Methods(http.MethodPost)
		},
		Endpoints: Endpoints,
	}
}

// Schema returns "" — the ops domain owns no tables; recorded jobs live in the
// jobs domain's schema.
func Schema() string { return "" }
