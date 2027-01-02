package fetch

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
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
	return d.transfer(ctx, rawURL, destPath, sha256.New(), 0, observe)
}

// Full transfers and valid resumed ranges share the same observed write.
// When a server ignores Range, its 200 already contains a full replacement.
func (d HTTPDownloader) transfer(ctx context.Context, url, dest string, digest hash.Hash, offset int64, observe func(int64, int64) error) (string, int64, error) {
	var requested string
	if offset > 0 {
		requested = fmt.Sprintf("bytes=%d-", offset)
	}
	response, err := requestBytes(ctx, d.Client, url, requested)
	if err != nil {
		return "", 0, err
	}
	if response.StatusCode == http.StatusRequestedRangeNotSatisfiable && offset > 0 {
		response.Body.Close()
		return d.downloadWithDigest(ctx, url, dest, observe)
	}
	defer response.Body.Close()
	mode, total := os.O_CREATE|os.O_WRONLY|os.O_TRUNC, response.ContentLength
	switch {
	case response.StatusCode == http.StatusOK:
		offset = 0
		digest.Reset()
	case response.StatusCode == http.StatusPartialContent && offset > 0:
		end, length, err := contentRange(response, offset)
		if err != nil || end != length-1 {
			return "", 0, errors.New("resume response has invalid Content-Range")
		}
		mode, total = os.O_WRONLY|os.O_APPEND, length
	default:
		return "", 0, fmt.Errorf("download %s: unexpected status %s", url, response.Status)
	}
	source := progressReader{r: response.Body, done: offset, total: total, observe: observe}
	return source.writeFile(dest, mode, digest)
}

func (pr *progressReader) writeFile(path string, mode int, digest hash.Hash) (string, int64, error) {
	f, err := corestorage.OpenFile(path, mode, 0o600)
	if err != nil {
		return "", 0, err
	}
	_, err = io.Copy(io.MultiWriter(f, digest), pr)
	if err = errors.Join(err, f.Close()); err != nil {
		return "", 0, err
	}
	if pr.total >= 0 && pr.done != pr.total {
		return "", 0, errors.New("download response did not complete asset")
	}
	return hex.EncodeToString(digest.Sum(nil)), pr.done, nil
}

type progressReader struct {
	r       io.Reader
	done    int64
	total   int64
	observe func(done, total int64) error
}

// Keep admission failures distinguishable from network failures even when the
// underlying error happens to look like a timeout or short read.
type observationError struct{ err error }

func (e *observationError) Error() string { return e.err.Error() }
func (e *observationError) Unwrap() error { return e.err }

func (pr *progressReader) Read(p []byte) (int, error) {
	n, err := pr.r.Read(p)
	if pr.total >= 0 && int64(n) > pr.total-pr.done {
		return 0, errors.New("download response exceeds declared length")
	}
	pr.done += int64(n)
	if pr.observe != nil {
		if observeErr := pr.observe(pr.done, pr.total); observeErr != nil {
			return 0, &observationError{err: observeErr}
		}
	}
	return n, err
}

// requestBytes is used by metadata probes and artifact transfers.
func requestBytes(ctx context.Context, client *http.Client, url, byteRange string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	if byteRange != "" {
		req.Header.Set("Range", byteRange)
	}
	if client == nil {
		client = http.DefaultClient
	}
	return client.Do(req)
}

func contentRange(resp *http.Response, offset int64) (int64, int64, error) {
	value := resp.Header.Get("Content-Range")
	var start, end, total int64
	_, err := fmt.Sscanf(value, "bytes %d-%d/%d", &start, &end, &total)
	if err != nil || value != fmt.Sprintf("bytes %d-%d/%d", start, end, total) || start != offset || end < start || total <= end || (resp.ContentLength >= 0 && resp.ContentLength != end-start+1) {
		return 0, 0, errors.New("invalid Content-Range")
	}
	return end, total, nil
}

// An absent, compressed or inaccurate Content-Length cannot bypass the
// streaming limit. One extra byte distinguishes a full buffer from overflow.
func readBounded(resp *http.Response, limit int64, tooLarge error) ([]byte, error) {
	if resp.ContentLength > limit {
		return nil, tooLarge
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if int64(len(body)) > limit {
		return nil, tooLarge
	}
	return body, err
}
