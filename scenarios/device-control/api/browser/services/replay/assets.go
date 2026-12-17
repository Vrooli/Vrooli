package replay

import (
	"errors"
	"io"
	"mime"
	"os"
	"path/filepath"
	"strings"

	"github.com/google/uuid"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/storage"
)

var (
	ErrPrivateAsset = errors.New("raw evidence is restricted")
)

// OpenAsset exposes exactly the media and archive entries in the execution
// catalog. Result files, workflow inputs and raw network logs stay private.
func (c *ArtifactCatalog) OpenAsset(id uuid.UUID, name string) (*os.File, error) {
	if !storage.ValidAssetPath(name) {
		return nil, storage.ErrInvalidAsset
	}
	parts := strings.Split(name, "/")
	if strings.EqualFold(filepath.Ext(name), ".har") || len(parts) > 1 && strings.EqualFold(parts[1], "har") {
		return nil, ErrPrivateAsset
	}
	switch {
	case len(parts) == 3 && parts[0] == "artifacts" && (parts[1] == "videos" || parts[1] == "traces"):
	case len(parts) == 1 || len(parts) == 2 && parts[0] == "screenshots":
		switch strings.ToLower(filepath.Ext(name)) {
		case ".png", ".jpeg", ".jpg", ".webp":
		default:
			return nil, storage.ErrInvalidAsset
		}
	default:
		return nil, storage.ErrInvalidAsset
	}
	root, err := storage.OpenAssetDirectory(c.root, append([]string{id.String()}, parts[:len(parts)-1]...)...)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	return storage.OpenAssetFile(root, parts[len(parts)-1])
}

// AssetType never consumes the stream used for a range read or a checksum.
func AssetType(file *os.File) string {
	if known := mime.TypeByExtension(filepath.Ext(file.Name())); known != "" {
		return known
	}
	return storage.SniffContentType(io.NewSectionReader(file, 0, 512))
}
