package research

import "errors"

// SourceFetchError keeps the transport outcome separate from the publisher's
// content. Never infer a browser permission or a recovery action from page text.
type SourceFetchError struct {
	Access     SourceAccessStatus
	HTTPStatus int
	Cause      error
}

func (e *SourceFetchError) Error() string { return e.Cause.Error() }
func (e *SourceFetchError) Unwrap() error { return e.Cause }

// Allow automatic public rendering only for availability failures. An attached
// browser is a separate action owned by the harness and the consenting user.
func AllowPublicRender(err error) bool {
	var failure *SourceFetchError
	if !errors.As(err, &failure) {
		return true
	}
	return failure.Access == SourceUnreachable && (failure.HTTPStatus == 0 || failure.HTTPStatus >= 500)
}
func classifyFailure(rawURL, receipt string, err error, retryable bool) *FetchFailure {
	f := &FetchFailure{URL: rawURL, ReceiptID: receipt, Code: "fetch_failed", Message: err.Error(), Retryable: retryable}
	var failure *SourceFetchError
	if errors.As(err, &failure) {
		f.Code = string(failure.Access)
		f.HTTPStatus = failure.HTTPStatus
		f.Retryable = retryable && AllowPublicRender(err)
	}
	return f
}
