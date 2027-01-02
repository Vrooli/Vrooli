package library

import (
	"fmt"
	"net/http"
	"net/url"

	"github.com/vrooli/cli-core/cliapp"
)

func libraryEndpoint(ctx cliapp.RunContext, name string) string {
	return "/api/v1/library/libraries/" + url.PathEscape(ctx.Positional("library-id")) + "/" + name
}
func (h *handlers) summary(ctx cliapp.RunContext) error {
	return h.request(ctx, http.MethodGet, libraryEndpoint(ctx, "summary"), nil)
}
func (h *handlers) analysis(ctx cliapp.RunContext) error {
	return h.request(ctx, http.MethodGet, libraryEndpoint(ctx, "analysis"), nil)
}
func (h *handlers) controlAnalysis(ctx cliapp.RunContext) error {
	action := ctx.Positional("action")
	switch action {
	case "pause", "resume", "retry":
		return h.request(ctx, http.MethodPost, libraryEndpoint(ctx, "analysis"), map[string]string{"action": action})
	default:
		return fmt.Errorf("action must be pause, resume or retry")
	}
}
func (h *handlers) thumbnailCacheStatus(ctx cliapp.RunContext) error {
	return h.request(ctx, http.MethodGet, libraryEndpoint(ctx, "thumbnail-cache"), nil)
}
