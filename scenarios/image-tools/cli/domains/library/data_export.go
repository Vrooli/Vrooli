package library

import (
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/vrooli/cli-core/cliapp"
)

func photoDataExportEndpoint(libraryID string) string {
	return "/api/v1/library/libraries/" + url.PathEscape(libraryID) + "/data-exports"
}

func (h *handlers) dataExportSnapshot(ctx cliapp.RunContext) error {
	return h.request(ctx, http.MethodPost, photoDataExportEndpoint(ctx.Positional("library-id")), map[string]any{})
}

func (h *handlers) dataExportSnapshots(ctx cliapp.RunContext) error {
	values := url.Values{}
	if raw := strings.TrimSpace(ctx.Flag("limit")); raw != "" {
		limit, err := strconv.Atoi(raw)
		if err != nil || limit < 1 || limit > 200 {
			return fmt.Errorf("--limit must be an integer from 1 to 200")
		}
		values.Set("limit", strconv.Itoa(limit))
	}
	if cursor := strings.TrimSpace(ctx.Flag("cursor")); cursor != "" {
		values.Set("cursor", cursor)
	}
	endpoint := photoDataExportEndpoint(ctx.Positional("library-id"))
	if encoded := values.Encode(); encoded != "" {
		endpoint += "?" + encoded
	}
	return h.request(ctx, http.MethodGet, endpoint, nil)
}

func (h *handlers) dataExportShow(ctx cliapp.RunContext) error {
	endpoint := photoDataExportEndpoint(ctx.Positional("library-id")) + "/" + url.PathEscape(ctx.Positional("run-id"))
	return h.request(ctx, http.MethodGet, endpoint, nil)
}

func (h *handlers) dataExportItems(ctx cliapp.RunContext) error {
	values := url.Values{}
	if raw := strings.TrimSpace(ctx.Flag("limit")); raw != "" {
		limit, err := strconv.Atoi(raw)
		if err != nil || limit < 1 || limit > 200 {
			return fmt.Errorf("--limit must be an integer from 1 to 200")
		}
		values.Set("limit", strconv.Itoa(limit))
	}
	if cursor := strings.TrimSpace(ctx.Flag("cursor")); cursor != "" {
		values.Set("cursor", cursor)
	}
	endpoint := photoDataExportEndpoint(ctx.Positional("library-id")) + "/" + url.PathEscape(ctx.Positional("run-id")) + "/items"
	if encoded := values.Encode(); encoded != "" {
		endpoint += "?" + encoded
	}
	return h.request(ctx, http.MethodGet, endpoint, nil)
}

func (h *handlers) dataExportDelete(ctx cliapp.RunContext) error {
	endpoint := photoDataExportEndpoint(ctx.Positional("library-id")) + "/" + url.PathEscape(ctx.Positional("run-id"))
	return h.request(ctx, http.MethodDelete, endpoint, nil)
}
