package handlers

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/services/replay"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/storage"
)

// ServeRecordingAsset handles GET /api/v1/browser/recordings/assets/{executionID}/*
// Streams stored recording assets from disk.
func (h *Handler) ServeRecordingAsset(w http.ResponseWriter, r *http.Request) {
	if h.recordingsRoot == nil {
		h.respondError(w, ErrServiceUnavailable.WithMessage("Recording storage unavailable"))
		return
	}

	execIDStr := chi.URLParam(r, "executionID")
	execID, err := uuid.Parse(execIDStr)
	if err != nil {
		h.respondError(w, ErrInvalidExecutionID)
		return
	}

	remainder := chi.URLParam(r, "*")
	if strings.TrimSpace(remainder) == "" {
		h.respondError(w, ErrMissingRequiredField.WithDetails(map[string]string{"field": "asset_path"}))
		return
	}

	root, err := h.recordingsRoot.Root(r.Context())
	if err != nil {
		h.respondError(w, ErrServiceUnavailable.WithMessage("Recording storage unavailable"))
		return
	}
	file, err := replay.NewArtifactCatalog(root).OpenAsset(execID, remainder)
	switch {
	case errors.Is(err, replay.ErrPrivateAsset):
		h.respondError(w, &APIError{Status: http.StatusForbidden, Code: "PROTECTED_EVIDENCE", Message: "Raw network evidence is private"})
		return
	case errors.Is(err, storage.ErrInvalidAsset):
		h.respondError(w, ErrInvalidRequest.WithMessage("Invalid recording asset"))
		return
	case os.IsNotExist(err):
		h.respondError(w, &APIError{Status: http.StatusNotFound, Code: "ASSET_NOT_FOUND", Message: "Asset not found"})
		return
	case err != nil:
		h.respondError(w, ErrInternalServer.WithDetails(map[string]string{"operation": "read_asset"}))
		return
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		h.respondError(w, ErrInternalServer.WithDetails(map[string]string{"operation": "stat_asset"}))
		return
	}
	privateEvidence(w, replay.AssetType(file))
	http.ServeContent(w, r, filepath.Base(remainder), info.ModTime(), file)
}
