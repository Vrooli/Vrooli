package fetch

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"time"

	corestorage "github.com/vrooli/api-core/storage"
)

type resumableDigestDownloader interface {
	downloadResumableWithDigest(context.Context, string, string, string, func(int64, int64) error) (string, int64, error)
}

// Retry only bounded, transient transport failures for pinned assets; the
// same staged bytes are rehashed and admitted again before any append.
func retryPinnedDownload(ctx context.Context, downloader resumableDigestDownloader, url, dest, expected string, observe func(int64, int64) error) (string, int64, error) {
	for attempt := 0; ; attempt++ {
		sum, size, err := downloader.downloadResumableWithDigest(ctx, url, dest, expected, observe)
		if err == nil {
			return sum, size, nil
		}
		var observed *observationError
		var network net.Error
		transient := errors.Is(err, io.ErrUnexpectedEOF) || (errors.As(err, &network) && network.Timeout())
		if attempt >= 2 || ctx.Err() != nil || errors.As(err, &observed) || !transient {
			return "", 0, err
		}
		timer := time.NewTimer(time.Duration(attempt+1) * 250 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			return "", 0, ctx.Err()
		case <-timer.C:
		}
	}
}

// Resume only immutable, SHA-256-pinned assets. Existing bytes are hashed and
// accounted before appending; publication still verifies the complete digest.
func (d HTTPDownloader) downloadResumableWithDigest(ctx context.Context, rawURL, dest, expected string, observe func(int64, int64) error) (string, int64, error) {
	if !ValidSHA256(expected) {
		return "", 0, errors.New("resumable download requires a SHA-256 pin")
	}
	info, err := os.Lstat(dest)
	if errors.Is(err, os.ErrNotExist) {
		return d.downloadWithDigest(ctx, rawURL, dest, observe)
	}
	if err != nil {
		return "", 0, err
	}
	if !info.Mode().IsRegular() {
		return "", 0, errors.New("resumable asset must be a regular file")
	}
	f, err := os.Open(dest)
	if err != nil {
		return "", 0, err
	}
	hash := sha256.New()
	existing, copyErr := io.Copy(hash, contextReader{ctx, f})
	closeErr := f.Close()
	if err = errors.Join(copyErr, closeErr); err != nil {
		return "", 0, err
	}
	if existing != info.Size() {
		return "", 0, errors.New("resumable asset changed while hashing")
	}
	if observe != nil {
		if err := observe(existing, -1); err != nil {
			return "", 0, &observationError{err: err}
		}
	}
	current := hex.EncodeToString(hash.Sum(nil))
	if strings.EqualFold(current, expected) {
		return current, existing, nil
	}
	if existing == 0 {
		return d.downloadWithDigest(ctx, rawURL, dest, observe)
	}
	client := d.Client
	if client == nil {
		client = http.DefaultClient
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return "", 0, err
	}
	req.Header.Set("Range", fmt.Sprintf("bytes=%d-", existing))
	resp, err := client.Do(req)
	if err != nil {
		return "", 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusRequestedRangeNotSatisfiable {
		_ = resp.Body.Close()
		return d.downloadWithDigest(ctx, rawURL, dest, observe)
	}
	if resp.StatusCode == http.StatusOK { // Server ignored Range; discard the prefix before writing.
		_ = resp.Body.Close()
		return d.downloadWithDigest(ctx, rawURL, dest, observe)
	}
	if resp.StatusCode != http.StatusPartialContent {
		return "", 0, fmt.Errorf("resume %s: unexpected status %s", rawURL, resp.Status)
	}
	var start, end, total int64
	contentRange := resp.Header.Get("Content-Range")
	n, err := fmt.Sscanf(contentRange, "bytes %d-%d/%d", &start, &end, &total)
	if err != nil || n != 3 || contentRange != fmt.Sprintf("bytes %d-%d/%d", start, end, total) || start != existing || end < start || total <= end || (resp.ContentLength >= 0 && resp.ContentLength != end-start+1) {
		return "", 0, errors.New("resume response has invalid Content-Range")
	}
	out, err := corestorage.OpenFile(dest, os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return "", 0, err
	}
	source := &progressReader{r: resp.Body, done: existing, total: total, observe: observe}
	appended, copyErr := io.Copy(io.MultiWriter(out, hash), source)
	closeErr = out.Close()
	if err = errors.Join(copyErr, closeErr); err != nil {
		return "", 0, err
	}
	if appended != end-start+1 || existing+appended != total {
		return "", 0, errors.New("resume response did not complete asset")
	}
	return hex.EncodeToString(hash.Sum(nil)), existing + appended, nil
}
