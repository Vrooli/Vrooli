package instance

import (
	"context"
	"database/sql"
	"time"
)

// QueueDB is the small durable surface required by the enrollment retry loop.
type QueueDB interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

type EnrollmentClient interface {
	CreateMachine(context.Context, string) (string, error)
	StartOnboarding(context.Context, string, string, string) (string, error)
}

// RetryPendingEnrollments drains queued bridge work without affecting the
// instance, provider, or meter state when the trust plane is unavailable.
func RetryPendingEnrollments(ctx context.Context, database QueueDB, client EnrollmentClient, now func() time.Time) error {
	if database == nil || client == nil {
		return nil
	}
	if now == nil {
		now = time.Now
	}
	rows, err := database.QueryContext(ctx, `SELECT id,host,user_name,machine_id FROM enrollment_queue WHERE state='pending' ORDER BY updated_at LIMIT 50`)
	if err != nil {
		return err
	}
	defer rows.Close()
	var queued []struct{ id, host, user, machineID string }
	for rows.Next() {
		var id, host, user, machineID string
		if err := rows.Scan(&id, &host, &user, &machineID); err != nil {
			return err
		}
		queued = append(queued, struct{ id, host, user, machineID string }{id, host, user, machineID})
	}
	if err := rows.Close(); err != nil {
		return err
	}
	for _, item := range queued {
		id, host, user, machineID := item.id, item.host, item.user, item.machineID
		if machineID == "" {
			machineID, err = client.CreateMachine(ctx, host)
			if err != nil {
				_, _ = database.ExecContext(ctx, `UPDATE enrollment_queue SET attempts=attempts+1,last_error=?,updated_at=? WHERE id=?`, err.Error(), now().UTC().Format(time.RFC3339Nano), id)
				continue
			}
			_, _ = database.ExecContext(ctx, `UPDATE enrollment_queue SET machine_id=?,attempts=attempts+1,last_error='',updated_at=? WHERE id=?`, machineID, now().UTC().Format(time.RFC3339Nano), id)
		}
		if _, err = client.StartOnboarding(ctx, host, user, machineID); err != nil {
			_, _ = database.ExecContext(ctx, `UPDATE enrollment_queue SET attempts=attempts+1,last_error=?,updated_at=? WHERE id=?`, err.Error(), now().UTC().Format(time.RFC3339Nano), id)
			continue
		}
		_, _ = database.ExecContext(ctx, `UPDATE enrollment_queue SET state='started',attempts=attempts+1,last_error='',updated_at=? WHERE id=?`, now().UTC().Format(time.RFC3339Nano), id)
	}
	return rows.Err()
}
