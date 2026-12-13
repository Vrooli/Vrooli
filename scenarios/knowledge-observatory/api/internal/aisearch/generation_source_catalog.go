package aisearch

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"strings"

	apidb "github.com/vrooli/api-core/database"
)

// SourceInventory stores body-free source identity and content hashes for one
// immutable generation. A saved generation manifest cannot later be changed.
type SourceInventory interface {
	LoadGenerationSourceInventory(context.Context, string) (map[string]string, error)
	SaveGenerationSourceInventory(context.Context, string, map[string]string) error
	LoadGenerationSourceExclusions(context.Context, string) ([]SourceExclusion, error)
	SaveGenerationSourceExclusions(context.Context, string, []SourceExclusion) error
}

// SQLiteGenerationSourceInventory persists KO-owned source hashes in its
// routed database, separately from the shared generation record adapter.
type SQLiteGenerationSourceInventory struct{ db *apidb.RoutedDB }

func NewSQLiteGenerationSourceInventory(db *apidb.RoutedDB) (*SQLiteGenerationSourceInventory, error) {
	if db == nil {
		return nil, errors.New("aisearch: routed database is required for source inventory")
	}
	return &SQLiteGenerationSourceInventory{db: db}, nil
}

func (c *SQLiteGenerationSourceInventory) LoadGenerationSourceInventory(ctx context.Context, generationID string) (map[string]string, error) {
	if c == nil || c.db == nil {
		return nil, errors.New("aisearch: source inventory is not configured")
	}
	generationID = strings.TrimSpace(generationID)
	if generationID == "" {
		return nil, errors.New("aisearch: generation ID is required for source inventory")
	}
	rows, err := c.db.QueryContext(ctx, "SELECT source_id, content_hash FROM ko_qdrant_generation_source_inventory WHERE generation_id = ? ORDER BY source_id", generationID)
	if err != nil {
		return nil, fmt.Errorf("load generation source inventory: %w", err)
	}
	defer rows.Close()
	inventory := make(map[string]string)
	for rows.Next() {
		var id, hash string
		if err := rows.Scan(&id, &hash); err != nil {
			return nil, fmt.Errorf("scan generation source inventory: %w", err)
		}
		inventory[id] = hash
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate generation source inventory: %w", err)
	}
	return inventory, nil
}

func (c *SQLiteGenerationSourceInventory) SaveGenerationSourceInventory(ctx context.Context, generationID string, inventory map[string]string) error {
	if c == nil || c.db == nil {
		return errors.New("aisearch: source inventory is not configured")
	}
	generationID = strings.TrimSpace(generationID)
	if generationID == "" {
		return errors.New("aisearch: generation ID is required for source inventory")
	}
	if err := c.validateDocumentManifest(ctx, generationID, inventory); err != nil {
		return err
	}
	ids := make([]string, 0, len(inventory))
	for id, hash := range inventory {
		if strings.TrimSpace(id) == "" || strings.TrimSpace(hash) == "" {
			return errors.New("aisearch: source inventory IDs and hashes are required")
		}
		ids = append(ids, id)
	}
	sort.Strings(ids)
	tx, err := c.db.BeginTx(ctx, &sql.TxOptions{})
	if err != nil {
		return fmt.Errorf("begin generation source inventory save: %w", err)
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx, "SELECT source_id, content_hash FROM ko_qdrant_generation_source_inventory WHERE generation_id = ? ORDER BY source_id", generationID)
	if err != nil {
		return fmt.Errorf("check generation source inventory: %w", err)
	}
	existing := make(map[string]string)
	for rows.Next() {
		var id, hash string
		if err := rows.Scan(&id, &hash); err != nil {
			rows.Close()
			return fmt.Errorf("scan existing source inventory: %w", err)
		}
		existing[id] = hash
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return fmt.Errorf("iterate existing source inventory: %w", err)
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("close existing source inventory: %w", err)
	}
	if len(existing) != 0 {
		if len(existing) != len(inventory) {
			return fmt.Errorf("source inventory for generation %q is immutable", generationID)
		}
		for id, hash := range inventory {
			if existing[id] != hash {
				return fmt.Errorf("source inventory for generation %q is immutable", generationID)
			}
		}
		return nil
	}
	stmt, err := tx.PrepareContext(ctx, "INSERT INTO ko_qdrant_generation_source_inventory (generation_id, source_id, content_hash) VALUES (?, ?, ?)")
	if err != nil {
		return fmt.Errorf("prepare generation source inventory: %w", err)
	}
	defer stmt.Close()
	for _, id := range ids {
		if _, err := stmt.ExecContext(ctx, generationID, id, inventory[id]); err != nil {
			return fmt.Errorf("save source inventory item %q: %w", id, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit generation source inventory: %w", err)
	}
	return nil
}

// LoadGenerationSourceExclusions returns the body-free, immutable accepted
// absence manifest retained for one generation.
func (c *SQLiteGenerationSourceInventory) LoadGenerationSourceExclusions(ctx context.Context, generationID string) ([]SourceExclusion, error) {
	if c == nil || c.db == nil {
		return nil, errors.New("aisearch: source inventory is not configured")
	}
	generationID = strings.TrimSpace(generationID)
	if generationID == "" {
		return nil, errors.New("aisearch: generation ID is required for source exclusions")
	}
	rows, err := c.db.QueryContext(ctx, "SELECT scenario, source_path, maturity, reason FROM ko_qdrant_generation_source_exclusions WHERE generation_id = ? ORDER BY scenario, source_path", generationID)
	if err != nil {
		return nil, fmt.Errorf("load generation source exclusions: %w", err)
	}
	defer rows.Close()
	var exclusions []SourceExclusion
	for rows.Next() {
		var exclusion SourceExclusion
		if err := rows.Scan(&exclusion.Scenario, &exclusion.Path, &exclusion.Maturity, &exclusion.Reason); err != nil {
			return nil, fmt.Errorf("scan generation source exclusion: %w", err)
		}
		exclusions = append(exclusions, exclusion)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate generation source exclusions: %w", err)
	}
	return exclusions, nil
}

// SaveGenerationSourceExclusions records an immutable accepted absence
// manifest. Repeating the same manifest is idempotent; changing a generation's
// exclusions is rejected.
func (c *SQLiteGenerationSourceInventory) SaveGenerationSourceExclusions(ctx context.Context, generationID string, exclusions []SourceExclusion) error {
	if c == nil || c.db == nil {
		return errors.New("aisearch: source inventory is not configured")
	}
	generationID = strings.TrimSpace(generationID)
	if generationID == "" {
		return errors.New("aisearch: generation ID is required for source exclusions")
	}
	ordered := cloneExclusions(exclusions)
	sort.Slice(ordered, func(i, j int) bool {
		if ordered[i].Scenario != ordered[j].Scenario {
			return ordered[i].Scenario < ordered[j].Scenario
		}
		return ordered[i].Path < ordered[j].Path
	})
	for _, exclusion := range ordered {
		if strings.TrimSpace(exclusion.Scenario) == "" || strings.TrimSpace(exclusion.Path) == "" || strings.TrimSpace(exclusion.Maturity) == "" || strings.TrimSpace(exclusion.Reason) == "" {
			return errors.New("aisearch: source exclusion fields are required")
		}
	}
	if err := c.validateExclusionManifest(ctx, generationID, ordered); err != nil {
		return err
	}
	got, err := c.LoadGenerationSourceExclusions(ctx, generationID)
	if err != nil {
		return err
	}
	if len(got) != 0 {
		if len(got) != len(ordered) {
			return fmt.Errorf("source exclusions for generation %q are immutable", generationID)
		}
		for n := range got {
			if got[n] != ordered[n] {
				return fmt.Errorf("source exclusions for generation %q are immutable", generationID)
			}
		}
		return nil
	}
	if len(ordered) == 0 {
		return nil
	}
	tx, err := c.db.BeginTx(ctx, &sql.TxOptions{})
	if err != nil {
		return fmt.Errorf("begin generation source exclusions save: %w", err)
	}
	defer tx.Rollback()
	stmt, err := tx.PrepareContext(ctx, "INSERT INTO ko_qdrant_generation_source_exclusions (generation_id, scenario, source_path, maturity, reason) VALUES (?, ?, ?, ?, ?)")
	if err != nil {
		return fmt.Errorf("prepare generation source exclusions: %w", err)
	}
	defer stmt.Close()
	for _, exclusion := range ordered {
		if _, err := stmt.ExecContext(ctx, generationID, exclusion.Scenario, exclusion.Path, exclusion.Maturity, exclusion.Reason); err != nil {
			return fmt.Errorf("save generation source exclusion %q: %w", exclusion.Path, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit generation source exclusions: %w", err)
	}
	return nil
}

func (c *SQLiteGenerationSourceInventory) validateDocumentManifest(ctx context.Context, generationID string, inventory map[string]string) error {
	var expectedDigest sql.NullString
	var expectedCount sql.NullInt64
	if err := c.db.QueryRowContext(ctx,
		"SELECT json_extract(record_json, '$.metadata.sourceDigest'), json_extract(record_json, '$.metadata.sourceCount') FROM ko_qdrant_generation_catalog WHERE generation_id = ?", generationID,
	).Scan(&expectedDigest, &expectedCount); err != nil {
		return fmt.Errorf("read generation source seal: %w", err)
	}
	count := int64(0)
	if expectedCount.Valid {
		count = expectedCount.Int64
	}
	if !expectedDigest.Valid || expectedDigest.String != inventoryDigest(inventory) || count != int64(len(inventory)) {
		return fmt.Errorf("source inventory for generation %q does not match sealed metadata", generationID)
	}
	return nil
}

func (c *SQLiteGenerationSourceInventory) validateExclusionManifest(ctx context.Context, generationID string, exclusions []SourceExclusion) error {
	var expectedDigest sql.NullString
	var expectedCount sql.NullInt64
	if err := c.db.QueryRowContext(ctx,
		"SELECT json_extract(record_json, '$.metadata.sourceExclusionDigest'), json_extract(record_json, '$.metadata.excludedSourceCount') FROM ko_qdrant_generation_catalog WHERE generation_id = ?", generationID,
	).Scan(&expectedDigest, &expectedCount); err != nil {
		return fmt.Errorf("read generation exclusion seal: %w", err)
	}
	count := int64(0)
	if expectedCount.Valid {
		count = expectedCount.Int64
	}
	if !expectedDigest.Valid || expectedDigest.String == "" || expectedDigest.String != snapshotExclusionDigest(exclusions) || count != int64(len(exclusions)) {
		return fmt.Errorf("source exclusions for generation %q do not match sealed metadata", generationID)
	}
	return nil
}
