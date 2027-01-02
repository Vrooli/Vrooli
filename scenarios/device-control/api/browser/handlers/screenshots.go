package handlers

import (
	"net/http"

	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/storage"
)

// ServeScreenshot handles GET /api/v1/browser/screenshots/*.
func (h *Handler) ServeScreenshot(w http.ResponseWriter, r *http.Request) {
	h.serveStoredObject(w, r, storedObjectRoute{
		MissingField: "screenshot_path",
		Unavailable:  "Screenshot storage not available",
		NotFound: func(objectName string) *APIError {
			return ErrScreenshotNotFound.WithDetails(map[string]string{"screenshot": objectName})
		},
		ReadError:   "Failed to get screenshot",
		StreamError: "Failed to stream screenshot",
		Read:        storage.StorageInterface.GetScreenshot,
	})
}

// ServeThumbnail handles GET /api/v1/browser/screenshots/thumbnail/*.
// For now, it serves the same image as the screenshot route.
func (h *Handler) ServeThumbnail(w http.ResponseWriter, r *http.Request) {
	h.ServeScreenshot(w, r)
}
