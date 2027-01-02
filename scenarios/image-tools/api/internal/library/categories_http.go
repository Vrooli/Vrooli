package library

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"

	"github.com/google/uuid"

	"image-tools/internal/opid"
	"image-tools/internal/photocategories"
)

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
	catalogResult(w, http.StatusOK, map[string]any{"suggestions": items, "imported_evidence": imported, "imported_evidence_truncated": truncated}, err)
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
	catalogResult(w, http.StatusOK, map[string]any{"override": override}, err)
}

func (h *HTTPHandler) setCategoryOverride(w http.ResponseWriter, r *http.Request, libraryID, assetID string) {
	var input struct {
		Categories []string `json:"categories"`
	}
	owner, ok := h.catalogWrite(w, r, &input, 16<<10, "invalid category override request")
	if !ok {
		return
	}
	if input.Categories == nil {
		http.Error(w, "invalid category override request", http.StatusBadRequest)
		return
	}
	override, err := h.repository.SetCategoryOverride(r.Context(), owner, libraryID, assetID, input.Categories)
	catalogResult(w, http.StatusOK, map[string]any{"override": override}, err)
}

func (h *HTTPHandler) clearCategoryOverride(w http.ResponseWriter, r *http.Request, libraryID, assetID string) {
	owner, ok := h.owner(w, r, WriteCapability)
	if !ok {
		return
	}
	catalogResult(w, http.StatusNoContent, nil, h.repository.ClearCategoryOverride(r.Context(), owner, libraryID, assetID))
}

func (h *HTTPHandler) batchSetCategoryOverrides(w http.ResponseWriter, r *http.Request, libraryID string) {
	var input struct {
		AssetIDs   []string `json:"asset_ids"`
		Categories []string `json:"categories"`
	}
	owner, ok := h.catalogWrite(w, r, &input, 32<<10, "invalid batch category override request")
	if !ok {
		return
	}
	if input.AssetIDs == nil || input.Categories == nil {
		http.Error(w, "invalid batch category override request", http.StatusBadRequest)
		return
	}
	count, err := h.repository.BatchSetCategoryOverrides(r.Context(), owner, libraryID, input.AssetIDs, input.Categories)
	catalogResult(w, http.StatusOK, map[string]int{"updated_count": count}, err)
}

func (h *HTTPHandler) batchClearCategoryOverrides(w http.ResponseWriter, r *http.Request, libraryID string) {
	var input struct {
		AssetIDs []string `json:"asset_ids"`
	}
	owner, ok := h.catalogWrite(w, r, &input, 32<<10, "invalid batch category override clear request")
	if !ok {
		return
	}
	count, err := h.repository.BatchClearCategoryOverrides(r.Context(), owner, libraryID, input.AssetIDs)
	catalogResult(w, http.StatusOK, map[string]int{"cleared_count": count}, err)
}

func (h *HTTPHandler) saveCategorySuggestions(w http.ResponseWriter, r *http.Request, libraryID, assetID string) {
	var input struct {
		ModelID     string `json:"model_id"`
		SourceJobID string `json:"source_job_id"`
	}
	owner, ok := h.catalogWrite(w, r, &input, 16<<10, "invalid category suggestions request")
	if !ok {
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
	evidence, err := h.categoryEvidence(r.Context(), provenance.ResultRef)
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	items, err := h.repository.SaveCategorySuggestions(r.Context(), owner, libraryID, assetID, input.ModelID, input.SourceJobID, provenance, evidence)
	catalogResult(w, http.StatusCreated, map[string]any{"suggestions": items}, err)
}

func (h *HTTPHandler) submitCategorySuggestion(w http.ResponseWriter, r *http.Request, libraryID, assetID string) {
	var input struct {
		OperationID string `json:"operation_id"`
	}
	owner, ok := h.catalogWrite(w, r, &input, 16<<10, "invalid category suggestion job request")
	if !ok {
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
	job, err := h.jobSubmitter.SubmitStoredAIJob(r.Context(), asset.BlobRef, input.OperationID, opid.Tagging, "qwen3-vl-4b")
	if err != nil {
		http.Error(w, fmt.Sprintf("could not start local category suggestion: %v", err), http.StatusServiceUnavailable)
		return
	}
	writeJSON(w, http.StatusAccepted, job)
}

func (h *HTTPHandler) reviewCategorySuggestion(w http.ResponseWriter, r *http.Request, libraryID, assetID, suggestionID string) {
	var input struct {
		ReviewState string `json:"review_state"`
	}
	owner, ok := h.catalogWrite(w, r, &input, 4<<10, "invalid category review request")
	if !ok {
		return
	}
	item, err := h.repository.ReviewCategorySuggestion(r.Context(), owner, libraryID, assetID, suggestionID, input.ReviewState)
	catalogResult(w, http.StatusOK, map[string]any{"suggestion": item}, err)
}

func (h *HTTPHandler) categoryEvidence(ctx context.Context, ref string) (map[string][]string, error) {
	result, _, err := h.blobs.Get(ctx, ref)
	if err != nil {
		return nil, ErrNotFound
	}
	defer result.Close()
	var tagged struct {
		Tags []struct {
			Tag string `json:"tag"`
		} `json:"tags"`
	}
	if err := json.NewDecoder(io.LimitReader(result, 64<<10)).Decode(&tagged); err != nil {
		return nil, ErrInvalid
	}
	labels := make([]string, 0, len(tagged.Tags))
	for _, taggedItem := range tagged.Tags {
		labels = append(labels, taggedItem.Tag)
	}
	evidence := photocategories.EvidenceFromLabels(labels)
	if len(evidence) == 0 {
		return nil, ErrInvalid
	}
	return evidence, nil
}
