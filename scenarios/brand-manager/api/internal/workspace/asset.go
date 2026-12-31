package workspace

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

func (s *store) assetRoot() string {
	if base := strings.TrimSpace(os.Getenv("ASSETS_PATH")); base != "" {
		return base
	}
	return filepath.Join(s.root, "assets")
}

func (s *store) openAsset(ctx context.Context, id string) (*os.File, string, error) {
	var brand, name, mime string
	if err := s.db.QueryRowContext(ctx, "SELECT brand_id,filename,mime_type FROM assets WHERE id=?", id).Scan(&brand, &name, &mime); err != nil {
		return nil, "", recordError(err)
	}
	if !validID.MatchString(brand) || filepath.Base(name) != name || !strings.HasPrefix(mime, "image/") {
		return nil, "", fs.ErrInvalid
	}
	file, err := os.Open(filepath.Join(s.assetRoot(), brand, name))
	if err != nil {
		return nil, "", recordError(err)
	}
	return file, mime, nil
}
