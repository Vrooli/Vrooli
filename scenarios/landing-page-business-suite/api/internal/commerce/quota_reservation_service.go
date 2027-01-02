package commerce

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/google/uuid"
)

var ErrQuotaInput = errors.New("invalid count quota request")
var ErrQuotaExhausted = errors.New("subscription quota limit exceeded")
var ErrQuotaUnavailable = errors.New("count quota limit authority is unavailable")
var ErrQuotaConflict = errors.New("quota reservation conflicts with prior settlement")
var ErrReservationNotOwned = errors.New("reservation does not belong to authenticated user")

const (
	defaultUsageEventAppKey = "unattributed"
	defaultUsageEventModel  = "unknown"
)

// QuotaReservationService owns count-based capacity. It never grants, reads,
// or spends Vrooli credits. The historical table name is storage identity only.
type QuotaReservationService struct {
	db           UsageStore
	limits       LimitsServicer
	bundleKey    string
	dialect      string
	insufficient error
	now          func() time.Time
}

func NewQuotaReservationService(db UsageStore, limits LimitsServicer, dialect string, insufficient error) *QuotaReservationService {
	if insufficient == nil {
		insufficient = errors.New("insufficient credits")
	}
	return &QuotaReservationService{db: db, limits: limits, dialect: dialect, insufficient: insufficient, now: time.Now}
}

func quotaTransition(state, event string) (string, error) {
	if state == "pending" {
		switch event {
		case "finalize":
			return "finalized", nil
		case "release":
			return "released", nil
		case "expire":
			return "expired", nil
		}
	}
	return "", fmt.Errorf("%w: cannot %s from %s", ErrQuotaConflict, event, state)
}

type QuotaRequest struct {
	Actor, Tier, LimitKey string
	Amount                int64
	Window                time.Duration
	IdempotencyKey        string
}

// QuotaHold is the subscription owner's exact authorization. Its deadline
// cannot be inferred from the time a network response finally reaches a caller.
type QuotaHold struct {
	ID        string    `json:"reservation_id"`
	LimitKey  string    `json:"limit_key"`
	Amount    int64     `json:"amount"`
	ExpiresAt time.Time `json:"expires_at"`
	Status    string    `json:"status"`
}

func (s *QuotaReservationService) Reserve(ctx context.Context, request QuotaRequest) (QuotaHold, error) {
	request.Actor = strings.ToLower(strings.TrimSpace(request.Actor))
	request.LimitKey = strings.ToLower(strings.TrimSpace(request.LimitKey))
	if request.Actor == "" || request.LimitKey == "" || request.Amount <= 0 {
		return QuotaHold{}, fmt.Errorf("%w: user_identity, limit_key, and positive amount are required", ErrQuotaInput)
	}
	limits, err := s.countLimits(ctx, request.Tier, request.LimitKey)
	if err != nil {
		return QuotaHold{}, err
	}
	if request.Window < 0 || request.Window > 24*time.Hour || request.Window%time.Second != 0 {
		return QuotaHold{}, fmt.Errorf("%w: reservation window must be whole seconds between zero and 24 hours", ErrQuotaInput)
	}
	if request.Window == 0 {
		request.Window = 10 * time.Minute
	}
	var id string
	if request.IdempotencyKey == "" {
		id = uuid.NewString()
	} else {
		if len(request.IdempotencyKey) > 160 || strings.TrimSpace(request.IdempotencyKey) != request.IdempotencyKey || strings.ContainsAny(request.IdempotencyKey, "\x00\r\n") {
			return QuotaHold{}, fmt.Errorf("%w: one bounded reservation idempotency key is required", ErrQuotaInput)
		}
		// The same actor cannot reserve twice after a lost reply. The request
		// key conveys no authority to read or change another actor's quota.
		name := []byte("vrooli:count-quota:v1\x00" + request.Actor + "\x00" + request.IdempotencyKey)
		id = uuid.NewHash(sha256.New(), uuid.NameSpaceURL, name, 8).String()
	}
	var hold QuotaHold
	err = retryQuotaTransaction(ctx, func() error {
		var attemptErr error
		hold, attemptErr = s.reserveOnce(ctx, id, request, limits)
		return attemptErr
	})
	return hold, err
}

// Resolve the server's verified app together with any global limit. A
// deployment with no app binding can reserve only an explicit global meter.
func (s *QuotaReservationService) countLimits(ctx context.Context, tier, key string) (MeterLimits, error) {
	var limits MeterLimits
	var err error
	if s.bundleKey == "" {
		limits.Global, err = requireMeterKind(ctx, s.limits, tier, key, "count_based")
		if err == nil {
			limits.Kind = limits.Global.LimitType
		}
	} else {
		limits, err = ResolveMeterLimits(ctx, s.limits, tier, key, s.bundleKey)
	}
	if err != nil || limits.Kind != "count_based" {
		return MeterLimits{}, errors.Join(ErrQuotaUnavailable, err)
	}
	return limits, nil
}

type quotaQuery interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

// The read-only check and serializable admission share the same counter.
// Expired holds no longer consume capacity even when cleanup runs late.
func (s *QuotaReservationService) remaining(ctx context.Context, db quotaQuery, actor, key, period string, limits MeterLimits, at time.Time, requested int64, replacing string) (int64, error) {
	if db == nil {
		return 0, ErrQuotaUnavailable
	}
	var all, app int64
	// Keep positional placeholders in order for both PostgreSQL and SQLite.
	err := db.QueryRowContext(ctx, `WITH used AS (
	SELECT usage_amount AS amount,app_bundle_key FROM usage_records WHERE user_identity=$1 AND billing_period=$2 AND limit_key=$3
	UNION ALL SELECT reserved_amount,app_bundle_key FROM credit_reservations
	WHERE user_identity=$1 AND billing_period=$2 AND limit_key=$3 AND status='pending' AND expires_at>$4 AND CAST(id AS TEXT)<>$5)
	SELECT COALESCE(SUM(amount),0),COALESCE(SUM(CASE WHEN app_bundle_key=$6 THEN amount ELSE 0 END),0) FROM used`, actor, period, key, at.UTC().Truncate(time.Microsecond), replacing, s.bundleKey).Scan(&all, &app)
	if err != nil {
		return 0, err
	}
	if all < 0 || app < 0 || app > all || requested < 0 || requested > math.MaxInt64-all {
		return 0, errors.New("invalid quota usage")
	}
	remaining := int64(-1)
	for _, item := range []struct {
		cap  *TierLimit
		used int64
	}{{limits.Global, all}, {limits.App, app}} {
		if item.cap == nil || item.cap.LimitValue == -1 {
			continue
		}
		if item.cap.LimitValue < 0 {
			return 0, ErrQuotaUnavailable
		}
		left := max(int64(0), item.cap.LimitValue-item.used)
		if remaining < 0 || left < remaining {
			remaining = left
		}
	}
	return remaining, nil
}

func retryQuotaTransaction(ctx context.Context, run func() error) error {
	for attempt := 0; ; attempt++ {
		err := run()
		if err == nil || attempt == 3 || !retryableCommerceTransaction(err) {
			return err
		}
		if err := waitCommerceRetry(ctx, attempt); err != nil {
			return err
		}
	}
}

func (s *QuotaReservationService) reserveOnce(ctx context.Context, id string, request QuotaRequest, limits MeterLimits) (QuotaHold, error) {
	if s.db == nil {
		return QuotaHold{}, errors.New("quota authority is unavailable")
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable})
	if err != nil {
		return QuotaHold{}, err
	}
	defer func() { _ = tx.Rollback() }()
	at := s.now()
	period := at.Format("2006-01")
	now := at.UTC().Truncate(time.Microsecond)
	actor, key, amount := request.Actor, request.LimitKey, request.Amount
	if request.IdempotencyKey != "" {
		prior := QuotaHold{ID: id}
		var owner, scope string
		var seconds int64
		err := tx.QueryRowContext(ctx, `SELECT user_identity,app_bundle_key,limit_key,reserved_amount,status,window_seconds,expires_at FROM credit_reservations WHERE id=$1`, id).Scan(&owner, &scope, &prior.LimitKey, &prior.Amount, &prior.Status, &seconds, &prior.ExpiresAt)
		if err == nil {
			if owner != actor || scope != s.bundleKey || key != prior.LimitKey || amount != prior.Amount || prior.Status != "pending" || !now.Before(prior.ExpiresAt) || seconds != int64(request.Window/time.Second) {
				return QuotaHold{}, ErrQuotaConflict
			}
			prior.ExpiresAt = prior.ExpiresAt.UTC()
			return prior, nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return QuotaHold{}, err
		}
	}
	remaining, err := s.remaining(ctx, tx, actor, key, period, limits, at, amount, "")
	if err != nil {
		return QuotaHold{}, err
	}
	if remaining >= 0 && amount > remaining {
		return QuotaHold{}, errors.Join(ErrQuotaExhausted, s.insufficient)
	}
	hold := QuotaHold{ID: id, LimitKey: key, Amount: amount, ExpiresAt: now.Add(request.Window), Status: "pending"}
	result, err := tx.ExecContext(ctx, `INSERT INTO credit_reservations(id,user_identity,billing_period,limit_key,reserved_amount,status,expires_at,created_at,app_bundle_key,window_seconds) VALUES($1,$2,$3,$4,$5,'pending',$6,$7,$8,$9) ON CONFLICT(id) DO NOTHING`, id, actor, period, key, amount, hold.ExpiresAt, now, s.bundleKey, int64(request.Window/time.Second))
	if err != nil {
		return QuotaHold{}, err
	}
	if n, err := result.RowsAffected(); err != nil || n != 1 {
		if err != nil {
			return QuotaHold{}, err
		}
		return QuotaHold{}, ErrQuotaConflict
	}
	if err := tx.Commit(); err != nil {
		return QuotaHold{}, err
	}
	return hold, nil
}

func (s *QuotaReservationService) binding(ctx context.Context, id string) (string, string, error) {
	if s.db == nil {
		return "", "", ErrQuotaUnavailable
	}
	if parsed, err := uuid.Parse(id); err != nil || parsed.String() != id {
		return "", "", fmt.Errorf("%w: reservation_id is required", ErrQuotaInput)
	}
	var actor, key, scope string
	err := s.db.QueryRowContext(ctx, `SELECT user_identity,limit_key,app_bundle_key FROM credit_reservations WHERE id=$1`, id).Scan(&actor, &key, &scope)
	if err == nil && scope != s.bundleKey {
		return "", "", ErrReservationNotOwned
	}
	return actor, key, err
}

func (s *QuotaReservationService) verify(ctx context.Context, actor, tier, id string) error {
	owner, key, err := s.binding(ctx, id)
	if err != nil {
		return err
	}
	if !strings.EqualFold(strings.TrimSpace(actor), owner) {
		return ErrReservationNotOwned
	}
	_, err = s.countLimits(ctx, tier, key)
	return err
}

func (s *QuotaReservationService) Finalize(ctx context.Context, actor, tier, id string, amount int64) error {
	if amount < 0 {
		return fmt.Errorf("%w: actual_amount must be non-negative", ErrQuotaInput)
	}
	if err := s.verify(ctx, actor, tier, id); err != nil {
		return err
	}
	return retryQuotaTransaction(ctx, func() error { return s.finalizeOnce(ctx, actor, id, amount) })
}

func (s *QuotaReservationService) finalizeOnce(ctx context.Context, actor, id string, amount int64) error {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable})
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	query := `SELECT user_identity,billing_period,limit_key,status,actual_amount,reserved_amount,expires_at,app_bundle_key FROM credit_reservations WHERE id=$1`
	if s.dialect != "sqlite" {
		query += ` FOR UPDATE`
	}
	var settled sql.NullInt64
	var reserved int64
	var expires time.Time
	var owner, period, key, status, scope string
	if err := tx.QueryRowContext(ctx, query, id).Scan(&owner, &period, &key, &status, &settled, &reserved, &expires, &scope); err != nil {
		return err
	}
	if !strings.EqualFold(owner, actor) || scope != s.bundleKey {
		return ErrReservationNotOwned
	}
	// A lost response can be replayed only with matching durable evidence.
	// Older rows have no per-reservation amount and cannot prove a match.
	if status == "finalized" && settled.Valid && settled.Int64 == amount {
		return nil
	}
	if amount > reserved || !s.now().Before(expires) {
		return fmt.Errorf("%w: amount or deadline exceeds the quota hold", ErrQuotaConflict)
	}
	next, err := quotaTransition(status, "finalize")
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE credit_reservations SET status=$1,actual_amount=$2,finalized_at=CURRENT_TIMESTAMP WHERE id=$3 AND status='pending'`, next, amount, id); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO usage_records(user_identity,billing_period,limit_key,usage_amount,app_bundle_key,last_operation_at) VALUES($1,$2,$3,$4,$5,CURRENT_TIMESTAMP) ON CONFLICT(user_identity,billing_period,limit_key,app_bundle_key) DO UPDATE SET usage_amount=usage_records.usage_amount+excluded.usage_amount,last_operation_at=CURRENT_TIMESTAMP,updated_at=CURRENT_TIMESTAMP`, owner, period, key, amount, scope); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *QuotaReservationService) Release(ctx context.Context, actor, tier, id string) error {
	if err := s.verify(ctx, actor, tier, id); err != nil {
		return err
	}
	next, err := quotaTransition("pending", "release")
	if err != nil {
		return err
	}
	result, err := s.db.ExecContext(ctx, `UPDATE credit_reservations SET status=$1 WHERE id=$2 AND user_identity=$3 AND status='pending'`, next, id, strings.ToLower(strings.TrimSpace(actor)))
	if err != nil {
		return err
	}
	changed, err := result.RowsAffected()
	if err != nil || changed == 1 {
		return err
	}
	var state string
	if err := s.db.QueryRowContext(ctx, `SELECT status FROM credit_reservations WHERE id=$1 AND user_identity=$2`, id, strings.ToLower(strings.TrimSpace(actor))).Scan(&state); err != nil {
		return err
	}
	if state == next {
		return nil
	}
	return ErrQuotaConflict
}

func (s *QuotaReservationService) Cleanup(ctx context.Context) (int64, error) {
	next, err := quotaTransition("pending", "expire")
	if err != nil {
		return 0, err
	}
	result, err := s.db.ExecContext(ctx, `UPDATE credit_reservations SET status=$1 WHERE status='pending' AND expires_at<CURRENT_TIMESTAMP AND limit_key IN (SELECT limit_key FROM subscription_tier_limits WHERE limit_type='count_based') AND limit_key NOT IN (SELECT limit_key FROM subscription_tier_limits WHERE limit_type<>'count_based')`, next)
	if err != nil {
		return 0, err
	}
	return result.RowsAffected()
}
