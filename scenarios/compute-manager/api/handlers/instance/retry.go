package instance

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	internalinstance "compute-manager/internal/instance"
)

// QueueDB is the small durable surface required by the enrollment retry loop.
type QueueDB interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

type EnrollmentClient interface {
	CreateMachine(context.Context, string) (string, error)
	StartOnboarding(context.Context, string, string, string) (string, error)
}

func enrollmentKey(r internalinstance.Record) string {
	return fmt.Sprintf("bridge-%x", sha256.Sum256([]byte(strings.Join([]string{r.ID, r.Provider, r.ProviderInstanceID, r.Tenant, r.Address, r.CreatedAt.UTC().Format(time.RFC3339Nano)}, "\x00"))))
}

func (s *service) enqueueEnrollment(ctx context.Context, r internalinstance.Record, bootstrapError string) error {
	id := enrollmentKey(r)
	stamp := s.now().UTC().Format(time.RFC3339Nano)
	reason := "bridge enrollment pending"
	if bootstrapError != "" {
		reason = "bootstrap unavailable"
	}
	persist, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	_, err := s.repo.DB.ExecContext(persist, `INSERT INTO enrollment_queue(id,instance_id,host,last_error,created_at,updated_at) VALUES(?,?,?,?,?,?) ON CONFLICT(id) DO NOTHING`, id, r.ID, r.Address, reason, stamp, stamp)
	if err != nil || s.enroller == nil || ctx.Err() != nil {
		return err
	}
	return enrollOne(ctx, s.repo.DB, s.enroller, s.now, id)
}

// A crashed worker leaves a recoverable claim. Only one worker can own a
// queue item at a time, including the inline attempt after provisioning.
const claimable = "(state='pending' OR (state='working' AND julianday(updated_at)<julianday(?,'-5 minutes')))"

func RetryPendingEnrollments(ctx context.Context, db QueueDB, client EnrollmentClient, now func() time.Time) error {
	if db == nil || client == nil {
		return nil
	}
	if now == nil {
		now = time.Now
	}
	rows, err := db.QueryContext(ctx, "SELECT id FROM enrollment_queue WHERE "+claimable+" ORDER BY updated_at LIMIT 50", now().UTC().Format(time.RFC3339Nano))
	if err != nil {
		return err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, id := range ids {
		if err := enrollOne(ctx, db, client, now, id); err != nil {
			return err
		}
	}
	return nil
}

func enrollOne(ctx context.Context, db QueueDB, client EnrollmentClient, now func() time.Time, id string) error {
	stamp := func() string { return now().UTC().Format(time.RFC3339Nano) }
	var instance, host, user, machine string
	var attempt int
	err := db.QueryRowContext(ctx, `UPDATE enrollment_queue SET state='working',attempts=attempts+1,updated_at=? WHERE id=? AND `+claimable+` RETURNING instance_id,host,user_name,machine_id,attempts`, stamp(), id, stamp()).Scan(&instance, &host, &user, &machine, &attempt)
	if err == sql.ErrNoRows {
		return nil
	}
	if err != nil {
		return err
	}
	finish := func(state, reason string) error {
		_, err := db.ExecContext(ctx, `UPDATE enrollment_queue SET state=?,last_error=?,updated_at=? WHERE id=? AND attempts=? AND state='working'`, state, reason, stamp(), id, attempt)
		return err
	}
	repo := internalinstance.Repository{DB: db}
	r, err := repo.Get(ctx, instance)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if errors.Is(err, sql.ErrNoRows) || host == "" || r.Address != host || r.Provider == "local-qemu" || r.State != "INSTANCE_STATE_RUNNING" || (!r.DestroyedAt.IsZero() && r.DestroyedAt.Unix() != 0) || !r.ExpiresAt.After(now()) || (strings.HasPrefix(id, "bridge-") && id != enrollmentKey(r)) {
		return finish("cancelled", "instance no longer eligible")
	}
	if !strings.HasPrefix(id, "bridge-") {
		// Older requests could enqueue both a bootstrap and an onboarding failure.
		var duplicate bool
		if err := db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM enrollment_queue WHERE instance_id=? AND host=? AND id<>? AND (state='started' OR (state='working' AND id<?)))`, instance, host, id, id).Scan(&duplicate); err != nil {
			return err
		}
		if duplicate {
			return finish("cancelled", "duplicate enrollment")
		}
	}
	if machine == "" {
		machine = r.BridgeMachineID
	}
	work, cancel := context.WithTimeout(ctx, 4*time.Minute)
	defer cancel()
	if machine == "" {
		machine, err = client.CreateMachine(work, host)
		if err != nil || machine == "" {
			return finish("pending", "machine registration unavailable")
		}
	}
	result, err := db.ExecContext(ctx, `UPDATE enrollment_queue SET machine_id=? WHERE id=? AND attempts=? AND state='working'`, machine, id, attempt)
	if err != nil {
		return err
	}
	if n, err := result.RowsAffected(); err != nil || n == 0 {
		return err
	}
	// Bind only the Bridge identity. A concurrent release or reassignment wins.
	result, err = db.ExecContext(ctx, `UPDATE instances SET bridge_machine_id=? WHERE id=? AND tenant=? AND provider=? AND provider_instance_id=? AND address=? AND state=? AND destroyed_at IN ('','1970-01-01T00:00:00Z') AND julianday(expires_at)>julianday(?) AND bridge_machine_id IN ('',?)`, machine, instance, r.Tenant, r.Provider, r.ProviderInstanceID, host, r.State, stamp(), machine)
	if err != nil {
		return err
	}
	if n, err := result.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return finish("cancelled", "instance changed")
	}
	if _, err = client.StartOnboarding(work, host, user, machine); err != nil {
		return finish("pending", "onboarding unavailable")
	}
	return finish("started", "")
}
