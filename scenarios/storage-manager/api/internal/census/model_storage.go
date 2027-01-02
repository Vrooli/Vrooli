package census

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// ModelStorageSample is a small allocation projection within the existing
// census snapshot. It never contributes to the broad census byte totals.
type ModelStorageSample struct {
	ObservedAt time.Time         `json:"observed_at"`
	Roots      []ModelRootSample `json:"roots"`
}

type ModelRootSample struct {
	ID             string `json:"id"`
	Path           string `json:"path,omitempty"`
	CanonicalPath  string `json:"canonical_path,omitempty"`
	Status         string `json:"status"`
	AllocatedBytes *int64 `json:"allocated_bytes,omitempty"`
}

// PreviousModelStorage projects the newest earlier model sample from recent
// census snapshots. At most eight snapshots are inspected to bound this
// lookup across older reports and duplicate samples written during caching.
func (s *SnapshotStore) PreviousModelStorage(ctx context.Context, root string, before time.Time) (*ModelStorageSample, error) {
	if s == nil {
		return nil, nil
	}
	var payload string
	err := s.db.QueryRowContext(ctx, `
		SELECT json_extract(report_json, '$.model_storage')
		FROM (
			SELECT report_json, observed_at FROM census_snapshots
			WHERE root = ? ORDER BY observed_at DESC LIMIT 8
		) AS recent
		WHERE julianday(json_extract(report_json, '$.model_storage.observed_at')) < julianday(?)
		ORDER BY observed_at DESC LIMIT 1`,
		root, before.UTC().Format(time.RFC3339Nano)).Scan(&payload)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read previous model storage observation: %w", err)
	}
	var previous ModelStorageSample
	if err := json.Unmarshal([]byte(payload), &previous); err != nil {
		return nil, fmt.Errorf("decode previous model storage observation: %w", err)
	}
	return &previous, nil
}
