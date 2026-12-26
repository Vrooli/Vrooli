package library

import (
	"net/http"
	"net/url"

	"github.com/vrooli/cli-core/cliapp"
)

func photoDataImportRunEndpoint(libraryID string) string {
	return "/api/v1/library/libraries/" + url.PathEscape(libraryID) + "/data-import-runs"
}

func (h *handlers) dataImportRuns(ctx cliapp.RunContext) error {
	return h.transferPage(ctx, photoDataImportRunEndpoint(ctx.Positional("library-id")), "cursor")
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
	endpoint := photoDataImportRunEndpoint(ctx.Positional("library-id")) + "/" + url.PathEscape(ctx.Positional("run-id")) + "/" + checkpointKind
	return h.transferPage(ctx, endpoint, "after-sequence")
}
