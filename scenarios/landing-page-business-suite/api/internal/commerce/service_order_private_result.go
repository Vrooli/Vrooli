package commerce

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"errors"
	"strings"

	"github.com/google/uuid"
	"github.com/vrooli/vrooli/scenarios/device-control/verification"
	"github.com/vrooli/vrooli/scenarios/device-control/verification/bundle"
)

var (
	ErrServiceOrderBuyerProof           = errors.New("private service order requires its buyer bearer")
	ErrServiceOrderBuyerBindingConflict = errors.New("the buyer bearer is already bound to another order")
	ErrServiceOrderResultDigest         = errors.New("private service order result differs from the verified SHA-256")
	ErrServiceOrderResultRefunded       = errors.New("service order result is unavailable after refund starts")
)

// A human CI label belongs to one buyer. Its storage identity never
// exposes the raw label or the buyer secret, even for a public fixture.
func scopedVerificationKey(key, digest string) string {
	sum := sha256.Sum256([]byte("website-verification:v1\x00" + digest + "\x00" + key))
	return "verification:" + hex.EncodeToString(sum[:])
}

// Preserve exact retries for pre-scope private orders, but only after the
// original buyer has matched. Fresh orders never reserve another buyer's key.
func (s *ServiceOrders) verificationStorageKey(ctx context.Context, key, digest string) (string, error) {
	var stored string
	err := s.db.QueryRowContext(ctx, `SELECT orders.idempotency_key FROM service_orders AS orders
		JOIN service_order_private_results AS binding ON binding.order_id=orders.id
		WHERE binding.buyer_token_sha256=$1 AND orders.offer_id=$2 AND orders.offer_version=1 AND orders.mode=$3`,
		digest, WebsiteVerificationOffer, s.Mode()).Scan(&stored)
	scoped := scopedVerificationKey(key, digest)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return scoped, nil
	case err != nil:
		return "", err
	case stored == scoped || stored == key:
		return stored, nil
	default:
		return "", ErrServiceOrderBuyerBindingConflict
	}
}

// RecoverVerificationOrder is a private read after the buyer lost an order
// response. Both identifiers must belong to the same sandbox order. A miss
// conveys no information about other buyers. Do not re-quote, run or pay.
func (s *ServiceOrders) RecoverVerificationOrder(ctx context.Context, key, bearer string) (*ServiceOrder, error) {
	digest := serviceOrderBuyerDigest(bearer)
	if digest == "" {
		return nil, ErrServiceOrderBuyerProof
	}
	if strings.TrimSpace(key) == "" {
		return nil, sql.ErrNoRows
	}
	var id string
	err := s.db.QueryRowContext(ctx, `SELECT orders.id::text FROM service_orders AS orders
		JOIN service_order_private_results AS binding ON binding.order_id=orders.id
		WHERE orders.idempotency_key IN ($1,$5) AND binding.buyer_token_sha256=$2
		  AND orders.offer_id=$3 AND orders.offer_version=1 AND orders.mode=$4`,
		key, digest, WebsiteVerificationOffer, s.Mode(), scopedVerificationKey(key, digest)).Scan(&id)
	if err != nil {
		return nil, err
	}
	return s.GetOrder(ctx, id)
}

// AuthorizeOrder reports whether the order requires a buyer bearer and, if so,
// checks the proof against the order's durable sandbox binding.
func (s *ServiceOrders) AuthorizeOrder(ctx context.Context, orderID, bearer string) (bool, error) {
	digest, private, err := s.privateResultBuyerDigest(ctx, orderID)
	if err != nil || !private {
		return private, err
	}
	if subtle.ConstantTimeCompare([]byte(digest), []byte(serviceOrderBuyerDigest(bearer))) != 1 {
		return true, ErrServiceOrderBuyerProof
	}
	return true, nil
}

func (s *ServiceOrders) privateResultBuyerDigest(ctx context.Context, orderID string) (string, bool, error) {
	parsed, err := uuid.Parse(orderID)
	if err != nil {
		return "", false, sql.ErrNoRows
	}
	var digest sql.NullString
	var version serviceOrderOfferVersion
	err = s.db.QueryRowContext(ctx, `SELECT binding.buyer_token_sha256,orders.offer_id,orders.offer_version FROM service_orders AS orders
		LEFT JOIN service_order_private_results AS binding ON binding.order_id=orders.id
		WHERE orders.id=$1 AND orders.mode=$2`, parsed.String(), s.Mode()).Scan(&digest, &version.id, &version.version)
	if err == nil && !digest.Valid && (version.id == WebsiteVerificationOffer || s.inputs[version].PrivateResult) {
		return "", true, ErrServiceOrderBuyerProof
	}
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

// VerificationDelivery is the approved archive and a summary derived from
// those exact bytes. No secondary result or score is stored.
type VerificationDelivery struct {
	ZIP           []byte
	Passed, Total int
}

// VerificationZIP retrieves the exact bytes persisted before capture. A
// runner's cache or network availability can no longer change a delivery.
func (s *ServiceOrders) VerificationZIP(ctx context.Context, orderID, bearer string) (*VerificationDelivery, error) {
	private, err := s.AuthorizeOrder(ctx, orderID, bearer)
	if err != nil {
		return nil, err
	}
	if !private {
		return nil, ErrServiceOrderBuyerProof
	}
	return s.storedVerificationZIP(ctx, orderID, ServiceOrderReconciled)
}

// verificationArchive binds both the immutable verification transition and
// the buyer-specific delivery hash. Only the unmodified original package can
// be read, captured, or restored from an independently retained copy.
type verificationArchive struct {
	digest, buyer, reportID, eventDigest string
	input                                []byte
	verificationAccess
}

const verificationArchiveFrom = ` FROM service_orders orders
    JOIN service_order_private_results b ON b.order_id=orders.id
    JOIN service_order_events e ON e.order_id=orders.id AND e.event_id='verification:'||orders.verification_id
        AND e.event_kind='verification_passed' AND e.receipt_id=orders.verification_id
    LEFT JOIN service_order_verification_reports report ON report.order_id=orders.id
    WHERE orders.id=$1 AND orders.state=$2 AND orders.mode=$4
        AND orders.offer_id=$3 AND orders.offer_version=1
        AND NOT EXISTS(SELECT 1 FROM service_order_refunds WHERE order_id=orders.id)`
const verificationArchiveFields = ` b.verified_result_sha256,b.buyer_token_sha256,orders.verification_id,
    e.payload_sha256,orders.job_payload,` + verificationReleasedSQL + `,` + verificationClosureSQL

func verificationEventDigest(reportID, digest string, duration, cost int64) string {
	return verificationTransition(ServiceOrderVerification{
		Passed: true, ReceiptID: reportID, Report: &VerificationReport{
			ID: strings.TrimPrefix(reportID, "website-report:"), DurationMS: duration, ProviderCostMicros: cost,
		},
	}, digest).digest()
}

func (a verificationArchive) verify(body []byte) (verification.Report, error) {
	var empty verification.Report
	hash := sha256.Sum256(body)
	input, err := verification.ParseInput(a.input)
	if err != nil || hex.EncodeToString(hash[:]) != a.digest {
		return empty, ErrServiceOrderResultDigest
	}
	report, _, err := bundle.Read(body, input, a.reportID, a.buyer)
	if err != nil {
		return empty, ErrServiceOrderResultDigest
	}
	if verificationEventDigest(a.reportID, a.digest, report.DurationMS, report.ProviderCostMicros) != a.eventDigest {
		return empty, ErrServiceOrderResultDigest
	}
	return report, nil
}

func (s *ServiceOrders) storedVerificationZIP(ctx context.Context, orderID, state string) (*VerificationDelivery, error) {
	var a verificationArchive
	var body []byte
	var id sql.NullString
	var duration, cost sql.NullInt64
	err := s.db.QueryRowContext(ctx, `SELECT `+verificationArchiveFields+`,
        report.report_zip,report.verification_id::text,report.duration_ms,report.provider_cost_micros`+
		verificationArchiveFrom, orderID, state, WebsiteVerificationOffer, s.Mode()).
		Scan(&a.digest, &a.buyer, &a.reportID, &a.eventDigest, &a.input, &a.released, &a.reason, &body, &id, &duration, &cost)
	if err != nil {
		return nil, err
	}
	if err := a.check(state, s.now().UTC()); err != nil {
		return nil, err
	}
	report, err := a.verify(body)
	if err != nil || !id.Valid || id.String != report.ID || duration.Int64 != report.DurationMS || cost.Int64 != report.ProviderCostMicros {
		return nil, ErrServiceOrderResultDigest
	}
	delivery := &VerificationDelivery{ZIP: body, Total: len(report.Checks)}
	for _, check := range report.Checks {
		if check.Status == verification.Passed {
			delivery.Passed++
		}
	}
	return delivery, nil
}

// RestoreVerification repairs only the storage row. It cannot restore an
// expired or revoked delivery, issue a new digest, extend access or initiate
// settlement. The same order lock serializes deletion, restoration and refund.
func (s *ServiceOrders) RestoreVerification(ctx context.Context, orderID string, body []byte) error {
	if !verification.ValidID(orderID) || len(body) == 0 || len(body) > bundle.MaxBytes {
		return ErrServiceOrderResultDigest
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var state string
	if err := tx.QueryRowContext(ctx, `SELECT state FROM service_orders WHERE id=$1 AND offer_id=$2
        AND mode=$3 AND offer_version=1 FOR UPDATE`, orderID, WebsiteVerificationOffer, s.Mode()).Scan(&state); err != nil {
		return err
	}
	switch state {
	case ServiceOrderVerified, ServiceOrderCapturePending, ServiceOrderCaptured, ServiceOrderLedgerPending, ServiceOrderReconciled:
	default:
		return ErrVerificationProtected
	}
	var a verificationArchive
	err = tx.QueryRowContext(ctx, `SELECT `+verificationArchiveFields+verificationArchiveFrom, orderID, state, WebsiteVerificationOffer, s.Mode()).
		Scan(&a.digest, &a.buyer, &a.reportID, &a.eventDigest, &a.input, &a.released, &a.reason)
	if err != nil {
		return err
	}
	if err = a.check(state, s.now().UTC()); err != nil {
		return err
	}
	// A damaged mutable binding can be reconstructed from the independently
	// committed transition. Refuse disagreement with any past buyer receipt.
	a.digest = verification.Digest(body)
	report, err := a.verify(body)
	if err != nil {
		return err
	}
	result, err := tx.ExecContext(ctx, `UPDATE service_order_private_results SET verified_result_sha256=$2 WHERE order_id=$1
        AND NOT EXISTS(SELECT 1 FROM service_order_events WHERE order_id=$1 AND event_kind IN ('result_issued','result_accepted') AND payload_sha256<>$2)`, orderID, a.digest)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return ErrServiceOrderResultDigest
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO service_order_verification_reports
        (order_id,verification_id,duration_ms,provider_cost_micros,report_zip) VALUES($1,$2,$3,$4,$5)
        ON CONFLICT(order_id) DO UPDATE SET verification_id=excluded.verification_id,duration_ms=excluded.duration_ms,
            provider_cost_micros=excluded.provider_cost_micros,report_zip=excluded.report_zip`,
		orderID, report.ID, report.DurationMS, report.ProviderCostMicros, body); err != nil {
		return err
	}
	now := s.now().UTC()
	if err = a.check(state, now); err != nil {
		return err
	}
	if _, err = recordServiceOrderEvent(ctx, tx, orderID, "verification-restored:"+orderID, "verification_restored", a.reportID, a.digest, now); err != nil {
		return err
	}
	return tx.Commit()
}
