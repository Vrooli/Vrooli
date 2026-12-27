package library

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sync"

	"image-tools/internal/steps"
	imageStorage "image-tools/internal/storage"
)

const maxFolderLabel = 200

// HTTPHandler exposes the first-party photo library API. The browser supplies
// selected file bytes and normalized relative paths; it never supplies a host
// filesystem path or an owner identifier.
type HTTPHandler struct {
	routes            *http.ServeMux
	repository        *SQLRepository
	blobs             *imageStorage.Store
	guard             imageStorage.Guard
	jobVerifier       CategoryJobVerifier
	jobSubmitter      StoredAIJobSubmitter
	jobCanceler       JobCanceler
	thumbnailStatus   ThumbnailRetentionStatusProvider
	objectJobVerifier ObjectDetectionJobVerifier
	faceDetector      FaceDetector
	lookup            func(context.Context, string) (map[string]string, error)
	check             func(context.Context, []byte) (map[string]string, error)
	files             sync.Mutex
	Local             LocalAnalysis
}

func NewHTTPHandler(repository *SQLRepository, blobs *imageStorage.Store, jobVerifier CategoryJobVerifier, objectJobVerifier ObjectDetectionJobVerifier, faceDetector FaceDetector, jobSubmitter StoredAIJobSubmitter, jobCanceler JobCanceler) *HTTPHandler {
	handler := &HTTPHandler{repository: repository, blobs: blobs, guard: imageStorage.DefaultGuard(), jobVerifier: jobVerifier, jobSubmitter: jobSubmitter, jobCanceler: jobCanceler, objectJobVerifier: objectJobVerifier, faceDetector: faceDetector}
	handler.routes = handler.router()
	return handler
}

func (h *HTTPHandler) SetJobSubmitter(submitter StoredAIJobSubmitter) { h.jobSubmitter = submitter }

func (h *HTTPHandler) SetThumbnailRetentionStatusProvider(provider ThumbnailRetentionStatusProvider) {
	h.thumbnailStatus = provider
}

func (h *HTTPHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	if guest(r.Context()) && !guestRoute(r) {
		http.NotFound(w, r)
		return
	}
	// ServeMux normally maps HEAD to GET. These operations require the
	// exact method, including handlers that multiplex backup and restore.
	if r.Method == http.MethodHead {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	h.routes.ServeHTTP(w, r)
}

func (h *HTTPHandler) router() *http.ServeMux {
	const root = "/api/v1/library/libraries"
	const library = root + "/{library}"
	mux := http.NewServeMux()
	scope := func(method, path string, handle func(http.ResponseWriter, *http.Request, string)) {
		mux.HandleFunc(method+" "+library+path, func(w http.ResponseWriter, r *http.Request) {
			handle(w, r, r.PathValue("library"))
		})
	}
	item := func(method, path string, handle func(http.ResponseWriter, *http.Request, string, string)) {
		mux.HandleFunc(method+" "+library+path, func(w http.ResponseWriter, r *http.Request) {
			handle(w, r, r.PathValue("library"), r.PathValue("id"))
		})
	}
	member := func(method, path string, handle func(http.ResponseWriter, *http.Request, string, string, string)) {
		mux.HandleFunc(method+" "+library+path, func(w http.ResponseWriter, r *http.Request) {
			handle(w, r, r.PathValue("library"), r.PathValue("id"), r.PathValue("member"))
		})
	}

	mux.HandleFunc(root, h.libraries)
	scope("PUT", "", h.updateLibrary)
	scope("GET", "/configuration/export", h.exportConfiguration)
	scope("POST", "/configuration/import", h.importConfiguration)
	scope("GET", "/audit-events", h.listAuditEvents)
	scope("GET", "/category-review-aggregates", h.categoryReviewAggregates)
	scope("GET", "/thumbnail-cache", h.thumbnailRetentionStatus)
	mux.HandleFunc("GET "+library+"/summary", h.gallery("summary"))
	mux.HandleFunc("GET "+library+"/analysis", h.gallery("analysis"))
	mux.HandleFunc("POST "+library+"/analysis", h.gallery("analysis"))
	mux.HandleFunc("GET "+library+"/tidy", h.gallery("tidy"))
	mux.HandleFunc("DELETE "+library+"/trash", h.gallery("empty"))
	mux.HandleFunc("GET "+library+"/backup", h.gallery("backup"))
	mux.HandleFunc("POST "+library+"/restore", h.gallery("backup"))

	scope("GET", "/folders", h.listFolders)
	scope("POST", "/folders", h.createFolder)
	item("PUT", "/folders/{id}", h.updateSourceFolder)
	item("DELETE", "/folders/{id}", h.removeSourceFolder)
	item("POST", "/folders/{id}/restore", h.restoreSourceFolder)
	item("POST", "/folders/{id}/resume-check", h.resumeCheck)
	item("GET", "/folders/{id}/locations", h.listSourceFolderLocations)
	item("GET", "/folders/{id}/reconciliations", h.listFolderReconciliations)
	item("POST", "/folders/{id}/reconciliations", h.startFolderReconciliation)
	item("POST", "/folders/{id}/reconciliations/unavailable", h.recordFolderReconciliationUnavailable)
	member("GET", "/folders/{id}/reconciliations/{member}/items", h.listFolderReconciliationItems)
	member("POST", "/folders/{id}/reconciliations/{member}/items", h.appendFolderReconciliationItems)
	member("POST", "/folders/{id}/reconciliations/{member}/complete", h.completeFolderReconciliation)
	item("POST", "/folders/{id}/relink", h.relinkSourceFolderLocation)
	item("POST", "/folders/{id}/runs", h.createImportRun)
	h.registerSources(mux, library)

	scope("GET", "/runs", h.listImportRuns)
	item("GET", "/runs/{id}", h.getImportRun)
	item("PATCH", "/runs/{id}", h.finishImportRun)
	item("POST", "/runs/{id}/start", h.startImportRun)
	item("POST", "/runs/{id}/resume-check", h.verifyImportRunManifest)
	item("POST", "/runs/{id}/resume", h.resumeImportRun)
	item("PATCH", "/runs/{id}/lease", h.heartbeatImportRun)
	item("POST", "/runs/{id}/category-lease", h.claimImportCategoryRun)
	item("PATCH", "/runs/{id}/category-tasks", h.updateImportCategoryTasks)
	item("GET", "/runs/{id}/items", h.listImportRunItems)
	item("POST", "/runs/{id}/items", h.appendImportRunCandidates)
	item("PATCH", "/runs/{id}/items", h.updateImportRunItem)
	scope("GET", "/repair-queue", h.listImportRepairQueue)
	scope("POST", "/import", h.importFile)

	scope("GET", "/saved-searches", h.listSavedSearches)
	scope("POST", "/saved-searches", h.createSavedSearch)
	item("DELETE", "/saved-searches/{id}", h.deleteSavedSearch)
	scope("GET", "/albums", h.listAlbums)
	scope("POST", "/albums", h.createAlbum)
	item("DELETE", "/albums/{id}", h.deleteAlbum)
	item("GET", "/albums/{id}/assets", h.listAlbumAssets)
	item("POST", "/albums/{id}/assets", h.addAlbumAssets)
	item("DELETE", "/albums/{id}/assets", h.removeAlbumAssets)

	scope("GET", "/subjects", h.subjects)
	scope("POST", "/subjects", h.createSubject)
	item("DELETE", "/subjects/{id}", h.deleteSubject)
	mux.HandleFunc("PUT "+library+"/subjects/{id}", h.gallery("rename"))
	mux.HandleFunc("PUT "+library+"/subjects/{id}/cover", h.gallery("portrait"))
	item("POST", "/subjects/{id}/merge", h.mergeSubject)
	item("POST", "/subjects/{id}/split", h.splitSubject)
	item("GET", "/subjects/{id}/assets", h.subjectAssets)
	item("POST", "/subjects/{id}/assets/batch", h.batchAssignSubject)
	item("POST", "/subjects/{id}/assets/batch-remove", h.batchRemoveSubject)
	item("GET", "/assets/{id}/subjects", h.assetSubjects)
	member("PUT", "/assets/{id}/subjects/{member}", h.assignSubject)
	member("DELETE", "/assets/{id}/subjects/{member}", h.removeSubjectAssignment)

	for _, regions := range []regionStore{faceRegions, petRegions} {
		policy := "/" + regions.kind + "-policy"
		scope("GET", policy, h.detectorPolicy(regions))
		scope("PUT", policy, h.detectorPolicy(regions))
		path := "/assets/{id}/" + regions.kind + "s"
		item("GET", path, h.detectionList(regions))
		member("PUT", path+"/{member}/subject", h.detectionSubject(regions))
		member("DELETE", path+"/{member}/subject", h.detectionSubject(regions))
	}
	item("POST", "/assets/{id}/faces", h.detectFaces)
	item("POST", "/assets/{id}/pets", h.detectPetInstances)
	item("POST", "/assets/{id}/pets/jobs", h.submitPetDetectionJob)

	scope("GET", "/assets", h.assets)
	scope("POST", "/assets/export", h.exportAssets)
	item("GET", "/assets/{id}", h.assetContent)
	item("GET", "/assets/{id}/thumbnail", h.assetThumbnail)
	item("GET", "/assets/{id}/locations", h.listAssetLocations)
	item("GET", "/assets/{id}/source-state-evidence", h.importedAssetStateEvidence)
	item("GET", "/assets/{id}/review", h.assetReview)
	item("PUT", "/assets/{id}/review", h.saveAssetReview)
	scope("POST", "/assets/review/batch", h.batchSaveAssetReview)
	scope("PATCH", "/assets/review/batch", h.patchReviews)
	mux.HandleFunc("GET "+library+"/assets/{id}/details", h.gallery("details"))
	mux.HandleFunc("PUT "+library+"/assets/{id}/private", h.gallery("private"))
	for _, action := range []string{"trash", "restore"} {
		item("POST", "/assets/{id}/"+action, func(w http.ResponseWriter, r *http.Request, library, id string) {
			h.setAssetTrash(w, r, library, id, action == "trash")
		})
		scope("POST", "/assets/"+action+"/batch", func(w http.ResponseWriter, r *http.Request, library string) {
			h.setAssetsTrash(w, r, library, action == "trash")
		})
	}

	scope("GET", "/tags", h.listUserTagCatalog)
	scope("POST", "/tags/batch", h.batchAssignTag)
	scope("POST", "/tags/batch-remove", h.batchRemoveTag)
	scope("POST", "/tags/batch-restore", h.batchRestoreTag)
	scope("POST", "/tags/remove-all", h.removeTagAcrossLibrary)
	scope("POST", "/tags/restore-all", h.restoreTagAcrossLibrary)
	scope("POST", "/tags/rename", h.renameTag)
	item("GET", "/assets/{id}/tags", h.assetTags)
	item("POST", "/assets/{id}/tags", h.assignTag)
	member("DELETE", "/assets/{id}/tags/{member}", h.removeTag)
	member("POST", "/assets/{id}/tags/{member}/restore", h.restoreTag)
	item("GET", "/assets/{id}/categories/suggestions", h.categorySuggestions)
	item("POST", "/assets/{id}/categories/suggestions", h.saveCategorySuggestions)
	item("POST", "/assets/{id}/categories/suggestions/jobs", h.submitCategorySuggestion)
	member("PATCH", "/assets/{id}/categories/suggestions/{member}", h.reviewCategorySuggestion)
	item("GET", "/assets/{id}/categories/override", h.categoryOverride)
	item("PUT", "/assets/{id}/categories/override", h.setCategoryOverride)
	item("DELETE", "/assets/{id}/categories/override", h.clearCategoryOverride)
	scope("PUT", "/assets/categories/override/batch", h.batchSetCategoryOverrides)
	scope("POST", "/assets/categories/override/batch-clear", h.batchClearCategoryOverrides)

	scope("POST", "/data-import-preview", h.photoDataImportPreview)
	h.registerTransfers(mux, library)
	return mux
}

func (h *HTTPHandler) owner(w http.ResponseWriter, r *http.Request, capability string) (string, bool) {
	owner, err := OwnerKey(r.Context(), capability)
	if err == nil {
		return owner, true
	}
	status := http.StatusForbidden
	if errors.Is(err, ErrUnauthenticated) {
		status = http.StatusUnauthorized
	}
	http.Error(w, err.Error(), status)
	return "", false
}

func writeLibraryError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, steps.ErrConflict):
		http.Error(w, "A picture in the trash is still rendering. Wait for it to finish or cancel it first.", http.StatusConflict)
	case errors.Is(err, ErrInvalid), errors.Is(err, ErrInvalidCursor):
		http.Error(w, "invalid photo library request", http.StatusBadRequest)
	case errors.Is(err, ErrAlreadyExists):
		http.Error(w, "photo library label already exists", http.StatusConflict)
	case errors.Is(err, ErrSourcePathExists):
		http.Error(w, "photo source-folder path already exists", http.StatusConflict)
	case errors.Is(err, ErrLeaseConflict):
		http.Error(w, "photo operation is active elsewhere or its lease expired; reacquire it before continuing", http.StatusConflict)
	case errors.Is(err, ErrDataExportSnapshotUnavailable):
		http.Error(w, "photo export snapshot predates catalog relationship capture; create a new snapshot", http.StatusConflict)
	case errors.Is(err, ErrPermissionDenied), errors.Is(err, ErrPolicyDisabled), errors.Is(err, ErrPetPolicyDisabled):
		http.Error(w, err.Error(), http.StatusForbidden)
	case errors.Is(err, ErrNotFound):
		http.NotFound(w, nil)
	default:
		http.Error(w, fmt.Sprintf("photo library request failed: %v", err), http.StatusInternalServerError)
	}
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
