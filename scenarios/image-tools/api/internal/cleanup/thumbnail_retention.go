package cleanup

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"image-tools/internal/storage"

	"github.com/vrooli/api-core/retention"
	corestorage "github.com/vrooli/api-core/storage"
)

// ThumbnailBudget loads the declared age and byte bounds for rebuildable photo
// derivatives. Unlike job outputs, thumbnail eligibility is filesystem age at
// the file level because the content-addressed cache has no one-to-one job row.
func ThumbnailBudget(manifestPath string) (retention.Budget, error) {
	specs, err := retention.LoadSpecs(retention.ScenarioConfig{ManifestPath: manifestPath})
	if err != nil {
		return retention.Budget{}, err
	}
	for _, spec := range specs {
		if spec.Budget.Name != ThumbnailBudgetName {
			continue
		}
		if !spec.Budget.HasAgeBound() || !spec.Budget.HasByteBound() {
			return retention.Budget{}, fmt.Errorf("%s requires age and byte bounds", ThumbnailBudgetName)
		}
		return spec.Budget, nil
	}
	return retention.Budget{}, fmt.Errorf("%s retention declaration is required", ThumbnailBudgetName)
}

// ThumbnailRetention prunes whole versioned thumbnail files through api-core's
// bounded directory pruner. Entry depth two selects <version>/<digest>.jpg,
// leaving each version namespace intact while reclaiming individual objects.
type ThumbnailRetention struct {
	Store *storage.Store
	Now   func() time.Time
}

func (t ThumbnailRetention) Prune(ctx context.Context, budget retention.Budget) (retention.Result, error) {
	if t.Store == nil {
		return retention.Result{Budget: budget.Name, Incomplete: true}, errors.New("thumbnail retention: blob store is required")
	}
	probe, err := t.Store.PathForKeyContext(ctx, thumbnailProbeKey)
	if err != nil {
		return retention.Result{Budget: budget.Name, Incomplete: true}, fmt.Errorf("thumbnail retention: resolve cache root: %w", err)
	}
	root := filepath.Dir(probe)
	removeBlob := func(path string, _ func() error) error {
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		rel = strings.TrimSuffix(rel, ".meta")
		if !strings.HasSuffix(rel, ".jpg") || strings.HasPrefix(rel, "../") {
			return fmt.Errorf("thumbnail retention: refusing unexpected cache entry %q", rel)
		}
		// BlobStore.Delete also removes the MIME sidecar. The pruner may see
		// both files as entries, so repeated deletion of the same blob is safe.
		return t.Store.Delete(ctx, "out/photo-thumbnails/"+rel)
	}
	pruner, err := retention.NewDirectoryPruner(retention.DirectoryConfig{
		Path: root, EntryDepth: 2, MaxItems: 5000,
		MaxDeleteFraction: 0.25, Now: t.Now, RemoveHook: removeBlob,
	})
	if err != nil {
		return retention.Result{Budget: budget.Name, Incomplete: true}, err
	}
	return pruner.Prune(ctx, budget)
}

type thumbnailCycleReceipt struct {
	Owner         string           `json:"owner"`
	Entry         string           `json:"entry"`
	CycleTime     time.Time        `json:"cycle_time"`
	MaxAgeSeconds int64            `json:"max_age_seconds"`
	MaxBytes      int64            `json:"max_bytes"`
	Result        retention.Result `json:"result"`
	Error         string           `json:"error,omitempty"`
}

func recordThumbnailReceipt(namespace string, at time.Time, budget retention.Budget, result retention.Result, cycleErr error) error {
	path, err := retention.EnforcementReceiptPath(namespace)
	if err != nil {
		return err
	}
	detail := thumbnailCycleReceipt{
		Owner: namespace, Entry: ThumbnailBudgetName, CycleTime: at,
		MaxAgeSeconds: int64(budget.MaxAge / time.Second), MaxBytes: budget.MaxBytes, Result: result,
	}
	if cycleErr != nil {
		detail.Error = cycleErr.Error()
	} else if result.OverBudget(budget) {
		detail.Error = fmt.Sprintf("photo thumbnails over budget after cycle: used %d of %d bytes", result.After.Bytes, budget.MaxBytes)
	} else if result.Incomplete {
		detail.Error = "photo thumbnail retention incomplete; backlog remains"
	}
	data, err := json.MarshalIndent(detail, "", "  ")
	if err != nil {
		return err
	}
	return corestorage.WriteFileAtomic(filepath.Join(filepath.Dir(path), thumbnailCycleReceiptName), append(data, '\n'), corestorage.DefaultFilePerm)
}
