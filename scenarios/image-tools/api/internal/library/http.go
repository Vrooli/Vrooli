package library

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"image-tools/internal/photocategories"
	imageStorage "image-tools/internal/storage"
)

const maxFolderLabel = 200

// HTTPHandler exposes the first-party photo library API. The browser supplies
// selected file bytes and normalized relative paths; it never supplies a host
// filesystem path or an owner identifier.
type HTTPHandler struct {
	repository         Repository
	blobs              *imageStorage.Store
	guard              imageStorage.Guard
	jobVerifier        CategoryJobVerifier
	jobSubmitter       StoredAIJobSubmitter
	jobCanceler        JobCanceler
	thumbnailSubmitter ThumbnailIndexJobSubmitter
	thumbnailStatus    ThumbnailRetentionStatusProvider
	objectJobVerifier  ObjectDetectionJobVerifier
	faceDetector       FaceDetector
}

func NewHTTPHandler(repository Repository, blobs *imageStorage.Store, jobVerifier CategoryJobVerifier, objectJobVerifier ObjectDetectionJobVerifier, faceDetector FaceDetector, jobSubmitter StoredAIJobSubmitter, jobCanceler JobCanceler, thumbnailSubmitter ...ThumbnailIndexJobSubmitter) *HTTPHandler {
	handler := &HTTPHandler{repository: repository, blobs: blobs, guard: imageStorage.DefaultGuard(), jobVerifier: jobVerifier, jobSubmitter: jobSubmitter, jobCanceler: jobCanceler, objectJobVerifier: objectJobVerifier, faceDetector: faceDetector}
	if len(thumbnailSubmitter) > 0 {
		handler.thumbnailSubmitter = thumbnailSubmitter[0]
	}
	return handler
}

func (h *HTTPHandler) SetThumbnailRetentionStatusProvider(provider ThumbnailRetentionStatusProvider) {
	h.thumbnailStatus = provider
}

func (h *HTTPHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/api/v1/library/libraries" {
		h.libraries(w, r)
		return
	}
	parts := strings.Split(strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/v1/library/"), "/"), "/")
	if len(parts) < 2 || parts[0] != "libraries" {
		http.NotFound(w, r)
		return
	}
	libraryID := parts[1]
	if len(parts) == 4 && parts[2] == "configuration" && parts[3] == "export" && r.Method == http.MethodGet {
		h.exportConfiguration(w, r, libraryID)
		return
	}
	if len(parts) == 4 && parts[2] == "configuration" && parts[3] == "import" && r.Method == http.MethodPost {
		h.importConfiguration(w, r, libraryID)
		return
	}
	if len(parts) == 2 && r.Method == http.MethodPut {
		h.updateLibrary(w, r, libraryID)
		return
	}
	if len(parts) == 3 && parts[2] == "audit-events" && r.Method == http.MethodGet {
		h.listAuditEvents(w, r, libraryID)
		return
	}
	if len(parts) == 3 && parts[2] == "category-review-aggregates" {
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", http.MethodGet)
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		h.categoryReviewAggregates(w, r, libraryID)
		return
	}
	if len(parts) == 3 && parts[2] == "orientation-reindex" {
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", http.MethodPost)
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		h.reindexUnknownOrientations(w, r, libraryID)
		return
	}
	if len(parts) == 3 && parts[2] == "metadata-reindex" {
		h.metadataReindexCollection(w, r, libraryID)
		return
	}
	if len(parts) == 3 && parts[2] == "thumbnail-cache" {
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", http.MethodGet)
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		h.thumbnailRetentionStatus(w, r, libraryID)
		return
	}
	if len(parts) >= 3 && parts[2] == "thumbnail-index" {
		h.thumbnailIndexRoute(w, r, libraryID, parts[3:])
		return
	}
	if len(parts) >= 3 && parts[2] == "data-exports" {
		h.photoDataExportRoute(w, r, libraryID, parts[3:])
		return
	}
	if len(parts) >= 3 && parts[2] == "data-import-runs" {
		h.photoDataImportRunRoute(w, r, libraryID, parts[3:])
		return
	}
	if len(parts) == 3 && parts[2] == "data-import-preview" {
		h.photoDataImportPreview(w, r, libraryID)
		return
	}
	if len(parts) >= 4 && parts[2] == "metadata-reindex" {
		action := ""
		if len(parts) == 5 {
			action = parts[4]
		} else if len(parts) != 4 {
			http.NotFound(w, r)
			return
		}
		h.metadataReindexRun(w, r, libraryID, parts[3], action)
		return
	}
	if len(parts) == 6 && parts[2] == "assets" && parts[3] == "categories" && parts[4] == "override" {
		switch {
		case parts[5] == "batch" && r.Method == http.MethodPut:
			h.batchSetCategoryOverrides(w, r, libraryID)
		case parts[5] == "batch-clear" && r.Method == http.MethodPost:
			h.batchClearCategoryOverrides(w, r, libraryID)
		default:
			http.NotFound(w, r)
		}
		return
	}
	if len(parts) == 3 && parts[2] == "folders" {
		switch r.Method {
		case http.MethodGet:
			h.listFolders(w, r, libraryID)
		case http.MethodPost:
			h.createFolder(w, r, libraryID)
		default:
			w.Header().Set("Allow", "GET, POST")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}
		return
	}
	if len(parts) == 3 && parts[2] == "saved-searches" {
		switch r.Method {
		case http.MethodGet:
			h.listSavedSearches(w, r, libraryID)
		case http.MethodPost:
			h.createSavedSearch(w, r, libraryID)
		default:
			w.Header().Set("Allow", "GET, POST")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}
		return
	}
	if len(parts) == 4 && parts[2] == "saved-searches" && r.Method == http.MethodDelete {
		h.deleteSavedSearch(w, r, libraryID, parts[3])
		return
	}
	if len(parts) == 3 && parts[2] == "albums" {
		switch r.Method {
		case http.MethodGet:
			h.listAlbums(w, r, libraryID)
		case http.MethodPost:
			h.createAlbum(w, r, libraryID)
		default:
			w.Header().Set("Allow", "GET, POST")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}
		return
	}
	if len(parts) == 4 && parts[2] == "albums" && r.Method == http.MethodDelete {
		h.deleteAlbum(w, r, libraryID, parts[3])
		return
	}
	if len(parts) == 5 && parts[2] == "albums" && parts[4] == "assets" {
		switch r.Method {
		case http.MethodGet:
			h.listAlbumAssets(w, r, libraryID, parts[3])
		case http.MethodPost:
			h.addAlbumAssets(w, r, libraryID, parts[3])
		case http.MethodDelete:
			h.removeAlbumAssets(w, r, libraryID, parts[3])
		default:
			w.Header().Set("Allow", "GET, POST, DELETE")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}
		return
	}
	if len(parts) == 4 && parts[2] == "folders" && r.Method == http.MethodDelete {
		h.removeSourceFolder(w, r, libraryID, parts[3])
		return
	}
	if len(parts) == 4 && parts[2] == "folders" && r.Method == http.MethodPut {
		h.updateSourceFolder(w, r, libraryID, parts[3])
		return
	}
	if len(parts) == 5 && parts[2] == "folders" && parts[4] == "restore" && r.Method == http.MethodPost {
		h.restoreSourceFolder(w, r, libraryID, parts[3])
		return
	}
	if len(parts) == 5 && parts[2] == "folders" && parts[4] == "locations" && r.Method == http.MethodGet {
		h.listSourceFolderLocations(w, r, libraryID, parts[3])
		return
	}
	if len(parts) == 5 && parts[2] == "folders" && parts[4] == "reconciliations" {
		switch r.Method {
		case http.MethodGet:
			h.listFolderReconciliations(w, r, libraryID, parts[3])
		case http.MethodPost:
			h.startFolderReconciliation(w, r, libraryID, parts[3])
		default:
			w.Header().Set("Allow", "GET, POST")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}
		return
	}
	if len(parts) == 6 && parts[2] == "folders" && parts[4] == "reconciliations" && parts[5] == "unavailable" {
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", http.MethodPost)
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		h.recordFolderReconciliationUnavailable(w, r, libraryID, parts[3])
		return
	}
	if len(parts) == 7 && parts[2] == "folders" && parts[4] == "reconciliations" && parts[6] == "items" {
		switch r.Method {
		case http.MethodGet:
			h.listFolderReconciliationItems(w, r, libraryID, parts[3], parts[5])
		case http.MethodPost:
			h.appendFolderReconciliationItems(w, r, libraryID, parts[3], parts[5])
		default:
			w.Header().Set("Allow", "GET, POST")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}
		return
	}
	if len(parts) == 7 && parts[2] == "folders" && parts[4] == "reconciliations" && parts[6] == "complete" {
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "POST")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		h.completeFolderReconciliation(w, r, libraryID, parts[3], parts[5])
		return
	}
	if len(parts) == 5 && parts[2] == "folders" && parts[4] == "relink" && r.Method == http.MethodPost {
		h.relinkSourceFolderLocation(w, r, libraryID, parts[3])
		return
	}
	if len(parts) == 5 && parts[2] == "folders" && parts[4] == "runs" && r.Method == http.MethodPost {
		h.createImportRun(w, r, libraryID, parts[3])
		return
	}
	if len(parts) == 3 && parts[2] == "runs" && r.Method == http.MethodGet {
		h.listImportRuns(w, r, libraryID)
		return
	}
	if len(parts) == 4 && parts[2] == "runs" && r.Method == http.MethodPatch {
		h.finishImportRun(w, r, libraryID, parts[3])
		return
	}
	if len(parts) == 4 && parts[2] == "runs" && r.Method == http.MethodGet {
		h.getImportRun(w, r, libraryID, parts[3])
		return
	}
	if len(parts) == 5 && parts[2] == "runs" && parts[4] == "start" && r.Method == http.MethodPost {
		h.startImportRun(w, r, libraryID, parts[3])
		return
	}
	if len(parts) == 5 && parts[2] == "runs" && parts[4] == "resume-check" && r.Method == http.MethodPost {
		h.verifyImportRunManifest(w, r, libraryID, parts[3])
		return
	}
	if len(parts) == 5 && parts[2] == "runs" && parts[4] == "resume" && r.Method == http.MethodPost {
		h.resumeImportRun(w, r, libraryID, parts[3])
		return
	}
	if len(parts) == 5 && parts[2] == "runs" && parts[4] == "lease" && r.Method == http.MethodPatch {
		h.heartbeatImportRun(w, r, libraryID, parts[3])
		return
	}
	if len(parts) == 5 && parts[2] == "runs" && parts[4] == "category-lease" && r.Method == http.MethodPost {
		h.claimImportCategoryRun(w, r, libraryID, parts[3])
		return
	}
	if len(parts) == 5 && parts[2] == "runs" && parts[4] == "category-tasks" && r.Method == http.MethodPatch {
		h.updateImportCategoryTasks(w, r, libraryID, parts[3])
		return
	}
	if len(parts) == 5 && parts[2] == "runs" && parts[4] == "items" {
		switch r.Method {
		case http.MethodGet:
			h.listImportRunItems(w, r, libraryID, parts[3])
		case http.MethodPost:
			h.appendImportRunCandidates(w, r, libraryID, parts[3])
		case http.MethodPatch:
			h.updateImportRunItem(w, r, libraryID, parts[3])
		default:
			w.Header().Set("Allow", "GET, POST, PATCH")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}
		return
	}
	if len(parts) == 5 && parts[2] == "folders" && parts[4] == "resume-check" && r.Method == http.MethodPost {
		h.resumeCheck(w, r, libraryID, parts[3])
		return
	}
	if len(parts) == 3 && parts[2] == "face-policy" {
		h.facePolicy(w, r, libraryID)
		return
	}
	if len(parts) == 3 && parts[2] == "pet-policy" {
		h.petDetectionPolicy(w, r, libraryID)
		return
	}
	if len(parts) == 3 && parts[2] == "assets" && r.Method == http.MethodGet {
		h.assets(w, r, libraryID)
		return
	}
	if len(parts) == 3 && parts[2] == "repair-queue" && r.Method == http.MethodGet {
		h.listImportRepairQueue(w, r, libraryID)
		return
	}
	if len(parts) == 3 && parts[2] == "tags" && r.Method == http.MethodGet {
		h.listUserTagCatalog(w, r, libraryID)
		return
	}
	if len(parts) == 4 && parts[2] == "tags" && parts[3] == "batch" && r.Method == http.MethodPost {
		h.batchAssignTag(w, r, libraryID)
		return
	}
	if len(parts) == 4 && parts[2] == "tags" && parts[3] == "batch-remove" && r.Method == http.MethodPost {
		h.batchRemoveTag(w, r, libraryID)
		return
	}
	if len(parts) == 4 && parts[2] == "tags" && parts[3] == "batch-restore" && r.Method == http.MethodPost {
		h.batchRestoreTag(w, r, libraryID)
		return
	}
	if len(parts) == 4 && parts[2] == "tags" && parts[3] == "remove-all" && r.Method == http.MethodPost {
		h.removeTagAcrossLibrary(w, r, libraryID)
		return
	}
	if len(parts) == 4 && parts[2] == "tags" && parts[3] == "restore-all" && r.Method == http.MethodPost {
		h.restoreTagAcrossLibrary(w, r, libraryID)
		return
	}
	if len(parts) == 4 && parts[2] == "tags" && parts[3] == "rename" && r.Method == http.MethodPost {
		h.renameTag(w, r, libraryID)
		return
	}
	if len(parts) == 3 && parts[2] == "subjects" {
		switch r.Method {
		case http.MethodGet:
			h.subjects(w, r, libraryID)
		case http.MethodPost:
			h.createSubject(w, r, libraryID)
		default:
			w.Header().Set("Allow", "GET, POST")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}
		return
	}
	if len(parts) == 4 && parts[2] == "subjects" && r.Method == http.MethodDelete {
		h.deleteSubject(w, r, libraryID, parts[3])
		return
	}
	if len(parts) == 5 && parts[2] == "subjects" && parts[4] == "merge" && r.Method == http.MethodPost {
		h.mergeSubject(w, r, libraryID, parts[3])
		return
	}
	if len(parts) == 5 && parts[2] == "subjects" && parts[4] == "split" && r.Method == http.MethodPost {
		h.splitSubject(w, r, libraryID, parts[3])
		return
	}
	if len(parts) == 5 && parts[2] == "subjects" && parts[4] == "assets" && r.Method == http.MethodGet {
		h.subjectAssets(w, r, libraryID, parts[3])
		return
	}
	if len(parts) == 6 && parts[2] == "subjects" && parts[4] == "assets" && parts[5] == "batch" && r.Method == http.MethodPost {
		h.batchAssignSubject(w, r, libraryID, parts[3])
		return
	}
	if len(parts) == 6 && parts[2] == "subjects" && parts[4] == "assets" && parts[5] == "batch-remove" && r.Method == http.MethodPost {
		h.batchRemoveSubject(w, r, libraryID, parts[3])
		return
	}
	if len(parts) == 4 && parts[2] == "assets" && r.Method == http.MethodGet {
		h.assetContent(w, r, libraryID, parts[3])
		return
	}
	if len(parts) == 4 && parts[2] == "assets" && parts[3] == "export" {
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "POST")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		h.exportAssets(w, r, libraryID)
		return
	}
	if len(parts) == 5 && parts[2] == "assets" && parts[4] == "locations" && r.Method == http.MethodGet {
		h.listAssetLocations(w, r, libraryID, parts[3])
		return
	}
	if len(parts) == 5 && parts[2] == "assets" && parts[4] == "source-state-evidence" && r.Method == http.MethodGet {
		h.importedAssetStateEvidence(w, r, libraryID, parts[3])
		return
	}
	if len(parts) == 5 && parts[2] == "assets" && parts[4] == "review" {
		switch r.Method {
		case http.MethodGet:
			h.assetReview(w, r, libraryID, parts[3])
		case http.MethodPut:
			h.saveAssetReview(w, r, libraryID, parts[3])
		default:
			w.Header().Set("Allow", "GET, PUT")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}
		return
	}
	if len(parts) == 5 && parts[2] == "assets" && (parts[4] == "trash" || parts[4] == "restore") {
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "POST")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		h.setAssetTrash(w, r, libraryID, parts[3], parts[4] == "trash")
		return
	}
	if len(parts) == 5 && parts[2] == "assets" && (parts[3] == "trash" || parts[3] == "restore") && parts[4] == "batch" {
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "POST")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		h.setAssetsTrash(w, r, libraryID, parts[3] == "trash")
		return
	}
	if len(parts) == 5 && parts[2] == "assets" && parts[3] == "review" && parts[4] == "batch" {
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "POST")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		h.batchSaveAssetReview(w, r, libraryID)
		return
	}
	if len(parts) == 5 && parts[2] == "assets" && parts[4] == "thumbnail" && r.Method == http.MethodGet {
		h.assetThumbnail(w, r, libraryID, parts[3])
		return
	}
	if len(parts) == 5 && parts[2] == "assets" && parts[4] == "tags" {
		switch r.Method {
		case http.MethodGet:
			h.assetTags(w, r, libraryID, parts[3])
		case http.MethodPost:
			h.assignTag(w, r, libraryID, parts[3])
		default:
			w.Header().Set("Allow", "GET, POST")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}
		return
	}
	if len(parts) == 5 && parts[2] == "assets" && parts[4] == "subjects" && r.Method == http.MethodGet {
		h.assetSubjects(w, r, libraryID, parts[3])
		return
	}
	if len(parts) == 5 && parts[2] == "assets" && parts[4] == "faces" {
		switch r.Method {
		case http.MethodGet:
			h.faceDetections(w, r, libraryID, parts[3])
		case http.MethodPost:
			h.detectFaces(w, r, libraryID, parts[3])
		default:
			w.Header().Set("Allow", "GET, POST")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}
		return
	}
	if len(parts) == 5 && parts[2] == "assets" && parts[4] == "pets" {
		switch r.Method {
		case http.MethodGet:
			h.petDetections(w, r, libraryID, parts[3])
		case http.MethodPost:
			h.detectPetInstances(w, r, libraryID, parts[3])
		default:
			w.Header().Set("Allow", "GET, POST")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}
		return
	}
	if len(parts) == 6 && parts[2] == "assets" && parts[4] == "pets" && parts[5] == "jobs" && r.Method == http.MethodPost {
		h.submitPetDetectionJob(w, r, libraryID, parts[3])
		return
	}
	if len(parts) == 7 && parts[2] == "assets" && parts[4] == "pets" && parts[6] == "subject" {
		switch r.Method {
		case http.MethodPut:
			h.assignPetSubject(w, r, libraryID, parts[3], parts[5])
		case http.MethodDelete:
			h.removePetSubject(w, r, libraryID, parts[3], parts[5])
		default:
			w.Header().Set("Allow", "PUT, DELETE")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}
		return
	}
	if len(parts) == 7 && parts[2] == "assets" && parts[4] == "faces" && parts[6] == "subject" {
		switch r.Method {
		case http.MethodPut:
			h.assignFaceSubject(w, r, libraryID, parts[3], parts[5])
		case http.MethodDelete:
			h.removeFaceSubject(w, r, libraryID, parts[3], parts[5])
		default:
			w.Header().Set("Allow", "PUT, DELETE")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}
		return
	}
	if len(parts) == 6 && parts[2] == "assets" && parts[4] == "subjects" {
		switch r.Method {
		case http.MethodPut:
			h.assignSubject(w, r, libraryID, parts[3], parts[5])
		case http.MethodDelete:
			h.removeSubjectAssignment(w, r, libraryID, parts[3], parts[5])
		default:
			w.Header().Set("Allow", "PUT, DELETE")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}
		return
	}
	if len(parts) == 6 && parts[2] == "assets" && parts[4] == "tags" && r.Method == http.MethodDelete {
		h.removeTag(w, r, libraryID, parts[3], parts[5])
		return
	}
	if len(parts) == 7 && parts[2] == "assets" && parts[4] == "tags" && parts[6] == "restore" && r.Method == http.MethodPost {
		h.restoreTag(w, r, libraryID, parts[3], parts[5])
		return
	}
	if len(parts) == 6 && parts[2] == "assets" && parts[4] == "categories" && parts[5] == "suggestions" {
		switch r.Method {
		case http.MethodGet:
			h.categorySuggestions(w, r, libraryID, parts[3])
		case http.MethodPost:
			h.saveCategorySuggestions(w, r, libraryID, parts[3])
		default:
			w.Header().Set("Allow", "GET, POST")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}
		return
	}
	if len(parts) == 6 && parts[2] == "assets" && parts[4] == "categories" && parts[5] == "override" {
		switch r.Method {
		case http.MethodGet:
			h.categoryOverride(w, r, libraryID, parts[3])
		case http.MethodPut:
			h.setCategoryOverride(w, r, libraryID, parts[3])
		case http.MethodDelete:
			h.clearCategoryOverride(w, r, libraryID, parts[3])
		default:
			w.Header().Set("Allow", "GET, PUT, DELETE")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}
		return
	}
	if len(parts) == 7 && parts[2] == "assets" && parts[4] == "categories" && parts[5] == "suggestions" && parts[6] == "jobs" {
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "POST")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		h.submitCategorySuggestion(w, r, libraryID, parts[3])
		return
	}
	if len(parts) == 7 && parts[2] == "assets" && parts[4] == "categories" && parts[5] == "suggestions" && r.Method == http.MethodPatch {
		h.reviewCategorySuggestion(w, r, libraryID, parts[3], parts[6])
		return
	}
	if len(parts) == 3 && parts[2] == "import" && r.Method == http.MethodPost {
		h.importFile(w, r, libraryID)
		return
	}
	http.NotFound(w, r)
}

func (h *HTTPHandler) exportConfiguration(w http.ResponseWriter, r *http.Request, libraryID string) {
	owner, ok := h.owner(w, r, ReadCapability)
	if !ok {
		return
	}
	config, err := h.repository.ExportConfiguration(r.Context(), owner, libraryID)
	if errors.Is(err, ErrConfigurationExportLimit) {
		http.Error(w, "configuration export exceeds its item or 8 MiB limit", http.StatusRequestEntityTooLarge)
		return
	}
	if errors.Is(err, ErrConfigurationExportInconsistent) {
		http.Error(w, "saved views reference missing subjects", http.StatusConflict)
		return
	}
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	encoded, err := json.Marshal(config)
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="image-tools-photo-configuration.json"`)
	w.Header().Set("Cache-Control", "private, no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(encoded)
}

func (h *HTTPHandler) importConfiguration(w http.ResponseWriter, r *http.Request, libraryID string) {
	owner, ok := h.owner(w, r, WriteCapability)
	if !ok {
		return
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, (8<<20)+(64<<10)))
	decoder.DisallowUnknownFields()
	var input PortableConfigurationImportRequest
	if err := decoder.Decode(&input); err != nil {
		http.Error(w, "invalid configuration import document", http.StatusBadRequest)
		return
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		http.Error(w, "configuration import must contain one JSON document", http.StatusBadRequest)
		return
	}
	config, err := normalizePortableConfiguration(input.Configuration)
	if err != nil {
		http.Error(w, "unsupported or invalid configuration document", http.StatusBadRequest)
		return
	}
	canonical, err := json.Marshal(config)
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	if len(canonical) > 8<<20 {
		http.Error(w, "configuration import exceeds the 8 MiB limit", http.StatusRequestEntityTooLarge)
		return
	}
	jobIDs, err := h.repository.ImportConfiguration(r.Context(), owner, libraryID, config, input.ApplyDetectionPolicies)
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	cancellationFailures := 0
	for _, jobID := range jobIDs {
		if h.jobCanceler == nil || h.jobCanceler.Cancel(jobID) != nil {
			cancellationFailures++
			continue
		}
		if err := h.repository.ClearPetDetectionJob(r.Context(), owner, libraryID, jobID); err != nil && !errors.Is(err, ErrNotFound) {
			cancellationFailures++
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status": "merged", "folders": len(config.Folders), "tags": len(config.Tags), "albums": len(config.Albums), "subjects": len(config.Subjects), "saved_views": len(config.SavedViews),
		"detection_policies_applied": input.ApplyDetectionPolicies, "pet_job_cancellation_failures": cancellationFailures,
	})
}

func (h *HTTPHandler) libraries(w http.ResponseWriter, r *http.Request) {
	owner, ok := h.owner(w, r, ReadCapability)
	if !ok {
		return
	}
	switch r.Method {
	case http.MethodGet:
		items, err := h.repository.ListLibraries(r.Context(), owner)
		if err != nil {
			writeLibraryError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"libraries": items})
	case http.MethodPost:
		owner, ok = h.owner(w, r, WriteCapability)
		if !ok {
			return
		}
		var input struct {
			Name     string `json:"name"`
			Timezone string `json:"timezone"`
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&input) != nil {
			http.Error(w, "invalid library request", http.StatusBadRequest)
			return
		}
		item, err := h.repository.CreateLibrary(r.Context(), owner, input.Name, input.Timezone)
		if err != nil {
			writeLibraryError(w, err)
			return
		}
		writeJSON(w, http.StatusCreated, item)
	default:
		w.Header().Set("Allow", "GET, POST")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (h *HTTPHandler) updateLibrary(w http.ResponseWriter, r *http.Request, libraryID string) {
	owner, ok := h.owner(w, r, WriteCapability)
	if !ok {
		return
	}
	var input struct {
		Name                  string `json:"name"`
		Timezone              string `json:"timezone"`
		DefaultMetadataPolicy string `json:"default_metadata_policy"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&input) != nil {
		writeLibraryError(w, ErrInvalid)
		return
	}
	item, err := h.repository.UpdateLibrary(r.Context(), owner, libraryID, input.Name, input.Timezone, input.DefaultMetadataPolicy)
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (h *HTTPHandler) createFolder(w http.ResponseWriter, r *http.Request, libraryID string) {
	owner, ok := h.owner(w, r, WriteCapability)
	if !ok {
		return
	}
	var input struct {
		Label    string         `json:"label"`
		Settings FolderSettings `json:"settings"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10)).Decode(&input) != nil || utf8.RuneCountInString(input.Label) > maxFolderLabel {
		http.Error(w, "invalid source folder request", http.StatusBadRequest)
		return
	}
	item, err := h.repository.CreateSourceFolder(r.Context(), owner, libraryID, input.Label, input.Settings)
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, item)
}

func (h *HTTPHandler) updateSourceFolder(w http.ResponseWriter, r *http.Request, libraryID, folderID string) {
	owner, ok := h.owner(w, r, WriteCapability)
	if !ok {
		return
	}
	var input struct {
		Label    string         `json:"label"`
		Settings FolderSettings `json:"settings"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10)).Decode(&input) != nil || utf8.RuneCountInString(input.Label) > maxFolderLabel {
		http.Error(w, "invalid source folder request", http.StatusBadRequest)
		return
	}
	item, err := h.repository.UpdateSourceFolder(r.Context(), owner, libraryID, folderID, input.Label, input.Settings)
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (h *HTTPHandler) listFolders(w http.ResponseWriter, r *http.Request, libraryID string) {
	owner, ok := h.owner(w, r, ReadCapability)
	if !ok {
		return
	}
	var folders []SourceFolder
	var err error
	if r.URL.Query().Get("state") == "removed" {
		folders, err = h.repository.ListRemovedSourceFolders(r.Context(), owner, libraryID)
	} else if r.URL.Query().Get("state") != "" && r.URL.Query().Get("state") != "active" {
		http.Error(w, "invalid source folder state", http.StatusBadRequest)
		return
	} else {
		folders, err = h.repository.ListSourceFolders(r.Context(), owner, libraryID)
	}
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"folders": folders})
}

func (h *HTTPHandler) removeSourceFolder(w http.ResponseWriter, r *http.Request, libraryID, folderID string) {
	owner, ok := h.owner(w, r, WriteCapability)
	if !ok {
		return
	}
	if err := h.repository.RemoveSourceFolder(r.Context(), owner, libraryID, folderID); err != nil {
		writeLibraryError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *HTTPHandler) restoreSourceFolder(w http.ResponseWriter, r *http.Request, libraryID, folderID string) {
	owner, ok := h.owner(w, r, WriteCapability)
	if !ok {
		return
	}
	if err := h.repository.RestoreSourceFolder(r.Context(), owner, libraryID, folderID); err != nil {
		writeLibraryError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *HTTPHandler) listSavedSearches(w http.ResponseWriter, r *http.Request, libraryID string) {
	owner, ok := h.owner(w, r, ReadCapability)
	if !ok {
		return
	}
	items, err := h.repository.ListSavedSearches(r.Context(), owner, libraryID)
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"saved_searches": items})
}

func (h *HTTPHandler) createSavedSearch(w http.ResponseWriter, r *http.Request, libraryID string) {
	owner, ok := h.owner(w, r, WriteCapability)
	if !ok {
		return
	}
	var input struct {
		Label             string                `json:"label"`
		Query             string                `json:"query"`
		Sort              string                `json:"sort"`
		SubjectID         string                `json:"subject_id"`
		ReviewFilters     AssetReviewFilter     `json:"review_filters"`
		StructuralFilters StructuralAssetFilter `json:"structural_filters"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&input) != nil || utf8.RuneCountInString(input.Label) > 64 || utf8.RuneCountInString(input.Query) > maxSearchQueryRunes {
		http.Error(w, "invalid saved search", http.StatusBadRequest)
		return
	}
	item, err := h.repository.CreateSavedSearch(r.Context(), owner, libraryID, input.Label, input.Query, input.Sort, input.SubjectID, input.ReviewFilters, input.StructuralFilters)
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, item)
}

func (h *HTTPHandler) deleteSavedSearch(w http.ResponseWriter, r *http.Request, libraryID, savedSearchID string) {
	owner, ok := h.owner(w, r, WriteCapability)
	if !ok {
		return
	}
	if err := h.repository.DeleteSavedSearch(r.Context(), owner, libraryID, savedSearchID); err != nil {
		writeLibraryError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *HTTPHandler) listAlbums(w http.ResponseWriter, r *http.Request, libraryID string) {
	owner, ok := h.owner(w, r, ReadCapability)
	if !ok {
		return
	}
	items, err := h.repository.ListAlbums(r.Context(), owner, libraryID)
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"albums": items})
}

func (h *HTTPHandler) createAlbum(w http.ResponseWriter, r *http.Request, libraryID string) {
	owner, ok := h.owner(w, r, WriteCapability)
	if !ok {
		return
	}
	var input struct {
		Label string `json:"label"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&input) != nil || utf8.RuneCountInString(input.Label) > 64 {
		http.Error(w, "invalid photo album", http.StatusBadRequest)
		return
	}
	item, err := h.repository.CreateAlbum(r.Context(), owner, libraryID, input.Label)
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, item)
}

func (h *HTTPHandler) deleteAlbum(w http.ResponseWriter, r *http.Request, libraryID, albumID string) {
	owner, ok := h.owner(w, r, WriteCapability)
	if !ok {
		return
	}
	if err := h.repository.DeleteAlbum(r.Context(), owner, libraryID, albumID); err != nil {
		writeLibraryError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *HTTPHandler) listAlbumAssets(w http.ResponseWriter, r *http.Request, libraryID, albumID string) {
	owner, ok := h.owner(w, r, ReadCapability)
	if !ok {
		return
	}
	reviewFilter, ok := parseAssetReviewFilter(w, r)
	if !ok {
		return
	}
	viewState, ok := parseAssetViewState(w, r)
	if !ok {
		return
	}
	structural, ok := parseStructuralAssetFilter(w, r)
	if !ok {
		return
	}
	limit := 50
	if value := r.URL.Query().Get("limit"); value != "" {
		parsed, err := strconv.Atoi(value)
		if err != nil || parsed < 1 {
			http.Error(w, "invalid album page size", http.StatusBadRequest)
			return
		}
		limit = parsed
	}
	assets, nextCursor, err := h.repository.ListAlbumAssetsSorted(r.Context(), owner, libraryID, albumID, r.URL.Query().Get("q"), r.URL.Query().Get("sort"), reviewFilter, structural, viewState, limit, r.URL.Query().Get("cursor"))
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"assets": assets, "next_cursor": nextCursor})
}

func (h *HTTPHandler) updateAlbumAssets(w http.ResponseWriter, r *http.Request, libraryID, albumID string, remove bool) {
	owner, ok := h.owner(w, r, WriteCapability)
	if !ok {
		return
	}
	var input struct {
		AssetIDs []string `json:"asset_ids"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10)).Decode(&input) != nil || len(input.AssetIDs) == 0 || len(input.AssetIDs) > maxBatchAssetCount {
		http.Error(w, "invalid photo album membership request", http.StatusBadRequest)
		return
	}
	var count int
	var err error
	if remove {
		count, err = h.repository.RemoveAlbumAssets(r.Context(), owner, libraryID, albumID, input.AssetIDs)
	} else {
		count, err = h.repository.AddAlbumAssets(r.Context(), owner, libraryID, albumID, input.AssetIDs)
	}
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	key := "added_count"
	if remove {
		key = "removed_count"
	}
	writeJSON(w, http.StatusOK, map[string]int{key: count})
}

func (h *HTTPHandler) addAlbumAssets(w http.ResponseWriter, r *http.Request, libraryID, albumID string) {
	h.updateAlbumAssets(w, r, libraryID, albumID, false)
}

func (h *HTTPHandler) removeAlbumAssets(w http.ResponseWriter, r *http.Request, libraryID, albumID string) {
	h.updateAlbumAssets(w, r, libraryID, albumID, true)
}

func (h *HTTPHandler) resumeCheck(w http.ResponseWriter, r *http.Request, libraryID, folderID string) {
	owner, ok := h.owner(w, r, WriteCapability)
	if !ok {
		return
	}
	var input struct {
		Candidates []ImportCandidate `json:"candidates"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&input) != nil || len(input.Candidates) == 0 || len(input.Candidates) > maxImportCheckpointCandidates {
		http.Error(w, "invalid import checkpoint request", http.StatusBadRequest)
		return
	}
	pending, err := h.repository.FindUnimportedPaths(r.Context(), owner, libraryID, folderID, input.Candidates)
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"pending_paths": pending})
}

func (h *HTTPHandler) listSourceFolderLocations(w http.ResponseWriter, r *http.Request, libraryID, folderID string) {
	owner, ok := h.owner(w, r, ReadCapability)
	if !ok {
		return
	}
	limit := 100
	if value := r.URL.Query().Get("limit"); value != "" {
		parsed, err := strconv.Atoi(value)
		if err != nil || parsed < 1 {
			http.Error(w, "invalid source location page size", http.StatusBadRequest)
			return
		}
		limit = parsed
	}
	locations, nextCursor, err := h.repository.ListSourceFolderLocations(r.Context(), owner, libraryID, folderID, limit, r.URL.Query().Get("cursor"))
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"locations": locations, "next_cursor": nextCursor})
}

func (h *HTTPHandler) startFolderReconciliation(w http.ResponseWriter, r *http.Request, libraryID, folderID string) {
	owner, ok := h.owner(w, r, WriteCapability)
	if !ok {
		return
	}
	var input struct {
		ExpectedItemCount int `json:"expected_item_count"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&input) != nil {
		http.Error(w, "invalid folder reconciliation request", http.StatusBadRequest)
		return
	}
	item, err := h.repository.StartFolderReconciliation(r.Context(), owner, libraryID, folderID, input.ExpectedItemCount)
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, item)
}

func (h *HTTPHandler) recordFolderReconciliationUnavailable(w http.ResponseWriter, r *http.Request, libraryID, folderID string) {
	owner, ok := h.owner(w, r, WriteCapability)
	if !ok {
		return
	}
	var input struct {
		ReasonCode string `json:"reason_code"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&input) != nil {
		http.Error(w, "invalid unavailable reconciliation request", http.StatusBadRequest)
		return
	}
	item, err := h.repository.RecordFolderReconciliationUnavailable(r.Context(), owner, libraryID, folderID, input.ReasonCode)
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, item)
}

func (h *HTTPHandler) appendFolderReconciliationItems(w http.ResponseWriter, r *http.Request, libraryID, folderID, runID string) {
	owner, ok := h.owner(w, r, WriteCapability)
	if !ok {
		return
	}
	var input struct {
		LeaseToken string                         `json:"lease_token"`
		Items      []FolderReconciliationScanItem `json:"items"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<20)).Decode(&input) != nil || len(input.Items) == 0 || len(input.Items) > maxFolderReconciliationBatch {
		http.Error(w, "invalid folder reconciliation items request", http.StatusBadRequest)
		return
	}
	if err := h.repository.AppendFolderReconciliationItems(r.Context(), owner, libraryID, folderID, runID, input.LeaseToken, input.Items); err != nil {
		writeLibraryError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *HTTPHandler) completeFolderReconciliation(w http.ResponseWriter, r *http.Request, libraryID, folderID, runID string) {
	owner, ok := h.owner(w, r, WriteCapability)
	if !ok {
		return
	}
	var input struct {
		LeaseToken string `json:"lease_token"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&input) != nil {
		http.Error(w, "invalid folder reconciliation completion request", http.StatusBadRequest)
		return
	}
	item, err := h.repository.CompleteFolderReconciliation(r.Context(), owner, libraryID, folderID, runID, input.LeaseToken)
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (h *HTTPHandler) listFolderReconciliations(w http.ResponseWriter, r *http.Request, libraryID, folderID string) {
	owner, ok := h.owner(w, r, ReadCapability)
	if !ok {
		return
	}
	limit := 100
	if value := r.URL.Query().Get("limit"); value != "" {
		parsed, err := strconv.Atoi(value)
		if err != nil || parsed < 1 {
			http.Error(w, "invalid folder reconciliation page size", http.StatusBadRequest)
			return
		}
		limit = parsed
	}
	items, nextCursor, err := h.repository.ListFolderReconciliations(r.Context(), owner, libraryID, folderID, limit, r.URL.Query().Get("cursor"))
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"reconciliations": items, "next_cursor": nextCursor})
}

func (h *HTTPHandler) listFolderReconciliationItems(w http.ResponseWriter, r *http.Request, libraryID, folderID, runID string) {
	owner, ok := h.owner(w, r, ReadCapability)
	if !ok {
		return
	}
	limit := 100
	if value := r.URL.Query().Get("limit"); value != "" {
		parsed, err := strconv.Atoi(value)
		if err != nil || parsed < 1 {
			http.Error(w, "invalid folder reconciliation item page size", http.StatusBadRequest)
			return
		}
		limit = parsed
	}
	items, nextCursor, err := h.repository.ListFolderReconciliationItems(r.Context(), owner, libraryID, folderID, runID, limit, r.URL.Query().Get("cursor"))
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "next_cursor": nextCursor})
}

func (h *HTTPHandler) relinkSourceFolderLocation(w http.ResponseWriter, r *http.Request, libraryID, folderID string) {
	owner, ok := h.owner(w, r, WriteCapability)
	if !ok {
		return
	}
	var input RelinkSourceFolderLocationRequest
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&input) != nil {
		http.Error(w, "invalid source path relink request", http.StatusBadRequest)
		return
	}
	if err := h.repository.RelinkSourceFolderLocation(r.Context(), owner, libraryID, folderID, input); err != nil {
		writeLibraryError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *HTTPHandler) createImportRun(w http.ResponseWriter, r *http.Request, libraryID, folderID string) {
	owner, ok := h.owner(w, r, WriteCapability)
	if !ok {
		return
	}
	run, err := h.repository.CreateImportRun(r.Context(), owner, libraryID, folderID)
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, run)
}

func (h *HTTPHandler) listImportRuns(w http.ResponseWriter, r *http.Request, libraryID string) {
	owner, ok := h.owner(w, r, ReadCapability)
	if !ok {
		return
	}
	runs, err := h.repository.ListImportRuns(r.Context(), owner, libraryID)
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"runs": runs})
}

func (h *HTTPHandler) getImportRun(w http.ResponseWriter, r *http.Request, libraryID, runID string) {
	owner, ok := h.owner(w, r, ReadCapability)
	if !ok {
		return
	}
	run, err := h.repository.GetImportRun(r.Context(), owner, libraryID, runID)
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, run)
}

func (h *HTTPHandler) listImportRunItems(w http.ResponseWriter, r *http.Request, libraryID, runID string) {
	owner, ok := h.owner(w, r, ReadCapability)
	if !ok {
		return
	}
	limit, err := strconv.Atoi(r.URL.Query().Get("limit"))
	if err != nil && r.URL.Query().Get("limit") != "" {
		writeLibraryError(w, ErrInvalid)
		return
	}
	items, nextCursor, err := h.repository.ListImportRunItems(r.Context(), owner, libraryID, runID, limit, r.URL.Query().Get("cursor"))
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "next_cursor": nextCursor})
}

func (h *HTTPHandler) listImportRepairQueue(w http.ResponseWriter, r *http.Request, libraryID string) {
	owner, ok := h.owner(w, r, ReadCapability)
	if !ok {
		return
	}
	limit := 50
	if value := r.URL.Query().Get("limit"); value != "" {
		parsed, err := strconv.Atoi(value)
		if err != nil || parsed < 1 {
			writeLibraryError(w, ErrInvalid)
			return
		}
		limit = parsed
	}
	items, nextCursor, err := h.repository.ListImportRepairQueue(r.Context(), owner, libraryID, limit, r.URL.Query().Get("cursor"))
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "next_cursor": nextCursor})
}

func (h *HTTPHandler) listAuditEvents(w http.ResponseWriter, r *http.Request, libraryID string) {
	owner, ok := h.owner(w, r, ReadCapability)
	if !ok {
		return
	}
	limit := 50
	if value := r.URL.Query().Get("limit"); value != "" {
		parsed, err := strconv.Atoi(value)
		if err != nil || parsed < 1 {
			writeLibraryError(w, ErrInvalid)
			return
		}
		limit = parsed
	}
	items, nextCursor, err := h.repository.ListAuditEvents(r.Context(), owner, libraryID, limit, r.URL.Query().Get("cursor"))
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"events": items, "next_cursor": nextCursor})
}

func (h *HTTPHandler) updateImportCategoryTasks(w http.ResponseWriter, r *http.Request, libraryID, runID string) {
	owner, ok := h.owner(w, r, WriteCapability)
	if !ok {
		return
	}
	var input ImportCategoryTasksUpdateRequest
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&input) != nil || len(input.Tasks) == 0 || !validImportRunLease(input.LeaseToken) {
		http.Error(w, "invalid category task update", http.StatusBadRequest)
		return
	}
	if err := h.repository.UpdateImportCategoryTasks(r.Context(), owner, libraryID, runID, input.LeaseToken, input.Tasks); err != nil {
		writeLibraryError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *HTTPHandler) startImportRun(w http.ResponseWriter, r *http.Request, libraryID, runID string) {
	owner, ok := h.owner(w, r, WriteCapability)
	if !ok {
		return
	}
	var input ImportRunLeaseRequest
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&input) != nil || !validImportRunLease(input.LeaseToken) {
		http.Error(w, "invalid import run lease", http.StatusBadRequest)
		return
	}
	lease, err := h.repository.StartImportRun(r.Context(), owner, libraryID, runID, input.LeaseToken)
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, lease)
}

func (h *HTTPHandler) resumeImportRun(w http.ResponseWriter, r *http.Request, libraryID, runID string) {
	owner, ok := h.owner(w, r, WriteCapability)
	if !ok {
		return
	}
	var input struct {
		RelativePath string `json:"relative_path"`
	}
	if r.ContentLength != 0 {
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&input); err != nil && !errors.Is(err, io.EOF) {
			http.Error(w, "invalid import resume request", http.StatusBadRequest)
			return
		}
	}
	var lease ImportRunLease
	var err error
	if input.RelativePath == "" {
		lease, err = h.repository.ResumeImportRun(r.Context(), owner, libraryID, runID)
	} else {
		lease, err = h.repository.ResumeImportRunItem(r.Context(), owner, libraryID, runID, input.RelativePath)
	}
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, lease)
}

func (h *HTTPHandler) claimImportCategoryRun(w http.ResponseWriter, r *http.Request, libraryID, runID string) {
	owner, ok := h.owner(w, r, WriteCapability)
	if !ok {
		return
	}
	lease, err := h.repository.ClaimImportCategoryRun(r.Context(), owner, libraryID, runID)
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, lease)
}

func (h *HTTPHandler) heartbeatImportRun(w http.ResponseWriter, r *http.Request, libraryID, runID string) {
	owner, ok := h.owner(w, r, WriteCapability)
	if !ok {
		return
	}
	var input ImportRunLeaseRequest
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&input) != nil || !validImportRunLease(input.LeaseToken) {
		http.Error(w, "invalid import run lease", http.StatusBadRequest)
		return
	}
	expires, err := h.repository.HeartbeatImportRun(r.Context(), owner, libraryID, runID, input.LeaseToken)
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]time.Time{"lease_expires_at": expires})
}

func (h *HTTPHandler) verifyImportRunManifest(w http.ResponseWriter, r *http.Request, libraryID, runID string) {
	owner, ok := h.owner(w, r, WriteCapability)
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	var input ImportRunResumeRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2<<20)).Decode(&input); err != nil || input.TotalCount < 1 || len(input.Candidates) == 0 {
		http.Error(w, "invalid import resume manifest", http.StatusBadRequest)
		return
	}
	if err := h.repository.VerifyImportRunCandidates(r.Context(), owner, libraryID, runID, input.TotalCount, input.Candidates); err != nil {
		writeLibraryError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *HTTPHandler) appendImportRunCandidates(w http.ResponseWriter, r *http.Request, libraryID, runID string) {
	owner, ok := h.owner(w, r, WriteCapability)
	if !ok {
		return
	}
	var input struct {
		LeaseToken string            `json:"lease_token"`
		Candidates []ImportCandidate `json:"candidates"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&input) != nil || !validImportRunLease(input.LeaseToken) || len(input.Candidates) == 0 || len(input.Candidates) > maxImportCheckpointCandidates {
		http.Error(w, "invalid import run manifest", http.StatusBadRequest)
		return
	}
	if err := h.repository.AppendImportRunCandidates(r.Context(), owner, libraryID, runID, input.LeaseToken, input.Candidates); err != nil {
		writeLibraryError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *HTTPHandler) updateImportRunItem(w http.ResponseWriter, r *http.Request, libraryID, runID string) {
	owner, ok := h.owner(w, r, WriteCapability)
	if !ok {
		return
	}
	var input ImportRunItemsUpdateRequest
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&input) != nil {
		http.Error(w, "invalid import run item update", http.StatusBadRequest)
		return
	}
	if !validImportRunLease(input.LeaseToken) || len(input.Items) == 0 || len(input.Items) > maxImportCheckpointCandidates {
		http.Error(w, "invalid import run item update", http.StatusBadRequest)
		return
	}
	if err := h.repository.UpdateImportRunItems(r.Context(), owner, libraryID, runID, input.LeaseToken, input.Items); err != nil {
		writeLibraryError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *HTTPHandler) finishImportRun(w http.ResponseWriter, r *http.Request, libraryID, runID string) {
	owner, ok := h.owner(w, r, WriteCapability)
	if !ok {
		return
	}
	var input struct {
		LeaseToken string `json:"lease_token"`
		State      string `json:"status"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&input) != nil {
		http.Error(w, "invalid import run status", http.StatusBadRequest)
		return
	}
	if !validImportRunLease(input.LeaseToken) {
		http.Error(w, "invalid import run lease", http.StatusBadRequest)
		return
	}
	if err := h.repository.FinishImportRun(r.Context(), owner, libraryID, runID, input.LeaseToken, input.State); err != nil {
		writeLibraryError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *HTTPHandler) facePolicy(w http.ResponseWriter, r *http.Request, libraryID string) {
	capability := ReadCapability
	if r.Method == http.MethodPut {
		capability = WriteCapability
	} else if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET, PUT")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	owner, ok := h.owner(w, r, capability)
	if !ok {
		return
	}
	if r.Method == http.MethodGet {
		policy, err := h.repository.GetFacePolicy(r.Context(), owner, libraryID)
		if err != nil {
			writeLibraryError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, policy)
		return
	}
	var input struct {
		Enabled bool `json:"face_detection_enabled"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&input) != nil {
		http.Error(w, "invalid face policy request", http.StatusBadRequest)
		return
	}
	policy, err := h.repository.SetFaceDetectionEnabled(r.Context(), owner, libraryID, input.Enabled)
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, policy)
}

func (h *HTTPHandler) faceDetections(w http.ResponseWriter, r *http.Request, libraryID, assetID string) {
	owner, ok := h.owner(w, r, ReadCapability)
	if !ok {
		return
	}
	items, err := h.repository.ListFaceDetections(r.Context(), owner, libraryID, assetID)
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	imported, truncated, err := h.repository.ListImportedRegionEvidence(r.Context(), owner, libraryID, assetID, "face", 100)
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"faces": items, "imported_evidence": imported, "imported_evidence_truncated": truncated})
}

func (h *HTTPHandler) detectFaces(w http.ResponseWriter, r *http.Request, libraryID, assetID string) {
	owner, ok := h.owner(w, r, WriteCapability)
	if !ok {
		return
	}
	policy, err := h.repository.GetFacePolicy(r.Context(), owner, libraryID)
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	if !policy.Enabled {
		http.Error(w, ErrPolicyDisabled.Error(), http.StatusForbidden)
		return
	}
	if h.faceDetector == nil {
		http.Error(w, "local face detection is unavailable", http.StatusServiceUnavailable)
		return
	}
	asset, err := h.repository.GetAsset(r.Context(), owner, libraryID, assetID)
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	reader, _, err := h.blobs.Get(r.Context(), asset.BlobRef)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	source, readErr := io.ReadAll(io.LimitReader(reader, imageStorage.DefaultMaxBytes+1))
	_ = reader.Close()
	if readErr != nil || int64(len(source)) > imageStorage.DefaultMaxBytes {
		http.Error(w, "stored photo could not be read safely", http.StatusUnprocessableEntity)
		return
	}
	output, err := h.faceDetector.DetectFaces(r.Context(), source)
	if err != nil {
		http.Error(w, fmt.Sprintf("local face detection failed: %v", err), http.StatusServiceUnavailable)
		return
	}
	if output.ImageWidth <= 0 || output.ImageHeight <= 0 {
		http.Error(w, "local face detector returned invalid image dimensions", http.StatusInternalServerError)
		return
	}
	detections, err := h.repository.ReplaceFaceDetections(r.Context(), owner, libraryID, assetID, policy.Revision, output.DetectorID, output.DetectorRev, output.Faces)
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"faces": detections})
}

func (h *HTTPHandler) assignFaceSubject(w http.ResponseWriter, r *http.Request, libraryID, assetID, faceID string) {
	owner, ok := h.owner(w, r, WriteCapability)
	if !ok {
		return
	}
	var input struct {
		SubjectID string `json:"subject_id"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&input) != nil || input.SubjectID == "" {
		http.Error(w, "invalid face assignment request", http.StatusBadRequest)
		return
	}
	if err := h.repository.AssignFaceSubject(r.Context(), owner, libraryID, assetID, faceID, input.SubjectID); err != nil {
		writeLibraryError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *HTTPHandler) removeFaceSubject(w http.ResponseWriter, r *http.Request, libraryID, assetID, faceID string) {
	owner, ok := h.owner(w, r, WriteCapability)
	if !ok {
		return
	}
	if err := h.repository.RemoveFaceSubject(r.Context(), owner, libraryID, assetID, faceID); err != nil {
		writeLibraryError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *HTTPHandler) petDetectionPolicy(w http.ResponseWriter, r *http.Request, libraryID string) {
	capability := ReadCapability
	if r.Method == http.MethodPut {
		capability = WriteCapability
	} else if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET, PUT")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	owner, ok := h.owner(w, r, capability)
	if !ok {
		return
	}
	if r.Method == http.MethodGet {
		policy, err := h.repository.GetPetDetectionPolicy(r.Context(), owner, libraryID)
		if err != nil {
			writeLibraryError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, policy)
		return
	}
	var input struct {
		Enabled bool `json:"pet_detection_enabled"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&input) != nil {
		http.Error(w, "invalid pet detection policy request", http.StatusBadRequest)
		return
	}
	_, jobIDs, err := h.repository.SetPetDetectionEnabled(r.Context(), owner, libraryID, input.Enabled)
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	cancellationFailures := make([]string, 0)
	for _, jobID := range jobIDs {
		if h.jobCanceler == nil {
			cancellationFailures = append(cancellationFailures, jobID+": cancellation service unavailable")
			continue
		}
		if err := h.jobCanceler.Cancel(jobID); err != nil {
			cancellationFailures = append(cancellationFailures, jobID+": "+err.Error())
			continue
		}
		if err := h.repository.ClearPetDetectionJob(r.Context(), owner, libraryID, jobID); err != nil && !errors.Is(err, ErrNotFound) {
			cancellationFailures = append(cancellationFailures, jobID+": cancellation succeeded but tracking cleanup failed: "+err.Error())
		}
	}
	policy, err := h.repository.GetPetDetectionPolicy(r.Context(), owner, libraryID)
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	policy.CancellationFailureCount = len(cancellationFailures)
	writeJSON(w, http.StatusOK, policy)
}

func (h *HTTPHandler) petDetections(w http.ResponseWriter, r *http.Request, libraryID, assetID string) {
	owner, ok := h.owner(w, r, ReadCapability)
	if !ok {
		return
	}
	items, err := h.repository.ListPetDetections(r.Context(), owner, libraryID, assetID)
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	imported, truncated, err := h.repository.ListImportedRegionEvidence(r.Context(), owner, libraryID, assetID, "pet", 100)
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"detections": items, "imported_evidence": imported, "imported_evidence_truncated": truncated})
}

func (h *HTTPHandler) detectPetInstances(w http.ResponseWriter, r *http.Request, libraryID, assetID string) {
	owner, ok := h.owner(w, r, WriteCapability)
	if !ok {
		return
	}
	var input struct {
		Revision    int64  `json:"revision"`
		ModelID     string `json:"model_id"`
		SourceJobID string `json:"source_job_id"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&input) != nil || input.Revision <= 0 || strings.TrimSpace(input.ModelID) == "" || strings.TrimSpace(input.SourceJobID) == "" {
		http.Error(w, "invalid pet detection request", http.StatusBadRequest)
		return
	}
	policy, err := h.repository.GetPetDetectionPolicy(r.Context(), owner, libraryID)
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	if !policy.Enabled || policy.Revision != input.Revision {
		writeLibraryError(w, ErrPetPolicyDisabled)
		return
	}
	asset, err := h.repository.GetAsset(r.Context(), owner, libraryID, assetID)
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	if h.objectJobVerifier == nil {
		http.Error(w, "object detection job verification is unavailable", http.StatusServiceUnavailable)
		return
	}
	modelVersion, resultRef, err := h.objectJobVerifier.VerifyObjectDetectionJob(r.Context(), input.SourceJobID, asset.BlobRef, input.ModelID)
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	result, _, err := h.blobs.Get(r.Context(), resultRef)
	if err != nil {
		writeLibraryError(w, ErrNotFound)
		return
	}
	defer result.Close()
	var output struct {
		Objects []struct {
			Label string    `json:"label"`
			Box   []float64 `json:"box"`
		} `json:"objects"`
		Detections []struct {
			Label string    `json:"label"`
			Box   []float64 `json:"box"`
			Score *float64  `json:"score"`
		} `json:"detections"`
	}
	if err := json.NewDecoder(io.LimitReader(result, 256<<10)).Decode(&output); err != nil {
		writeLibraryError(w, ErrInvalid)
		return
	}
	geometries := make([]PetDetectionGeometry, 0, len(output.Objects)+len(output.Detections))
	appendBox := func(label string, box []float64, confidence *float64, orientedPixelSpace bool) {
		label = strings.TrimSpace(label)
		if !isAnimalDetectionLabel(label) || len(box) != 4 {
			return
		}
		x1, y1, x2, y2 := box[0], box[1], box[2], box[3]
		if orientedPixelSpace {
			// Florence consumes an EXIF-oriented PIL image and reports oriented pixels.
			x1 /= float64(asset.Width)
			x2 /= float64(asset.Width)
			y1 /= float64(asset.Height)
			y2 /= float64(asset.Height)
		} else {
			// The normalized detections form is used by raw-raster ONNX adapters.
			// Convert its encoded-image basis to the catalog's oriented basis.
			x1, y1, width, height := orientNormalizedRect(x1, y1, x2-x1, y2-y1, asset.Orientation)
			x2, y2 = x1+width, y1+height
		}
		x1 = math.Max(0, math.Min(1, x1))
		y1 = math.Max(0, math.Min(1, y1))
		x2 = math.Max(0, math.Min(1, x2))
		y2 = math.Max(0, math.Min(1, y2))
		if x2 <= x1 || y2 <= y1 {
			return
		}
		geometries = append(geometries, PetDetectionGeometry{X: x1, Y: y1, Width: x2 - x1, Height: y2 - y1, Label: label, Confidence: confidence})
	}
	for _, object := range output.Objects {
		appendBox(object.Label, object.Box, nil, true)
	}
	for _, detection := range output.Detections {
		appendBox(detection.Label, detection.Box, detection.Score, false)
	}
	if len(geometries) > 100 {
		geometries = geometries[:100]
	}
	items, err := h.repository.ReplacePetDetections(r.Context(), owner, libraryID, assetID, input.Revision, input.ModelID, modelVersion, input.SourceJobID, geometries)
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"detections": items})
}

func isAnimalDetectionLabel(label string) bool {
	label = strings.ToLower(strings.Join(strings.Fields(label), " "))
	if label == "hot dog" {
		return false
	}
	for _, animal := range []string{"animal", "pet", "dog", "cat", "bird", "horse", "sheep", "cow", "elephant", "bear", "zebra", "giraffe", "hamster", "guinea pig", "rabbit", "bunny", "mouse", "rat", "parrot", "fish", "turtle", "tortoise", "lizard", "snake", "frog", "chicken", "duck", "goose", "pig", "goat", "deer", "ferret", "raccoon", "fox", "wolf", "monkey", "squirrel", "hedgehog", "chinchilla", "gerbil", "pony"} {
		if label == animal || strings.HasPrefix(label, animal+" ") || strings.HasSuffix(label, " "+animal) {
			return true
		}
	}
	return false
}

func (h *HTTPHandler) assignPetSubject(w http.ResponseWriter, r *http.Request, libraryID, assetID, detectionID string) {
	owner, ok := h.owner(w, r, WriteCapability)
	if !ok {
		return
	}
	var input struct {
		SubjectID string `json:"subject_id"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&input) != nil || input.SubjectID == "" {
		http.Error(w, "invalid pet assignment request", http.StatusBadRequest)
		return
	}
	if err := h.repository.AssignPetSubject(r.Context(), owner, libraryID, assetID, detectionID, input.SubjectID); err != nil {
		writeLibraryError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *HTTPHandler) removePetSubject(w http.ResponseWriter, r *http.Request, libraryID, assetID, detectionID string) {
	owner, ok := h.owner(w, r, WriteCapability)
	if !ok {
		return
	}
	if err := h.repository.RemovePetSubject(r.Context(), owner, libraryID, assetID, detectionID); err != nil {
		writeLibraryError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *HTTPHandler) assets(w http.ResponseWriter, r *http.Request, libraryID string) {
	owner, ok := h.owner(w, r, ReadCapability)
	if !ok {
		return
	}
	reviewFilter, ok := parseAssetReviewFilter(w, r)
	if !ok {
		return
	}
	viewState, ok := parseAssetViewState(w, r)
	if !ok {
		return
	}
	structural, ok := parseStructuralAssetFilter(w, r)
	if !ok {
		return
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	search := strings.TrimSpace(r.URL.Query().Get("q"))
	if utf8.RuneCountInString(search) > maxSearchQueryRunes {
		http.Error(w, "photo search query is too long", http.StatusBadRequest)
		return
	}
	items, next, err := h.repository.SearchAssetsSorted(r.Context(), owner, libraryID, search, r.URL.Query().Get("sort"), reviewFilter, structural, viewState, limit, r.URL.Query().Get("cursor"))
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"assets": items, "next_cursor": next})
}

func parseAssetReviewFilter(w http.ResponseWriter, r *http.Request) (AssetReviewFilter, bool) {
	filter := AssetReviewFilter{ReviewState: strings.TrimSpace(r.URL.Query().Get("review_state"))}
	if value, exists := r.URL.Query()["favorite"]; exists {
		if len(value) != 1 {
			http.Error(w, "invalid favorite filter", http.StatusBadRequest)
			return AssetReviewFilter{}, false
		}
		favorite, err := strconv.ParseBool(value[0])
		if err != nil {
			http.Error(w, "invalid favorite filter", http.StatusBadRequest)
			return AssetReviewFilter{}, false
		}
		filter.Favorite = &favorite
	}
	if value := r.URL.Query().Get("min_rating"); value != "" {
		minRating, err := strconv.Atoi(value)
		if err != nil || minRating < 1 || minRating > 5 {
			http.Error(w, "invalid minimum rating filter", http.StatusBadRequest)
			return AssetReviewFilter{}, false
		}
		filter.MinRating = minRating
	}
	if filter.ReviewState != "" && filter.ReviewState != "unreviewed" && filter.ReviewState != "keep" && filter.ReviewState != "reject" {
		http.Error(w, "invalid review state filter", http.StatusBadRequest)
		return AssetReviewFilter{}, false
	}
	return filter, true
}

func parseStructuralAssetFilter(w http.ResponseWriter, r *http.Request) (StructuralAssetFilter, bool) {
	query := r.URL.Query()
	filter := StructuralAssetFilter{
		Format: query.Get("format"), MediaType: query.Get("media_type"), OrientationState: query.Get("orientation_state"),
	}
	for key, target := range map[string]*int{
		"min_width": &filter.MinWidth, "max_width": &filter.MaxWidth,
		"min_height": &filter.MinHeight, "max_height": &filter.MaxHeight,
	} {
		values, exists := query[key]
		if !exists {
			continue
		}
		if len(values) != 1 {
			http.Error(w, "invalid structural image filter", http.StatusBadRequest)
			return StructuralAssetFilter{}, false
		}
		parsed, err := strconv.Atoi(values[0])
		if err != nil {
			http.Error(w, "invalid structural image filter", http.StatusBadRequest)
			return StructuralAssetFilter{}, false
		}
		*target = parsed
	}
	for _, key := range []string{"format", "media_type", "orientation_state"} {
		if values, exists := query[key]; exists && len(values) != 1 {
			http.Error(w, "invalid structural image filter", http.StatusBadRequest)
			return StructuralAssetFilter{}, false
		}
	}
	filter, err := normalizeStructuralAssetFilter(filter)
	if err != nil {
		http.Error(w, "invalid structural image filter", http.StatusBadRequest)
		return StructuralAssetFilter{}, false
	}
	return filter, true
}

func parseAssetViewState(w http.ResponseWriter, r *http.Request) (string, bool) {
	state := strings.TrimSpace(r.URL.Query().Get("state"))
	if state == "" {
		return "active", true
	}
	if state != "active" && state != "trash" {
		http.Error(w, "invalid photo lifecycle state", http.StatusBadRequest)
		return "", false
	}
	return state, true
}

func (h *HTTPHandler) importFile(w http.ResponseWriter, r *http.Request, libraryID string) {
	owner, ok := h.owner(w, r, WriteCapability)
	if !ok {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, imageStorage.DefaultMaxBytes+(1<<20))
	if err := r.ParseMultipartForm(1 << 20); err != nil {
		http.Error(w, "invalid or oversized photo upload", http.StatusRequestEntityTooLarge)
		return
	}
	if r.MultipartForm != nil {
		defer r.MultipartForm.RemoveAll()
	}
	folderID := r.FormValue("source_folder_id")
	runID := strings.TrimSpace(r.FormValue("import_run_id"))
	runToken := strings.TrimSpace(r.FormValue("lease_token"))
	relativePath := r.FormValue("relative_path")
	dataImportRunID := strings.TrimSpace(r.FormValue("data_import_run_id"))
	dataImportFingerprint := strings.TrimSpace(r.FormValue("package_fingerprint"))
	dataImportAssetKey := strings.TrimSpace(r.FormValue("asset_key"))
	dataImportAssetSequence, _ := strconv.Atoi(strings.TrimSpace(r.FormValue("asset_sequence")))
	var dataImportAsset *PhotoDataImportAsset
	if dataImportRunID != "" {
		if runID != "" || dataImportAssetSequence < 1 || !validDataImportFingerprint(dataImportFingerprint) || !validDataImportAssetKey(dataImportAssetKey) {
			writeLibraryError(w, ErrInvalid)
			return
		}
		dataRun, err := h.repository.GetPhotoDataImportRun(r.Context(), owner, libraryID, dataImportRunID)
		if err != nil {
			writeLibraryError(w, err)
			return
		}
		if dataRun.PackageFingerprint != dataImportFingerprint || dataRun.DestinationFolderID == "" {
			writeLibraryError(w, ErrInvalid)
			return
		}
		checkpoint, err := h.repository.GetPhotoDataImportAssetForUpload(r.Context(), owner, libraryID, dataImportRunID, dataImportAssetSequence, runToken, dataImportFingerprint, dataImportAssetKey)
		if err != nil {
			writeLibraryError(w, err)
			return
		}
		dataImportAsset = &checkpoint
		folderID = dataRun.DestinationFolderID
		relativePath = photoDataImportRelativePath(checkpoint.SHA256, checkpoint.Format)
	}
	folder, err := h.repository.GetSourceFolder(r.Context(), owner, libraryID, folderID)
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	effectiveSettings := folder.Settings
	if runID != "" {
		run, err := h.repository.GetImportRun(r.Context(), owner, libraryID, runID)
		if err != nil {
			writeLibraryError(w, err)
			return
		}
		if run.FolderID != folderID {
			writeLibraryError(w, ErrInvalid)
			return
		}
		effectiveSettings = run.Settings
	}
	timezone := ""
	if effectiveSettings.MetadataPolicy == "basic" || effectiveSettings.MetadataPolicy == "descriptive" {
		library, err := h.repository.GetLibrary(r.Context(), owner, libraryID)
		if err != nil {
			writeLibraryError(w, err)
			return
		}
		timezone = library.Timezone
	}
	file, _, err := r.FormFile("file")
	if err != nil {
		http.Error(w, "photo file is required", http.StatusBadRequest)
		return
	}
	defer file.Close()
	inspected, err := h.guard.Inspect(file)
	if errors.Is(err, imageStorage.ErrTooLarge) {
		http.Error(w, "photo exceeds the 64 MiB encoded upload limit", http.StatusRequestEntityTooLarge)
		return
	}
	if errors.Is(err, imageStorage.ErrTooManyPixels) {
		http.Error(w, "photo dimensions exceed the library pixel limit", http.StatusUnprocessableEntity)
		return
	}
	if err != nil {
		http.Error(w, "unsupported or invalid image", http.StatusUnprocessableEntity)
		return
	}
	if inspected.Format == "" {
		http.Error(w, "image format is not supported by the library", http.StatusUnsupportedMediaType)
		return
	}
	if dataImportAsset != nil && (inspected.Format != dataImportAsset.Format || int64(len(inspected.Bytes)) != dataImportAsset.SizeBytes) {
		http.Error(w, "uploaded package asset does not match its registered format and size", http.StatusUnprocessableEntity)
		return
	}
	if len(effectiveSettings.AcceptedFormats) > 0 {
		accepted := false
		for _, format := range effectiveSettings.AcceptedFormats {
			if format == inspected.Format {
				accepted = true
				break
			}
		}
		if !accepted {
			http.Error(w, "image format is excluded by this source folder's settings", http.StatusUnprocessableEntity)
			return
		}
	}
	if inspected.Width <= 0 || inspected.Height <= 0 {
		http.Error(w, "invalid image dimensions", http.StatusUnprocessableEntity)
		return
	}
	path, err := NormalizeRelativePath(relativePath)
	if err != nil {
		http.Error(w, "invalid relative path", http.StatusBadRequest)
		return
	}
	if runID != "" {
		if !validImportRunLease(runToken) {
			http.Error(w, "invalid import run lease", http.StatusBadRequest)
			return
		}
		if err := h.repository.UpdateImportRunItem(r.Context(), owner, libraryID, runID, runToken, path, "pending", ""); err != nil {
			writeLibraryError(w, err)
			return
		}
	}
	var sourceModifiedAt time.Time
	if raw := strings.TrimSpace(r.FormValue("source_modified_at")); raw != "" {
		sourceModifiedAt, err = time.Parse(time.RFC3339Nano, raw)
		if err != nil {
			http.Error(w, "invalid source modified time", http.StatusBadRequest)
			return
		}
	}
	digest := sha256.Sum256(inspected.Bytes)
	sha := hex.EncodeToString(digest[:])
	if dataImportAsset != nil && (sha != dataImportAsset.SHA256 || dataImportAsset.AssetKey != "sha256:"+sha) {
		http.Error(w, "uploaded package asset does not match its registered SHA-256", http.StatusUnprocessableEntity)
		return
	}
	blobRef := "library/" + sha[:2] + "/" + sha
	mimeType := photoMediaType(inspected.Format)
	if mimeType == "" {
		http.Error(w, "uploaded file is not an image", http.StatusUnprocessableEntity)
		return
	}
	if err := h.blobs.Put(r.Context(), blobRef, bytes.NewReader(inspected.Bytes), mimeType); err != nil {
		http.Error(w, "photo storage failed", http.StatusInternalServerError)
		return
	}
	photoMetadata := extractPhotoMetadata(inspected.Bytes, timezone, effectiveSettings.MetadataPolicy, inspected.Format)
	width, height := orientedDimensions(inspected.Width, inspected.Height, photoMetadata.Orientation)
	asset, duplicate, err := h.repository.ImportAsset(r.Context(), owner, AssetInput{
		LibraryID: libraryID, SourceFolderID: folderID, RelativePath: path, SHA256: sha,
		MediaType: mimeType, Format: inspected.Format, Width: width, Height: height,
		Orientation: photoMetadata.Orientation, SizeBytes: int64(len(inspected.Bytes)), BlobRef: blobRef, MetadataJSON: photoMetadata.BasicJSON, SourceModifiedAt: sourceModifiedAt,
		ImportRunID: runID, ImportRunToken: runToken, DataImportRunID: dataImportRunID, DataImportRunToken: runToken,
		DataImportFingerprint: dataImportFingerprint, DataImportAssetSequence: dataImportAssetSequence, DataImportAssetKey: dataImportAssetKey,
	})
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	status := http.StatusCreated
	if duplicate {
		status = http.StatusOK
	}
	writeJSON(w, status, map[string]any{"asset": asset, "duplicate": duplicate})
}

func photoMediaType(format string) string {
	switch format {
	case "jpeg":
		return "image/jpeg"
	case "png":
		return "image/png"
	case "gif":
		return "image/gif"
	case "webp":
		return "image/webp"
	case "avif":
		return "image/avif"
	case "heic":
		return "image/heic"
	case "tiff":
		return "image/tiff"
	case "bmp":
		return "image/bmp"
	default:
		return ""
	}
}

func (h *HTTPHandler) assetContent(w http.ResponseWriter, r *http.Request, libraryID, assetID string) {
	owner, ok := h.owner(w, r, ReadCapability)
	if !ok {
		return
	}
	asset, err := h.repository.GetAsset(r.Context(), owner, libraryID, assetID)
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	reader, mimeType, err := h.blobs.Get(r.Context(), asset.BlobRef)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer reader.Close()
	w.Header().Set("Content-Type", mimeType)
	w.Header().Set("Content-Length", strconv.FormatInt(asset.SizeBytes, 10))
	w.Header().Set("Cache-Control", "private, max-age=3600")
	if _, err := io.Copy(w, reader); err != nil {
		return
	}
}

func (h *HTTPHandler) listAssetLocations(w http.ResponseWriter, r *http.Request, libraryID, assetID string) {
	owner, ok := h.owner(w, r, ReadCapability)
	if !ok {
		return
	}
	limit := 100
	if value := r.URL.Query().Get("limit"); value != "" {
		parsed, err := strconv.Atoi(value)
		if err != nil || parsed < 1 {
			http.Error(w, "invalid asset location page size", http.StatusBadRequest)
			return
		}
		limit = parsed
	}
	locations, nextCursor, err := h.repository.ListAssetLocations(r.Context(), owner, libraryID, assetID, limit, r.URL.Query().Get("cursor"))
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"locations": locations, "next_cursor": nextCursor})
}

func (h *HTTPHandler) importedAssetStateEvidence(w http.ResponseWriter, r *http.Request, libraryID, assetID string) {
	owner, ok := h.owner(w, r, ReadCapability)
	if !ok {
		return
	}
	items, truncated, err := h.repository.ListImportedAssetStateEvidence(r.Context(), owner, libraryID, assetID, 100)
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"evidence": items, "truncated": truncated})
}

func (h *HTTPHandler) assetTags(w http.ResponseWriter, r *http.Request, libraryID, assetID string) {
	owner, ok := h.owner(w, r, ReadCapability)
	if !ok {
		return
	}
	tags, err := h.repository.ListAssetTags(r.Context(), owner, libraryID, assetID)
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	imported, truncated, err := h.repository.ListImportedTagEvidence(r.Context(), owner, libraryID, assetID, 100)
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"tags": tags, "imported_evidence": imported, "imported_evidence_truncated": truncated})
}

func (h *HTTPHandler) listUserTagCatalog(w http.ResponseWriter, r *http.Request, libraryID string) {
	owner, ok := h.owner(w, r, ReadCapability)
	if !ok {
		return
	}
	limit := 50
	if value := r.URL.Query().Get("limit"); value != "" {
		parsed, err := strconv.Atoi(value)
		if err != nil || parsed < 1 {
			writeLibraryError(w, ErrInvalid)
			return
		}
		limit = parsed
	}
	tags, nextCursor, err := h.repository.ListUserTagCatalog(r.Context(), owner, libraryID, r.URL.Query().Get("q"), limit, r.URL.Query().Get("cursor"))
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"tags": tags, "next_cursor": nextCursor})
}

func (h *HTTPHandler) assetReview(w http.ResponseWriter, r *http.Request, libraryID, assetID string) {
	owner, ok := h.owner(w, r, ReadCapability)
	if !ok {
		return
	}
	item, err := h.repository.GetAssetReview(r.Context(), owner, libraryID, assetID)
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"review": item})
}

func (h *HTTPHandler) saveAssetReview(w http.ResponseWriter, r *http.Request, libraryID, assetID string) {
	owner, ok := h.owner(w, r, WriteCapability)
	if !ok {
		return
	}
	var input AssetReview
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10)).Decode(&input) != nil {
		http.Error(w, "invalid asset review request", http.StatusBadRequest)
		return
	}
	item, err := h.repository.SaveAssetReview(r.Context(), owner, libraryID, assetID, input)
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"review": item})
}

func (h *HTTPHandler) setAssetTrash(w http.ResponseWriter, r *http.Request, libraryID, assetID string, trashed bool) {
	owner, ok := h.owner(w, r, WriteCapability)
	if !ok {
		return
	}
	if err := h.repository.SetAssetTrash(r.Context(), owner, libraryID, assetID, trashed); err != nil {
		writeLibraryError(w, err)
		return
	}
	state := "active"
	if trashed {
		state = "trashed"
	}
	writeJSON(w, http.StatusOK, map[string]string{"asset_id": assetID, "lifecycle_state": state})
}

func (h *HTTPHandler) setAssetsTrash(w http.ResponseWriter, r *http.Request, libraryID string, trashed bool) {
	owner, ok := h.owner(w, r, WriteCapability)
	if !ok {
		return
	}
	var input struct {
		AssetIDs []string `json:"asset_ids"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&input) != nil {
		http.Error(w, "invalid batch asset lifecycle request", http.StatusBadRequest)
		return
	}
	count, err := h.repository.SetAssetsTrash(r.Context(), owner, libraryID, input.AssetIDs, trashed)
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	state := "active"
	if trashed {
		state = "trashed"
	}
	writeJSON(w, http.StatusOK, map[string]any{"updated_count": count, "lifecycle_state": state})
}

func (h *HTTPHandler) batchSaveAssetReview(w http.ResponseWriter, r *http.Request, libraryID string) {
	owner, ok := h.owner(w, r, WriteCapability)
	if !ok {
		return
	}
	var input struct {
		AssetIDs    []string `json:"asset_ids"`
		Rating      int      `json:"rating"`
		Favorite    bool     `json:"favorite"`
		ReviewState string   `json:"review_state"`
		Note        string   `json:"note"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&input) != nil {
		http.Error(w, "invalid batch asset review request", http.StatusBadRequest)
		return
	}
	count, err := h.repository.BatchSaveAssetReview(r.Context(), owner, libraryID, input.AssetIDs, AssetReview{
		Rating: input.Rating, Favorite: input.Favorite, ReviewState: input.ReviewState, Note: input.Note,
	})
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"updated_count": count})
}

func (h *HTTPHandler) assignTag(w http.ResponseWriter, r *http.Request, libraryID, assetID string) {
	owner, ok := h.owner(w, r, WriteCapability)
	if !ok {
		return
	}
	var input struct {
		Label string `json:"label"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&input) != nil {
		http.Error(w, "invalid tag request", http.StatusBadRequest)
		return
	}
	tag, err := h.repository.AssignUserTag(r.Context(), owner, libraryID, assetID, input.Label)
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, tag)
}

func (h *HTTPHandler) batchAssignTag(w http.ResponseWriter, r *http.Request, libraryID string) {
	owner, ok := h.owner(w, r, WriteCapability)
	if !ok {
		return
	}
	var input struct {
		AssetIDs []string `json:"asset_ids"`
		Label    string   `json:"label"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10)).Decode(&input) != nil {
		http.Error(w, "invalid batch tag request", http.StatusBadRequest)
		return
	}
	count, err := h.repository.BatchAssignUserTag(r.Context(), owner, libraryID, input.AssetIDs, input.Label)
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"assigned_count": count})
}

func (h *HTTPHandler) batchRemoveTag(w http.ResponseWriter, r *http.Request, libraryID string) {
	owner, ok := h.owner(w, r, WriteCapability)
	if !ok {
		return
	}
	var input struct {
		AssetIDs []string `json:"asset_ids"`
		Label    string   `json:"label"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10)).Decode(&input) != nil {
		http.Error(w, "invalid batch tag removal request", http.StatusBadRequest)
		return
	}
	count, err := h.repository.BatchRemoveUserTag(r.Context(), owner, libraryID, input.AssetIDs, input.Label)
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"removed_count": count})
}

func (h *HTTPHandler) batchRestoreTag(w http.ResponseWriter, r *http.Request, libraryID string) {
	owner, ok := h.owner(w, r, WriteCapability)
	if !ok {
		return
	}
	var input struct {
		AssetIDs []string `json:"asset_ids"`
		Label    string   `json:"label"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10)).Decode(&input) != nil {
		http.Error(w, "invalid batch tag restore request", http.StatusBadRequest)
		return
	}
	count, err := h.repository.BatchRestoreUserTag(r.Context(), owner, libraryID, input.AssetIDs, input.Label)
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"restored_count": count})
}

func (h *HTTPHandler) removeTagAcrossLibrary(w http.ResponseWriter, r *http.Request, libraryID string) {
	owner, ok := h.owner(w, r, WriteCapability)
	if !ok {
		return
	}
	var input struct {
		Label string `json:"label"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&input) != nil {
		http.Error(w, "invalid collection tag removal request", http.StatusBadRequest)
		return
	}
	count, err := h.repository.RemoveUserTagAcrossLibrary(r.Context(), owner, libraryID, input.Label)
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"removed_count": count})
}

func (h *HTTPHandler) restoreTagAcrossLibrary(w http.ResponseWriter, r *http.Request, libraryID string) {
	owner, ok := h.owner(w, r, WriteCapability)
	if !ok {
		return
	}
	var input struct {
		Label string `json:"label"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&input) != nil {
		http.Error(w, "invalid collection tag restore request", http.StatusBadRequest)
		return
	}
	count, err := h.repository.RestoreUserTagAcrossLibrary(r.Context(), owner, libraryID, input.Label)
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"restored_count": count})
}

func (h *HTTPHandler) renameTag(w http.ResponseWriter, r *http.Request, libraryID string) {
	owner, ok := h.owner(w, r, WriteCapability)
	if !ok {
		return
	}
	var input struct {
		OldLabel string `json:"old_label"`
		NewLabel string `json:"new_label"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&input) != nil {
		http.Error(w, "invalid tag rename request", http.StatusBadRequest)
		return
	}
	count, err := h.repository.RenameUserTag(r.Context(), owner, libraryID, input.OldLabel, input.NewLabel)
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"moved_count": count})
}

func (h *HTTPHandler) removeTag(w http.ResponseWriter, r *http.Request, libraryID, assetID, tagID string) {
	owner, ok := h.owner(w, r, WriteCapability)
	if !ok {
		return
	}
	if err := h.repository.RemoveUserTag(r.Context(), owner, libraryID, assetID, tagID); err != nil {
		writeLibraryError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *HTTPHandler) restoreTag(w http.ResponseWriter, r *http.Request, libraryID, assetID, tagID string) {
	owner, ok := h.owner(w, r, WriteCapability)
	if !ok {
		return
	}
	if err := h.repository.RestoreUserTag(r.Context(), owner, libraryID, assetID, tagID); err != nil {
		writeLibraryError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"restored": true})
}

func (h *HTTPHandler) subjects(w http.ResponseWriter, r *http.Request, libraryID string) {
	owner, ok := h.owner(w, r, ReadCapability)
	if !ok {
		return
	}
	items, err := h.repository.ListSubjects(r.Context(), owner, libraryID)
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"subjects": items})
}

func (h *HTTPHandler) createSubject(w http.ResponseWriter, r *http.Request, libraryID string) {
	owner, ok := h.owner(w, r, WriteCapability)
	if !ok {
		return
	}
	var input struct {
		Kind  string `json:"kind"`
		Label string `json:"label"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&input) != nil {
		http.Error(w, "invalid subject request", http.StatusBadRequest)
		return
	}
	item, err := h.repository.CreateSubject(r.Context(), owner, libraryID, input.Kind, input.Label)
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, item)
}

func (h *HTTPHandler) deleteSubject(w http.ResponseWriter, r *http.Request, libraryID, subjectID string) {
	owner, ok := h.owner(w, r, WriteCapability)
	if !ok {
		return
	}
	if err := h.repository.DeleteSubject(r.Context(), owner, libraryID, subjectID); err != nil {
		writeLibraryError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *HTTPHandler) mergeSubject(w http.ResponseWriter, r *http.Request, libraryID, sourceSubjectID string) {
	owner, ok := h.owner(w, r, WriteCapability)
	if !ok {
		return
	}
	var input struct {
		TargetSubjectID string `json:"target_subject_id"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&input) != nil {
		http.Error(w, "invalid subject merge request", http.StatusBadRequest)
		return
	}
	item, err := h.repository.MergeSubjects(r.Context(), owner, libraryID, sourceSubjectID, input.TargetSubjectID)
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"subject": item})
}

func (h *HTTPHandler) splitSubject(w http.ResponseWriter, r *http.Request, libraryID, sourceSubjectID string) {
	owner, ok := h.owner(w, r, WriteCapability)
	if !ok {
		return
	}
	var input struct {
		Label    string   `json:"label"`
		AssetIDs []string `json:"asset_ids"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10)).Decode(&input) != nil {
		http.Error(w, "invalid subject split request", http.StatusBadRequest)
		return
	}
	result, err := h.repository.SplitSubject(r.Context(), owner, libraryID, sourceSubjectID, input.Label, input.AssetIDs)
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, result)
}

func (h *HTTPHandler) batchAssignSubject(w http.ResponseWriter, r *http.Request, libraryID, subjectID string) {
	owner, ok := h.owner(w, r, WriteCapability)
	if !ok {
		return
	}
	var input struct {
		AssetIDs []string `json:"asset_ids"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&input) != nil {
		http.Error(w, "invalid batch subject assignment request", http.StatusBadRequest)
		return
	}
	count, err := h.repository.BatchAssignSubject(r.Context(), owner, libraryID, subjectID, input.AssetIDs)
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"assigned_count": count})
}

func (h *HTTPHandler) batchRemoveSubject(w http.ResponseWriter, r *http.Request, libraryID, subjectID string) {
	owner, ok := h.owner(w, r, WriteCapability)
	if !ok {
		return
	}
	var input struct {
		AssetIDs []string `json:"asset_ids"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&input) != nil {
		http.Error(w, "invalid batch subject removal request", http.StatusBadRequest)
		return
	}
	count, err := h.repository.BatchRemoveSubject(r.Context(), owner, libraryID, subjectID, input.AssetIDs)
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"removed_count": count})
}

func (h *HTTPHandler) subjectAssets(w http.ResponseWriter, r *http.Request, libraryID, subjectID string) {
	owner, ok := h.owner(w, r, ReadCapability)
	if !ok {
		return
	}
	reviewFilter, ok := parseAssetReviewFilter(w, r)
	if !ok {
		return
	}
	viewState, ok := parseAssetViewState(w, r)
	if !ok {
		return
	}
	structural, ok := parseStructuralAssetFilter(w, r)
	if !ok {
		return
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	items, next, err := h.repository.ListSubjectAssetsSorted(r.Context(), owner, libraryID, subjectID, strings.TrimSpace(r.URL.Query().Get("search")), r.URL.Query().Get("sort"), reviewFilter, structural, viewState, limit, r.URL.Query().Get("cursor"))
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"assets": items, "next_cursor": next})
}

func (h *HTTPHandler) assetSubjects(w http.ResponseWriter, r *http.Request, libraryID, assetID string) {
	owner, ok := h.owner(w, r, ReadCapability)
	if !ok {
		return
	}
	items, err := h.repository.ListAssetSubjects(r.Context(), owner, libraryID, assetID)
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"subjects": items})
}

func (h *HTTPHandler) assignSubject(w http.ResponseWriter, r *http.Request, libraryID, assetID, subjectID string) {
	owner, ok := h.owner(w, r, WriteCapability)
	if !ok {
		return
	}
	if err := h.repository.AssignSubject(r.Context(), owner, libraryID, subjectID, assetID); err != nil {
		writeLibraryError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *HTTPHandler) removeSubjectAssignment(w http.ResponseWriter, r *http.Request, libraryID, assetID, subjectID string) {
	owner, ok := h.owner(w, r, WriteCapability)
	if !ok {
		return
	}
	if err := h.repository.RemoveSubjectAssignment(r.Context(), owner, libraryID, subjectID, assetID); err != nil {
		writeLibraryError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *HTTPHandler) categorySuggestions(w http.ResponseWriter, r *http.Request, libraryID, assetID string) {
	owner, ok := h.owner(w, r, ReadCapability)
	if !ok {
		return
	}
	items, err := h.repository.ListCategorySuggestions(r.Context(), owner, libraryID, assetID)
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	imported, truncated, err := h.repository.ListImportedCategoryEvidence(r.Context(), owner, libraryID, assetID, 100)
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"suggestions": items, "imported_evidence": imported, "imported_evidence_truncated": truncated})
}

func (h *HTTPHandler) categoryReviewAggregates(w http.ResponseWriter, r *http.Request, libraryID string) {
	owner, ok := h.owner(w, r, ReadCapability)
	if !ok {
		return
	}
	items, err := h.repository.ListCategoryReviewAggregates(r.Context(), owner, libraryID, 501)
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	truncated := len(items) > 500
	if truncated {
		items = items[:500]
	}
	writeJSON(w, http.StatusOK, map[string]any{"aggregates": items, "truncated": truncated, "counts_are_review_observations": true})
}

func (h *HTTPHandler) categoryOverride(w http.ResponseWriter, r *http.Request, libraryID, assetID string) {
	owner, ok := h.owner(w, r, ReadCapability)
	if !ok {
		return
	}
	override, err := h.repository.GetCategoryOverride(r.Context(), owner, libraryID, assetID)
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"override": override})
}

func (h *HTTPHandler) setCategoryOverride(w http.ResponseWriter, r *http.Request, libraryID, assetID string) {
	owner, ok := h.owner(w, r, WriteCapability)
	if !ok {
		return
	}
	var input struct {
		Categories []string `json:"categories"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&input) != nil || input.Categories == nil {
		http.Error(w, "invalid category override request", http.StatusBadRequest)
		return
	}
	override, err := h.repository.SetCategoryOverride(r.Context(), owner, libraryID, assetID, input.Categories)
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"override": override})
}

func (h *HTTPHandler) clearCategoryOverride(w http.ResponseWriter, r *http.Request, libraryID, assetID string) {
	owner, ok := h.owner(w, r, WriteCapability)
	if !ok {
		return
	}
	if err := h.repository.ClearCategoryOverride(r.Context(), owner, libraryID, assetID); err != nil {
		writeLibraryError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *HTTPHandler) batchSetCategoryOverrides(w http.ResponseWriter, r *http.Request, libraryID string) {
	owner, ok := h.owner(w, r, WriteCapability)
	if !ok {
		return
	}
	var input struct {
		AssetIDs   []string `json:"asset_ids"`
		Categories []string `json:"categories"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10)).Decode(&input) != nil || input.AssetIDs == nil || input.Categories == nil {
		http.Error(w, "invalid batch category override request", http.StatusBadRequest)
		return
	}
	count, err := h.repository.BatchSetCategoryOverrides(r.Context(), owner, libraryID, input.AssetIDs, input.Categories)
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"updated_count": count})
}

func (h *HTTPHandler) batchClearCategoryOverrides(w http.ResponseWriter, r *http.Request, libraryID string) {
	owner, ok := h.owner(w, r, WriteCapability)
	if !ok {
		return
	}
	var input struct {
		AssetIDs []string `json:"asset_ids"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10)).Decode(&input) != nil {
		http.Error(w, "invalid batch category override clear request", http.StatusBadRequest)
		return
	}
	count, err := h.repository.BatchClearCategoryOverrides(r.Context(), owner, libraryID, input.AssetIDs)
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"cleared_count": count})
}

func (h *HTTPHandler) saveCategorySuggestions(w http.ResponseWriter, r *http.Request, libraryID, assetID string) {
	owner, ok := h.owner(w, r, WriteCapability)
	if !ok {
		return
	}
	var input struct {
		ModelID     string `json:"model_id"`
		SourceJobID string `json:"source_job_id"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&input) != nil {
		http.Error(w, "invalid category suggestions request", http.StatusBadRequest)
		return
	}
	asset, err := h.repository.GetAsset(r.Context(), owner, libraryID, assetID)
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	if h.jobVerifier == nil {
		http.Error(w, "category job verification is unavailable", http.StatusServiceUnavailable)
		return
	}
	provenance, err := h.jobVerifier.VerifyCategoryJob(r.Context(), input.SourceJobID, asset.BlobRef, input.ModelID)
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	result, _, err := h.blobs.Get(r.Context(), provenance.ResultRef)
	if err != nil {
		writeLibraryError(w, ErrNotFound)
		return
	}
	defer result.Close()
	var tagged struct {
		Tags []struct {
			Tag string `json:"tag"`
		} `json:"tags"`
	}
	if err := json.NewDecoder(io.LimitReader(result, 64<<10)).Decode(&tagged); err != nil {
		writeLibraryError(w, ErrInvalid)
		return
	}
	labels := make([]string, 0, len(tagged.Tags))
	for _, taggedItem := range tagged.Tags {
		labels = append(labels, taggedItem.Tag)
	}
	evidence := photocategories.EvidenceFromLabels(labels)
	if len(evidence) == 0 {
		writeLibraryError(w, ErrInvalid)
		return
	}
	items, err := h.repository.SaveCategorySuggestions(r.Context(), owner, libraryID, assetID, input.ModelID, input.SourceJobID, provenance, evidence)
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"suggestions": items})
}

func (h *HTTPHandler) submitCategorySuggestion(w http.ResponseWriter, r *http.Request, libraryID, assetID string) {
	owner, ok := h.owner(w, r, WriteCapability)
	if !ok {
		return
	}
	var input struct {
		OperationID string `json:"operation_id"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&input) != nil {
		http.Error(w, "invalid category suggestion job request", http.StatusBadRequest)
		return
	}
	if _, err := uuid.Parse(input.OperationID); err != nil {
		http.Error(w, "invalid category suggestion job request", http.StatusBadRequest)
		return
	}
	asset, err := h.repository.GetAsset(r.Context(), owner, libraryID, assetID)
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	if h.jobSubmitter == nil {
		http.Error(w, "local category suggestion submission is unavailable", http.StatusServiceUnavailable)
		return
	}
	job, err := h.jobSubmitter.SubmitStoredAIJob(r.Context(), asset.BlobRef, input.OperationID, "tagging", "qwen3-vl-4b")
	if err != nil {
		http.Error(w, fmt.Sprintf("could not start local category suggestion: %v", err), http.StatusServiceUnavailable)
		return
	}
	writeJSON(w, http.StatusAccepted, job)
}

func (h *HTTPHandler) submitPetDetectionJob(w http.ResponseWriter, r *http.Request, libraryID, assetID string) {
	owner, ok := h.owner(w, r, WriteCapability)
	if !ok {
		return
	}
	var input struct {
		OperationID string `json:"operation_id"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&input) != nil {
		http.Error(w, "invalid pet detection job request", http.StatusBadRequest)
		return
	}
	if _, err := uuid.Parse(input.OperationID); err != nil {
		http.Error(w, "invalid pet detection job request", http.StatusBadRequest)
		return
	}
	policy, err := h.repository.GetPetDetectionPolicy(r.Context(), owner, libraryID)
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	if !policy.Enabled {
		writeLibraryError(w, ErrPetPolicyDisabled)
		return
	}
	asset, err := h.repository.GetAsset(r.Context(), owner, libraryID, assetID)
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	if h.jobSubmitter == nil {
		http.Error(w, "local pet detection submission is unavailable", http.StatusServiceUnavailable)
		return
	}
	if h.jobCanceler == nil {
		http.Error(w, "pet detection revocation is unavailable", http.StatusServiceUnavailable)
		return
	}
	if err := h.repository.ReservePetDetectionJob(r.Context(), owner, libraryID, assetID, policy.Revision, input.OperationID); err != nil {
		writeLibraryError(w, err)
		return
	}
	job, err := h.jobSubmitter.SubmitStoredAIJob(r.Context(), asset.BlobRef, input.OperationID, "object_detection", "florence-2")
	if err != nil {
		_ = h.repository.ReleasePetDetectionJobReservation(r.Context(), owner, input.OperationID)
		http.Error(w, fmt.Sprintf("could not start local pet detection: %v", err), http.StatusServiceUnavailable)
		return
	}
	if err := h.repository.BindPetDetectionJob(r.Context(), owner, libraryID, assetID, policy.Revision, input.OperationID, job.JobID); err != nil {
		cancelErr := h.jobCanceler.Cancel(job.JobID)
		if cancelErr != nil {
			trackErr := h.repository.TrackPetDetectionJobForCancellation(r.Context(), owner, libraryID, assetID, policy.Revision, job.JobID)
			if trackErr != nil {
				http.Error(w, fmt.Sprintf("pet job registration failed (%v) and cancellation failed (%v); cancellation tracking also failed (%v)", err, cancelErr, trackErr), http.StatusServiceUnavailable)
				return
			}
			http.Error(w, fmt.Sprintf("pet job registration failed (%v); cancellation failed and is retained for retry: %v", err, cancelErr), http.StatusServiceUnavailable)
			return
		}
		_ = h.repository.ClearPetDetectionJob(r.Context(), owner, libraryID, job.JobID)
		_ = h.repository.ReleasePetDetectionJobReservation(r.Context(), owner, input.OperationID)
		writeLibraryError(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{
		"job_id": job.JobID, "model_id": job.ModelID, "tier": job.Tier,
		"estimated_seconds": job.EstimatedSeconds, "revision": policy.Revision,
	})
}

func (h *HTTPHandler) reviewCategorySuggestion(w http.ResponseWriter, r *http.Request, libraryID, assetID, suggestionID string) {
	owner, ok := h.owner(w, r, WriteCapability)
	if !ok {
		return
	}
	var input struct {
		ReviewState string `json:"review_state"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&input) != nil {
		http.Error(w, "invalid category review request", http.StatusBadRequest)
		return
	}
	item, err := h.repository.ReviewCategorySuggestion(r.Context(), owner, libraryID, assetID, suggestionID, input.ReviewState)
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"suggestion": item})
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
	case errors.Is(err, ErrPolicyDisabled), errors.Is(err, ErrPetPolicyDisabled):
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
