package aisearch

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	pkg "github.com/vrooli/ai-go/search"
)

// NewLocalPreview indexes the app's own public component names in memory.
// It has no inventory client, credentials, embedder, vector DB or route crawler.
// Search uses the normal keyword fallback. Reindex plans against an empty
// collection and refuses writes before allocating a job.
func NewLocalPreview(repoRoot string) (*Service, error) {
	root, err := os.OpenRoot(filepath.Join(repoRoot, "scenarios", "ui-health", "ui", "src"))
	if err != nil {
		return nil, err
	}
	defer root.Close()
	var components componentInventory
	err = fs.WalkDir(root.FS(), ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		if !d.Type().IsRegular() || !strings.HasSuffix(path, ".tsx") || strings.Contains(path, ".test.") || strings.Contains(path, ".spec.") {
			return nil
		}
		name := strings.TrimSuffix(d.Name(), ".tsx")
		if name == "" || name[0] < 'A' || name[0] > 'Z' {
			return nil
		}
		if len(components) >= 2048 {
			return errors.New("local component inventory is too large")
		}
		kind := "SURFACE_KIND_COMPONENT"
		if strings.HasSuffix(name, "Page") {
			kind = "SURFACE_KIND_PAGE"
		}
		components = append(components, SurfaceRecord{Scenario: "ui-health", Kind: kind, DisplayName: name, FilePath: "ui/src/" + path})
		return nil
	})
	if err != nil {
		return nil, err
	}
	if len(components) == 0 {
		return nil, errors.New("local component inventory is missing")
	}
	binding := pkg.NewDenseBinding(surfaceKind, idPrefix, emptyInventory{}, newSurfaceSource(components))
	service := pkg.NewService(pkg.ServiceOptions{TextFallback: surfaceTextFallback(components), Reconciler: pkg.NewReconciler(nil, []pkg.SourceBinding{binding}, 1)})
	return &Service{svc: service}, nil
}

type componentInventory []SurfaceRecord

func (componentInventory) ListScenarios(context.Context) ([]string, error) {
	return []string{"ui-health"}, nil
}
func (items componentInventory) Discover(_ context.Context, scenario string) ([]SurfaceRecord, error) {
	if scenario != "ui-health" {
		return nil, errors.New("outside isolated application")
	}
	return items, nil
}

// An empty, unavailable collection is sufficient to compute a first-index
// plan. Every mutation and dense query is explicitly unavailable.
type emptyInventory struct{}

var errPreview = errors.New("local inventory supports planning only")

func (emptyInventory) ScrollIDs(context.Context) (map[string]pkg.ScrollItem, error) { return nil, nil }
func (emptyInventory) CountPoints(context.Context) (int, error)                     { return 0, nil }
func (emptyInventory) Available(context.Context) bool                               { return false }
func (emptyInventory) EnsureCollection(context.Context, pkg.CollectionSpec) error   { return errPreview }
func (emptyInventory) Upsert(context.Context, pkg.Point) error                      { return errPreview }
func (emptyInventory) SetPayload(context.Context, string, map[string]any) error     { return errPreview }
func (emptyInventory) BatchDelete(context.Context, []string) error                  { return errPreview }
func (emptyInventory) Query(context.Context, pkg.HybridQuery) ([]pkg.SearchResult, error) {
	return nil, errPreview
}
