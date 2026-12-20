package instance

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	internalinstance "compute-manager/internal/instance"
	"compute-manager/internal/integration"
	"compute-manager/internal/provision"
	effectgate "github.com/vrooli/vrooli/packages/provider-effect-gate"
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

type rentalBridge interface {
	EnrollmentClient
	RegisterRental(context.Context, string, time.Time, bool) (string, error)
	FindOnboarding(context.Context, string, string) (integration.OnboardingEvidence, bool, error)
	GetOnboarding(context.Context, string) (integration.OnboardingEvidence, error)
}

func matchesOnboarding(e integration.OnboardingEvidence, host, user, machine string) bool {
	return e.OperationID != "" && e.Host == host && e.User == user && e.MachineID == machine
}

func (s *service) enqueueEnrollment(ctx context.Context, r internalinstance.Record) error {
	id := internalinstance.EnrollmentKey(r)
	persist, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	err := s.repo.QueueEnrollment(persist, r, s.now(), false)
	if err != nil || s.enroller == nil || ctx.Err() != nil {
		return err
	}
	var effects *effectgate.Gate
	if s.provisioner != nil {
		effects = s.provisioner.Effects
	}
	return enrollOne(ctx, s.repo.DB, s.enroller, effects, s.now, id)
}

// A crashed worker leaves a recoverable claim. Only one worker can own a
// queue item at a time, including the inline attempt after provisioning.
const claimable = "(state='pending' OR (state='working' AND julianday(updated_at)<julianday(?,'-5 minutes')))"

func RetryPendingEnrollments(ctx context.Context, db QueueDB, client EnrollmentClient, effects *effectgate.Gate, now func() time.Time) error {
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
		if err := enrollOne(ctx, db, client, effects, now, id); err != nil {
			return err
		}
	}
	return nil
}

func enrollOne(ctx context.Context, db QueueDB, client EnrollmentClient, effects *effectgate.Gate, now func() time.Time, id string) error {
	stamp := func() string { return now().UTC().Format(time.RFC3339Nano) }
	var instance, host, user, machine, previous string
	var attempt int
	err := db.QueryRowContext(ctx, `UPDATE enrollment_queue SET state='working',attempts=attempts+1,updated_at=? WHERE id=? AND `+claimable+` RETURNING instance_id,host,user_name,machine_id,attempts,last_error`, stamp(), id, stamp()).Scan(&instance, &host, &user, &machine, &attempt, &previous)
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
	if errors.Is(err, sql.ErrNoRows) || host == "" || r.Address != host || r.Provider == "local-qemu" || r.Provider == "adopted-vps" || r.State != "INSTANCE_STATE_RUNNING" || (!r.DestroyedAt.IsZero() && r.DestroyedAt.Unix() != 0) || !r.ExpiresAt.After(now()) || (strings.HasPrefix(id, "bridge-") && id != internalinstance.EnrollmentKey(r)) {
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
	const dispatched = "onboarding dispatched"
	active, err := repo.EnrollmentActive(ctx, r, machine, now())
	if err != nil {
		return err
	}
	if !active {
		return finish("cancelled", "instance changed or release pending")
	}
	bridge, ok := client.(rentalBridge)
	direct := provision.DirectCloud(r.Provider)
	if direct && !effects.AllowsMutation(r.Provider) {
		// Retain a prior dispatch marker across configuration changes.
		return finish("pending", previous)
	}
	if direct && (!ok || user != "root" || (r.SSHUser != "" && r.SSHUser != user)) {
		return finish("pending", "rental enrollment unavailable")
	}
	if machine == "" {
		if direct {
			// CreateMachine is idempotent by active locator. RegisterRental
			// also rejects a stale or claimed machine returned for a reused IP.
			machine, err = bridge.RegisterRental(work, host, r.CreatedAt, false)
		} else {
			machine, err = client.CreateMachine(work, host)
		}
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
	if direct && (attempt > 1 || previous == dispatched) {
		evidence, found, err := bridge.FindOnboarding(work, host, machine)
		if err != nil || (found && !matchesOnboarding(evidence, host, user, machine)) {
			return finish("pending", dispatched)
		}
		if found {
			if evidence.State == "ONBOARDING_STATE_CANCELLED" || evidence.State == "ONBOARDING_STATE_FAILED" {
				return finish("cancelled", "Bridge onboarding stopped")
			}
			return finish("started", "")
		}
		if previous == dispatched {
			return finish("pending", dispatched)
		}
	}
	if direct {
		// Persist the point of no automatic replay before dispatch. A lost
		// response can only be resolved by the original Bridge operation.
		result, err = db.ExecContext(ctx, `UPDATE enrollment_queue SET last_error=? WHERE id=? AND attempts=? AND state='working' AND machine_id=?`, dispatched, id, attempt, machine)
		if err != nil {
			return err
		}
		if n, err := result.RowsAffected(); err != nil || n == 0 {
			return err
		}
	}
	if bound, err := repo.BindEnrollment(ctx, r, machine, now()); err != nil {
		return err
	} else if !bound {
		return finish("cancelled", "instance changed or release pending")
	}
	if op, err := client.StartOnboarding(work, host, user, machine); err != nil || op == "" {
		if direct {
			return finish("pending", dispatched)
		}
		return finish("pending", "onboarding unavailable")
	}
	return finish("started", "")
}
