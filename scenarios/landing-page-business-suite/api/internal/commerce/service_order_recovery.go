package commerce

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"time"
)

var (
	ErrServiceOrderCancelConflict  = errors.New("cancellation requires an uncaptured, unverified authorization")
	ErrServiceOrderRecoveryPending = errors.New("service order recovery is pending")
)

// CancelVerification competes with the verification transition on the same
// authorized row. Only one can win. The event distinguishes a buyer request
// from a missing report while both follow the existing no-delivery void path.
// A verified report, uncertain capture or known transfer must never be voided.
func (s *ServiceOrders) CancelVerification(ctx context.Context, orderID, buyer string) (*ServiceOrder, error) {
	order, err := s.privateVerificationOrder(ctx, orderID, buyer)
	if err != nil {
		return nil, err
	}
	return s.cancelUnverified(ctx, order, "buyer")
}

func (s *ServiceOrders) cancelUnverified(ctx context.Context, order *serviceOrderRecord, actor string) (*ServiceOrder, error) {
	switch order.State {
	case ServiceOrderVoided:
		return publicOrder(order), nil
	case ServiceOrderAuthorized:
		err := s.transition(ctx, order.ID, OrderTransition{
			EventID: actor + "-cancel:" + order.ID, Kind: actor + "_cancel_requested", ReceiptID: order.AuthorizationID,
			State: ServiceOrderVerifyFailed, Expected: ServiceOrderAuthorized,
		})
		// Re-read the winner even after a lost commit acknowledgement.
		order, readErr := s.Get(ctx, byOrderID(order.ID, ""))
		if readErr != nil || (err != nil && order.State == ServiceOrderAuthorized) {
			return nil, ErrServiceOrderRecoveryPending
		}
		if order.State == ServiceOrderVoided {
			return publicOrder(order), nil
		}
		return s.voidUncaptured(ctx, order)
	case ServiceOrderVerifyFailed:
		return s.voidUncaptured(ctx, order)
	default:
		return nil, ErrServiceOrderCancelConflict
	}
}

func (s *ServiceOrders) privateVerificationOrder(ctx context.Context, orderID, buyer string) (*serviceOrderRecord, error) {
	private, err := s.AuthorizeOrder(ctx, orderID, buyer)
	if err != nil {
		return nil, err
	}
	if !private {
		return nil, ErrServiceOrderBuyerProof
	}
	order, err := s.Get(ctx, byOrderID(orderID, ""))
	if err != nil {
		return nil, err
	}
	if order.OfferID != WebsiteVerificationOffer || order.OfferVersion != 1 || order.Mode != s.Mode() {
		return nil, ErrServiceOrderBuyerProof
	}
	return order, nil
}

// A review is a durable request to the seller, never a reversal or a new
// payment. It neither changes result access nor invents a ledger posting.
type X402RefundReview struct {
	OrderID     string     `json:"order_id"`
	ReviewID    string     `json:"review_id"`
	Status      string     `json:"status"`
	Mode        string     `json:"mode"`
	CaptureID   string     `json:"capture_id"`
	AmountMinor int64      `json:"amount_minor"`
	Currency    string     `json:"currency"`
	RequestedAt time.Time  `json:"requested_at"`
	DecidedAt   *time.Time `json:"decided_at,omitempty"`
}

func (s *ServiceOrders) RequestX402RefundReview(ctx context.Context, orderID, buyer string) (*X402RefundReview, error) {
	order, err := s.privateVerificationOrder(ctx, orderID, buyer)
	if err != nil {
		return nil, err
	}
	receipt, err := order.public().X402Receipt()
	if err != nil {
		return nil, ErrServiceOrderRefundConflict
	}
	review := &X402RefundReview{OrderID: order.ID, ReviewID: "refund-review:" + order.ID, Status: "requested", Mode: order.Mode, CaptureID: order.CaptureID, AmountMinor: order.AmountMinor, Currency: order.Currency}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, ErrServiceOrderRecoveryPending
	}
	defer tx.Rollback()
	digest := fmt.Sprintf("%x", sha256.Sum256([]byte(receipt)))
	if _, err := recordServiceOrderEvent(ctx, tx, order.ID, review.ReviewID, "refund_review_requested", order.CaptureID, digest, s.now().UTC()); err != nil {
		return nil, ErrServiceOrderRecoveryPending
	}
	if err := tx.QueryRowContext(ctx, `SELECT r.created_at,coalesce(d.receipt_id,'requested'),d.created_at
        FROM service_order_events r LEFT JOIN service_order_events d ON d.order_id=r.order_id
            AND d.event_id='refund-decision:'||r.order_id::text AND d.event_kind='refund_review_decided'
        WHERE r.event_id=$1 AND r.order_id=$2 AND r.receipt_id=$3`, review.ReviewID, order.ID, order.CaptureID).Scan(&review.RequestedAt, &review.Status, &review.DecidedAt); err != nil {
		return nil, ErrServiceOrderRecoveryPending
	}
	if err := tx.Commit(); err != nil {
		return nil, ErrServiceOrderRecoveryPending
	}
	return review, nil
}

func (s *ServiceOrders) voidUncaptured(ctx context.Context, order *serviceOrderRecord) (*ServiceOrder, error) {
	if order.State != ServiceOrderVerifyFailed || order.AuthorizationID == "" || order.CaptureID != "" || order.Mode != s.Mode() {
		return nil, ErrServiceOrderCancelConflict
	}
	void, voidErr := s.provider.Void(ctx, ServiceOrderVoidRequest{OrderID: order.ID, JobID: order.JobID, ResourceID: order.resourceID(), PriceID: order.X402PriceID, Payer: order.X402Payer, Network: order.X402Network, AuthorizationID: order.AuthorizationID, IdempotencyKey: serviceOrderProviderKey(order.ID, "void"), Door: order.Door})
	if voidErr != nil {
		return nil, fmt.Errorf("%w: %w", ErrServiceOrderRecoveryPending, voidErr)
	}
	if void.Sandbox == s.production || !void.Voided || void.EventID == "" || void.VoidID == "" {
		return nil, ErrServiceOrderRecoveryPending
	}
	if err := s.transition(ctx, order.ID, OrderTransition{EventID: void.EventID, Kind: "void", ReceiptID: void.VoidID, State: ServiceOrderVoided, Expected: ServiceOrderVerifyFailed}); err != nil {
		return nil, err
	}
	return s.getOrder(ctx, order.ID)
}
