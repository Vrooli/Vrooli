package store

import (
	"context"
	"fmt"

	"github.com/vrooli/api-core/filerouting"
	"github.com/vrooli/api-core/storage"
)

// withRoutedConfig copies a file store onto the request's Config root. The
// callback only updates root state; each store keeps its other fields intact.
func withRoutedConfig[T any](ctx context.Context, roots *filerouting.RoutedRoots, original *T, setRoot func(*T, string)) (*T, error) {
	if roots == nil {
		return original, nil
	}
	configDir, err := roots.Pick(ctx, storage.ClassConfig)
	if err != nil {
		return nil, fmt.Errorf("resolve routed config root: %w", err)
	}
	copy := *original
	setRoot(&copy, configDir)
	return &copy, nil
}
