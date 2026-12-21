package commerce

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/verification"
)

// VerificationCase is the seller's view of the existing order and its receipts.
// Never serialize the order, job, customer proof, wallet, ZIP or payment headers.
type VerificationCase struct {
	OrderID         string     `json:"order_id"`
	Mode            string     `json:"mode"`
	State           string     `json:"state"`
	Door            string     `json:"door"`
	AmountMinor     int64      `json:"amount_minor"`
	Currency        string     `json:"currency"`
	CreatedAt       time.Time  `json:"created_at"`
	AuthorizationID string     `json:"authorization_id,omitempty"`
	CaptureID       string     `json:"capture_id,omitempty"`
	PostingID       string     `json:"ledger_posting_id,omitempty"`
	ReceiptID       string     `json:"ledger_receipt_id,omitempty"`
	RefundPostingID string     `json:"refund_posting_id,omitempty"`
	RefundReceiptID string     `json:"refund_receipt_id,omitempty"`
	RefundReview    string     `json:"refund_review,omitempty"`
	Archive         string     `json:"archive"`
	SHA256          string     `json:"result_sha256,omitempty"`
	Issued          bool       `json:"issued"`
	Accepted        bool       `json:"accepted"`
	ExpiresAt       *time.Time `json:"expires_at,omitempty"`
	ErasedAt        *time.Time `json:"seller_erased_at,omitempty"`
	Reason          string     `json:"removal_reason,omitempty"`
	WorkerState     string     `json:"worker_state"`
	WorkerAttempts  int        `json:"worker_attempts"`
	WorkerRetryAt   *time.Time `json:"worker_retry_at,omitempty"`
	WorkerErasedAt  *time.Time `json:"worker_erased_at,omitempty"`
	DurationMS      *int64     `json:"duration_ms,omitempty"`
	ProviderCost    *int64     `json:"provider_cost_usd_micros,omitempty"`
}

type VerificationCases struct {
	Cases []VerificationCase `json:"cases"`
	Next  string             `json:"next_after,omitempty"`
}

// Bound each pass to 20 records. Only hashes are inspected inside PostgreSQL.
// The full ZIP and original job never cross this query's trust boundary.
func (s *ServiceOrders) VerificationCases(ctx context.Context, after, id string) (VerificationCases, error) {
	out := VerificationCases{Cases: []VerificationCase{}}
	if after != "" && (!verification.ValidID(after) || id != "") || id != "" && !verification.ValidID(id) {
		return out, sql.ErrNoRows
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx, `SELECT orders.id::text,orders.mode,
        `+serviceOrderStateSQL+`,
        orders.door,orders.amount_minor,orders.currency,orders.created_at,
        coalesce(orders.authorization_id,''),coalesce(orders.capture_id,''),
        coalesce(orders.ledger_posting_id,''),coalesce(orders.ledger_receipt_id,''),
        coalesce(r.refund_ledger_posting_id,''),coalesce(r.refund_ledger_receipt_id,''),
        CASE WHEN request.event_id IS NULL THEN '' ELSE coalesce(decision.receipt_id,'requested') END,
        CASE WHEN c.erased_at IS NOT NULL THEN 'removed' WHEN b.verified_result_sha256 IS NULL THEN 'none'
            WHEN report.order_id IS NULL THEN 'missing'
            WHEN orders.verification_id='website-report:'||report.verification_id::text
                AND encode(sha256(report.report_zip),'hex')=b.verified_result_sha256 THEN 'intact' ELSE 'damaged' END,
        coalesce(b.verified_result_sha256,''),
        EXISTS(SELECT 1 FROM service_order_events e WHERE e.order_id=orders.id AND e.event_kind='result_issued'),
        EXISTS(SELECT 1 FROM service_order_events e WHERE e.order_id=orders.id AND e.event_kind='result_accepted'),
        `+verificationReleasedSQL+`,c.erased_at,coalesce(c.reason,''),coalesce(c.worker_attempts,0),c.worker_retry_at,c.worker_erased_at,
        coalesce(c.duration_ms,report.duration_ms),coalesce(c.provider_cost_micros,report.provider_cost_micros),
        `+verificationWorkerSQL+`,coalesce(orders.verification_id,''),coalesce(verified.payload_sha256,'')
        FROM service_orders orders
        JOIN service_order_private_results b ON b.order_id=orders.id
        LEFT JOIN service_order_verification_cleanup c ON c.order_id=orders.id
        LEFT JOIN service_order_verification_reports report ON report.order_id=orders.id
        LEFT JOIN service_order_refunds r ON r.order_id=orders.id
        LEFT JOIN service_order_events verified ON verified.order_id=orders.id AND verified.event_id='verification:'||orders.verification_id
            AND verified.event_kind='verification_passed' AND verified.receipt_id=orders.verification_id
        LEFT JOIN service_order_events request ON request.order_id=orders.id AND request.event_id='refund-review:'||orders.id::text
        LEFT JOIN service_order_events decision ON decision.order_id=orders.id AND decision.event_id='refund-decision:'||orders.id::text
        WHERE orders.offer_id=$1 AND orders.offer_version=1 AND orders.mode=$4
            AND ($2='' OR orders.id>nullif($2,'')::uuid) AND ($3='' OR orders.id=nullif($3,'')::uuid)
        ORDER BY orders.id LIMIT 21`, WebsiteVerificationOffer, after, id, s.Mode())
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		if len(out.Cases) == 20 {
			out.Next = out.Cases[19].OrderID
			break
		}
		var c VerificationCase
		var workerPin, reportID, eventDigest string
		var access verificationAccess
		if err = rows.Scan(&c.OrderID, &c.Mode, &c.State, &c.Door, &c.AmountMinor, &c.Currency, &c.CreatedAt,
			&c.AuthorizationID, &c.CaptureID, &c.PostingID, &c.ReceiptID, &c.RefundPostingID, &c.RefundReceiptID, &c.RefundReview,
			&c.Archive, &c.SHA256, &c.Issued, &c.Accepted, &access.released, &c.ErasedAt, &c.Reason,
			&c.WorkerAttempts, &c.WorkerRetryAt, &c.WorkerErasedAt, &c.DurationMS, &c.ProviderCost, &workerPin, &reportID, &eventDigest); err != nil {
			return out, err
		}
		switch {
		case c.WorkerErasedAt != nil:
			c.WorkerState = "confirmed"
		case workerPin == "" || workerPin != s.verificationWorkerPin():
			c.WorkerState = "original_worker_unavailable"
		case c.WorkerAttempts > 0:
			c.WorkerState = "pending"
		default:
			c.WorkerState = "bound"
		}
		if c.Archive == "intact" && (c.DurationMS == nil || c.ProviderCost == nil ||
			verificationEventDigest(reportID, c.SHA256, *c.DurationMS, *c.ProviderCost) != eventDigest) {
			c.Archive = "damaged"
		}
		if access.released.Valid {
			expiry := access.deadline()
			c.ExpiresAt = &expiry
			if c.ErasedAt == nil && !s.now().UTC().Before(expiry) {
				c.Archive = "expired"
			}
		}
		out.Cases = append(out.Cases, c)
	}
	if err = rows.Err(); err != nil {
		return out, err
	}
	if id != "" && len(out.Cases) == 0 {
		return out, sql.ErrNoRows
	}
	return out, nil
}

func (s *ServiceOrders) RemoveVerification(ctx context.Context, orderID string) (*EvidenceRemoval, error) {
	if !verification.ValidID(orderID) {
		return nil, sql.ErrNoRows
	}
	receipt, _, err := s.cleanVerification(ctx, orderID, "operator", "")
	return receipt, err
}

var ErrVerificationAction = errors.New("action is unavailable for this verification state")

// RecoverVerification can resume a persisted attempt only. It cannot create
// a job, authorize a purchase, choose new terms, or start a refund.
func (s *ServiceOrders) RecoverVerification(ctx context.Context, id, action string) error {
	if !verification.ValidID(id) {
		return sql.ErrNoRows
	}
	order, err := s.loadRecord(ctx, byOrderID(id, ""))
	if err != nil {
		return err
	}
	if order.OfferID != WebsiteVerificationOffer || order.OfferVersion != 1 {
		return sql.ErrNoRows
	}
	switch action {
	case "observe_capture":
		if order.State != ServiceOrderCapturePending || !x402Door(order.Door) {
			return ErrVerificationAction
		}
		provider := s.provider
		if router, ok := provider.(*ServiceOrderProviderRouter); ok && router != nil {
			provider = router.Treasury
		}
		treasury, ok := provider.(*TreasuryX402ServiceOrderProvider)
		if !ok || treasury == nil {
			return ErrVerificationAction
		}
		receipt, readErr := treasury.ObserveCapture(ctx, order.captureRequest())
		_, err = s.finishCapture(ctx, order, receipt, readErr)
	case "retry_capture":
		if order.State != ServiceOrderCapturePending && order.State != ServiceOrderVerified {
			return ErrVerificationAction
		}
		_, err = s.VerifyAndCapture(ctx, id)
	case "reconcile":
		if order.State != ServiceOrderCaptured && order.State != ServiceOrderLedgerPending {
			return ErrVerificationAction
		}
		_, err = s.Reconcile(ctx, id)
	case "void_unverified":
		_, err = s.cancelUnverified(ctx, order, "operator")
	case "resume_refund":
		_, err = s.refund(ctx, id, true)
	case "manual_return_required", "declined":
		return s.decideRefundReview(ctx, order, action)
	default:
		return ErrVerificationAction
	}
	return err
}

// These dispositions are human review outcomes. Neither path moves money
// or records a refund on the ledger. The decision is bound to the original
// signed-payment receipt, survives evidence deletion and cannot be reversed
// by replaying the other action.
func (s *ServiceOrders) decideRefundReview(ctx context.Context, order *serviceOrderRecord, disposition string) error {
	receipt, err := order.public().X402Receipt()
	if err != nil {
		return ErrVerificationAction
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var digest string
	err = tx.QueryRowContext(ctx, `SELECT payload_sha256 FROM service_order_events
        WHERE order_id=$1 AND event_id=$2 AND event_kind='refund_review_requested' AND receipt_id=$3 FOR UPDATE`,
		order.ID, "refund-review:"+order.ID, order.CaptureID).Scan(&digest)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrVerificationAction
	}
	if err != nil {
		return err
	}
	if digest != fmt.Sprintf("%x", sha256.Sum256([]byte(receipt))) {
		return ErrVerificationAction
	}
	eventID := "refund-decision:" + order.ID
	var prior string
	err = tx.QueryRowContext(ctx, "SELECT receipt_id FROM service_order_events WHERE order_id=$1 AND event_id=$2", order.ID, eventID).Scan(&prior)
	if err == nil && prior != disposition {
		return ErrVerificationAction
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	decision := fmt.Sprintf("%x", sha256.Sum256([]byte(digest+":"+disposition)))
	if _, err = recordServiceOrderEvent(ctx, tx, order.ID, eventID, "refund_review_decided", disposition, decision, s.now().UTC()); err != nil {
		return err
	}
	return tx.Commit()
}
