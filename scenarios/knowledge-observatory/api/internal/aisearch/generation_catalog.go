package aisearch

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	search "github.com/vrooli/ai-go/search"
	apidb "github.com/vrooli/api-core/database"
)

// SQLiteGenerationCatalog persists ai-go generation records in KO's routed
// SQLite database. The adapter never owns database construction or routing.
type SQLiteGenerationCatalog struct {
	db *apidb.RoutedDB
}

var _ search.GenerationCatalog = (*SQLiteGenerationCatalog)(nil)

// NewSQLiteGenerationCatalog binds the catalog to KO's existing routed DB.
func NewSQLiteGenerationCatalog(db *apidb.RoutedDB) (*SQLiteGenerationCatalog, error) {
	if db == nil {
		return nil, errors.New("aisearch: routed database is required for generation catalog")
	}
	return &SQLiteGenerationCatalog{db: db}, nil
}

func (c *SQLiteGenerationCatalog) ListGenerationRecords(ctx context.Context, namespace, alias string) ([]search.GenerationRecord, error) {
	if c == nil || c.db == nil {
		return nil, errors.New("aisearch: generation catalog is not configured")
	}
	namespace, alias = strings.TrimSpace(namespace), strings.TrimSpace(alias)
	if namespace == "" || alias == "" {
		return nil, errors.New("aisearch: generation catalog namespace and alias are required")
	}
	rows, err := c.db.QueryContext(ctx,
		"SELECT record_json FROM ko_qdrant_generation_catalog "+
			"WHERE namespace = ? AND alias_name = ? ORDER BY created_at, generation_id", namespace, alias)
	if err != nil {
		return nil, fmt.Errorf("list Qdrant generation records: %w", err)
	}
	defer rows.Close()

	var records []search.GenerationRecord
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return nil, fmt.Errorf("scan Qdrant generation record: %w", err)
		}
		var record search.GenerationRecord
		if err := json.Unmarshal([]byte(raw), &record); err != nil {
			return nil, fmt.Errorf("decode Qdrant generation record: %w", err)
		}
		records = append(records, record)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate Qdrant generation records: %w", err)
	}
	return records, nil
}

func (c *SQLiteGenerationCatalog) SaveGenerationRecord(ctx context.Context, record search.GenerationRecord) error {
	if c == nil || c.db == nil {
		return errors.New("aisearch: generation catalog is not configured")
	}
	if err := normalizeGenerationRecord(&record); err != nil {
		return err
	}
	encoded, err := json.Marshal(record)
	if err != nil {
		return fmt.Errorf("encode Qdrant generation record: %w", err)
	}
	metadata := record.Metadata
	createdAt := metadata.CreatedAt.UTC().Format(time.RFC3339Nano)
	updatedAt := record.UpdatedAt.UTC().Format(time.RFC3339Nano)
	tx, err := c.db.BeginTx(ctx, &sql.TxOptions{})
	if err != nil {
		return fmt.Errorf("begin Qdrant generation catalog save: %w", err)
	}
	defer tx.Rollback()

	// A restored alias can make a retired generation active while the formerly
	// active candidate is still cataloged active until rollback cleanup. Retire
	// that displaced row in the same transaction so the active uniqueness
	// constraint remains true throughout supported rollback recovery.
	if record.State == search.GenerationStateActive {
		var activeID, activeJSON string
		query := "SELECT generation_id, record_json FROM ko_qdrant_generation_catalog " +
			"WHERE namespace = ? AND alias_name = ? AND state = 'active' LIMIT 1"
		err := tx.QueryRowContext(ctx, query, metadata.Namespace, metadata.Alias).Scan(&activeID, &activeJSON)
		if err != nil && err != sql.ErrNoRows {
			return fmt.Errorf("find active Qdrant generation: %w", err)
		}
		if err == nil && activeID != metadata.ID {
			var displaced search.GenerationRecord
			if decodeErr := json.Unmarshal([]byte(activeJSON), &displaced); decodeErr != nil {
				return fmt.Errorf("decode displaced active Qdrant generation %q: %w", activeID, decodeErr)
			}
			displaced.State = search.GenerationStateRetired
			displaced.UpdatedAt = record.UpdatedAt
			displacedJSON, marshalErr := json.Marshal(displaced)
			if marshalErr != nil {
				return fmt.Errorf("encode displaced active Qdrant generation %q: %w", activeID, marshalErr)
			}
			if _, err := tx.ExecContext(ctx,
				"UPDATE ko_qdrant_generation_catalog SET state = ?, updated_at = ?, record_json = ? "+
					"WHERE generation_id = ? AND state = 'active'",
				string(displaced.State), updatedAt, string(displacedJSON), activeID); err != nil {
				return fmt.Errorf("retire displaced active Qdrant generation %q: %w", activeID, err)
			}
		}
	}

	_, err = tx.ExecContext(ctx,
		"INSERT INTO ko_qdrant_generation_catalog "+
			"(generation_id, owner, namespace, alias_name, collection_name, state, created_at, updated_at, record_json) "+
			"VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?) "+
			"ON CONFLICT(generation_id) DO UPDATE SET owner = excluded.owner, namespace = excluded.namespace, "+
			"alias_name = excluded.alias_name, collection_name = excluded.collection_name, "+
			"created_at = excluded.created_at, state = excluded.state, "+
			"updated_at = excluded.updated_at, record_json = excluded.record_json "+
			"WHERE ko_qdrant_generation_catalog.record_json != excluded.record_json",
		metadata.ID, metadata.Owner, metadata.Namespace, metadata.Alias, record.CollectionName,
		string(record.State), createdAt, updatedAt, string(encoded))
	if err != nil {
		return fmt.Errorf("save Qdrant generation record %q: %w", metadata.ID, err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit Qdrant generation record %q: %w", metadata.ID, err)
	}
	return nil
}

func normalizeGenerationRecord(record *search.GenerationRecord) error {
	record.Metadata.ID = strings.TrimSpace(record.Metadata.ID)
	record.Metadata.Owner = strings.TrimSpace(record.Metadata.Owner)
	record.Metadata.Namespace = strings.TrimSpace(record.Metadata.Namespace)
	record.Metadata.Alias = strings.TrimSpace(record.Metadata.Alias)
	record.CollectionName = strings.TrimSpace(record.CollectionName)
	if record.Metadata.ID == "" || record.Metadata.Owner == "" || record.Metadata.Namespace == "" || record.Metadata.Alias == "" || record.CollectionName == "" {
		return errors.New("aisearch: generation ID, owner, namespace, alias, and collection are required")
	}
	switch record.State {
	case search.GenerationStateBuilding, search.GenerationStateCandidate, search.GenerationStateActive,
		search.GenerationStateRetired, search.GenerationStateProtected, search.GenerationStateExpired,
		search.GenerationStateFailed, search.GenerationStateQuarantined, search.GenerationStateDeleted:
	default:
		return fmt.Errorf("aisearch: invalid Qdrant generation state %q", record.State)
	}
	now := time.Now().UTC()
	if record.Metadata.CreatedAt.IsZero() {
		if record.UpdatedAt.IsZero() {
			record.Metadata.CreatedAt = now
		} else {
			record.Metadata.CreatedAt = record.UpdatedAt
		}
	}
	if record.UpdatedAt.IsZero() {
		record.UpdatedAt = record.Metadata.CreatedAt
	}
	record.Metadata.CreatedAt = record.Metadata.CreatedAt.UTC()
	record.UpdatedAt = record.UpdatedAt.UTC()
	return nil
}
