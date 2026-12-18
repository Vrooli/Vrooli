package journal

import (
	"context"
	"database/sql"

	"source-ledger/internal/policy"
	"source-ledger/internal/sourcepolicy"
)

// PublicationReader fetches the selected body and declared source only. It
// omits imported paths, enrichment, and private attribution and always
// enforces ordinary evidence eligibility.
type PublicationReader struct {
	db interface {
		QueryRowContext(context.Context, string, ...any) *sql.Row
	}
}

func NewPublicationReader(db interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}) PublicationReader {
	return PublicationReader{db: db}
}

func (r PublicationReader) Get(ctx context.Context, id string, maxBodyBytes int) (Entry, error) {
	var entry Entry
	err := r.db.QueryRowContext(ctx, `SELECT e.id,e.scope,
CASE WHEN length(CAST(e.body AS BLOB))<=? THEN e.body ELSE '' END,
`+sourcepolicy.ReferenceFields+`
FROM entries e`+sourcepolicy.ReferenceJoin+`
WHERE e.id=? AND e.scope=? AND `+sourcepolicy.Visible, maxBodyBytes, id, policy.ScopeFromContext(ctx)).
		Scan(append([]any{&entry.ID, &entry.Scope, &entry.Body}, entry.Source.Destinations()...)...)
	return entry, err
}
