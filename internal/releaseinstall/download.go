package releaseinstall

import (
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

const downloadAttempts = 3

// DownloadFunc fetches one release asset to a local file.
type DownloadFunc func(assetURL, destination string) error

func joinReleaseURL(baseURL, asset string) string {
	return strings.TrimRight(baseURL, "/") + "/" + url.PathEscape(asset)
}

// defaultDownload mirrors the installer curl behavior: bounded timeouts, a few
// retries on transient failures, and no acceptance of non-2xx responses.
func defaultDownload(assetURL, destination string) error {
	client := &http.Client{Timeout: 5 * time.Minute}
	var lastErr error
	for attempt := 0; attempt < downloadAttempts; attempt++ {
		if attempt > 0 {
			time.Sleep(time.Second)
		}
		req, err := http.NewRequest(http.MethodGet, assetURL, nil)
		if err != nil {
			return fmt.Errorf("download %s: %w", assetURL, err)
		}
		resp, err := client.Do(req)
		if err != nil {
			lastErr = fmt.Errorf("download %s: %w", assetURL, err)
			continue
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			resp.Body.Close()
			lastErr = fmt.Errorf("download %s: HTTP %d", assetURL, resp.StatusCode)
			if resp.StatusCode >= 400 && resp.StatusCode < 500 {
				return lastErr
			}
			continue
		}
		if err := writeResponse(resp.Body, destination); err != nil {
			resp.Body.Close()
			lastErr = fmt.Errorf("download %s: %w", assetURL, err)
			continue
		}
		resp.Body.Close()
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
