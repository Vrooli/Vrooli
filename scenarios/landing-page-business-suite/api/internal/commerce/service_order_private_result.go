package commerce

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"errors"

	"github.com/google/uuid"
)

var (
	ErrServiceOrderBuyerProof           = errors.New("private service order requires its buyer bearer")
	ErrServiceOrderBuyerBindingConflict = errors.New("the buyer bearer is already bound to another order")
	ErrServiceOrderResultDigest         = errors.New("private service order result differs from the verified SHA-256")
	ErrServiceOrderResultRefunded       = errors.New("service order result is unavailable after refund starts")
)

// AuthorizeOrder reports whether the order requires a buyer bearer and, if so,
// checks the proof against the order's durable sandbox binding.
func (s *ServiceOrderSandbox) AuthorizeOrder(ctx context.Context, orderID, bearer string) (bool, error) {
	digest, private, err := s.privateResultBuyerDigest(ctx, orderID)
	if err != nil || !private {
		return private, err
	}
	if subtle.ConstantTimeCompare([]byte(digest), []byte(serviceOrderBuyerDigest(bearer))) != 1 {
		return true, ErrServiceOrderBuyerProof
	}
	return true, nil
}

func (s *ServiceOrderSandbox) privateResultBuyerDigest(ctx context.Context, orderID string) (string, bool, error) {
	parsed, err := uuid.Parse(orderID)
	if err != nil {
		return "", false, sql.ErrNoRows
	}
	var digest sql.NullString
	err = s.db.QueryRowContext(ctx, `SELECT binding.buyer_token_sha256 FROM service_orders AS orders
		LEFT JOIN service_order_private_results AS binding ON binding.order_id=orders.id
		WHERE orders.id=$1`, parsed.String()).Scan(&digest)
	return digest.String, digest.Valid, err
}

func serviceOrderBuyerDigest(bearer string) string {
	if !validServiceOrderSHA256(bearer) {
		return ""
	}
	digest := sha256.Sum256([]byte(bearer))
	return hex.EncodeToString(digest[:])
}

func validServiceOrderSHA256(value string) bool {
	if len(value) != sha256.Size*2 {
		return false
	}
	for _, ch := range value {
		if !(ch >= '0' && ch <= '9' || ch >= 'a' && ch <= 'f') {
			return false
		}
	}
	return true
}
