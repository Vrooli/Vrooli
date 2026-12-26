package commerce

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/google/uuid"
)

var ErrServiceOrderResultNotIssued = errors.New("service order result must be issued before buyer acceptance")

// ServiceOrderResultAcceptance is the buyer's acknowledgment of the issued
// private result. Capture, refund, and bank receipts have their own records.
type ServiceOrderResultAcceptance struct {
	OrderID      string    `json:"order_id"`
	ResultSHA256 string    `json:"result_sha256"`
	ReceiptID    string    `json:"receipt_id"`
	AcceptedAt   time.Time `json:"accepted_at"`
	Mode         string    `json:"mode"`
}

func (s *ServiceOrders) AcceptResult(ctx context.Context, orderID, bearer, digest string) (*ServiceOrderResultAcceptance, error) {
	parsed, err := uuid.Parse(orderID)
	if err != nil {
		return nil, sql.ErrNoRows
	}
	orderID = parsed.String()
	private, err := s.AuthorizeOrder(ctx, orderID, bearer)
	if err != nil {
		return nil, err
	}
	if !private {
		return nil, ErrServiceOrderBuyerProof
	}
	if !validServiceOrderSHA256(digest) {
		return nil, ErrServiceOrderResultDigest
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	// Issuance and refund intent lock the same order. An acknowledgment may
	// precede a refund, but it cannot be added once the refund has started.
	var mode, state string
	err = tx.QueryRowContext(ctx, "SELECT mode, state FROM service_orders WHERE id=$1 FOR UPDATE", orderID).Scan(&mode, &state)
	if err != nil {
		return nil, err
	}
	if state == ServiceOrderRefundPending || state == ServiceOrderRefunded {
		return nil, ErrServiceOrderResultRefunded
	}
	if mode != s.Mode() || state != ServiceOrderReconciled {
		return nil, ErrServiceOrderResultNotIssued
	}

	if err := s.checkResultAccess(ctx, tx, orderID); err != nil {
		return nil, err
	}
	var verified, issued sql.NullString
	var refundRequested bool
	err = tx.QueryRowContext(ctx, `SELECT binding.verified_result_sha256, issued.payload_sha256,
		EXISTS (SELECT 1 FROM service_order_refunds WHERE order_id=binding.order_id)
		FROM service_order_private_results AS binding
		LEFT JOIN service_order_events AS issued ON issued.order_id=binding.order_id
			AND issued.event_id=$2 AND issued.event_kind='result_issued'
		WHERE binding.order_id=$1`, orderID, "result-issued:"+orderID).Scan(&verified, &issued, &refundRequested)
	if err != nil {
		return nil, err
	}
	if refundRequested {
		return nil, ErrServiceOrderResultRefunded
	}
	if !issued.Valid {
		return nil, ErrServiceOrderResultNotIssued
	}
	if !verified.Valid || verified.String != digest || issued.String != digest {
		return nil, ErrServiceOrderResultDigest
	}

	receipt := ServiceOrderResultAcceptance{
		OrderID: orderID, ResultSHA256: digest, ReceiptID: "result-accepted:" + orderID, Mode: mode,
	}
	if _, err := recordServiceOrderEvent(ctx, tx, orderID, receipt.ReceiptID, "result_accepted", receipt.ReceiptID, digest, s.now().UTC()); err != nil {
		return nil, err
	}
	if err := tx.QueryRowContext(ctx, "SELECT created_at FROM service_order_events WHERE event_id=$1", receipt.ReceiptID).Scan(&receipt.AcceptedAt); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	receipt.AcceptedAt = receipt.AcceptedAt.UTC()
	return &receipt, nil
}
