package drafts

import (
	"context"
	"path/filepath"

	"github.com/vrooli/api-core/blobstore"
	"github.com/vrooli/api-core/filerouting"
	"github.com/vrooli/api-core/storage"
)

// NewRoutedAttachmentStore resolves each operation against the request's
// leased test roots, refusing to fall back to primary storage in test mode.
func NewRoutedAttachmentStore(repo AttachmentRepository, roots *filerouting.RoutedRoots) *AttachmentStore {
	return &AttachmentStore{Repository: repo, Blobs: func(ctx context.Context) (blobstore.BlobStore, error) {
		root, err := roots.PickRequired(ctx, storage.ClassData)
		if err != nil {
			return nil, err
		}
		return blobstore.NewFilesystemBlobStore(filepath.Join(root, "outgoing-attachments")), nil
	}, RecordWrite: roots.RecordWrite}
}
