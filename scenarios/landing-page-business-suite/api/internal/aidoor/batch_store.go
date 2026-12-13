package aidoor

import (
	"context"
	"database/sql"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"landing-page-business-suite-api/internal/commerce"
)

//go:embed batch_schema.sql
var batchSchema string

func BatchSchema() string { return batchSchema }

var (
	errBatchConflict                = errors.New("operation is bound to another batch request")
	errBatchCanceledBeforeAdmission = errors.New("batch was canceled before admission")
)

// Match the wallet's provisional hold horizon without retaining request content.
const batchPreAdmissionCancellationSeconds = 600

type BatchScope struct {
	Account  string
	Actor    string
	App      string
	Feature  string
	liveMode bool
}

type batchBinding struct {
	BatchScope
	ID, Digest, Meter                             string
	UnitsPerCredit, Units, Credits, MaxCostMicros int64
	ExpiresAt                                     time.Time
}

type batchDelivery struct {
	batchBinding
	Phase                               string
	Result                              BatchResult
	ProcessedUnits, CostMicros          int64
	SettlementModel, SettlementProvider string
}

// BatchStore owns replay material and phase transitions. Reservations, usage
// events, and funding allocations stay in the shared wallet.
type BatchStore struct{ DB *sql.DB }

// Every admitted delivery has a wallet reservation from the same transaction.
// The reservation owns the funding mode even after processing or settlement.
const batchReservationScope = `r.id=d.operation_id::uuid AND r.business_account_id=d.account_id
	AND r.app_bundle_key=d.app_key AND r.limit_key='ai_credits'`

const batchReservationJoin = ` JOIN business_account_credit_reservations r ON ` + batchReservationScope

func (s BatchStore) lookup(ctx context.Context, scope BatchScope, id string) (batchDelivery, error) {
	return s.read(ctx, scope, id, true)
}

func (s BatchStore) read(ctx context.Context, scope BatchScope, id string, includeResult bool) (batchDelivery, error) {
	d := batchDelivery{batchBinding: batchBinding{ID: id, BatchScope: scope}}
	var result string
	err := s.DB.QueryRowContext(ctx, `SELECT d.input_sha256,d.meter_version,d.units_per_credit,d.units,d.reserved_credits,d.max_cost_micros,d.phase,
		CASE WHEN $6 THEN d.result_json ELSE '' END,d.expires_at,d.processed_units,d.settlement_cost_micros,d.settlement_model,d.settlement_provider
		FROM ai_batch_deliveries d`+batchReservationJoin+`
		WHERE d.operation_id=$1 AND d.account_id=$2 AND d.actor_id=$3 AND d.app_key=$4 AND d.feature_id=$5 AND r.livemode=$7`,
		id, scope.Account, scope.Actor, scope.App, scope.Feature, includeResult, scope.liveMode).
		Scan(&d.Digest, &d.Meter, &d.UnitsPerCredit, &d.Units, &d.Credits, &d.MaxCostMicros, &d.Phase, &result, &d.ExpiresAt,
			&d.ProcessedUnits, &d.CostMicros, &d.SettlementModel, &d.SettlementProvider)
	if err != nil {
		return batchDelivery{}, err
	}
	if result != "" {
		err = json.Unmarshal([]byte(result), &d.Result)
	}
	return d, err
}

func (s BatchStore) admission(b batchBinding) *commerce.ReservationAdmission {
	inserted := false
	return &commerce.ReservationAdmission{
		Reserve: func(ctx context.Context, tx *sql.Tx) error {
			if err := lockBatchOperation(ctx, tx, b.ID); err != nil {
				return err
			}
			var canceled bool
			if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM ai_batch_pre_admission_cancellations
				WHERE operation_id=$1 AND account_id=$2 AND actor_id=$3 AND app_key=$4 AND feature_id=$5
				AND livemode=$6 AND expires_at>statement_timestamp()
				AND NOT EXISTS(SELECT 1 FROM ai_batch_deliveries WHERE operation_id=$1))`,
				b.ID, b.Account, b.Actor, b.App, b.Feature, b.liveMode).Scan(&canceled); err != nil {
				return err
			}
			if canceled {
				return errBatchCanceledBeforeAdmission
			}
			result, err := tx.ExecContext(ctx, `INSERT INTO ai_batch_deliveries
				(operation_id,account_id,actor_id,app_key,feature_id,input_sha256,meter_version,units_per_credit,units,reserved_credits,max_cost_micros,phase,expires_at)
				VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,'queued',$12) ON CONFLICT(operation_id) DO NOTHING`,
				b.ID, b.Account, b.Actor, b.App, b.Feature, b.Digest, b.Meter, b.UnitsPerCredit, b.Units, b.Credits, b.MaxCostMicros, b.ExpiresAt)
			if err != nil {
				return err
			}
			n, err := result.RowsAffected()
			inserted = n == 1
			if err != nil || inserted {
				return err
			}
			var exists bool
			err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM ai_batch_deliveries d`+batchReservationJoin+`
				WHERE d.operation_id=$1 AND d.account_id=$2 AND d.actor_id=$3 AND d.app_key=$4 AND d.feature_id=$5
				AND d.input_sha256=$6 AND r.livemode=$7)`, b.ID, b.Account, b.Actor, b.App, b.Feature, b.Digest, b.liveMode).Scan(&exists)
			if err == nil && !exists {
				return errBatchConflict
			}
			return err
		},
		Reject: func(ctx context.Context, tx *sql.Tx) error {
			if !inserted {
				return nil
			}
			_, err := tx.ExecContext(ctx, `DELETE FROM ai_batch_deliveries WHERE operation_id=$1 AND phase='queued'`, b.ID)
			return err
		},
	}
}

// recordPreAdmissionCancellation commits a scoped cancellation before any hold
// exists. An admitted operation continues through the ordinary wallet-linked
// lookup and release, after this transaction has released the operation lock.
func (s BatchStore) recordPreAdmissionCancellation(ctx context.Context, scope BatchScope, id string) (bool, error) {
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	if err := lockBatchOperation(ctx, tx, id); err != nil {
		return false, err
	}
	var admitted bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(
		SELECT 1 FROM ai_batch_deliveries WHERE operation_id=$1
		UNION ALL SELECT 1 FROM business_account_credit_reservations WHERE id=$1::uuid)`, id).Scan(&admitted); err != nil {
		return false, err
	}
	if admitted {
		return false, nil
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO ai_batch_pre_admission_cancellations
		(operation_id,account_id,actor_id,app_key,feature_id,livemode,expires_at)
		VALUES($1,$2,$3,$4,$5,$6,statement_timestamp()+make_interval(secs => $7))
		ON CONFLICT (operation_id,account_id,actor_id,app_key,feature_id,livemode) DO UPDATE
		SET expires_at=EXCLUDED.expires_at
		WHERE ai_batch_pre_admission_cancellations.expires_at<=statement_timestamp()`,
		id, scope.Account, scope.Actor, scope.App, scope.Feature, scope.liveMode, batchPreAdmissionCancellationSeconds)
	if err != nil {
		return false, err
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	return true, nil
}

// Admission and early cancellation share this lock until their writes commit.
// Only admission owns a wallet account lock.
func lockBatchOperation(ctx context.Context, tx *sql.Tx, id string) error {
	_, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('ai-batch-operation/' || $1, 0))`, id)
	return err
}

func (s BatchStore) clearExpiredPreAdmissionCancellations(ctx context.Context, liveMode bool, limit int) error {
	_, err := s.DB.ExecContext(ctx, `WITH expired AS (
		SELECT operation_id, account_id, actor_id, app_key, feature_id, livemode
		FROM ai_batch_pre_admission_cancellations
		WHERE livemode=$1 AND expires_at<=statement_timestamp()
		ORDER BY expires_at LIMIT $2 FOR UPDATE SKIP LOCKED
	)
	DELETE FROM ai_batch_pre_admission_cancellations AS c USING expired
	WHERE (c.operation_id,c.account_id,c.actor_id,c.app_key,c.feature_id,c.livemode)
		=(expired.operation_id,expired.account_id,expired.actor_id,expired.app_key,expired.feature_id,expired.livemode)`, liveMode, limit)
	return err
}

func (s BatchStore) start(ctx context.Context, b batchBinding) (bool, error) {
	result, err := s.DB.ExecContext(ctx, `UPDATE ai_batch_deliveries d SET phase='running' FROM business_account_credit_reservations r
		WHERE d.operation_id=$1 AND d.phase='queued' AND d.expires_at>statement_timestamp()
		AND `+batchReservationScope+` AND r.livemode=$2 AND r.status='pending' AND r.expires_at>statement_timestamp()`, b.ID, b.liveMode)
	return batchChanged(result, err)
}

func (s BatchStore) isRunning(ctx context.Context, b batchBinding) (bool, error) {
	var running bool
	err := s.DB.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM ai_batch_deliveries d`+batchReservationJoin+`
		WHERE d.operation_id=$1 AND d.account_id=$2 AND d.actor_id=$3 AND d.app_key=$4 AND d.feature_id=$5
		AND d.phase='running' AND d.expires_at>statement_timestamp()
		AND r.livemode=$6 AND r.status='pending' AND r.expires_at>statement_timestamp())`,
		b.ID, b.Account, b.Actor, b.App, b.Feature, b.liveMode).Scan(&running)
	return running, err
}

func (s BatchStore) prepare(ctx context.Context, b batchBinding, output BatchResult) (bool, error) {
	body, err := json.Marshal(output)
	if err != nil {
		return false, err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	locked, err := lockBatchPhase(ctx, tx, b.ID, "running")
	if err != nil || !locked {
		return false, err
	}
	// The delivery can expire while waiting for another transaction. Check
	// the deadline after taking the row lock before retaining any media.
	result, err := tx.ExecContext(ctx, `UPDATE ai_batch_deliveries d SET phase='ready',result_json=$2,processed_units=$3,provider_receipt_id=$4,
		settlement_model=$5,settlement_provider=$6,settlement_cost_micros=$7
		FROM business_account_credit_reservations r WHERE d.operation_id=$1 AND d.phase='running' AND d.expires_at>statement_timestamp()
		AND `+batchReservationScope+` AND r.livemode=$8 AND r.status='pending' AND r.expires_at>statement_timestamp()`, b.ID, string(body), output.units(),
		output.ProviderReceiptID, output.Model, output.Provider, output.CostMicros, b.liveMode)
	prepared, err := batchChanged(result, err)
	if err != nil || !prepared {
		return false, err
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	return true, nil
}

func (s BatchStore) acknowledge(ctx context.Context, tx *sql.Tx, d batchDelivery) (bool, error) {
	// A concurrent writer can hold the delivery row past its expiry. Lock
	// first so the update checks the deadline after the wait, in the same
	// transaction that retains the wallet reservation.
	locked, err := lockBatchPhase(ctx, tx, d.ID, "ready")
	if err != nil || !locked {
		return false, err
	}
	result, err := tx.ExecContext(ctx, `UPDATE ai_batch_deliveries SET phase='acking',acknowledged_at=statement_timestamp()
		WHERE operation_id=$1 AND phase='ready' AND expires_at>statement_timestamp()`, d.ID)
	return batchChanged(result, err)
}

func lockBatchPhase(ctx context.Context, tx *sql.Tx, id, phase string) (bool, error) {
	var found int
	err := tx.QueryRowContext(ctx, `SELECT 1 FROM ai_batch_deliveries WHERE operation_id=$1 AND phase=$2 FOR UPDATE`, id, phase).Scan(&found)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

func (s BatchStore) markDelivered(ctx context.Context, d batchDelivery) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE ai_batch_deliveries SET phase='delivered' WHERE operation_id=$1 AND phase='acking'`, d.ID)
	return err
}

func (s BatchStore) cancel(ctx context.Context, d batchDelivery) (bool, error) {
	result, err := s.DB.ExecContext(ctx, `UPDATE ai_batch_deliveries SET phase='releasing',result_json='' WHERE operation_id=$1 AND phase IN ('queued','running','ready','releasing')`, d.ID)
	return batchChanged(result, err)
}

func (s BatchStore) markReleased(ctx context.Context, d batchDelivery) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE ai_batch_deliveries SET phase='released' WHERE operation_id=$1 AND phase='releasing'`, d.ID)
	return err
}

type batchRecoveryPage struct {
	items      []batchBinding
	claimUntil time.Time
}

// claimRecoveryPage reserves the page across worker processes in a short
// transaction. A crashed worker's claims become eligible after they expire.
func (s BatchStore) claimRecoveryPage(ctx context.Context, liveMode bool, startedAt time.Time, limit, leaseSeconds int) (batchRecoveryPage, error) {
	var page batchRecoveryPage
	rows, err := s.DB.QueryContext(ctx, `WITH candidates AS (
		SELECT d.operation_id,d.recovery_attempted_at,d.expires_at
		FROM ai_batch_deliveries d`+batchReservationJoin+`
		WHERE r.livemode=$1 AND (d.recovery_attempted_at IS NULL OR d.recovery_attempted_at<$2)
			AND (d.recovery_claim_until IS NULL OR d.recovery_claim_until<=statement_timestamp())
			AND (d.phase IN ('acking','releasing') OR
				(d.expires_at<=statement_timestamp() AND (d.phase NOT IN ('released','delivered') OR d.result_json <> '')))
		ORDER BY d.recovery_attempted_at NULLS FIRST, d.expires_at, d.operation_id LIMIT $3
		FOR NO KEY UPDATE OF d SKIP LOCKED
	), claimed AS (
		UPDATE ai_batch_deliveries d SET recovery_attempted_at=GREATEST(statement_timestamp(),$2),
			recovery_claim_until=statement_timestamp()+make_interval(secs => $4)
		FROM candidates c WHERE d.operation_id=c.operation_id
		RETURNING d.operation_id,d.account_id,d.actor_id,d.app_key,d.feature_id,d.recovery_claim_until
	)
	SELECT a.operation_id,a.account_id,a.actor_id,a.app_key,a.feature_id,a.recovery_claim_until
	FROM claimed a JOIN candidates c USING(operation_id)
	ORDER BY c.recovery_attempted_at NULLS FIRST, c.expires_at, c.operation_id`, liveMode, startedAt, limit, leaseSeconds)
	if err != nil {
		return page, err
	}
	defer rows.Close()
	for rows.Next() {
		var b batchBinding
		b.liveMode = liveMode
		if err := rows.Scan(&b.ID, &b.Account, &b.Actor, &b.App, &b.Feature, &page.claimUntil); err != nil {
			return page, err
		}
		page.items = append(page.items, b)
	}
	return page, rows.Err()
}

func (s BatchStore) releaseRecoveryPage(ctx context.Context, page batchRecoveryPage) error {
	ids := make([]string, len(page.items))
	for i, item := range page.items {
		ids[i] = item.ID
	}
	if len(ids) == 0 {
		return nil
	}
	placeholders, args := batchTextPlaceholders(ids, 1)
	args = append(args, page.claimUntil)
	// A delivery can become busy after selection. Clear the other claims and
	// let the busy claim expire. The original timestamp fences older workers.
	query := fmt.Sprintf(`WITH unlocked AS (
		SELECT operation_id FROM ai_batch_deliveries
		WHERE operation_id IN (%s) AND recovery_claim_until=$%d
		FOR NO KEY UPDATE SKIP LOCKED
	)
	UPDATE ai_batch_deliveries d SET recovery_claim_until=NULL
	FROM unlocked u WHERE d.operation_id=u.operation_id`, placeholders, len(args))
	_, err := s.DB.ExecContext(ctx, query, args...)
	return err
}

func batchTextPlaceholders(values []string, first int) (string, []any) {
	placeholders := make([]string, len(values))
	args := make([]any, len(values))
	for i, value := range values {
		placeholders[i] = fmt.Sprintf("$%d", first+i)
		args[i] = value
	}
	return strings.Join(placeholders, ","), args
}

func (s BatchStore) clearResult(ctx context.Context, d batchDelivery) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE ai_batch_deliveries SET result_json='' WHERE operation_id=$1 AND phase IN ('acking','delivered') AND expires_at<=$2 AND result_json<>''`,
		d.ID, time.Now().UTC())
	return err
}

func batchChanged(result sql.Result, err error) (bool, error) {
	if err != nil {
		return false, err
	}
	n, err := result.RowsAffected()
	return n == 1, err
}
