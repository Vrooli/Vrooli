package instance

import (
	"context"
	"crypto/sha256"
	"fmt"
	"strings"
	"time"
)

// EnrollmentKey identifies an immutable owner and remote machine. A reused
// public address or provider ID must never inherit another onboarding.
func EnrollmentKey(r Record) string {
	return fmt.Sprintf("bridge-%x", sha256.Sum256([]byte(strings.Join([]string{r.ID, r.Provider, r.ProviderInstanceID, r.Tenant, r.Address, r.CreatedAt.UTC().Format(time.RFC3339Nano)}, "\x00"))))
}

func (r Repository) QueueEnrollment(ctx context.Context, item Record, now time.Time, bootstrapMissing bool) error {
	stamp := format(now)
	reason := "bridge enrollment pending"
	if bootstrapMissing {
		reason = "bootstrap unavailable"
	}
	_, err := r.DB.ExecContext(ctx, `INSERT INTO enrollment_queue(id,instance_id,host,last_error,created_at,updated_at) VALUES(?,?,?,?,?,?) ON CONFLICT(id) DO NOTHING`, EnrollmentKey(item), item.ID, item.Address, reason, stamp, stamp)
	return err
}

// A release receipt fences enrollment even while provider deletion is pending.
// Compare the durable incarnation, not just a provider ID or a reused IP.
// Both managed and queued first touch share this fence.
const enrollmentTarget = `id=? AND tenant=? AND provider=? AND provider_instance_id=?
 AND address=? AND created_at=? AND reservation_id=? AND spend_idempotency_key=?
 AND state IN ('running','INSTANCE_STATE_RUNNING') AND destroyed_at IN ('','1970-01-01T00:00:00Z')
 AND julianday(expires_at)>julianday(?) AND bridge_machine_id IN ('',?)
 AND NOT EXISTS (SELECT 1 FROM release_operations op WHERE op.instance_id=instances.id
 AND op.provider=instances.provider AND op.provider_instance_id=instances.provider_instance_id AND op.state<>'refused')`

func (item Record) enrollmentArgs(machine string, now time.Time) []any {
	return []any{item.ID, item.Tenant, item.Provider, item.ProviderInstanceID, item.Address, format(item.CreatedAt), item.ReservationID, item.SpendIdempotencyKey, format(now), machine}
}

func (r Repository) EnrollmentActive(ctx context.Context, item Record, machine string, now time.Time) (bool, error) {
	var active bool
	err := r.DB.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM instances WHERE `+enrollmentTarget+`)`, item.enrollmentArgs(machine, now)...).Scan(&active)
	return active, err
}

// BindEnrollment never rewrites the rental, its charge hold, or its deadline.
func (r Repository) BindEnrollment(ctx context.Context, item Record, machine string, now time.Time) (bool, error) {
	if machine == "" {
		return false, fmt.Errorf("a Bridge identity is required")
	}
	args := append([]any{machine}, item.enrollmentArgs(machine, now)...)
	result, err := r.DB.ExecContext(ctx, `UPDATE instances SET bridge_machine_id=? WHERE `+enrollmentTarget, args...)
	if err != nil {
		return false, err
	}
	n, err := result.RowsAffected()
	return n == 1, err
}
