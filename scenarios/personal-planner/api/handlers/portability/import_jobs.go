package portability

import (
	"errors"
	"mime"
	"net/http"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/apihttp"

	"personal-planner/internal/httpx"
	"personal-planner/internal/module"
	d "personal-planner/internal/portability"
)

const (
	ImportJobsPath  = "/api/v1/portability/imports/native"
	ImportJobPath   = ImportJobsPath + "/{id}"
	ImportApplyPath = ImportJobPath + "/apply"
	ImportKeyHeader = "X-Planner-Import-Key"
)

var importJobEndpoints = []module.EndpointDescriptor{
	{ID: "portability_import_start", Method: http.MethodPost, Path: ImportJobsPath, Summary: "Upload a native backup for private background validation", Category: "portability", RESTException: nativeRESTException(module.ManualJSONPayload(), module.ManualJSONPayload())},
	{ID: "portability_import_latest", Method: http.MethodGet, Path: ImportJobsPath, Summary: "Read the latest private workspace restore job", Category: "portability", RESTException: nativeRESTException(module.BodylessPayload(), module.ManualJSONPayload())},
	{ID: "portability_import_status", Method: http.MethodGet, Path: ImportJobPath, Summary: "Read progress and preview for an owned restore job", Category: "portability", RESTException: nativeRESTException(module.BodylessPayload(), module.ManualJSONPayload())},
	{ID: "portability_import_cancel", Method: http.MethodDelete, Path: ImportJobPath, Summary: "Cancel an owned workspace restore job", Category: "portability", RESTException: nativeRESTException(module.BodylessPayload(), module.ManualJSONPayload())},
	{ID: "portability_import_apply", Method: http.MethodPost, Path: ImportApplyPath, Summary: "Confirm and queue the reviewed workspace restore", Category: "portability", RESTException: nativeRESTException(module.BodylessPayload(), module.ManualJSONPayload())},
}

func mountImportJobs(router *mux.Router, jobs *d.TransferJobs) {
	if jobs == nil {
		unavailable := withTransferOwner(func(w http.ResponseWriter, _ *http.Request, _, _ string) {
			httpx.WriteError(w, http.StatusServiceUnavailable, "import_unavailable", "background backup restore is unavailable")
		})
		for _, endpoint := range importJobEndpoints {
			router.HandleFunc(endpoint.Path, unavailable).Methods(endpoint.Method)
		}
		return
	}
	router.HandleFunc(ImportJobsPath, withTransferOwner(func(w http.ResponseWriter, r *http.Request, key, owner string) {
		content, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil || content != "application/json" {
			writeError(w, d.InvalidSnapshot{Problem: "upload a native Planner JSON backup"})
			return
		}
		keys := r.Header.Values(ImportKeyHeader)
		if len(keys) != 1 {
			writeImportStatus(w, http.StatusAccepted, d.RestoreJob{}, d.ErrImportKey)
			return
		}
		if r.ContentLength > d.MaxBytes {
			writeError(w, d.ErrTooLarge)
			return
		}
		job, err := jobs.StartImport(r.Context(), key, owner, keys[0], r.Body)
		writeImportStatus(w, http.StatusAccepted, job, err)
	})).Methods(http.MethodPost)
	router.HandleFunc(ImportJobsPath, withTransferOwner(func(w http.ResponseWriter, r *http.Request, key, _ string) {
		result, err := jobs.LatestImport(r.Context(), key)
		if err != nil && !errors.Is(err, d.ErrImportMissing) {
			writeImportStatus(w, http.StatusOK, result, err)
			return
		}
		var latest *d.RestoreJob
		if err == nil {
			latest = &result
		}
		apihttp.WriteJSONResponse(w, http.StatusOK, struct {
			Job *d.RestoreJob `json:"job"`
		}{latest})
	})).Methods(http.MethodGet)
	router.HandleFunc(ImportJobPath, withTransferOwner(func(w http.ResponseWriter, r *http.Request, key, _ string) {
		job, err := jobs.GetImport(r.Context(), key, mux.Vars(r)["id"])
		writeImportStatus(w, http.StatusOK, job, err)
	})).Methods(http.MethodGet)
	router.HandleFunc(ImportJobPath, withTransferOwner(func(w http.ResponseWriter, r *http.Request, key, _ string) {
		job, err := jobs.CancelImport(r.Context(), key, mux.Vars(r)["id"])
		writeImportStatus(w, http.StatusOK, job, err)
	})).Methods(http.MethodDelete)
	router.HandleFunc(ImportApplyPath, withTransferOwner(func(w http.ResponseWriter, r *http.Request, key, _ string) {
		digests := r.Header.Values(DigestHeader)
		if len(digests) != 1 || len(digests[0]) != 64 {
			writeImportStatus(w, http.StatusAccepted, d.RestoreJob{}, d.ErrPreview)
			return
		}
		job, err := jobs.ApplyImport(r.Context(), key, mux.Vars(r)["id"], digests[0])
		writeImportStatus(w, http.StatusAccepted, job, err)
	})).Methods(http.MethodPost)
}

func writeImportStatus(w http.ResponseWriter, status int, job d.RestoreJob, err error) {
	switch {
	case err == nil:
		apihttp.WriteJSONResponse(w, status, job)
	case errors.Is(err, d.ErrImportMissing):
		httpx.WriteError(w, http.StatusNotFound, httpx.CodeNotFound, err.Error())
	case errors.Is(err, d.ErrImportState):
		httpx.WriteError(w, http.StatusConflict, "restore_conflict", err.Error())
	case errors.Is(err, d.ErrImportBusy):
		httpx.WriteError(w, http.StatusTooManyRequests, "import_busy", err.Error())
	case errors.Is(err, d.ErrImportKey):
		httpx.WriteError(w, http.StatusBadRequest, httpx.CodeInvalidRequest, err.Error())
	default:
		writeError(w, err)
	}
}
