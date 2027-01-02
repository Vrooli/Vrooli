package repository

import (
	"context"
	"database/sql"
	"time"

	postgres "github.com/vrooli/scenarios/api-library/api/internal/postgres"
)

func (r Repository) WebhookSubscribers(ctx context.Context, event string) (*sql.Rows, error) {
	return r.db.QueryContext(ctx, `SELECT id,url,failure_count FROM webhook_subscriptions
	 WHERE active=true AND $1=ANY(events)`, event)
}

func (r Repository) WebhookActive(ctx context.Context, id, url string) bool {
	var active bool
	err := r.db.QueryRowContext(ctx, "SELECT active FROM webhook_subscriptions WHERE id=$1 AND url=$2", id, url).Scan(&active)
	return err == nil && active
}

func (r Repository) RecordWebhookSuccess(ctx context.Context, id string, at time.Time) error {
	_, err := r.db.ExecContext(ctx, `UPDATE webhook_subscriptions SET failure_count=0,last_triggered=$1 WHERE id=$2`, at, id)
	return err
}

func (r Repository) DisableWebhook(ctx context.Context, id string) error {
	_, err := r.db.ExecContext(ctx, `UPDATE webhook_subscriptions SET failure_count=failure_count+1,active=false WHERE id=$1`, id)
	return err
}

func (r Repository) CreateWebhook(ctx context.Context, id, url string, events []string) (time.Time, error) {
	var createdAt time.Time
	err := r.db.QueryRowContext(ctx, `INSERT INTO webhook_subscriptions
	 (id,url,events,active,created_at,failure_count) VALUES ($1,$2,$3,true,CURRENT_TIMESTAMP,0) RETURNING created_at`,
		id, url, postgres.Array(events)).Scan(&createdAt)
	return createdAt, err
}

func (r Repository) Webhooks(ctx context.Context) (*sql.Rows, error) {
	return r.db.QueryContext(ctx, `SELECT id,url,events,active,created_at,last_triggered,failure_count
	 FROM webhook_subscriptions ORDER BY created_at DESC`)
}

func (r Repository) DeleteWebhook(ctx context.Context, id string) (int64, error) {
	result, err := r.db.ExecContext(ctx, "DELETE FROM webhook_subscriptions WHERE id=$1", id)
	if err != nil {
		return 0, err
	}
	return result.RowsAffected()
}

func (r Repository) WebhookURL(ctx context.Context, id string) (string, error) {
	var url string
	err := r.db.QueryRowContext(ctx, "SELECT url FROM webhook_subscriptions WHERE id=$1", id).Scan(&url)
	return url, err
}
