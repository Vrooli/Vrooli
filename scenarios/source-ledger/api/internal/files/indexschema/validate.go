// Package indexschema defines the shared file cache contract for startup
// and offline storage conversion.
package indexschema

import (
	"context"
	"database/sql"
	"fmt"
)

const Version = 2

type reader interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

// Validate accepts a complete cache of a supported generation.
func Validate(ctx context.Context, db reader) error {
	// Require the dedicated FTS cache shape and an explicit INTEGER PRIMARY KEY
	// for the chunk identifiers shared with the FTS rowids. In particular a
	// renamed ledger or a SQLite file with a different shape cannot be rewritten.
	var known bool
	if err := db.QueryRowContext(ctx, `SELECT
		EXISTS (SELECT 1 FROM pragma_user_version WHERE user_version BETWEEN 0 AND ?)
		AND ((SELECT user_version FROM pragma_user_version)<2 OR (
			EXISTS (SELECT 1 FROM pragma_table_info('vectors') WHERE name='recipe_id')
			AND (SELECT count(*) FROM pragma_table_info('file_vector_space') WHERE name IN ('slot','recipe_id','generation'))=3))
		AND EXISTS (SELECT 1 FROM sqlite_schema WHERE type='table' AND name='chunks_fts' AND instr(lower(sql), 'using fts5(') > 0)
		AND EXISTS (SELECT 1 FROM pragma_table_info('chunks') WHERE name='id' AND upper(type)='INTEGER' AND pk=1)
		AND NOT EXISTS (SELECT 1 FROM pragma_index_list('chunks') WHERE origin='pk')
		AND NOT EXISTS (SELECT 1 FROM sqlite_schema WHERE type='table' AND name='entries')`, Version).Scan(&known); err != nil {
		return fmt.Errorf("verify file-index schema: %w", err)
	}
	if !known {
		return fmt.Errorf("incompatible file index version or table layout")
	}
	// Resolve the columns and FTS operator without scanning the corpus.
	// Any failed validation rolls back the entire schema change.
	rows, err := db.QueryContext(ctx, `
SELECT f.corpus,f.path,f.size,f.mtime_ns,f.ctime_ns,f.truncated,f.read_limit,f.hash,f.topic,f.feed,f.title,
       c.id,c.corpus,c.path,c.topic,c.feed,c.line_start,c.line_end,c.heading,c.hash,
       chunks_fts.rowid,chunks_fts.path,chunks_fts.heading,chunks_fts.text,v.hash,v.vec
FROM files f, chunks c, chunks_fts, vectors v WHERE chunks_fts MATCH 'probe' LIMIT 0`)
	if err != nil {
		return fmt.Errorf("validate files index: %w", err)
	}
	if err := rows.Close(); err != nil {
		return err
	}
	return nil
}
