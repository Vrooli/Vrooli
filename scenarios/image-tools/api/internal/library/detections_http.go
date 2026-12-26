package library

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"github.com/google/uuid"
)

// Disabling either detector erases observations and assignments. Require
// exactly one explicit boolean so an empty, misspelled or ambiguous request
// cannot be mistaken for the user's decision to delete those records.
func detectorChoice(src io.Reader, field string) (bool, bool) {
	d := json.NewDecoder(src)
	start, err := d.Token()
	if err != nil || start != json.Delim('{') {
		return false, false
	}
	name, err := d.Token()
	if err != nil || name != field {
		return false, false
	}
	value, err := d.Token()
	enabled, ok := value.(bool)
	if err != nil || !ok {
		return false, false
	}
	end, err := d.Token()
	return enabled, err == nil && end == json.Delim('}') && d.Decode(new(any)) == io.EOF
}

func (h *HTTPHandler) detectorPolicy(regions regionStore) func(http.ResponseWriter, *http.Request, string) {
	return func(w http.ResponseWriter, r *http.Request, lib string) {
		capability := ReadCapability
		if r.Method == http.MethodPut {
			capability = WriteCapability
		}
		owner, ok := h.owner(w, r, capability)
		if !ok {
			return
		}
		failures := 0
		ctx := r.Context()
		if r.Method == http.MethodPut {
			enabled, ok := detectorChoice(http.MaxBytesReader(w, r.Body, 4<<10), regions.kind+"_detection_enabled")
			if !ok {
				writeLibraryError(w, ErrInvalid)
				return
			}
			if regions.kind == "face" {
				policy, err := h.repository.SetFaceDetectionEnabled(ctx, owner, lib, enabled)
				catalogResult(w, http.StatusOK, policy, err)
				return
			}
			_, ids, err := h.repository.SetPetDetectionEnabled(ctx, owner, lib, enabled)
			if err != nil {
				writeLibraryError(w, err)
				return
			}
			failures = h.cancelPetJobs(ctx, owner, lib, ids)
		}
		if regions.kind == "face" {
			policy, err := h.repository.GetFacePolicy(ctx, owner, lib)
			catalogResult(w, http.StatusOK, policy, err)
			return
		}
		policy, err := h.repository.GetPetDetectionPolicy(ctx, owner, lib)
		policy.CancellationFailureCount = failures
		catalogResult(w, http.StatusOK, policy, err)
	}
}

func (h *HTTPHandler) detectionList(regions regionStore) func(http.ResponseWriter, *http.Request, string, string) {
	return func(w http.ResponseWriter, r *http.Request, lib, asset string) {
		owner, ok := h.owner(w, r, ReadCapability)
		if !ok {
			return
		}
		var items any
		var err error
		field := "faces"
		if regions.kind == "face" {
			items, err = h.repository.ListFaceDetections(r.Context(), owner, lib, asset)
		} else {
			field = "detections"
			items, err = h.repository.ListPetDetections(r.Context(), owner, lib, asset)
		}
		if err != nil {
			writeLibraryError(w, err)
			return
		}
		imported, truncated, err := h.repository.ListImportedRegionEvidence(r.Context(), owner, lib, asset, regions.kind, 100)
		catalogResult(w, http.StatusOK, map[string]any{field: items, "imported_evidence": imported, "imported_evidence_truncated": truncated}, err)
	}
}

func (h *HTTPHandler) detectionSubject(regions regionStore) func(http.ResponseWriter, *http.Request, string, string, string) {
	return func(w http.ResponseWriter, r *http.Request, lib, asset, id string) {
		if r.Method == http.MethodDelete {
			owner, ok := h.owner(w, r, WriteCapability)
			if ok {
				catalogResult(w, http.StatusNoContent, nil, regions.remove(r.Context(), h.repository, owner, lib, asset, id))
			}
			return
		}
		var input struct {
			SubjectID string `json:"subject_id"`
		}
		owner, ok := h.catalogWrite(w, r, &input, 4<<10, "invalid subject assignment")
		if ok {
			catalogResult(w, http.StatusNoContent, nil, regions.assign(r.Context(), h.repository, owner, lib, asset, id, input.SubjectID))
		}
	}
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
	source, err := h.originalBytes(r.Context(), asset)
	if err != nil {
		http.Error(w, "stored photo could not be read safely", http.StatusUnprocessableEntity)
		return
	}
	output, err := h.faceDetector.DetectFaces(r.Context(), source)
	if err != nil {
		http.Error(w, "local face detection failed", http.StatusServiceUnavailable)
		return
	}
	if output.ImageWidth <= 0 || output.ImageHeight <= 0 {
		http.Error(w, "local face detector returned invalid image dimensions", http.StatusInternalServerError)
		return
	}
	detections, err := h.repository.ReplaceFaceDetections(r.Context(), owner, libraryID, assetID, policy.Revision, output.DetectorID, output.DetectorRev, output.Faces)
	catalogResult(w, http.StatusOK, map[string]any{"faces": detections}, err)
}

func (h *HTTPHandler) detectPetInstances(w http.ResponseWriter, r *http.Request, libraryID, assetID string) {
	var input struct {
		Revision    int64  `json:"revision"`
		ModelID     string `json:"model_id"`
		SourceJobID string `json:"source_job_id"`
	}
	owner, ok := h.catalogWrite(w, r, &input, 8<<10, "invalid pet detection request")
	if !ok {
		return
	}
	if input.Revision <= 0 || strings.TrimSpace(input.ModelID) == "" || strings.TrimSpace(input.SourceJobID) == "" {
		http.Error(w, "invalid pet detection request", http.StatusBadRequest)
		return
	}
	if err := h.repository.requireOwnedLibrary(r.Context(), owner, libraryID); err != nil {
		writeLibraryError(w, err)
		return
	}
	if err := petRegions.check(r.Context(), h.repository.db, libraryID, input.Revision); err != nil {
		writeLibraryError(w, err)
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
	result, err := h.verifiedObjects(r.Context(), asset, input.SourceJobID, input.ModelID)
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	items, err := h.repository.ReplacePetDetections(r.Context(), owner, libraryID, assetID, input.Revision, input.ModelID, result.version, input.SourceJobID, result.boxes)
	catalogResult(w, http.StatusOK, map[string]any{"detections": items}, err)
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

func (h *HTTPHandler) submitPetDetectionJob(w http.ResponseWriter, r *http.Request, libraryID, assetID string) {
	var input struct {
		OperationID string `json:"operation_id"`
	}
	owner, ok := h.catalogWrite(w, r, &input, 16<<10, "invalid pet detection job request")
	if !ok {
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
	job, err := h.submitPetJob(r.Context(), owner, asset, policy.Revision, input.OperationID)
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{
		"job_id": job.JobID, "model_id": job.ModelID, "tier": job.Tier,
		"estimated_seconds": job.EstimatedSeconds, "revision": policy.Revision,
	})
}
