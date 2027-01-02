package replay

import (
	"context"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/google/uuid"
	basevidence "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/evidence"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/services/evidence"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/storage"
)

// ExecutionArtifact is the public metadata projection for a durable execution
// artifact. The local path is intentionally kept out of this type.
type ExecutionArtifact struct {
	ArtifactID  string
	StorageURL  string
	ContentType string
	Label       string
	SizeBytes   int64
	Payload     map[string]any
}

// ArtifactCatalog is the canonical read owner for execution artifact files.
// The writer owns admission and durable bytes; this catalog owns the safe
// metadata and URL projection consumed by execution APIs.
type ArtifactCatalog struct {
	root string
}

func NewArtifactCatalog(root string) *ArtifactCatalog {
	return &ArtifactCatalog{root: strings.TrimSpace(root)}
}

func (c *ArtifactCatalog) List(ctx context.Context, executionID uuid.UUID, kind string) ([]ExecutionArtifact, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if c == nil || c.root == "" {
		return []ExecutionArtifact{}, nil
	}
	if kind != "videos" && kind != "traces" && kind != "har" {
		return nil, fmt.Errorf("unsupported execution artifact kind %q", kind)
	}
	base, err := storage.OpenAssetDirectory(c.root, executionID.String(), "artifacts", kind)
	if err != nil {
		if os.IsNotExist(err) {
			return []ExecutionArtifact{}, nil
		}
		return nil, fmt.Errorf("read artifacts directory: %w", err)
	}

	defer base.Close()
	entries, err := fs.ReadDir(base.FS(), ".")
	if err != nil {
		return nil, err
	}
	items := make([]ExecutionArtifact, 0, len(entries))
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		name := entry.Name()
		if !storage.ValidAssetPath(name) || !entry.Type().IsRegular() {
			continue
		}
		file, err := storage.OpenAssetFile(base, name)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return nil, err
		}
		contentType := AssetType(file)
		descriptor, err := evidence.DescribeReader(kind, contentType, file, evidence.DefaultPolicy())
		file.Close()
		if err != nil {
			return nil, fmt.Errorf("describe %s artifact %q: %w", kind, name, err)
		}
		assetURL := ""
		if descriptor.Access != basevidence.AccessPolicy_ACCESS_POLICY_PROTECTED_STORAGE_ONLY && !strings.EqualFold(filepath.Ext(name), ".har") {
			assetURL = fmt.Sprintf("/api/v1/browser/recordings/assets/%s/artifacts/%s/%s", executionID, kind, url.PathEscape(name))
		}
		size := descriptor.SizeBytes
		items = append(items, ExecutionArtifact{
			ArtifactID: name, StorageURL: assetURL, ContentType: contentType,
			Label: strings.TrimSuffix(name, filepath.Ext(name)), SizeBytes: size,
			Payload: map[string]any{
				"size_bytes": size, "sha256": descriptor.SHA256,
				"classification":  descriptor.Classification.String(),
				"retention_class": descriptor.Retention.String(),
				"access_policy":   descriptor.Access.String(),
				"redacted":        descriptor.Redacted,
			},
		})
	}
	return items, nil
}
