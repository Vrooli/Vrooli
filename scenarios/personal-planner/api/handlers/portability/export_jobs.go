package portability

import (
	"errors"
	"net/http"
	"time"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/apihttp"

	"personal-planner/internal/httpx"
	"personal-planner/internal/module"
	d "personal-planner/internal/portability"
	"personal-planner/internal/workspaceaccess"
)

const (
	ExportJobsPath     = "/api/v1/portability/exports/native"
	ExportJobPath      = ExportJobsPath + "/{id}"
	ExportDownloadPath = ExportJobPath + "/download"
	ExportKeyHeader    = "X-Planner-Export-Key"
)

var exportJobEndpoints = []module.EndpointDescriptor{
	{ID: "portability_export_start", Method: http.MethodPost, Path: ExportJobsPath, Summary: "Prepare one private workspace backup in the background", Category: "portability", RESTException: nativeRESTException(module.BodylessPayload(), module.ManualJSONPayload())},
	{ID: "portability_export_latest", Method: http.MethodGet, Path: ExportJobsPath, Summary: "Read the latest private workspace backup job", Category: "portability", RESTException: nativeRESTException(module.BodylessPayload(), module.ManualJSONPayload())},
	{ID: "portability_export_status", Method: http.MethodGet, Path: ExportJobPath, Summary: "Read progress for an owned backup job", Category: "portability", RESTException: nativeRESTException(module.BodylessPayload(), module.ManualJSONPayload())},
	{ID: "portability_export_cancel", Method: http.MethodDelete, Path: ExportJobPath, Summary: "Cancel preparation or discard an owned backup artifact", Category: "portability", RESTException: nativeRESTException(module.BodylessPayload(), module.ManualJSONPayload())},
	{ID: "portability_export_download", Method: http.MethodGet, Path: ExportDownloadPath, Summary: "Stream a completed private workspace backup", Category: "portability", RESTException: nativeRESTException(module.BodylessPayload(), module.ManualJSONPayload())},
}

func mountExportJobs(router *mux.Router, jobs *d.TransferJobs) {
	if jobs == nil {
		unavailable := withTransferOwner(func(w http.ResponseWriter, _ *http.Request, _, _ string) {
			httpx.WriteError(w, http.StatusServiceUnavailable, "export_unavailable", "background backup preparation is unavailable")
		})
		for _, endpoint := range exportJobEndpoints {
			router.HandleFunc(endpoint.Path, unavailable).Methods(endpoint.Method)
		}
		return
	}
	router.HandleFunc(ExportJobsPath, withTransferOwner(func(w http.ResponseWriter, r *http.Request, key, owner string) {
		keys := r.Header.Values(ExportKeyHeader)
		if len(keys) != 1 {
			writeExportError(w, d.ErrExportKey)
			return
		}
		result, err := jobs.Start(r.Context(), key, owner, keys[0])
		if err != nil {
			writeExportError(w, err)
			return
		}
		apihttp.WriteJSONResponse(w, http.StatusAccepted, result)
	})).Methods(http.MethodPost)
	router.HandleFunc(ExportJobsPath, withTransferOwner(func(w http.ResponseWriter, r *http.Request, key, _ string) {
		result, err := jobs.Latest(r.Context(), key)
		if err != nil && !errors.Is(err, d.ErrExportMissing) {
			writeExportError(w, err)
			return
		}
		var response *d.ExportJob
		if err == nil {
			response = &result
		}
		apihttp.WriteJSONResponse(w, http.StatusOK, struct {
			Job *d.ExportJob `json:"job"`
		}{response})
	})).Methods(http.MethodGet)
	router.HandleFunc(ExportJobPath, withTransferOwner(func(w http.ResponseWriter, r *http.Request, key, _ string) {
		result, err := jobs.Get(r.Context(), key, mux.Vars(r)["id"])
		writeExportStatus(w, result, err)
	})).Methods(http.MethodGet)
	router.HandleFunc(ExportJobPath, withTransferOwner(func(w http.ResponseWriter, r *http.Request, key, _ string) {
		result, err := jobs.Cancel(r.Context(), key, mux.Vars(r)["id"])
		writeExportStatus(w, result, err)
	})).Methods(http.MethodDelete)
	router.HandleFunc(ExportDownloadPath, withTransferOwner(func(w http.ResponseWriter, r *http.Request, key, _ string) {
		file, _, err := jobs.Download(r.Context(), key, mux.Vars(r)["id"])
		if err != nil {
			writeExportError(w, err)
			return
		}
		defer file.Close()
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Content-Disposition", `attachment; filename="personal-planner-workspace.json"`)
		http.ServeContent(w, r, "personal-planner-workspace.json", time.Time{}, file)
	})).Methods(http.MethodGet)
}

func withTransferOwner(fn func(http.ResponseWriter, *http.Request, string, string)) http.HandlerFunc {
	return withOwner(func(w http.ResponseWriter, r *http.Request, owner string) {
		key, err := workspaceaccess.RequestKey(r.Context(), r.Header)
		if err != nil {
			httpx.WriteError(w, http.StatusUnauthorized, httpx.CodeUnauthenticated, "open your private workspace first")
			return
		}
		fn(w, r, key, owner)
	})
}

func writeExportStatus(w http.ResponseWriter, job d.ExportJob, err error) {
	if err != nil {
		writeExportError(w, err)
		return
	}
	apihttp.WriteJSONResponse(w, http.StatusOK, job)
}

func writeExportError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, d.ErrExportMissing):
		httpx.WriteError(w, http.StatusNotFound, httpx.CodeNotFound, err.Error())
	case errors.Is(err, d.ErrExportNotReady):
		httpx.WriteError(w, http.StatusConflict, "export_not_ready", err.Error())
	case errors.Is(err, d.ErrExportBusy):
		httpx.WriteError(w, http.StatusTooManyRequests, "export_busy", err.Error())
	case errors.Is(err, d.ErrExportKey):
		httpx.WriteError(w, http.StatusBadRequest, httpx.CodeInvalidRequest, err.Error())
	default:
		writeError(w, err)
	}
}
