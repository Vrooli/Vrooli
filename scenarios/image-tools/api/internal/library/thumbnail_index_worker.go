package library

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image/jpeg"
	"io"
	"time"

	"github.com/disintegration/imaging"
	imageStorage "image-tools/internal/storage"
)

// ThumbnailIndexer performs durable, leased work for one library-owned run.
// The payload crossing the jobs boundary is only the opaque run ID.
type ThumbnailIndexer struct {
	repository ThumbnailIndexRepository
	blobs      *imageStorage.Store
	guard      imageStorage.Guard
}

func NewThumbnailIndexer(repository ThumbnailIndexRepository, blobs *imageStorage.Store, guard imageStorage.Guard) *ThumbnailIndexer {
	return &ThumbnailIndexer{repository: repository, blobs: blobs, guard: guard}
}

func (w *ThumbnailIndexer) Run(ctx context.Context, runID string, emit func(int, string)) error {
	if w == nil || w.repository == nil || w.blobs == nil {
		return fmt.Errorf("thumbnail index worker is unavailable")
	}
	if emit == nil {
		emit = func(int, string) {}
	}
	if _, err := w.repository.GetThumbnailIndexRunInternal(ctx, runID); err != nil {
		return err
	}
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		claim, done, err := w.repository.ClaimThumbnailIndexItem(ctx, runID)
		if err != nil {
			return err
		}
		if done {
			return nil
		}
		if claim == nil {
			// Another live lease owns the remaining work. Wait for its checkpoint
			// or expiry instead of spinning or prematurely finalizing the job.
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(500 * time.Millisecond):
				continue
			}
		}
		if err := ctx.Err(); err != nil {
			_ = w.repository.ReleaseThumbnailIndexClaim(context.Background(), *claim)
			return err
		}
		ready, size, failure := w.makeThumbnail(ctx, *claim)
		if err := ctx.Err(); err != nil {
			current, statusErr := w.repository.GetThumbnailIndexRunInternal(context.Background(), runID)
			if statusErr == nil && current.Status == "canceling" {
				_ = w.repository.FinishThumbnailIndexItem(context.Background(), *claim, false, 0, "cancelled")
			} else {
				_ = w.repository.ReleaseThumbnailIndexClaim(context.Background(), *claim)
			}
			return err
		}
		if err := w.repository.FinishThumbnailIndexItem(ctx, *claim, ready, size, failure); err != nil && !errors.Is(err, ErrStaleThumbnailIndexLease) {
			return err
		}
		updated, err := w.repository.GetThumbnailIndexRunInternal(ctx, runID)
		if err != nil {
			return err
		}
		progress := 100
		if updated.Total > 0 {
			completed := updated.Ready + updated.Failed + updated.Cancelled
			progress = completed * 100 / updated.Total
		}
		emit(progress, fmt.Sprintf("thumbnails %d/%d; %d failed", updated.Ready+updated.Failed+updated.Cancelled, updated.Total, updated.Failed))
	}
}

func (w *ThumbnailIndexer) makeThumbnail(ctx context.Context, claim ThumbnailIndexClaim) (bool, int64, string) {
	if claim.ExpectedSHA256 == "" || claim.BlobRef == "" || claim.SpecVersion != photoThumbnailSpec {
		return false, 0, "asset_changed"
	}
	key := photoThumbnailKey(claim.ExpectedSHA256)
	if data, ok := readPhotoThumbnailFromStore(ctx, w.blobs, key); ok {
		return true, int64(len(data)), ""
	}
	select {
	case photoThumbnailDecodeSlots <- struct{}{}:
		defer func() { <-photoThumbnailDecodeSlots }()
	case <-ctx.Done():
		return false, 0, "cancelled"
	}
	original, _, err := w.blobs.Get(ctx, claim.BlobRef)
	if err != nil {
		return false, 0, "source_unavailable"
	}
	inspected, inspectErr := w.guard.Inspect(original)
	closeErr := original.Close()
	if inspectErr != nil || closeErr != nil {
		return false, 0, "source_invalid"
	}
	digest := sha256.Sum256(inspected.Bytes)
	if hex.EncodeToString(digest[:]) != claim.ExpectedSHA256 {
		return false, 0, "asset_changed"
	}
	img, err := imaging.Decode(bytes.NewReader(inspected.Bytes), imaging.AutoOrientation(true))
	if err != nil {
		return false, 0, "decode_failed"
	}
	thumbnail := imaging.Fit(img, photoThumbnailSize, photoThumbnailSize, imaging.Lanczos)
	var encoded bytes.Buffer
	if err := jpeg.Encode(&encoded, thumbnail, &jpeg.Options{Quality: photoThumbnailJPEGQuality}); err != nil || encoded.Len() == 0 || encoded.Len() > photoThumbnailMaxBytes {
		return false, 0, "encode_failed"
	}
	data := encoded.Bytes()
	if err := w.blobs.Put(ctx, key, bytes.NewReader(data), "image/jpeg"); err != nil {
		return false, 0, "cache_write_failed"
	}
	return true, int64(len(data)), ""
}

func readPhotoThumbnailFromStore(ctx context.Context, blobs *imageStorage.Store, key string) ([]byte, bool) {
	reader, mimeType, err := blobs.Get(ctx, key)
	if err != nil || mimeType != "image/jpeg" {
		if reader != nil {
			_ = reader.Close()
		}
		return nil, false
	}
	defer reader.Close()
	data, err := io.ReadAll(io.LimitReader(reader, photoThumbnailMaxBytes+1))
	if err != nil || len(data) == 0 || len(data) > photoThumbnailMaxBytes || !validPhotoThumbnail(data) {
		return nil, false
	}
	return data, true
}
