package ops

import (
	"image-tools/internal/fetch"
	"log"
	"net/http"

	sharedcapacity "github.com/vrooli/vrooli/packages/capacity"
	"image-tools/internal/httpx"
	internaljobs "image-tools/internal/jobs"
	"image-tools/internal/module"
	"image-tools/internal/storage"
	videoEngine "image-tools/internal/video"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/connectx"

	opsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/ops/ops_v1connect"
)

// Module returns the ops domain's contribution: the OpsService discovery
// handler (Connect-RPC) plus the two REST edges — the multipart execution edge
// (POST /api/v1/ops/{operation}) and the result-blob serve (GET
// /api/v1/blobs/{key}). Single-view operations run synchronously and record a
// terminal job. Parallax sequences submit to the existing durable CPU lane.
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
			video := videoJobs{store: store, disk: disk, logger: logger}
			if len(modeled) != 0 && modeled[0] != nil {
				video.modeled, video.gate = modeled[0], modeled[0].Gate
			}
			r.HandleFunc(videoGeneratePath, video.submitGeneration(jobs)).Methods(http.MethodPost)
			r.HandleFunc(appearanceClipPath, video.submit(jobs, videoEngine.AppearanceOperation)).Methods(http.MethodPost)
			r.HandleFunc(faceClipPath, video.submit(jobs, faceClipOperation)).Methods(http.MethodPost)
			r.HandleFunc(videoAssemblePath, video.submit(jobs, videoEngine.AssembleOperation)).Methods(http.MethodPost)
			r.HandleFunc(videoAnimatePath, video.submit(jobs, videoEngine.AnimateOperation)).Methods(http.MethodPost)
			r.HandleFunc(videoContinuePath, video.submit(jobs, videoEngine.ContinueOperation)).Methods(http.MethodPost)
			r.HandleFunc(videoExportAnimationPath, video.submit(jobs, videoEngine.AnimationOperation)).Methods(http.MethodPost)
			r.HandleFunc(videoSegmentPath, video.submit(jobs, videoEngine.SegmentOperation)).Methods(http.MethodPost)
			r.HandleFunc(videoDeblurPath, video.submit(jobs, videoEngine.DeblurOperation)).Methods(http.MethodPost)
			r.HandleFunc(videoStillsPath, video.submit(jobs, videoEngine.StillsOperation)).Methods(http.MethodPost)
			r.HandleFunc(videoOCRPath, video.submit(jobs, videoEngine.OCROperation)).Methods(http.MethodPost)
			r.HandleFunc(videoAnalyzePath, video.submit(jobs, videoEngine.AnalyzeOperation)).Methods(http.MethodPost)
			r.HandleFunc(videoJoinPath, video.submit(jobs, videoEngine.JoinOperation)).Methods(http.MethodPost)
			r.HandleFunc(videoEditPath, video.submit(jobs, videoEngine.EditOperation)).Methods(http.MethodPost)
			r.HandleFunc("/api/v1/blobs/{key:.*}", rest.blobHandler).Methods(http.MethodGet)
			r.Handle("/api/v1/import/link", importLinkHandler(store, fetch.RemoteImage{}, storage.DefaultGuard(), disk, store.ImportReservationRoot)).Methods(http.MethodPost)
		},
		Endpoints: Endpoints,
	}
}

// Schema returns "" — the ops domain owns no tables; recorded jobs live in the
// jobs domain's schema.
func Schema() string { return "" }
