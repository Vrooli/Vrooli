package channelmanager

import (
	"context"
	"net/http"
	"strings"

	"channel-manager/integrations/assetstudio"
	"channel-manager/integrations/contentdesk"
	"channel-manager/internal/module"

	"github.com/vrooli/api-core/endpoints"
)

var releasedAssetEndpoints = []module.EndpointDescriptor{
	{ID: "channel_manager_released_asset", Path: "/api/v1/released-asset", Method: http.MethodGet, Summary: "Search released media or verify one Asset Studio reference", Category: "channel-manager", Response: &module.Schema{Type: "object"}, RESTException: endpoints.BrowserRESTException("The composer reads released metadata from Asset Studio without transferring artifact bytes.")},
	{ID: "channel_manager_content_drafts", Path: "/api/v1/content-drafts", Method: http.MethodGet, Summary: "Browse Content Desk captions or read a saved revision by draft ID", Category: "channel-manager", Response: &module.Schema{Type: "object"}, RESTException: endpoints.BrowserRESTException("The composer reads draft previews and the selected current revision without granting approval.")},
}

func (h *api) releasedAsset(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if id := strings.TrimSpace(r.URL.Query().Get("id")); id != "" {
		if h.assets != nil {
			ref, err := h.assets.ResolveReleasedAsset(r.Context(), id)
			if err == nil && ref.ID == id {
				// Procedural producer notes belong in provenance, not the caption.
				if !ref.AI {
					ref.Disclosure = ""
				}
				writeJSON(w, http.StatusOK, ref)
				return
			}
		}
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "Asset Studio could not confirm this release. Check the ID and connection."})
		return
	}
	if c, ok := h.assets.(interface {
		SearchReleased(context.Context, string) ([]assetstudio.Reference, error)
	}); ok {
		refs, err := c.SearchReleased(r.Context(), strings.TrimSpace(r.URL.Query().Get("q")))
		if err == nil {
			writeJSON(w, http.StatusOK, map[string]any{"items": refs})
			return
		}
	}
	writeJSON(w, http.StatusBadGateway, map[string]string{"error": "Could not search Asset Studio. Check the connection or enter a release ID."})
}

func (h *api) contentDrafts(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if c, ok := h.deliverer.(interface {
		Drafts(context.Context, string) ([]contentdesk.Draft, error)
	}); ok {
		drafts, err := c.Drafts(r.Context(), strings.TrimSpace(r.URL.Query().Get("id")))
		if err == nil {
			writeJSON(w, http.StatusOK, map[string]any{"items": drafts})
			return
		}
	}
	writeJSON(w, http.StatusBadGateway, map[string]string{"error": "Could not load saved drafts. Check Content Desk and try again."})
}
