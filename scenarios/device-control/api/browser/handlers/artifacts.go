package handlers

import (
	"net/http"

	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/storage"
)

// ServeArtifact handles GET /api/v1/browser/artifacts/*
func (h *Handler) ServeArtifact(w http.ResponseWriter, r *http.Request) {
	h.serveStoredObject(w, r, storedObjectRoute{
		MissingField: "artifact_path",
		Unavailable:  "Artifact storage not available",
		NotFound: func(objectName string) *APIError {
			return ErrArtifactNotFound.WithDetails(map[string]string{"artifact": objectName})
		},
		ReadError:   "Failed to get artifact",
		StreamError: "Failed to stream artifact",
		Read:        storage.StorageInterface.GetArtifact,
	})
}
