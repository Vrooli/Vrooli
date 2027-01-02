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
	return h.transferPage(ctx, photoDataExportEndpoint(ctx.Positional("library-id")), "cursor")
}

func (h *handlers) dataExportShow(ctx cliapp.RunContext) error {
	endpoint := photoDataExportEndpoint(ctx.Positional("library-id")) + "/" + url.PathEscape(ctx.Positional("run-id"))
	return h.request(ctx, http.MethodGet, endpoint, nil)
}

func (h *handlers) dataExportItems(ctx cliapp.RunContext) error {
	return h.transferPage(ctx, photoDataExportEndpoint(ctx.Positional("library-id"))+"/"+url.PathEscape(ctx.Positional("run-id"))+"/items", "cursor")
}

func (h *handlers) dataExportDelete(ctx cliapp.RunContext) error {
	endpoint := photoDataExportEndpoint(ctx.Positional("library-id")) + "/" + url.PathEscape(ctx.Positional("run-id"))
	return h.request(ctx, http.MethodDelete, endpoint, nil)
}

// Snapshot and run history pages take an opaque cursor. Checkpoint pages
// take the last observed sequence. Never send one in place of the other.
func (h *handlers) transferPage(ctx cliapp.RunContext, endpoint, position string) error {
	values := url.Values{}
	if raw := strings.TrimSpace(ctx.Flag("limit")); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > 200 {
			return fmt.Errorf("--limit must be an integer from 1 to 200")
		}
		values.Set("limit", strconv.Itoa(n))
	}
	if raw := strings.TrimSpace(ctx.Flag(position)); raw != "" {
		if position == "after-sequence" {
			n, err := strconv.Atoi(raw)
			if err != nil || n < 0 {
				return fmt.Errorf("--after-sequence must be a non-negative integer")
			}
			values.Set("after_sequence", strconv.Itoa(n))
		} else {
			values.Set("cursor", raw)
		}
	}
	if len(values) > 0 {
		endpoint += "?" + values.Encode()
	}
	return h.request(ctx, http.MethodGet, endpoint, nil)
}
