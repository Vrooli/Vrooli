package fetch

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net"
	"os"
	"strings"
	"time"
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
		if attempt >= 2 || ctx.Err() != nil || !isTransferInterruption(err) {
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

func isTransferInterruption(err error) bool {
	var network net.Error
	var observed *observationError
	return !errors.As(err, &observed) && (errors.Is(err, io.ErrUnexpectedEOF) || (errors.As(err, &network) && network.Timeout()))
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
	hash := sha256.New()
	existing, err := hashInto(ctx, dest, hash)
	if err != nil {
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
	return d.transfer(ctx, rawURL, dest, hash, existing, observe)
}
