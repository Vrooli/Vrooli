package releaseinstall

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

const downloadAttempts = 3

// ErrDownloadTooLarge means a bounded fetch exceeded its reviewed byte limit.
var ErrDownloadTooLarge = errors.New("download exceeds its reviewed size")

// HTTPStatusError preserves the non-2xx response status and location for
// callers that distinguish missing releases from transport failures.
type HTTPStatusError struct {
	URL        string
	StatusCode int
}

func (e *HTTPStatusError) Error() string {
	return fmt.Sprintf("download %s: HTTP %d", e.URL, e.StatusCode)
}

// DownloadError wraps a transport or local-write failure while preserving the
// original cause for errors.Is/As and diagnostics.
type DownloadError struct {
	URL string
	Err error
}

func (e *DownloadError) Error() string {
	return fmt.Sprintf("download %s: %v", e.URL, e.Err)
}

func (e *DownloadError) Unwrap() error { return e.Err }

// DownloadFunc fetches one release asset to a local file.
type DownloadFunc func(assetURL, destination string) error

func joinReleaseURL(baseURL, asset string) string {
	return strings.TrimRight(baseURL, "/") + "/" + url.PathEscape(asset)
}

// defaultDownload mirrors the installer curl behavior: bounded timeouts, a few
// retries on transient failures, and no acceptance of non-2xx responses.
func defaultDownload(assetURL, destination string) error {
	return download(context.Background(), assetURL, destination, 0)
}

func download(ctx context.Context, assetURL, destination string, limit int64) error {
	client := &http.Client{Timeout: 5 * time.Minute}
	if limit > 0 {
		client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
			if req.URL.Scheme != "https" || req.URL.User != nil || len(via) >= 10 {
				return http.ErrUseLastResponse
			}
			return nil
		}
	}
	var lastErr error
	for attempt := 0; attempt < downloadAttempts; attempt++ {
		if attempt > 0 {
			select {
			case <-time.After(time.Second):
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, assetURL, nil)
		if err != nil {
			return &DownloadError{URL: assetURL, Err: err}
		}
		resp, err := client.Do(req)
		if err != nil {
			lastErr = &DownloadError{URL: assetURL, Err: err}
			continue
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			resp.Body.Close()
			lastErr = &HTTPStatusError{URL: assetURL, StatusCode: resp.StatusCode}
			if resp.StatusCode >= 400 && resp.StatusCode < 500 {
				return lastErr
			}
			continue
		}
		body := io.Reader(resp.Body)
		if limit > 0 {
			if resp.ContentLength > limit {
				resp.Body.Close()
				return ErrDownloadTooLarge
			}
			body = io.LimitReader(body, limit+1)
		}
		if err := writeResponse(body, destination); err != nil {
			resp.Body.Close()
			lastErr = &DownloadError{URL: assetURL, Err: err}
			continue
		}
		resp.Body.Close()
		if limit > 0 {
			if stat, err := os.Stat(destination); err != nil || stat.Size() > limit {
				return ErrDownloadTooLarge
			}
		}
		return nil
	}
	return lastErr
}

func writeResponse(body io.Reader, destination string) error {
	file, err := os.Create(destination)
	if err != nil {
		return err
	}
	if _, err := io.Copy(file, body); err != nil {
		file.Close()
		_ = os.Remove(destination)
		return err
	}
	if err := file.Close(); err != nil {
		_ = os.Remove(destination)
		return err
	}
	return nil
}
