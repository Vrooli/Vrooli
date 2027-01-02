package commerce

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"

	"landing-page-business-suite-api/internal/stripefacts"
)

// Fee evidence must describe the original, same-currency charge. Settlement
// conversions, pending expansions and unrelated charges stay uncounted.
func chargeFee(session, charge map[string]any, live bool) (string, int64, bool) {
	tx, _ := charge["balance_transaction"].(map[string]any)
	amount, ok := session["amount_total"].(float64)
	currency, _ := session["currency"].(string)
	payment := stripeReference(session["payment_intent"])
	if !ok || amount <= 0 || amount > 9007199254740991 || amount != float64(int64(amount)) || len(currency) != 3 || payment == "" {
		return "", 0, false
	}
	if charge["livemode"] != live || charge["status"] != "succeeded" || charge["paid"] != true || charge["captured"] != true || charge["amount_captured"] != amount || charge["currency"] != currency || stripeReference(charge["payment_intent"]) != payment {
		return "", 0, false
	}
	id := stripeObjectID(tx)
	source := stripeObjectID(charge)
	if id == "" || source == "" || stripeReference(tx["source"]) != source || tx["object"] != "balance_transaction" || tx["type"] != "charge" || tx["amount"] != amount || tx["currency"] != currency {
		return "", 0, false
	}
	fee, ok := tx["fee"].(float64)
	if !ok || fee < 0 || fee > amount || float64(int64(fee)) != fee || tx["net"] != amount-fee {
		return "", 0, false
	}
	return id, int64(fee), true
}

func (s *StripeWebhookService) recordCheckoutFee(ctx context.Context, session, charge map[string]any, live bool) error {
	id, fee, ok := chargeFee(session, charge, live)
	if !ok || session["payment_status"] != "paid" {
		return nil
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO stripe_checkout_fees
 (session_id,livemode,payment_intent_id,transaction_id,currency,amount_minor,fee_minor,charge_id)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8) ON CONFLICT DO NOTHING`,
		stripeObjectID(session), live, stripeReference(session["payment_intent"]), id, session["currency"], int64(session["amount_total"].(float64)), fee, stripeObjectID(charge))
	return err
}

// A claim is committed before network I/O. The conflict condition also
// covers concurrent workers which selected the same previously unseen row.
// First retry after five minutes, then back off up to one day.
const claimFeeChecks = stripefacts.CheckoutEvidence + `,
due AS (
 SELECT e.session_id,e.livemode,e.payment_intent_id,e.amount_minor,e.currency
 FROM stripe_checkout_evidence e
 JOIN checkout_sessions c ON c.session_id=e.session_id
 LEFT JOIN stripe_checkout_fee_checks q ON q.session_id=e.session_id AND q.livemode=e.livemode
 WHERE e.livemode=$1 AND e.amount_minor IS NOT NULL
 AND NULLIF(e.payment_intent_id,'') IS NOT NULL
 AND c.status='complete' AND c.metadata->>'bundle_key'=$2
 AND c.metadata->>'shop'='website' AND NULLIF(c.metadata->>'app_key','') IS NOT NULL
 AND (q.next_check IS NULL OR q.next_check<=now())
 AND NOT EXISTS (SELECT FROM stripe_checkout_fees f WHERE f.session_id=e.session_id AND f.livemode=e.livemode)
 ORDER BY q.next_check NULLS FIRST,e.paid_at DESC,e.session_id
 LIMIT 10
), claimed AS (
 INSERT INTO stripe_checkout_fee_checks AS q(session_id,livemode,attempts,next_check)
 SELECT session_id,livemode,1,now()+interval '5 minutes' FROM due ORDER BY session_id
 ON CONFLICT(session_id,livemode) DO UPDATE SET attempts=q.attempts+1,
 next_check=now()+LEAST(interval '1 day', interval '5 minutes' * power(4,LEAST(q.attempts,5)))
 WHERE q.next_check<=now()
 RETURNING session_id,livemode
)
SELECT COALESCE(json_agg(due),'[]') FROM due JOIN claimed USING(session_id,livemode)`

type feeCheck struct {
	Session  string `json:"session_id"`
	Live     bool   `json:"livemode"`
	Intent   string `json:"payment_intent_id"`
	Amount   int64  `json:"amount_minor"`
	Currency string `json:"currency"`
}

// ReconcileCheckoutFees is a reporting operation. A paid checkout may
// precede the balance transaction, including when its webhook arrived first.
func (s *StripeWebhookService) ReconcileCheckoutFees(ctx context.Context, bundle string, live bool) error {
	if bundle == "" {
		return errors.New("missing checkout fee bundle")
	}
	var raw []byte
	if err := s.db.QueryRowContext(ctx, claimFeeChecks, live, bundle).Scan(&raw); err != nil {
		return err
	}
	var checks []feeCheck
	if err := json.Unmarshal(raw, &checks); err != nil {
		return err
	}
	var failed error
	for _, check := range checks {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := s.reconcileFee(ctx, check); err != nil {
			failed = err
		}
	}
	return failed
}

func (s *StripeWebhookService) reconcileFee(ctx context.Context, check feeCheck) error {
	session, err := s.stripeObject(ctx, "/v1/checkout/sessions/"+url.PathEscape(check.Session)+"?expand[]=payment_intent.latest_charge.balance_transaction")
	if err != nil {
		return errors.New("checkout fee read unavailable")
	}
	intent, _ := session["payment_intent"].(map[string]any)
	if stripeObjectID(session) != check.Session || session["livemode"] != check.Live || session["status"] != "complete" || session["amount_total"] != float64(check.Amount) || session["currency"] != check.Currency || stripeObjectID(intent) != check.Intent {
		return nil
	}
	charge, _ := intent["latest_charge"].(map[string]any)
	return s.recordCheckoutFee(ctx, session, charge, check.Live)
}
