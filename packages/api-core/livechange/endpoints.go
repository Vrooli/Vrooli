package livechange

import (
	"net/http"

	"github.com/vrooli/api-core/endpoints"
	"github.com/vrooli/vrooli/packages/proto/gen/go/live-change/v1/livechangev1connect"
)

// Endpoints returns the canonical descriptor for the shared WatchChanges
// Connect procedure. The transport is the generated Connect procedure only;
// there is no REST alias.
func Endpoints() []endpoints.EndpointDescriptor {
	return []endpoints.EndpointDescriptor{{
		ID:          "live_changes",
		Path:        livechangev1connect.ChangeFeedServiceWatchChangesProcedure,
		Method:      http.MethodPost,
		Summary:     "Watch for the next committed dataset change",
		Description: "Long-polls the authenticated scope's opaque dataset cursor and returns the changed cursor or the same cursor after the hold window.",
		Category:    "operations",
	}}
}
