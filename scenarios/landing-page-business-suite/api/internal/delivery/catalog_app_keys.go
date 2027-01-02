package delivery

import (
	"context"
	"fmt"
)

// ListAppKeysContext returns the registered app identities for a bundle using
// the pool selected by the caller's context.
func (s *CatalogService) ListAppKeysContext(ctx context.Context, bundleKey string) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT app_key FROM download_apps WHERE bundle_key = $1`, bundleKey)
	if err != nil {
		return nil, fmt.Errorf("query download app keys: %w", err)
	}
	defer rows.Close()
	keys := make([]string, 0)
	for rows.Next() {
		var key string
		if err := rows.Scan(&key); err != nil {
			return nil, fmt.Errorf("scan download app key: %w", err)
		}
		keys = append(keys, key)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read download app keys: %w", err)
	}
	return keys, nil
}
