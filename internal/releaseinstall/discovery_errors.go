package releaseinstall

import (
	"context"
	"errors"
	"fmt"
)

// Sentinels for metadata-only release discovery. Callers classify failures with
// errors.Is; diagnostic context remains in the wrapped cause and is never
// returned to UI callers.
var (
	ErrReleaseNotPublished         = errors.New("no release is published at the configured release location")
	ErrReleaseIncomplete           = errors.New("the release is incomplete or could not be verified")
	ErrReleaseUnsupported          = errors.New("the release does not support this target or setup profile")
	ErrReleaseUnreachable          = errors.New("the release location could not be reached")
	ErrReleaseStale                = errors.New("the release does not match the requested fixed tag")
	ErrReleaseMalformed            = errors.New("the release metadata is malformed")
	ErrReleaseAuthorityUnavailable = errors.New("the compiled release authority is unavailable")
	ErrReleaseNoStable             = errors.New("the release is not an exact clean stable build")
	ErrReleaseSourceInvalid        = errors.New("the configured release source is invalid")
	ErrReleaseInvalidInput         = errors.New("the release check input is invalid")
)

func discoveryError(sentinel, cause error) error {
	if cause == nil {
		return sentinel
	}
	return fmt.Errorf("%w: %w", sentinel, cause)
}

// discoveryFetchError turns bounded-downloader causes into discovery outcomes.
// The first manifest (SHA256SUMS) being absent means the location has no
// published release; any later absent or unreadable asset means the release is
// incomplete. Genuine transport/status failures stay unreachable, and
// cancellation is preserved unchanged.
func discoveryFetchError(firstManifest bool, err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	var status *HTTPStatusError
	if errors.As(err, &status) {
		switch status.StatusCode {
		case 404, 410:
			if firstManifest {
				return discoveryError(ErrReleaseNotPublished, err)
			}
			return discoveryError(ErrReleaseIncomplete, err)
		default:
			return discoveryError(ErrReleaseUnreachable, err)
		}
	}
	if errors.Is(err, ErrDownloadTooLarge) {
		return discoveryError(ErrReleaseIncomplete, err)
	}
	var downloadErr *DownloadError
	if errors.As(err, &downloadErr) {
		return discoveryError(ErrReleaseUnreachable, err)
	}
	return discoveryError(ErrReleaseIncomplete, err)
}
