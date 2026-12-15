package library

import (
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/vrooli/cli-core/cliapp"
)

func thumbnailIndexEndpoint(libraryID string) string {
	return "/api/v1/library/libraries/" + url.PathEscape(libraryID) + "/thumbnail-index"
}

func (h *handlers) thumbnailIndex(ctx cliapp.RunContext) error {
	return h.request(ctx, http.MethodPost, thumbnailIndexEndpoint(ctx.Positional("library-id")), map[string]any{})
}

func (h *handlers) thumbnailIndexes(ctx cliapp.RunContext) error {
	values := url.Values{}
	for _, name := range []string{"limit", "cursor"} {
		if value := strings.TrimSpace(ctx.Flag(name)); value != "" {
			values.Set(name, value)
		}
	}
	endpoint := thumbnailIndexEndpoint(ctx.Positional("library-id"))
	if encoded := values.Encode(); encoded != "" {
		endpoint += "?" + encoded
	}
	return h.request(ctx, http.MethodGet, endpoint, nil)
}

func (h *handlers) thumbnailIndexShow(ctx cliapp.RunContext) error {
	endpoint := thumbnailIndexEndpoint(ctx.Positional("library-id")) + "/" + url.PathEscape(ctx.Positional("run-id"))
	return h.request(ctx, http.MethodGet, endpoint, nil)
}

func (h *handlers) thumbnailIndexItems(ctx cliapp.RunContext) error {
	values := url.Values{}
	if raw := strings.TrimSpace(ctx.Flag("limit")); raw != "" {
		limit, err := strconv.Atoi(raw)
		if err != nil || limit < 1 || limit > 200 {
			return fmt.Errorf("--limit must be an integer from 1 to 200")
		}
		values.Set("limit", strconv.Itoa(limit))
	}
	for _, name := range []string{"cursor", "state"} {
		if value := strings.TrimSpace(ctx.Flag(name)); value != "" {
			values.Set(name, value)
		}
	}
	if state := values.Get("state"); state != "" && state != "pending" && state != "processing" && state != "ready" && state != "failed" && state != "cancelled" {
		return fmt.Errorf("--state must be pending, processing, ready, failed, or cancelled")
	}
	endpoint := thumbnailIndexEndpoint(ctx.Positional("library-id")) + "/" + url.PathEscape(ctx.Positional("run-id")) + "/items"
	if encoded := values.Encode(); encoded != "" {
		endpoint += "?" + encoded
	}
	return h.request(ctx, http.MethodGet, endpoint, nil)
}

func (h *handlers) thumbnailIndexAction(ctx cliapp.RunContext, action string) error {
	endpoint := thumbnailIndexEndpoint(ctx.Positional("library-id")) + "/" + url.PathEscape(ctx.Positional("run-id")) + "/" + action
	return h.request(ctx, http.MethodPost, endpoint, map[string]any{})
}

func (h *handlers) thumbnailIndexRetry(ctx cliapp.RunContext) error {
	return h.thumbnailIndexAction(ctx, "retry")
}

func (h *handlers) thumbnailIndexPause(ctx cliapp.RunContext) error {
	return h.thumbnailIndexAction(ctx, "pause")
}

func (h *handlers) thumbnailIndexResume(ctx cliapp.RunContext) error {
	return h.thumbnailIndexAction(ctx, "resume")
}

func (h *handlers) thumbnailIndexCancel(ctx cliapp.RunContext) error {
	return h.thumbnailIndexAction(ctx, "cancel")
}

func (h *handlers) thumbnailCacheStatus(ctx cliapp.RunContext) error {
	endpoint := "/api/v1/library/libraries/" + url.PathEscape(ctx.Positional("library-id")) + "/thumbnail-cache"
	return h.request(ctx, http.MethodGet, endpoint, nil)
}
