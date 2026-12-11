// Package catalog owns the embedded model-forge recipe vocabulary.
package catalog

import (
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/vrooli/vrooli/packages/modelvariant"
)

//go:embed recipes/*.json
var embedded embed.FS

// LoadEmbedded returns the reviewed recipe catalog shipped with the resource.
func LoadEmbedded() (modelvariant.Catalog, error) {
	return loadFS(embedded, "recipes")
}

// LoadFile loads an operator-supplied catalog. A custom catalog must still pass
// the same validation as the embedded one; it is an explicit replacement, not a
// silent merge.
func LoadFile(path string) (modelvariant.Catalog, error) {
	body, err := os.ReadFile(path)
	if err != nil {
		return modelvariant.Catalog{}, fmt.Errorf("read recipe catalog: %w", err)
	}
	var catalog modelvariant.Catalog
	if err := json.Unmarshal(body, &catalog); err != nil {
		return modelvariant.Catalog{}, fmt.Errorf("decode recipe catalog: %w", err)
	}
	if err := modelvariant.ValidateCatalog(catalog); err != nil {
		return modelvariant.Catalog{}, err
	}
	return catalog, nil
}

func loadFS(fsys fs.FS, dir string) (modelvariant.Catalog, error) {
	entries, err := fs.ReadDir(fsys, dir)
	if err != nil {
		return modelvariant.Catalog{}, err
	}
	catalog := modelvariant.Catalog{Schema: modelvariant.CatalogSchema, Recipes: map[string]modelvariant.Recipe{}}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		names = append(names, entry.Name())
	}
	sort.Strings(names)
	for _, name := range names {
		body, err := fs.ReadFile(fsys, filepath.ToSlash(filepath.Join(dir, name)))
		if err != nil {
			return modelvariant.Catalog{}, err
		}
		var recipe modelvariant.Recipe
		if err := json.Unmarshal(body, &recipe); err != nil {
			return modelvariant.Catalog{}, fmt.Errorf("decode %s: %w", name, err)
		}
		if _, exists := catalog.Recipes[recipe.ID]; exists {
			return modelvariant.Catalog{}, fmt.Errorf("duplicate recipe id %q", recipe.ID)
		}
		catalog.Recipes[recipe.ID] = recipe
	}
	if err := modelvariant.ValidateCatalog(catalog); err != nil {
		return modelvariant.Catalog{}, err
	}
	return catalog, nil
}
