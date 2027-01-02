package emaildelivery

import (
	"context"
	"database/sql"
)

type OutboxQueryStore interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

// StatusCounts returns the number of outbox rows in each durable status.
func StatusCounts(ctx context.Context, db OutboxQueryStore) (map[string]int, error) {
	rows, err := db.QueryContext(ctx, `SELECT status, COUNT(*) FROM email_outbox GROUP BY status`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	counts := map[string]int{}
	for rows.Next() {
		var status string
		var count int
		if err := rows.Scan(&status, &count); err != nil {
			return nil, err
		}
		counts[status] = count
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return counts, nil
}
