package workspace

import (
	"errors"
	"net/http"

	"brand-manager/internal/httpx"
)

var (
	errInvalidID      = errors.New("Use an identifier with 1–128 letters, digits, hyphens or underscores.")
	errRoutedTest     = errors.New("Routed tests cannot access the live workspace.")
	errRecordNotFound = errors.New("This record is unavailable. Refresh the library and check the requested ID or version.")
	errTooLarge       = errors.New("Reduce this workspace document to 64 MiB or less.")
	errBriefTooLarge  = errors.New("Shorten the review notes or guide. The review brief must fit in 24,000 bytes.")
)

func decodeDocument(w http.ResponseWriter, r *http.Request) (doc, error) {
	var b doc
	err := httpx.ReadJSON(w, r, 64<<20, &b)
	var overflow *http.MaxBytesError
	if errors.As(err, &overflow) {
		return nil, errTooLarge
	}
	if err != nil {
		return nil, invalidDocument("Send one JSON object for this workspace request.")
	}
	return b, nil
}

// Only these domain messages are safe to expose. Never send a wrapper
// containing a storage path or provider response to the browser.
var workspaceFailures = []struct {
	cause  error
	status int
	code   string
}{
	{errInvalidID, 400, "invalid_identifier"},
	{errRoutedTest, 403, "permission_denied"},
	{errRecordNotFound, 404, "not_found"},
	{errChanged, 412, "revision_conflict"},
	{errVersionConflict, 409, "version_conflict"},
	{errReviewRequired, 409, "review_required"},
	{errReviewOffline, 503, "review_unavailable"},
	{errReviewTimeout, 504, "review_timeout"},
	{errTooLarge, 413, "payload_too_large"},
	{errBriefTooLarge, 413, "payload_too_large"},
}

func writeFailure(w http.ResponseWriter, err error) {
	// A failed commit can wrap a more specific cause. Check the receipt first.
	if errors.Is(err, errSaveUnconfirmed) {
		httpx.WriteError(w, 500, "save_unconfirmed", errSaveUnconfirmed.Error())
		return
	}
	if invalid, ok := errors.AsType[invalidDocument](err); ok {
		httpx.WriteError(w, 400, "invalid_document", invalid.Error())
		return
	}
	for _, problem := range workspaceFailures {
		if errors.Is(err, problem.cause) {
			httpx.WriteError(w, problem.status, problem.code, problem.cause.Error())
			return
		}
	}
	httpx.WriteError(w, 500, "workspace_error", "Brand Manager could not access the library. Keep your edits and check library storage before retrying.")
}
