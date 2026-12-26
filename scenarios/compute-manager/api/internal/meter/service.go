// Package meter is the only compute-manager package allowed to coordinate
// business-suite credit reservations.
package meter

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/google/uuid"
)

var (
	ErrInsufficientCredits = errors.New("insufficient credits")
	ErrCeilingExceeded     = errors.New("tenant compute ceiling exceeded")
)

type Reservation struct {
	ID        string
	ExpiresAt time.Time
}

type Credits interface {
	ReserveComputeMinutes(ctx context.Context, user, intentID string, quantity int64, window time.Duration) (Reservation, error)
	RefreshReservation(ctx context.Context, user string, previous Reservation, quantity int64, window time.Duration) (Reservation, error)
	ReleaseReservation(ctx context.Context, id string) error
	FinalizeReservation(ctx context.Context, id string, amount float64) error
}

type Service struct {
	Credits              Credits
	DB                   *sql.DB
	TenantCeilingMinutes int64
	Now                  func() time.Time
}

// OwnedReservations uses the admission owner before a provider instance exists.
// Only legacy rows without a named intent fall back to the recorded instance.
const OwnedReservations = `SELECT r.*, COALESCE(NULLIF(i.requested_by,''),inst.tenant) AS owner
 FROM reservations r LEFT JOIN instance_intents i ON i.id=r.intent_id
 LEFT JOIN instances inst ON inst.id=r.instance_id`

// CeilingUsage is the shared counter for admission and reporting. A temporary
// hold covers the external credit call until a durable reservation replaces it.
func CeilingUsage(ctx context.Context, db interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, tenant string, now time.Time) (int64, error) {
	var used int64
	err := db.QueryRowContext(ctx, `SELECT COALESCE(SUM(quantity),0) FROM (
 SELECT quantity, owner FROM (`+OwnedReservations+`) WHERE state='held'
 UNION ALL
 SELECT quantity, tenant FROM tenant_ceiling_holds WHERE julianday(expires_at)>julianday(?)
 ) WHERE ?='' OR owner=?`, now.UTC().Format(time.RFC3339Nano), tenant, tenant).Scan(&used)
	if err != nil {
		return 0, fmt.Errorf("read tenant compute usage: %w", err)
	}
	return used, nil
}

func (s Service) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

// Minutes rounds a reservation up to the next whole credit unit. Fractional
// requests must not evade the ceiling by truncating to zero.
func Minutes(amount float64) (int64, error) {
	if math.IsNaN(amount) || amount <= 0 || amount >= float64(math.MaxInt64) {
		return 0, errors.New("invalid compute minute quantity")
	}
	return int64(math.Ceil(amount)), nil
}

// AcquireCeilingHold takes the SQLite writer lock before reading the counter.
// Another process can only see a committed hold or its replacement.
func (s Service) AcquireCeilingHold(ctx context.Context, tenant string, amount float64, window time.Duration) (string, error) {
	if s.TenantCeilingMinutes <= 0 {
		return "", nil
	}
	if s.DB == nil || strings.TrimSpace(tenant) == "" || window < time.Second {
		return "", errors.New("tenant, ledger and positive hold window required for compute ceiling")
	}
	requested, err := Minutes(amount)
	if err != nil {
		return "", err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	now := s.now()
	id := uuid.NewString()
	if _, err = tx.ExecContext(ctx, `INSERT INTO tenant_ceiling_holds (id,tenant,quantity,expires_at) VALUES (?,?,?,?)`, id, tenant, requested, now.Add(window).Format(time.RFC3339Nano)); err != nil {
		return "", fmt.Errorf("acquire tenant ceiling hold: %w", err)
	}
	used, err := CeilingUsage(ctx, tx, tenant, now)
	if err != nil {
		return "", err
	}
	if used > s.TenantCeilingMinutes {
		return "", &CeilingError{Used: used - requested, Requested: requested, Limit: s.TenantCeilingMinutes}
	}
	if err := tx.Commit(); err != nil {
		return "", err
	}
	return id, nil
}

// RecordReservation consumes a live hold for this exact tenant, intent and
// quantity. A slow credit call cannot resurrect an expired admission.
func (s Service) RecordReservation(ctx context.Context, hold, intent string, reservation Reservation, quantity int64, at time.Time) error {
	if s.DB == nil || reservation.ID == "" || !reservation.ExpiresAt.After(at) || quantity <= 0 {
		return errors.New("invalid reservation or missing ledger")
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if s.TenantCeilingMinutes > 0 {
		result, err := tx.ExecContext(ctx, `DELETE FROM tenant_ceiling_holds WHERE id=? AND quantity=?
 AND tenant=(SELECT requested_by FROM instance_intents WHERE id=? AND state='open')
 AND julianday(expires_at)>julianday(?)`, hold, quantity, intent, s.now().Format(time.RFC3339Nano))
		if err != nil {
			return err
		}
		count, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if count != 1 {
			return errors.New("compute ceiling hold expired or changed")
		}
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO reservations (id,intent_id,meter_key,state,held_at,expires_at,quantity) VALUES (?,?,'compute_minutes','held',?,?,?)`, reservation.ID, intent, at.UTC().Format(time.RFC3339Nano), reservation.ExpiresAt.UTC().Format(time.RFC3339Nano), quantity); err != nil {
		return err
	}
	return tx.Commit()
}

func (s Service) ReleaseCeilingHold(ctx context.Context, id string) error {
	if id == "" || s.DB == nil {
		return nil
	}
	_, err := s.DB.ExecContext(ctx, `DELETE FROM tenant_ceiling_holds WHERE id=?`, id)
	return err
}

type CeilingError struct {
	Used, Requested, Limit int64
}

func (e *CeilingError) Error() string {
	return fmt.Sprintf("%s: tenant usage %d + requested %d exceeds ceiling %d; upgrade required", ErrCeilingExceeded, e.Used, e.Requested, e.Limit)
}

func (e *CeilingError) Unwrap() error { return ErrCeilingExceeded }

func (s Service) CheckCeiling(ctx context.Context, user string, amount float64) error {
	if s.TenantCeilingMinutes <= 0 {
		return nil
	}
	if s.DB == nil || strings.TrimSpace(user) == "" {
		return errors.New("tenant and ledger required for compute ceiling")
	}
	used, err := CeilingUsage(ctx, s.DB, user, s.now())
	if err != nil {
		return err
	}
	requested, err := Minutes(amount)
	if err != nil {
		return err
	}
	if requested > s.TenantCeilingMinutes-used {
		return &CeilingError{Used: used, Requested: requested, Limit: s.TenantCeilingMinutes}
	}
	return nil
}

func (s Service) Reserve(ctx context.Context, user, intentID string, quantity int64, window time.Duration) (Reservation, error) {
	if s.Credits == nil {
		return Reservation{}, fmt.Errorf("meter credits service is unavailable")
	}
	r, err := s.Credits.ReserveComputeMinutes(ctx, user, intentID, quantity, window)
	if err != nil {
		if errors.Is(err, ErrInsufficientCredits) {
			return Reservation{}, fmt.Errorf("%w: upgrade required", err)
		}
		return Reservation{}, err
	}
	return r, nil
}

// Refresh keeps the same subscription hold. A refresh never grants more
// minutes or changes the instance's approved lifetime.
func (s Service) Refresh(ctx context.Context, user string, previous Reservation, quantity int64, window time.Duration) (Reservation, error) {
	if s.Credits == nil || previous.ID == "" || previous.ExpiresAt.IsZero() || user == "" || quantity <= 0 || window < 2*time.Second || window%time.Second != 0 || window > 24*time.Hour {
		return Reservation{}, errors.New("invalid compute reservation refresh")
	}
	next, err := s.Credits.RefreshReservation(ctx, user, previous, quantity, window)
	if err != nil {
		return Reservation{}, err
	}
	if next.ID != previous.ID || !next.ExpiresAt.Equal(previous.ExpiresAt.Add(window/2)) {
		return Reservation{}, errors.New("subscription service changed the compute reservation")
	}
	return next, nil
}

func (s Service) Release(ctx context.Context, id string) error {
	if s.Credits == nil {
		return fmt.Errorf("meter credits service is unavailable")
	}
	return s.Credits.ReleaseReservation(ctx, id)
}

func (s Service) Finalize(ctx context.Context, id string, amount float64) error {
	if s.Credits == nil {
		return fmt.Errorf("meter credits service is unavailable")
	}
	return s.Credits.FinalizeReservation(ctx, id, amount)
}
