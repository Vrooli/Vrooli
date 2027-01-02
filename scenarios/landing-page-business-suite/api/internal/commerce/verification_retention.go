package commerce

import (
	"context"
	"crypto/subtle"
	"database/sql"
	"errors"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/verification"
	"github.com/vrooli/vrooli/scenarios/offer-desk/servicequote"
)

var (
	ErrVerificationGone      = errors.New("website verification evidence is no longer available")
	ErrVerificationProtected = errors.New("resolve the authorization, capture or ledger hold before erasing website evidence")
)

// The original accounting acknowledgment is immutable across retries, reads,
// acknowledgments and refund requests. Do not base expiry on updated_at.
const verificationReleasedSQL = `(SELECT MIN(e.created_at) FROM service_order_events e
    WHERE e.order_id=orders.id AND e.event_kind IN ('ledger_reconciled','treasury_ledger_receipt'))`
const verificationClosureSQL = `(SELECT c.reason FROM service_order_verification_cleanup c WHERE c.order_id=orders.id)`

const verificationWorkerSQL = `COALESCE((SELECT w.payload_sha256 FROM service_order_events w
    WHERE w.order_id=orders.id AND w.event_id='verification-worker:'||orders.id::text AND w.event_kind='verification_worker_bound'),'')`

type verificationAccess struct {
	released sql.NullTime
	reason   sql.NullString
}

func (a verificationAccess) deadline() time.Time {
	if !a.released.Valid {
		return time.Time{}
	}
	return a.released.Time.UTC().Add(servicequote.VerificationRetrievalWindow)
}

func (a verificationAccess) check(state string, now time.Time) error {
	if a.reason.Valid {
		return ErrVerificationGone
	}
	if a.released.Valid && !now.Before(a.deadline()) {
		return ErrVerificationGone
	}
	if state == ServiceOrderReconciled && !a.released.Valid {
		return ErrServiceOrderRecoveryPending
	}
	return nil
}

// Must be called after locking the order for result issuance or acceptance.
// Deletion takes the same lock. The last successful issuance may already be
// in transit and is never represented as having been recalled.
func (s *ServiceOrders) checkResultAccess(ctx context.Context, tx *sql.Tx, orderID string) error {
	var a verificationAccess
	err := tx.QueryRowContext(ctx, `SELECT `+verificationReleasedSQL+`,`+verificationClosureSQL+`
        FROM service_orders orders WHERE id=$1 AND offer_id=$2 AND offer_version=1 AND mode=$3`, orderID, WebsiteVerificationOffer, s.Mode()).Scan(&a.released, &a.reason)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return a.check(ServiceOrderReconciled, s.now().UTC())
}

type EvidenceRemoval struct {
	OrderID         string    `json:"order_id"`
	Status          string    `json:"status"`
	Reason          string    `json:"reason"`
	ErasedAt        time.Time `json:"seller_erased_at"`
	WorkerConfirmed bool      `json:"worker_confirmed"`
}

type VerificationCleanup struct {
	Examined  int `json:"examined"`
	Erased    int `json:"seller_erased"`
	Confirmed int `json:"worker_confirmed"`
	Pending   int `json:"worker_pending"`
}

// EraseVerification is retryable with the original proof after revocation.
// Returning a deletion receipt conveys no authorization to read an order.
func (s *ServiceOrders) EraseVerification(ctx context.Context, orderID, bearer string) (*EvidenceRemoval, error) {
	digest := serviceOrderBuyerDigest(bearer)
	if digest == "" || !verification.ValidID(orderID) {
		return nil, ErrServiceOrderBuyerProof
	}
	result, _, err := s.cleanVerification(ctx, orderID, "buyer", digest)
	return result, err
}

type verificationCleanupRow struct {
	verificationAccess
	jobID, owner, state, workerPin    string
	refunded                          bool
	erased, workerErased, workerRetry sql.NullTime
	attempts                          int
}

func (s *ServiceOrders) cleanVerification(ctx context.Context, orderID, request, proof string) (*EvidenceRemoval, bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, false, err
	}
	defer tx.Rollback()
	// Lock first, then observe any deletion or refund committed by the prior
	// owner. A joined snapshot taken before a lock wait could be stale.
	var row verificationCleanupRow
	err = tx.QueryRowContext(ctx, `SELECT job_id::text,state FROM service_orders
        WHERE id=$1 AND mode=$3 AND offer_id=$2 AND offer_version=1 FOR UPDATE`, orderID, WebsiteVerificationOffer, s.Mode()).Scan(&row.jobID, &row.state)
	if err != nil {
		return nil, false, err
	}
	err = tx.QueryRowContext(ctx, `SELECT b.buyer_token_sha256,`+verificationReleasedSQL+`, c.reason,c.erased_at,c.worker_erased_at,c.worker_retry_at,
            coalesce(c.worker_attempts,0),r.reconciled_at IS NOT NULL,`+verificationWorkerSQL+`
        FROM service_orders orders JOIN service_order_private_results b ON b.order_id=orders.id
        LEFT JOIN service_order_verification_cleanup c ON c.order_id=orders.id
        LEFT JOIN service_order_refunds r ON r.order_id=orders.id WHERE orders.id=$1`, orderID).
		Scan(&row.owner, &row.released, &row.reason, &row.erased, &row.workerErased, &row.workerRetry, &row.attempts, &row.refunded, &row.workerPin)
	if err != nil {
		return nil, false, err
	}
	if request == "buyer" && subtle.ConstantTimeCompare([]byte(proof), []byte(row.owner)) != 1 {
		return nil, false, ErrServiceOrderBuyerProof
	}
	now := s.now().UTC().Truncate(time.Microsecond)
	reason := row.reason.String
	if reason == "" {
		switch row.state {
		case ServiceOrderReconciled:
			switch {
			case row.refunded:
				reason = "refunded"
			case row.released.Valid && !now.Before(row.deadline()):
				reason = "expired"
			case request != "":
				reason = request
			}
		case ServiceOrderVoided, ServiceOrderDeclined:
			reason = "undelivered"
		case ServiceOrderVerified, ServiceOrderCapturePending, ServiceOrderLedgerPending, ServiceOrderCaptured:
			if request != "" {
				return nil, false, ErrVerificationProtected
			}
			// LPBS already holds the complete verified ZIP. Keep those exact
			// bytes while settlement is unresolved. The worker can let go.
		default:
			return nil, false, ErrVerificationProtected
		}
	}
	erased := reason != "" && !row.erased.Valid
	if erased {
		if _, err = tx.ExecContext(ctx, `WITH removed AS (
            DELETE FROM service_order_verification_reports WHERE order_id=$1 RETURNING duration_ms,provider_cost_micros)
            INSERT INTO service_order_verification_cleanup(order_id,erased_at,reason,duration_ms,provider_cost_micros)
            VALUES($1,$2,$3,(SELECT duration_ms FROM removed),(SELECT provider_cost_micros FROM removed))
            ON CONFLICT(order_id) DO UPDATE SET erased_at=EXCLUDED.erased_at,reason=EXCLUDED.reason,
                duration_ms=EXCLUDED.duration_ms,provider_cost_micros=EXCLUDED.provider_cost_micros`, orderID, now, reason); err != nil {
			return nil, false, err
		}
		if _, err = tx.ExecContext(ctx, `UPDATE service_orders SET job_payload='{}'::jsonb WHERE id=$1`, orderID); err != nil {
			return nil, false, err
		}
		if _, err = tx.ExecContext(ctx, `DELETE FROM service_order_acquisition WHERE order_id=$1`, orderID); err != nil {
			return nil, false, err
		}
		row.erased.Time = now
	}
	// Claim a bounded retry before leaving the transaction. A lost network
	// reply or process restart replays the same worker key after the delay.
	// A replacement launch can reserve a tombstone but cannot attest to
	// removing anything from the original worker.
	worker := s.verificationWorker()
	doRelease := worker != nil && row.workerPin == worker.workerPin && !row.workerErased.Valid && (!row.workerRetry.Valid || !now.Before(row.workerRetry.Time))
	if doRelease {
		retry := now.Add(time.Minute << min(row.attempts, 4))
		if _, err = tx.ExecContext(ctx, `INSERT INTO service_order_verification_cleanup(order_id,worker_attempts,worker_retry_at)
            VALUES($1,1,$2) ON CONFLICT(order_id) DO UPDATE SET
            worker_attempts=service_order_verification_cleanup.worker_attempts+1,worker_retry_at=EXCLUDED.worker_retry_at`,
			orderID, retry); err != nil {
			return nil, false, err
		}
	}
	if err = tx.Commit(); err != nil {
		return nil, false, err
	}
	receipt := &EvidenceRemoval{OrderID: orderID, Reason: reason, ErasedAt: row.erased.Time.UTC(), WorkerConfirmed: row.workerErased.Valid}
	if doRelease {
		release, cancel := context.WithTimeout(ctx, 2*time.Second)
		err = worker.ReleaseWorkerEvidence(release, orderID, row.jobID, row.owner)
		cancel()
		if err == nil {
			_, err = s.db.ExecContext(ctx, `UPDATE service_order_verification_cleanup
                    SET worker_erased_at=$2,worker_retry_at=NULL WHERE order_id=$1 AND worker_erased_at IS NULL`, orderID, s.now().UTC())
			receipt.WorkerConfirmed = err == nil
		}
	}
	receipt.Status = "worker_pending"
	if receipt.WorkerConfirmed {
		receipt.Status = "erased"
	}
	return receipt, erased, nil
}

// SweepVerificationEvidence processes one bounded page. No job submission,
// settlement, refund or ledger operation can originate from this path.
func (s *ServiceOrders) SweepVerificationEvidence(ctx context.Context) (VerificationCleanup, error) {
	var out VerificationCleanup
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	now := s.now().UTC()
	// Prioritize local erasure over worker-only retries. A fresh capture
	// validates the durable archive before claiming its first release. The
	// sweeper resumes existing releases or removes terminal deliveries.
	rows, err := tx.QueryContext(ctx, `WITH candidates AS (
        SELECT orders.id,orders.created_at,
            c.erased_at IS NULL AND (orders.state IN ('declined','voided') OR r.reconciled_at IS NOT NULL
                OR (orders.state='reconciled' AND `+verificationReleasedSQL+` <= $3)) AS seller_due,
            c.worker_erased_at IS NULL AND (c.worker_retry_at<=$2 OR
                (c.worker_retry_at IS NULL AND orders.state IN ('reconciled','declined','voided')))
                AND $4<>'' AND `+verificationWorkerSQL+`=$4 AS worker_due
        FROM service_orders orders
        JOIN service_order_private_results b ON b.order_id=orders.id
        LEFT JOIN service_order_verification_cleanup c ON c.order_id=orders.id
        LEFT JOIN service_order_refunds r ON r.order_id=orders.id
        WHERE orders.mode=$5 AND orders.offer_id=$1 AND orders.offer_version=1
            AND orders.state IN ('capture_pending','ledger_pending','captured','reconciled','declined','voided')
    ) SELECT id::text FROM candidates WHERE seller_due OR worker_due
        ORDER BY seller_due DESC NULLS LAST,created_at,id LIMIT 32`, WebsiteVerificationOffer, now, now.Add(-servicequote.VerificationRetrievalWindow), s.verificationWorkerPin(), s.Mode())
	if err != nil {
		return out, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return out, err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return out, err
	}
	if err := tx.Commit(); err != nil {
		return out, err
	}
	var failures error
	for _, id := range ids {
		if err := ctx.Err(); err != nil {
			return out, errors.Join(failures, err)
		}
		out.Examined++
		receipt, removed, err := s.cleanVerification(ctx, id, "", "")
		if err != nil {
			failures = errors.Join(failures, err)
			continue
		}
		if removed {
			out.Erased++
		}
		if receipt.WorkerConfirmed {
			out.Confirmed++
		} else {
			out.Pending++
		}
	}
	return out, failures
}
