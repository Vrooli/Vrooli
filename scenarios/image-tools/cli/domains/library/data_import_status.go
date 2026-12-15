package library

import (
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/vrooli/cli-core/cliapp"
)

func photoDataImportRunEndpoint(libraryID string) string {
	return "/api/v1/library/libraries/" + url.PathEscape(libraryID) + "/data-import-runs"
}

func (h *handlers) dataImportRuns(ctx cliapp.RunContext) error {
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
	endpoint := photoDataImportRunEndpoint(ctx.Positional("library-id"))
	if query := values.Encode(); query != "" {
		endpoint += "?" + query
	}
	return h.request(ctx, http.MethodGet, endpoint, nil)
}

func (h *handlers) dataImportStatus(ctx cliapp.RunContext) error {
	endpoint := photoDataImportRunEndpoint(ctx.Positional("library-id")) + "/" + url.PathEscape(ctx.Positional("run-id"))
	return h.request(ctx, http.MethodGet, endpoint, nil)
}

func (h *handlers) dataImportCancel(ctx cliapp.RunContext) error {
	endpoint := photoDataImportRunEndpoint(ctx.Positional("library-id")) + "/" + url.PathEscape(ctx.Positional("run-id")) + "/cancel"
	return h.request(ctx, http.MethodPost, endpoint, nil)
}

func (h *handlers) dataImportAssets(ctx cliapp.RunContext) error {
	return h.requestDataImportCheckpointPage(ctx, "assets")
}

func (h *handlers) dataImportRecords(ctx cliapp.RunContext) error {
	return h.requestDataImportCheckpointPage(ctx, "records")
}

func (h *handlers) sourceStateEvidence(ctx cliapp.RunContext) error {
	endpoint := "/api/v1/library/libraries/" + url.PathEscape(ctx.Positional("library-id")) + "/assets/" + url.PathEscape(ctx.Positional("asset-id")) + "/source-state-evidence"
	return h.request(ctx, http.MethodGet, endpoint, nil)
}

func (h *handlers) requestDataImportCheckpointPage(ctx cliapp.RunContext, checkpointKind string) error {
	values := url.Values{}
	if raw := strings.TrimSpace(ctx.Flag("limit")); raw != "" {
		limit, err := strconv.Atoi(raw)
		if err != nil || limit < 1 || limit > 200 {
			return fmt.Errorf("--limit must be an integer from 1 to 200")
		}
		values.Set("limit", strconv.Itoa(limit))
	}
	if raw := strings.TrimSpace(ctx.Flag("after-sequence")); raw != "" {
		sequence, err := strconv.Atoi(raw)
		if err != nil || sequence < 0 {
			return fmt.Errorf("--after-sequence must be a non-negative integer")
		}
		values.Set("after_sequence", strconv.Itoa(sequence))
	}
	endpoint := photoDataImportRunEndpoint(ctx.Positional("library-id")) + "/" + url.PathEscape(ctx.Positional("run-id")) + "/" + checkpointKind
	if query := values.Encode(); query != "" {
		endpoint += "?" + query
	}
	return h.request(ctx, http.MethodGet, endpoint, nil)
}
