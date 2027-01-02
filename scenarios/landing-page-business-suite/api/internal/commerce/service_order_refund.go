package commerce

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	sharedpb "github.com/vrooli/vrooli/packages/proto/gen/go/money-ledger/v1/shared"
	"google.golang.org/protobuf/types/known/timestamppb"
)

const serviceOrderRefundCategory = "test.service_order.refund"

var (
	ErrServiceOrderRefundConflict = errors.New("service order refund refused")
	ErrServiceOrderRefundPending  = errors.New("service order refund pending; retry the same order")
)

type ServiceOrderRefundRequest struct {
	OrderID, JobID, CaptureID, IdempotencyKey, Door, Currency string
	AmountMinor                                               int64
}

type ServiceOrderRefundReceipt struct {
	EventID, RefundID string
	Sandbox, Refunded bool
}

type ServiceOrderSandboxRefundProvider interface {
	Refund(context.Context, ServiceOrderRefundRequest) (ServiceOrderRefundReceipt, error)
}

type ServiceOrderRefundLedgerWriter interface {
	IngestSandboxRefund(context.Context, *sharedpb.MoneyEvent) (ServiceOrderLedgerReceipt, error)
}

// Refund records one full refund for a reconciled local test capture. The
// provider key and Ledger event are derived from durable order facts so both
// effects can be retried after an uncertain response.
func (s *ServiceOrders) Refund(ctx context.Context, orderID string) (*ServiceOrder, error) {
	return s.refund(ctx, orderID, false)
}

func (s *ServiceOrders) refund(ctx context.Context, orderID string, resumeOnly bool) (*ServiceOrder, error) {
	load := s.Get
	if resumeOnly {
		load = s.loadRecord
	}
	order, err := load(ctx, byOrderID(orderID, ""))
	if err != nil {
		return nil, err
	}
	if resumeOnly {
		if order.OfferID != WebsiteVerificationOffer || order.OfferVersion != 1 || !localTestDoor(order.Door) ||
			(order.State != ServiceOrderRefundPending && order.State != ServiceOrderRefunded) {
			return nil, ErrServiceOrderRefundConflict
		}
		order.JobInput = nil
	}
	if order.State == ServiceOrderRefunded {
		return publicOrder(order), nil
	}
	if order.State != ServiceOrderReconciled && order.State != ServiceOrderRefundPending {
		return nil, fmt.Errorf("%w while order is %s", ErrServiceOrderRefundConflict, order.State)
	}
	paymentProvider := s.provider
	if router, ok := paymentProvider.(*ServiceOrderProviderRouter); ok && router != nil {
		paymentProvider = router.LocalTest
	}
	provider, providerOK := paymentProvider.(ServiceOrderSandboxRefundProvider)
	ledger, ledgerOK := s.ledger.(ServiceOrderRefundLedgerWriter)
	if !localTestDoor(order.Door) || order.Mode != serviceOrderSandboxMode || order.Currency != "USD" || !providerOK || !ledgerOK {
		return nil, fmt.Errorf("%w: this order has no supported sandbox refund rail", ErrServiceOrderRefundConflict)
	}
	if err := s.requestRefund(ctx, order); err != nil {
		if errors.Is(err, ErrServiceOrderRefundConflict) || errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
		return nil, fmt.Errorf("%w: store intent: %v", ErrServiceOrderRefundPending, err)
	}
	if order.RefundID == "" {
		providerReceipt, err := provider.Refund(ctx, ServiceOrderRefundRequest{
			OrderID: order.ID, JobID: order.JobID, CaptureID: order.CaptureID, Door: order.Door,
			IdempotencyKey: serviceOrderProviderKey(order.ID, "refund"), AmountMinor: order.AmountMinor, Currency: order.Currency,
		})
		if err != nil {
			return nil, fmt.Errorf("%w: sandbox provider: %v", ErrServiceOrderRefundPending, err)
		}
		if !providerReceipt.Sandbox || !providerReceipt.Refunded || strings.TrimSpace(providerReceipt.EventID) == "" || strings.TrimSpace(providerReceipt.RefundID) == "" || providerReceipt.RefundID == order.CaptureID {
			return nil, fmt.Errorf("%w: provider did not confirm a sandbox refund", ErrServiceOrderRefundPending)
		}
		if err := s.recordRefund(ctx, order.ID, providerReceipt); err != nil {
			return nil, fmt.Errorf("%w: store provider receipt: %v", ErrServiceOrderRefundPending, err)
		}
	}
	event, err := s.refundMoneyEvent(ctx, order)
	if err != nil {
		return nil, fmt.Errorf("%w: read refund event: %v", ErrServiceOrderRefundPending, err)
	}
	receipt, err := ledger.IngestSandboxRefund(ctx, event)
	if err != nil {
		return nil, fmt.Errorf("%w: Money Ledger: %v", ErrServiceOrderRefundPending, err)
	}
	if receipt.ExternalID != event.ExternalId || strings.TrimSpace(receipt.PostingID) == "" || strings.TrimSpace(receipt.ReceiptID) == "" ||
		receipt.PostingID == order.LedgerPostingID || receipt.ReceiptID == order.LedgerReceiptID {
		return nil, fmt.Errorf("%w: Money Ledger returned a mismatched or incomplete refund receipt", ErrServiceOrderRefundPending)
	}
	if err := s.completeRefund(ctx, order.ID, receipt); err != nil {
		return nil, fmt.Errorf("%w: store Ledger receipt: %v", ErrServiceOrderRefundPending, err)
	}
	refunded, err := load(ctx, byOrderID(order.ID, ""))
	if err != nil {
		return nil, fmt.Errorf("%w: read order: %v", ErrServiceOrderRefundPending, err)
	}
	if resumeOnly {
		refunded.JobInput = nil
	}
	return publicOrder(refunded), nil
}

func (s *ServiceOrders) requestRefund(ctx context.Context, order *serviceOrderRecord) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	// Serialize starting a refund with durable result issuance. Capture facts and
	// routing are immutable once reconciliation has completed.
	var state string
	if err := tx.QueryRowContext(ctx, `SELECT state FROM service_orders WHERE id=$1 FOR UPDATE`, order.ID).Scan(&state); err != nil {
		return err
	}
	if state != ServiceOrderReconciled || order.LedgerReceiptID == "" {
		return fmt.Errorf("%w: the original capture is not reconciled", ErrServiceOrderRefundConflict)
	}
	var matches bool
	err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM service_order_ledger_outbox
		WHERE order_id=$1 AND fixture_id=$2 AND adapter_id=$3 AND book_id=$4 AND account_id=$5
		AND capture_id=$6 AND amount_minor=$7 AND currency=$8 AND posting_id=$9 AND delivered_at IS NOT NULL)`,
		order.ID, s.target.FixtureID, s.target.AdapterID, s.target.BookID, s.target.RevenueAccountID,
		order.CaptureID, order.AmountMinor, order.Currency, order.LedgerPostingID).Scan(&matches)
	if err != nil {
		return err
	}
	if !matches {
		return fmt.Errorf("%w: the capture does not match the configured test Ledger target", ErrServiceOrderRefundConflict)
	}
	now := s.now().UTC()
	if _, err := tx.ExecContext(ctx, `INSERT INTO service_order_refunds(order_id,requested_at) VALUES($1,$2) ON CONFLICT(order_id) DO NOTHING`, order.ID, now); err != nil {
		return err
	}
	digest := fmt.Sprintf("%x", sha256.Sum256([]byte(order.CaptureID)))
	if _, err := recordServiceOrderEvent(ctx, tx, order.ID, "refund-request:"+order.ID, "refund_requested", order.CaptureID, digest, now); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *ServiceOrders) recordRefund(ctx context.Context, orderID string, receipt ServiceOrderRefundReceipt) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var existing sql.NullString
	if err := tx.QueryRowContext(ctx, `SELECT refund_id FROM service_order_refunds WHERE order_id=$1 FOR UPDATE`, orderID).Scan(&existing); err != nil {
		return err
	}
	payload, _ := json.Marshal(receipt)
	digest := fmt.Sprintf("%x", sha256.Sum256(payload))
	now := s.now().UTC()
	duplicate, err := recordServiceOrderEvent(ctx, tx, orderID, receipt.EventID, "refund", receipt.RefundID, digest, now)
	if err != nil {
		return err
	}
	if existing.Valid {
		if !duplicate || existing.String != receipt.RefundID {
			return errors.New("sandbox provider returned a different refund for the same order")
		}
		return tx.Commit()
	}
	if _, err := tx.ExecContext(ctx, `UPDATE service_order_refunds SET refund_id=$2,refunded_at=$3 WHERE order_id=$1`, orderID, receipt.RefundID, now); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *ServiceOrders) refundMoneyEvent(ctx context.Context, order *serviceOrderRecord) (*sharedpb.MoneyEvent, error) {
	var refundID string
	var occurred time.Time
	if err := s.db.QueryRowContext(ctx, `SELECT refund_id,refunded_at FROM service_order_refunds WHERE order_id=$1`, order.ID).Scan(&refundID, &occurred); err != nil {
		return nil, err
	}
	return &sharedpb.MoneyEvent{
		ExternalId: serviceOrderProviderKey(order.ID, "refund") + ":" + refundID,
		AdapterId:  s.target.AdapterID, BookId: s.target.BookID, AccountId: s.target.RevenueAccountID,
		AmountMinor: -order.AmountMinor, Currency: order.Currency,
		OccurredAt: timestamppb.New(occurred.UTC()), FetchedAt: timestamppb.New(occurred.UTC()), Basis: sharedpb.Basis_BASIS_DERIVED,
		Description: "TEST ONLY sandbox refund of capture " + order.CaptureID + "; no real funds moved",
		Category:    serviceOrderRefundCategory,
	}, nil
}

func (s *ServiceOrders) completeRefund(ctx context.Context, orderID string, receipt ServiceOrderLedgerReceipt) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var existing, existingReceipt sql.NullString
	if err := tx.QueryRowContext(ctx, `SELECT refund_ledger_posting_id,refund_ledger_receipt_id FROM service_order_refunds WHERE order_id=$1 FOR UPDATE`, orderID).Scan(&existing, &existingReceipt); err != nil {
		return err
	}
	if existing.Valid || existingReceipt.Valid {
		if existing.String != receipt.PostingID || existingReceipt.String != receipt.ReceiptID {
			return errors.New("Money Ledger returned a different refund posting or receipt for the same order")
		}
		return tx.Commit()
	}
	now := s.now().UTC()
	digest := fmt.Sprintf("%x", sha256.Sum256([]byte(receipt.PostingID+":"+receipt.ReceiptID)))
	if _, err := recordServiceOrderEvent(ctx, tx, orderID, "ledger-ack:"+receipt.ExternalID, "refund_ledger_reconciled", receipt.PostingID, digest, now); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE service_order_refunds SET refund_ledger_posting_id=$2,refund_ledger_receipt_id=$3,reconciled_at=$4 WHERE order_id=$1`, orderID, receipt.PostingID, receipt.ReceiptID, now); err != nil {
		return err
	}
	return tx.Commit()
}
