package vector

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
)

type entryVectorReader interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

// EntryVectors reads both datasets at one generation and scope. A nil ID
// slice requests the complete scope. An empty non-nil slice requests no rows.
func EntryVectors(ctx context.Context, db entryVectorReader, generations *SQLiteGenerationServing, scope string, ids ...string) (map[string][][]float64, error) {
	if ids != nil && len(ids) == 0 {
		return map[string][][]float64{}, nil
	}
	if generations == nil {
		return readEntryVectors(ctx, db, scope, ids, servingGeneration{}, false)
	}
	vectors, _, err := generations.scopedVectors(ctx, scope, ids, false)
	return vectors, err
}

// FrontierVectors returns only active root summaries. When there is no active
// generation the forest reader already has the legacy blobs in its own rows.
func (s *SQLiteGenerationServing) FrontierVectors(ctx context.Context, scope string) (map[string][][]float64, bool, error) {
	return s.scopedVectors(ctx, scope, nil, true)
}

func (s *SQLiteGenerationServing) scopedVectors(ctx context.Context, scope string, ids []string, frontier bool) (map[string][][]float64, bool, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, false, err
	}
	defer tx.Rollback()
	active, err := activeGeneration(ctx, tx)
	if err != nil || (frontier && !active.Active) {
		return nil, false, err
	}
	vectors, err := readEntryVectors(ctx, tx, scope, ids, active, frontier)
	if err != nil {
		return nil, false, err
	}
	return vectors, active.Active, tx.Commit()
}

// Match both the persisted scope and current owner row. A point whose source
// changed after the generation watermark stays absent until catch-up. When
// caught up, a single sequence lookup skips all per-point change probes.
const currentPoint = `
 AND p.generation_id=:generation AND p.scope=:scope
 AND (NOT EXISTS (SELECT 1 FROM vector_generation_changes WHERE sequence>:watermark)
 OR NOT EXISTS (SELECT 1 FROM vector_generation_changes c
   WHERE c.dataset_id=p.dataset_id AND c.source_id=p.source_id
     AND c.sequence>:watermark))`

func readEntryVectors(ctx context.Context, db entryVectorReader, scope string, ids []string, active servingGeneration, frontier bool) (map[string][][]float64, error) {
	facets := `SELECT ft.entry_id,em.vector_blob,em.vector_json
 FROM facet_texts ft JOIN embeddings em ON em.facet_text_id=ft.id
 JOIN entries e ON e.id=ft.entry_id WHERE e.scope=:scope`
	summaries := `SELECT sm.id,sm.vector_blob,sm.vector_json FROM summaries sm WHERE sm.scope=:scope`
	if active.Active {
		facets = `SELECT ft.entry_id,p.vector_blob,'' FROM vector_generation_points p
 JOIN facet_texts ft ON ft.id=p.source_id JOIN entries e ON e.id=ft.entry_id
 WHERE p.dataset_id='journal.facets' AND e.scope=:scope` + currentPoint
		summaries = `SELECT sm.id,p.vector_blob,'' FROM vector_generation_points p
 JOIN summaries sm ON sm.id=p.source_id
 WHERE p.dataset_id='forest.summaries' AND sm.scope=:scope` + currentPoint
	}
	args := []any{sql.Named("scope", scope)}
	if active.Active {
		args = append(args, sql.Named("generation", active.GenerationID), sql.Named("watermark", active.watermark))
	}
	if ids != nil {
		raw, err := json.Marshal(ids)
		if err != nil {
			return nil, err
		}
		args = append(args, sql.Named("ids", string(raw)))
		facets += " AND ft.entry_id IN (SELECT value FROM json_each(:ids))"
		summaries += " AND sm.id IN (SELECT value FROM json_each(:ids))"
	}
	if frontier {
		summaries += " AND NOT EXISTS (SELECT 1 FROM tree_edges edge WHERE edge.child_kind='summary' AND edge.child_id=sm.id)"
	} else {
		summaries = facets + " UNION ALL " + summaries
	}
	rows, err := db.QueryContext(ctx, summaries, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][][]float64{}
	for rows.Next() {
		var id, raw string
		var blob sql.RawBytes
		if err := rows.Scan(&id, &blob, &raw); err != nil {
			return nil, err
		}
		var vector []float64
		switch {
		case active.Active:
			vector, err = decodeGenerationVector(blob, active.Dimensions)
		case len(blob) > 0:
			vector, err = Decode(blob)
		case raw != "" && raw != "[]":
			err = json.Unmarshal([]byte(raw), &vector)
		default:
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("decode vector for %s: %w", id, err)
		}
		out[id] = append(out[id], vector)
	}
	return out, rows.Err()
}
