package commerce

// A webhook can be late or never come, so LPBS also asks Stripe what became of
// a checkout it has no outcome for. A paid answer goes through the same
// receipt and handlers as a signed webhook, so a payment counts once whichever
// way it arrives.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sync"
	"time"
)

const (
	// A checkout page lapses after a day; a delayed bank payment can settle
	// days later. After this nothing asks about a checkout again.
	checkoutConfirmationWindow = 14 * 24 * time.Hour
	checkoutConfirmationBatch  = 20
	checkoutConfirmationBuyer  = 3
)

// A checkout stays open for us until Stripe's answer was applied in full.
const openCheckout = `session_id LIKE 'cs\_%'
	AND (status NOT IN ('complete', 'expired') OR metadata->>'confirming' = 'true')
	AND created_at > LOCALTIMESTAMP - INTERVAL '14 days'`

// askGap spaces the questions about one checkout: often while it is new,
// rarely once it is probably abandoned.
type askGap struct {
	shortest, longest time.Duration
	ageShare          int
}

func (g askGap) after(age time.Duration) time.Duration {
	return min(max(age/time.Duration(g.ageShare), g.shortest), g.longest)
}

var (
	// The buyer is waiting: their return from Stripe, or "Look again".
	buyerAsks = askGap{shortest: 15 * time.Second, longest: 5 * time.Minute, ageShare: 60}
	// Nobody is waiting.
	quietAsks = askGap{shortest: time.Minute, longest: time.Hour, ageShare: 4}
)

// CheckoutConfirmer asks Stripe about open checkouts. With none open it makes
// no request at all.
type CheckoutConfirmer struct {
	db      StripeStore
	webhook func() *StripeWebhookService
	Now     func() time.Time

	mu      sync.Mutex
	asked   map[string]time.Time
	refusal string
}

// keyRefusal is a Stripe error saying the key lacks a right. It names what the
// key may not read, or nothing when Stripe did not say.
type keyRefusal interface {
	error
	MissingRight() (string, bool)
}

// Refusal is what the owner must be told: that Stripe will not answer, so a
// payment whose webhook is missed stays missed. Empty when Stripe answers.
func (c *CheckoutConfirmer) Refusal() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.refusal
}

// ForgetRefusal is for a changed key, or an answer that shows the right is there.
func (c *CheckoutConfirmer) ForgetRefusal() { c.setRefusal("") }

func (c *CheckoutConfirmer) setRefusal(words string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.refusal = words
}

// noteRefusal keeps a refusal and replaces Stripe's own text, which quotes part
// of the key.
func (c *CheckoutConfirmer) noteRefusal(err error) error {
	var refused keyRefusal
	if !errors.As(err, &refused) {
		return err
	}
	right, ok := refused.MissingRight()
	if !ok {
		return err
	}
	lacks := "a right it needs"
	if right != "" {
		lacks = "the right to read " + right
	}
	words := "Stripe refuses to answer about payments: the key lacks " + lacks
	c.setRefusal(words)
	return errors.New(words)
}

func NewCheckoutConfirmer(db StripeStore, webhook func() *StripeWebhookService) *CheckoutConfirmer {
	return &CheckoutConfirmer{db: db, webhook: webhook, Now: time.Now, asked: map[string]time.Time{}}
}

// ConfirmSession is the buyer's return from checkout. An ID that is not an
// open checkout of ours costs no request to Stripe.
func (c *CheckoutConfirmer) ConfirmSession(ctx context.Context, sessionID string) error {
	return c.confirmOpen(ctx, buyerAsks, 1, "session_id = $1", sessionID)
}

// ConfirmBuyer is a buyer, or their app, asking what they have.
func (c *CheckoutConfirmer) ConfirmBuyer(ctx context.Context, email, businessAccountID string) error {
	return c.confirmOpen(ctx, buyerAsks, checkoutConfirmationBuyer,
		"(($1 <> '' AND customer_email = $1) OR ($2 <> '' AND business_account_id = $2))", normalizeEmail(email), businessAccountID)
}

// ConfirmDue is the quiet regular check.
func (c *CheckoutConfirmer) ConfirmDue(ctx context.Context) error {
	return c.confirmOpen(ctx, quietAsks, checkoutConfirmationBatch, "TRUE")
}

func (c *CheckoutConfirmer) confirmOpen(ctx context.Context, gap askGap, limit int, where string, args ...any) error {
	// The store offers one row at a time, so the open set travels as one value.
	var encoded string
	if err := c.db.QueryRowContext(ctx, `SELECT COALESCE(json_agg(json_build_object(
			'id', session_id, 'age', EXTRACT(EPOCH FROM LOCALTIMESTAMP - created_at)) ORDER BY created_at DESC), '[]')
		FROM checkout_sessions WHERE `+openCheckout+` AND `+where, args...).Scan(&encoded); err != nil {
		return fmt.Errorf("list open checkouts: %w", err)
	}
	var open []struct {
		ID  string  `json:"id"`
		Age float64 `json:"age"`
	}
	if err := json.Unmarshal([]byte(encoded), &open); err != nil {
		return fmt.Errorf("read open checkouts: %w", err)
	}
	var failures []error
	for _, checkout := range open {
		if limit == 0 || ctx.Err() != nil {
			break
		}
		if !c.claimAsk(checkout.ID, gap.after(time.Duration(checkout.Age*float64(time.Second)))) {
			continue
		}
		limit--
		if err := c.noteRefusal(c.confirm(ctx, checkout.ID)); err != nil && !errors.Is(err, ErrStripeWebhookReceiptBusy) {
			failures = append(failures, fmt.Errorf("confirm checkout %s: %w", checkout.ID, err))
		}
	}
	return errors.Join(failures...)
}

// claimAsk marks a checkout as asked before the request goes out, so that two
// callers at once, or one pressing repeatedly, make one request.
func (c *CheckoutConfirmer) claimAsk(sessionID string, gap time.Duration) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.Now()
	if last, ok := c.asked[sessionID]; ok && now.Sub(last) < gap {
		return false
	}
	for id, at := range c.asked {
		if now.Sub(at) > checkoutConfirmationWindow {
			delete(c.asked, id)
		}
	}
	c.asked[sessionID] = now
	return true
}

func (c *CheckoutConfirmer) confirm(ctx context.Context, sessionID string) error {
	w := c.webhook()
	session, err := w.stripeObject(ctx, "/v1/checkout/sessions/"+url.PathEscape(sessionID)+"?expand[]=payment_intent.latest_charge&expand[]=invoice")
	if err != nil {
		return err
	}
	live, hasMode := session["livemode"].(bool)
	if stripeObjectID(session) != sessionID || !hasMode {
		return errors.New("Stripe answered about a different checkout or without its mode")
	}
	if session["status"] == "expired" {
		_, err := c.db.ExecContext(ctx, `UPDATE checkout_sessions SET status = 'expired', updated_at = CURRENT_TIMESTAMP WHERE session_id = $1 AND status <> 'complete'`, sessionID)
		return err
	}
	if session["status"] != "complete" || session["payment_status"] == "unpaid" {
		return nil
	}

	// A webhook carries IDs where this answer carries whole objects.
	intent, _ := session["payment_intent"].(map[string]interface{})
	charge, _ := intent["latest_charge"].(map[string]interface{})
	invoice, _ := session["invoice"].(map[string]interface{})
	for _, key := range []string{"payment_intent", "invoice"} {
		if expanded, ok := session[key].(map[string]interface{}); ok {
			session[key] = expanded["id"]
		}
	}

	// Set until every step below has worked, so a half-applied answer is asked
	// again. Each step is safe to repeat.
	if _, err := c.db.ExecContext(ctx, `UPDATE checkout_sessions SET metadata = jsonb_set(COALESCE(metadata, '{}'::jsonb), '{confirming}', '"true"') WHERE session_id = $1`, sessionID); err != nil {
		return err
	}
	if err := w.applyStripeAnswer(ctx, "checkout.session.completed", session, live); err != nil {
		return err
	}
	if invoice != nil && invoice["status"] == "paid" {
		// A subscription's first invoice carries its included credits.
		if err := w.applyStripeAnswer(ctx, "invoice.paid", invoice, live); err != nil {
			return err
		}
		if charge, err = w.creditInvoiceCharge(ctx, sessionID, invoice); err != nil {
			return err
		}
	}
	if err := w.applyReturnedMoney(ctx, charge, live); err != nil {
		return err
	}
	if _, err := c.db.ExecContext(ctx, `UPDATE checkout_sessions SET metadata = metadata - 'confirming' WHERE session_id = $1`, sessionID); err != nil {
		return err
	}
	// Only a paid answer proves the rights: an open checkout has no charge to read.
	c.ForgetRefusal()
	return nil
}

func (s *StripeWebhookService) stripeObject(ctx context.Context, path string) (map[string]interface{}, error) {
	if s.provider == nil {
		return nil, errors.New("Stripe is unavailable")
	}
	raw, err := s.provider.Request(ctx, http.MethodGet, path, nil, "")
	if err != nil {
		return nil, err
	}
	var object map[string]interface{}
	if err := json.Unmarshal(raw, &object); err != nil {
		return nil, fmt.Errorf("decode Stripe answer: %w", err)
	}
	return object, nil
}

// applyStripeAnswer runs an object Stripe answered with through the webhook's
// own path. The event ID follows the content: the same answer is a replay.
func (s *StripeWebhookService) applyStripeAnswer(ctx context.Context, eventType string, object map[string]interface{}, live bool) error {
	encoded, err := json.Marshal(object)
	if err != nil {
		return err
	}
	digest := sha256.Sum256(encoded)
	event, err := json.Marshal(map[string]interface{}{
		"id":       "asked:" + stripeObjectID(object) + ":" + hex.EncodeToString(digest[:8]),
		"type":     eventType,
		"livemode": live,
		"data":     map[string]interface{}{"object": object},
	})
	if err != nil {
		return err
	}
	_, err = s.processEventPayload(ctx, event)
	return err
}

// creditInvoiceCharge reads the charge behind a subscription invoice that
// granted credits, the only subscription money a refund takes back by itself.
func (s *StripeWebhookService) creditInvoiceCharge(ctx context.Context, sessionID string, invoice map[string]interface{}) (map[string]interface{}, error) {
	session, err := NewStripeRepository(s.db).LoadCheckoutSession(ctx, sessionID)
	if err != nil || session == nil || s.planService == nil {
		return nil, err
	}
	plan, err := s.planService.GetPlanByPriceID(session.PriceID.String)
	if err != nil || plan.GetMonthlyIncludedCredits() <= 0 {
		return nil, nil
	}
	payment := stripeReference(invoice["payment_intent"])
	if payment == "" {
		if payment, err = s.invoicePayment(ctx, stripeObjectID(invoice), stripeAmount(invoice["amount_paid"])); err != nil {
			return nil, err
		}
	}
	intent, err := s.stripeObject(ctx, "/v1/payment_intents/"+url.PathEscape(payment)+"?expand[]=latest_charge")
	if err != nil {
		return nil, err
	}
	charge, _ := intent["latest_charge"].(map[string]interface{})
	return charge, nil
}

// applyReturnedMoney takes back what was refunded or disputed before we heard
// of the payment. The handlers decide what a partial refund or an open dispute
// means, exactly as for their webhooks.
func (s *StripeWebhookService) applyReturnedMoney(ctx context.Context, charge map[string]interface{}, live bool) error {
	if charge == nil {
		return nil
	}
	if stripeAmount(charge["amount_refunded"]) > 0 {
		if err := s.applyStripeAnswer(ctx, "charge.refunded", charge, live); err != nil {
			return err
		}
	}
	if charge["disputed"] != true {
		return nil
	}
	disputes, err := s.stripeObject(ctx, "/v1/disputes?charge="+url.QueryEscape(stripeObjectID(charge)))
	if err != nil {
		return err
	}
	list, _ := disputes["data"].([]interface{})
	for _, item := range list {
		dispute, _ := item.(map[string]interface{})
		kind := "charge.dispute.updated"
		if dispute["status"] == "won" || dispute["status"] == "lost" {
			kind = "charge.dispute.closed"
		}
		if err := s.applyStripeAnswer(ctx, kind, dispute, live); err != nil {
			return err
		}
	}
	return nil
}
