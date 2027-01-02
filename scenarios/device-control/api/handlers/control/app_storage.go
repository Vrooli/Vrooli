package control

import (
	"net/http"
	"os"
	"strings"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/appstorage"
)

// appStorageCatalog returns the current known-application storage catalog:
// the embedded declarations merged with the optional operator overlay named by
// DEVICE_CONTROL_APP_STORAGE_CATALOG. The resolver is cached per overlay path
// and re-reads the file when its signature changes, so an operator can update
// the declaration without restarting the API. An invalid overlay returns an
// explicit conflict with the last-good generation instead of a stale catalog.
func (h *handler) appStorageCatalog(w http.ResponseWriter, _ *http.Request) {
	overlayPath := strings.TrimSpace(os.Getenv("DEVICE_CONTROL_APP_STORAGE_CATALOG"))
	h.storageMu.Lock()
	if !h.storageLoaded || overlayPath != h.storagePath {
		resolver, err := appstorage.LoadResolver(overlayPath)
		if err != nil {
			h.storageMu.Unlock()
			writeError(w, http.StatusConflict, "app_storage_catalog_invalid", err.Error())
			return
		}
		h.storageResolver = resolver
		h.storagePath = overlayPath
		h.storageLoaded = true
	}
	resolver := h.storageResolver
	h.storageMu.Unlock()
	snapshot, err := resolver.Snapshot()
	if err != nil {
		write(w, http.StatusConflict, map[string]any{
			"status":       "failed",
			"code":         "app_storage_catalog_invalid",
			"message":      err.Error(),
			"source":       snapshot.Source,
			"overlay_path": snapshot.OverlayPath,
			"generation":   snapshot.Generation,
			"loaded_at":    snapshot.LoadedAt,
		})
		return
	}
	write(w, http.StatusOK, snapshot)
}
