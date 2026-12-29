package appinstall

import (
	"context"
	"crypto/sha256"
	"encoding/hex"

	"github.com/vrooli/api-core/storage"
	"github.com/vrooli/vrooli/internal/appdata"
)

func (v view) reviewRemoval(ctx context.Context, wish Wish) (*appdata.Removal, error) {
	review, err := v.folder.data.ReviewRemoval(ctx, wish.DeleteData, wish.DeleteCopy)
	if err != nil || wish.DeleteCopy != "" {
		return review, err
	}
	review.Releases = make(map[string]string)
	visit := func(id string) error {
		if !v.folder.has(id) {
			return nil
		}
		digest, err := v.folder.reviewRelease(ctx, id)
		if err != nil {
			return err
		}
		review.Releases[id] = digest
		return nil
	}
	if wish.Release != "" {
		return review, visit(wish.Release)
	}
	return review, v.folder.walkReleases(visit, nil)
}

func (f folder) reviewRelease(ctx context.Context, id string) (string, error) {
	p, err := f.release(id)
	if err != nil {
		return "", err
	}
	tree, err := storage.TreeDigest(ctx, p.path)
	if err != nil {
		return "", err
	}
	// Release folder names use only a prefix. Bind the complete signed
	// archive identity and the bytes on disk, including local changes.
	h := sha256.New()
	h.Write([]byte(p.entry.SHA256))
	h.Write(tree[:])
	return hex.EncodeToString(h.Sum(nil)), nil
}
