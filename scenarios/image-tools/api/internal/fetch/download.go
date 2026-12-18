package fetch

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"

	corestorage "github.com/vrooli/api-core/storage"
)

// Downloader fetches a remote artifact to a local path. It is a seam so a catalog
// installer is testable without network access; the production implementation is
// HTTPDownloader. emit reports byte progress (total may be -1 if unknown).
type Downloader interface {
	Download(ctx context.Context, rawURL, destPath string, emit func(done, total int64)) error
}

// ObservedDownloader can stop a streaming write before the next response chunk
// is persisted when an admission owner cannot extend its peak.
type ObservedDownloader interface {
	DownloadObserved(ctx context.Context, rawURL, destPath string, observe func(done, total int64) error) error
}

// HTTPDownloader is the production Downloader: a streaming HTTP GET.
type HTTPDownloader struct {
	Client *http.Client
}

type digestDownloader interface {
	downloadWithDigest(ctx context.Context, rawURL, destPath string, observe func(done, total int64) error) (string, int64, error)
}

// Download streams rawURL to destPath, reporting byte progress.
func (d HTTPDownloader) Download(ctx context.Context, rawURL, destPath string, emit func(done, total int64)) error {
	return d.DownloadObserved(ctx, rawURL, destPath, func(done, total int64) error {
		if emit != nil {
			emit(done, total)
		}
		return nil
	})
}

func (d HTTPDownloader) DownloadObserved(ctx context.Context, rawURL, destPath string, observe func(done, total int64) error) error {
	_, _, err := d.downloadWithDigest(ctx, rawURL, destPath, observe)
	return err
}

// downloadWithDigest hashes the exact bytes written after each disk observation.
func (d HTTPDownloader) downloadWithDigest(ctx context.Context, rawURL, destPath string, observe func(done, total int64) error) (string, int64, error) {
	client := d.Client
	if client == nil {
		client = http.DefaultClient
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return "", 0, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", 0, fmt.Errorf("download %s: unexpected status %s", rawURL, resp.Status)
	}

	f, err := corestorage.OpenFile(destPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return "", 0, err
	}
	hash := sha256.New()
	source := &progressReader{r: resp.Body, total: resp.ContentLength, observe: observe}
	written, err := io.Copy(io.MultiWriter(f, hash), source)
	if err = errors.Join(err, f.Close()); err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(hash.Sum(nil)), written, nil
}

type progressReader struct {
	r       io.Reader
	done    int64
	total   int64
	emit    func(done, total int64)
	observe func(done, total int64) error
}

// Keep admission failures distinguishable from network failures even when the
// underlying error happens to look like a timeout or short read.
type observationError struct{ err error }

func (e *observationError) Error() string { return e.err.Error() }
func (e *observationError) Unwrap() error { return e.err }

func (pr *progressReader) Read(p []byte) (int, error) {
	n, err := pr.r.Read(p)
	pr.done += int64(n)
	if pr.observe != nil {
		if observeErr := pr.observe(pr.done, pr.total); observeErr != nil {
			return 0, &observationError{err: observeErr}
		}
	} else if pr.emit != nil {
		pr.emit(pr.done, pr.total)
	}
	return n, err
}
