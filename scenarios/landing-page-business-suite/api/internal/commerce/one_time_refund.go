package commerce

import (
	"context"
	"errors"
	"fmt"
)

// A supporter payment and a household license have no funding lot. A full
// refund or a lost dispute withdraws the receipt from the next signed answer.
func (s *StripeWebhookService) withdrawOneTimePurchase(ctx context.Context, kind string, object map[string]interface{}, live bool) (bool, error) {
	payment := stripeReference(object["payment_intent"])
	if s.db == nil || payment == "" {
		return false, nil
	}
	const purchasedWith = `session_type IN ('supporter_contribution','household_license') AND session_id IN (
		SELECT e.stripe_object_id FROM stripe_webhook_events e
		JOIN stripe_checkout_payment_evidence p ON p.stripe_event_id = e.stripe_event_id
		WHERE p.payment_intent_id = $1 AND e.livemode = $2)`
	var matches int
	if err := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM checkout_sessions WHERE "+purchasedWith, payment, live).Scan(&matches); err != nil {
		return false, fmt.Errorf("match one-time purchase: %w", err)
	}
	if matches == 0 {
		return false, nil
	}
	full, _ := object["refunded"].(bool)
	switch {
	case kind == "charge.refunded" && full:
	case kind == "charge.dispute.closed" && object["status"] == "lost":
	default:
		return true, nil
	}
	result, err := s.db.ExecContext(ctx, `UPDATE checkout_sessions
		SET metadata = jsonb_set(COALESCE(metadata, '{}'::jsonb), '{refunded}', '"true"'), updated_at = CURRENT_TIMESTAMP
		WHERE `+purchasedWith, payment, live)
	if err != nil {
		return true, fmt.Errorf("withdraw one-time purchase: %w", err)
	}
	if rows, err := result.RowsAffected(); err != nil || rows == 0 {
		return true, errors.Join(err, errors.New("one-time purchase was not withdrawn"))
	}
	return true, nil
}
