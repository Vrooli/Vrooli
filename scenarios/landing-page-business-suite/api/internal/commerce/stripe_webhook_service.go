package commerce

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	shared "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1/shared"
)

// StripeWebhookService owns signature verification and Stripe event
// processing. Application composition injects provider configuration,
// normalization, logging, and workflows that belong to adjacent domains.
type StripeWebhookService struct {
	db                         StripeStore
	provider                   StripeRequester
	planService                *PlanService
	getConfig                  func() StripeWebhookConfig
	normalizeEmailFn           func(string) string
	handleCreditTopupTx        func(context.Context, *sql.Tx, string, int64, *PlanOption, string, map[string]interface{}) error
	refreshSubscription        func(string, string) (*shared.SubscriptionStatus, error)
	refreshSubscriptionContext func(context.Context, string, string) (*shared.SubscriptionStatus, error)
	persistSubscription        func(string, *StripeSubscription) (*shared.SubscriptionStatus, error)
	persistSubscriptionContext func(context.Context, string, *StripeSubscription) (*shared.SubscriptionStatus, error)
	checkIntroEligibility      func(context.Context, string) (bool, error)
	markIntroUsed              func(context.Context, string, string, string, string, string) error
	extractIntroCoupon         func(map[string]interface{}) string
	logIntroAnomaly            func(string, string, string, string, map[string]interface{})
	logf                       func(string, map[string]interface{})
	logErrorf                  func(string, map[string]interface{})
}

type StripeWebhookConfig struct {
	WebhookSecret           string
	AdditionalWebhookSecret string
	HasWebhook              bool
}

func (s *StripeWebhookService) log(message string, fields map[string]interface{}) {
	if s.logf != nil {
		s.logf(message, fields)
	}
}

func (s *StripeWebhookService) logError(message string, fields map[string]interface{}) {
	if s.logErrorf != nil {
		s.logErrorf(message, fields)
	}
}

func (s *StripeWebhookService) normalizeEmail(value string) string {
	if s.normalizeEmailFn != nil {
		return s.normalizeEmailFn(value)
	}
	return strings.ToLower(strings.TrimSpace(value))
}

type StripeWebhookOptions struct {
	DB                         StripeStore
	Provider                   StripeRequester
	PlanService                *PlanService
	Config                     func() StripeWebhookConfig
	NormalizeEmail             func(string) string
	HandleCreditTopupTx        func(context.Context, *sql.Tx, string, int64, *PlanOption, string, map[string]interface{}) error
	RefreshSubscription        func(string, string) (*shared.SubscriptionStatus, error)
	RefreshSubscriptionContext func(context.Context, string, string) (*shared.SubscriptionStatus, error)
	PersistSubscription        func(string, *StripeSubscription) (*shared.SubscriptionStatus, error)
	PersistSubscriptionContext func(context.Context, string, *StripeSubscription) (*shared.SubscriptionStatus, error)
	CheckIntroEligibility      func(context.Context, string) (bool, error)
	MarkIntroUsed              func(context.Context, string, string, string, string, string) error
	ExtractIntroCoupon         func(map[string]interface{}) string
	LogIntroAnomaly            func(string, string, string, string, map[string]interface{})
	Log                        func(string, map[string]interface{})
	LogError                   func(string, map[string]interface{})
}

func NewStripeWebhookService(options StripeWebhookOptions) *StripeWebhookService {
	return &StripeWebhookService{
		db: options.DB, provider: options.Provider, planService: options.PlanService, getConfig: options.Config,
		normalizeEmailFn:    options.NormalizeEmail,
		handleCreditTopupTx: options.HandleCreditTopupTx,
		refreshSubscription: options.RefreshSubscription, refreshSubscriptionContext: options.RefreshSubscriptionContext,
		persistSubscription: options.PersistSubscription, persistSubscriptionContext: options.PersistSubscriptionContext,
		checkIntroEligibility: options.CheckIntroEligibility, markIntroUsed: options.MarkIntroUsed,
		extractIntroCoupon: options.ExtractIntroCoupon, logIntroAnomaly: options.LogIntroAnomaly,
		logf: options.Log, logErrorf: options.LogError,
	}
}

// copyTrafficAttribution copies the first-touch tuple from the originating
// checkout metadata. The capability is optional for compatibility with old
// installations whose subscription table predates the attribution columns.
func copyTrafficAttribution(ctx context.Context, tx *sql.Tx, subscriptionID string, metadata map[string]interface{}) error {
	if subscriptionID == "" || len(metadata) == 0 {
		return nil
	}
	visitorID, _ := metadata["visitor_id"].(string)
	source, _ := metadata["utm_source"].(string)
	medium, _ := metadata["utm_medium"].(string)
	campaign, _ := metadata["utm_campaign"].(string)
	referrer, _ := metadata["referrer_kind"].(string)
	country, _ := metadata["country_code"].(string)
	if visitorID == "" && source == "" && medium == "" && campaign == "" && referrer == "" && country == "" {
		return nil
	}
	var available int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM information_schema.columns WHERE table_name = 'subscriptions' AND column_name = 'visitor_id'`).Scan(&available); err != nil || available == 0 {
		return nil
	}
	_, err := tx.ExecContext(ctx, `UPDATE subscriptions SET visitor_id = NULLIF($1, ''), utm_source = NULLIF($2, ''), utm_medium = NULLIF($3, ''), utm_campaign = NULLIF($4, ''), referrer_kind = NULLIF($5, ''), country_code = NULLIF($6, '') WHERE subscription_id = $7`, visitorID, source, medium, campaign, referrer, country, subscriptionID)
	if err != nil {
		return fmt.Errorf("copy subscription traffic attribution: %w", err)
	}
	return nil
}

func recordConversion(ctx context.Context, tx *sql.Tx, session *CheckoutSessionRecord, amount int64, currency, kind string, live bool) error {
	if session == nil || strings.TrimSpace(session.SessionID) == "" {
		return nil
	}
	trafficClass, mode := "internal", "test"
	if live {
		trafficClass, mode = "human", "live"
	}
	data, _ := json.Marshal(map[string]interface{}{"checkout_kind": kind, "amount_minor": amount, "currency": currency, "stripe_session_id": session.SessionID, "payment_mode": mode})
	metadata := session.Metadata
	value := func(key string) string {
		if metadata == nil {
			return ""
		}
		v, _ := metadata[key].(string)
		return v
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO metrics_events (event_type,event_id,event_data,session_id,visitor_id,variant_slug,utm_source,utm_medium,utm_campaign,landing_path,referrer_kind,country_code,device_class,traffic_class) VALUES ('conversion',$1,$2,NULLIF($3,''),NULLIF($4,''),NULLIF($5,''),NULLIF($6,''),NULLIF($7,''),NULLIF($8,''),NULLIF($9,''),NULLIF($10,''),NULLIF($11,''),NULLIF($12,''),$13) ON CONFLICT (event_id) WHERE event_id IS NOT NULL DO NOTHING`, "conversion:"+session.SessionID, data, value("session_id"), value("visitor_id"), value("variant_slug"), value("utm_source"), value("utm_medium"), value("utm_campaign"), value("landing_path"), value("referrer_kind"), value("country_code"), value("device_class"), trafficClass)
	return err
}

func (s *StripeWebhookService) config() StripeWebhookConfig {
	if s.getConfig != nil {
		return s.getConfig()
	}
	return StripeWebhookConfig{}
}

func (s *StripeWebhookService) subscriptionRefresh(identity, subscriptionID string) (*shared.SubscriptionStatus, error) {
	if s.refreshSubscription == nil {
		return nil, errors.New("subscription refresh unavailable")
	}
	return s.refreshSubscription(identity, subscriptionID)
}

func (s *StripeWebhookService) subscriptionRefreshContext(ctx context.Context, identity, subscriptionID string) (*shared.SubscriptionStatus, error) {
	if s.refreshSubscriptionContext != nil {
		return s.refreshSubscriptionContext(ctx, identity, subscriptionID)
	}
	return s.subscriptionRefresh(identity, subscriptionID)
}

func (s *StripeWebhookService) subscriptionPersist(identity string, subscription *StripeSubscription) (*shared.SubscriptionStatus, error) {
	if s.persistSubscription == nil {
		return nil, errors.New("subscription persistence unavailable")
	}
	return s.persistSubscription(identity, subscription)
}

func (s *StripeWebhookService) subscriptionPersistContext(ctx context.Context, identity string, subscription *StripeSubscription) (*shared.SubscriptionStatus, error) {
	if s.persistSubscriptionContext != nil {
		return s.persistSubscriptionContext(ctx, identity, subscription)
	}
	return s.subscriptionPersist(identity, subscription)
}

func (s *StripeWebhookService) persistSubscriptionFromStripe(identity string, subscription *StripeSubscription) (*shared.SubscriptionStatus, error) {
	return s.subscriptionPersist(identity, subscription)
}

func (s *StripeWebhookService) extractIntroCouponFromInvoice(obj map[string]interface{}) string {
	if s.extractIntroCoupon == nil {
		return ""
	}
	return s.extractIntroCoupon(obj)
}

func (s *StripeWebhookService) refreshSubscriptionFromStripe(identity, subscriptionID string) (*shared.SubscriptionStatus, error) {
	return s.subscriptionRefresh(identity, subscriptionID)
}

// webhookTimestampTolerance defines the maximum age of webhook timestamps
// to prevent replay attacks. Stripe recommends 5 minutes.
const (
	webhookTimestampTolerance = 5 * time.Minute
	sessionTypeSubscription   = "subscription"
)

// --- StripeWebhookService Interface Implementation ---
// This file contains webhook signature verification and event handling.

// VerifyWebhookSignature validates the Stripe webhook signature
// [REQ:STRIPE-SIG] Webhook signature verification
func (s *StripeWebhookService) VerifyWebhookSignature(payload []byte, signature string) bool {
	cfg := s.config()
	// [REQ:STRIPE-CONFIG] Uses the authority-backed webhook secret supplied by the caller
	if !cfg.HasWebhook {
		s.log("Stripe webhook secret not configured", map[string]interface{}{"level": "warn"})
		return false
	}

	// Extract timestamp and signature from header
	// Format: t=timestamp,v1=signature
	parts := strings.Split(signature, ",")
	if len(parts) < 2 {
		return false
	}

	var timestamp string
	var signatures []string
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if strings.HasPrefix(part, "t=") {
			if timestamp != "" {
				return false
			}
			timestamp = strings.TrimPrefix(part, "t=")
			if timestamp == "" {
				return false
			}
		} else if strings.HasPrefix(part, "v1=") {
			signatures = append(signatures, strings.TrimPrefix(part, "v1="))
		}
	}

	if timestamp == "" || len(signatures) == 0 {
		return false
	}

	// Validate timestamp is within acceptable window to prevent replay attacks
	timestampInt, err := strconv.ParseInt(timestamp, 10, 64)
	if err != nil {
		s.logError("webhook_timestamp_invalid", map[string]interface{}{
			"timestamp": timestamp,
			"error":     err.Error(),
		})
		return false
	}
	eventTime := time.Unix(timestampInt, 0)
	age := time.Since(eventTime)
	if age < 0 {
		age = -age // Handle future timestamps (clock skew)
	}
	if age > webhookTimestampTolerance {
		s.logError("webhook_timestamp_out_of_range", map[string]interface{}{
			"timestamp":    timestamp,
			"event_time":   eventTime.Format(time.RFC3339),
			"age_seconds":  age.Seconds(),
			"tolerance_ms": webhookTimestampTolerance.Milliseconds(),
		})
		return false
	}

	// Construct signed payload: timestamp.payload
	signedPayload := timestamp + "." + string(payload)

	for index, secret := range []string{cfg.WebhookSecret, cfg.AdditionalWebhookSecret} {
		if secret == "" {
			continue
		}
		mac := hmac.New(sha256.New, []byte(secret))
		mac.Write([]byte(signedPayload))
		expectedSig := hex.EncodeToString(mac.Sum(nil))
		for _, sig := range signatures {
			if hmac.Equal([]byte(sig), []byte(expectedSig)) {
				if index == 0 {
					return true
				}
				// Only the temporary test listener supplies the second secret.
				var event stripeEventEnvelope
				return json.Unmarshal(payload, &event) == nil && event.LiveMode != nil && !*event.LiveMode
			}
		}
	}
	return false
}

// HandleWebhook processes Stripe webhook events
// [REQ:STRIPE-ROUTES] POST /api/webhooks/stripe endpoint
func (s *StripeWebhookService) HandleWebhook(body []byte, signature string) error {
	return s.HandleWebhookContext(context.Background(), body, signature)
}

// HandleWebhookContext keeps request-selected storage and cancellation context
// attached to every event effect, including account credit top-ups.
func (s *StripeWebhookService) HandleWebhookContext(ctx context.Context, body []byte, signature string) error {
	if ctx == nil {
		return errors.New("webhook context is required")
	}
	// [REQ:STRIPE-SIG] Verify signature before processing
	if !s.VerifyWebhookSignature(body, signature) {
		return errors.New("invalid webhook signature")
	}
	_, err := s.processEventPayload(ctx, body)
	return err
}

// ApplyReconciliationEvent routes an authenticated Stripe API event through
// the same durable receipt and transition handlers as a signed webhook. The
// reconciliation source has already authenticated the provider response; this
// method verifies the event envelope against the source cursor before it
// allows the shared dispatcher to run.
func (s *StripeWebhookService) ApplyReconciliationEvent(ctx context.Context, expected PaymentReconciliationEvent) (PaymentReconciliationOutcome, error) {
	if ctx == nil || !expected.Cursor.Valid() || expected.Type == "" || expected.ObjectID == "" || len(expected.Payload) == 0 {
		return "", ErrInvalidReconciliationEvent
	}
	event, err := decodeStripeReconciliationEvent(expected.Payload)
	if err != nil {
		return "", err
	}
	if event.Cursor.Compare(expected.Cursor) != 0 || event.Type != expected.Type || event.LiveMode != expected.LiveMode || event.ObjectID != expected.ObjectID {
		return "", ErrInvalidReconciliationEvent
	}
	processed, err := s.processEventPayload(ctx, expected.Payload)
	if err != nil {
		return "", err
	}
	if !processed {
		return PaymentReconciliationReplay, nil
	}
	return PaymentReconciliationApplied, nil
}

type stripeEventEnvelope struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Created  int64  `json:"created"`
	LiveMode *bool  `json:"livemode"`
	Data     struct {
		Object struct {
			ID string `json:"id"`
		} `json:"object"`
	} `json:"data"`
}

func (s *StripeWebhookService) processEventPayload(ctx context.Context, body []byte) (bool, error) {

	var event map[string]interface{}
	if err := json.Unmarshal(body, &event); err != nil {
		return false, err
	}

	eventType, ok := event["type"].(string)
	if !ok {
		return false, errors.New("missing event type")
	}

	// Extract event ID for idempotency - required for safe webhook processing
	eventID, ok := event["id"].(string)
	if !ok || eventID == "" {
		s.logError("webhook_missing_event_id", map[string]interface{}{
			"event_type": eventType,
		})
		return false, errors.New("missing or invalid event ID - cannot process webhook safely")
	}

	data, ok := event["data"].(map[string]interface{})
	if !ok {
		return false, errors.New("missing event data")
	}

	obj, ok := data["object"].(map[string]interface{})
	if !ok {
		return false, errors.New("missing event object")
	}
	eventLiveMode, hasMode := event["livemode"].(bool)
	if _, supplied := event["livemode"]; !hasMode && (supplied || obj["payment_status"] != nil) {
		return false, errors.New("invalid or missing payment event livemode")
	}
	link, err := stripeTestOutcomeLink(stripeObjectOutcomeMetadata(eventType, obj), eventLiveMode)
	if err != nil {
		return false, err
	}
	claimToken, shouldProcess, receiptErr := s.beginWebhookReceipt(ctx, eventID, eventType, stripeObjectID(obj), eventLiveMode, body, link)
	if receiptErr != nil {
		return false, receiptErr
	}
	if !shouldProcess {
		return false, nil
	}

	// Handle different event types
	var handlerErr error
	switch eventType {
	case "charge.dispute.created", "charge.dispute.updated", "charge.dispute.closed", "charge.dispute.funds_withdrawn", "charge.dispute.funds_reinstated", "charge.refunded", "radar.early_fraud_warning.created", "radar.early_fraud_warning.updated":
		var purchase bool
		purchase, handlerErr = s.withdrawOneTimePurchase(ctx, eventType, obj, eventLiveMode)
		if handlerErr == nil && !purchase {
			handlerErr = s.handleFundingReversal(ctx, eventID, eventType, obj, eventLiveMode)
		}
	case "checkout.session.completed", "checkout.session.async_payment_succeeded":
		handlerErr = s.handleCheckoutCompleted(ctx, obj, eventID, eventLiveMode)
		if handlerErr == nil {
			handlerErr = s.recordCheckoutPaymentEvidence(ctx, eventID, obj)
		}
	case "customer.subscription.created":
		handlerErr = s.handleSubscriptionCreated(ctx, obj)
	case "customer.subscription.updated":
		handlerErr = s.handleSubscriptionUpdated(ctx, obj)
	case "customer.subscription.pending_update_applied", "customer.subscription.pending_update_expired":
		handlerErr = s.refreshChangedSubscription(ctx, stripeObjectID(obj))
	case "customer.subscription.deleted":
		handlerErr = s.handleSubscriptionDeleted(ctx, obj)
	case "customer.updated":
		handlerErr = s.handleCustomerUpdated(ctx, obj)
	case "invoice.paid":
		handlerErr = s.handleInvoicePaid(ctx, obj)
		if handlerErr == nil {
			handlerErr = s.grantInvoiceCredits(ctx, obj, eventLiveMode, hasMode)
		}
		if handlerErr == nil && hasMode {
			handlerErr = s.recordCyclePaymentEvidence(ctx, eventID, obj)
		}
	case "invoice.payment_failed":
		handlerErr = s.handleInvoicePaymentFailed(ctx, obj)
	default:
		s.log("Unhandled webhook event", map[string]interface{}{
			"event_type": eventType,
		})
	}
	if handlerErr == nil && link != nil && !eventLiveMode && (eventType == "checkout.session.completed" || eventType == "checkout.session.async_payment_succeeded") {
		handlerErr = s.recordStripeTestEconomicReceipt(ctx, eventID, obj, link)
	}
	if handlerErr == nil && link != nil && !eventLiveMode && (eventType == "invoice.paid" || eventType == "invoice.payment_failed" || eventType == "customer.subscription.updated" || eventType == "customer.subscription.deleted") {
		handlerErr = s.recordStripeTestLifecycleReceipt(ctx, eventID, eventType, obj, link)
	}
	if receiptErr := s.finishWebhookReceipt(ctx, eventID, claimToken, handlerErr); receiptErr != nil {
		return false, receiptErr
	}
	return true, handlerErr
}

// HandleCustomerUpdated exposes the customer update operation to the API adapter.
func (s *StripeWebhookService) HandleCustomerUpdated(obj map[string]interface{}) error {
	return s.handleCustomerUpdated(context.Background(), obj)
}

func (s *StripeWebhookService) PersistInvoiceStatus(subscriptionID, customerID, customerEmail, priceID, status string) error {
	return s.persistInvoiceStatus(subscriptionID, customerID, customerEmail, priceID, status)
}

func (s *StripeWebhookService) BillingIntervalDuration(interval shared.BillingInterval) time.Duration {
	return s.billingIntervalDuration(interval)
}

// A paid top-up always needs the provider total. For other checkouts,
// a reported zero (for example a trial) takes precedence over the list price.
func checkoutAmount(obj map[string]any, session *CheckoutSessionRecord, topup bool) (int64, error) {
	total, present := obj["amount_total"]
	if present || topup {
		return validStripeMinorAmount(total)
	}
	if amount, ok := obj["amount"]; ok {
		return validStripeMinorAmount(amount)
	}
	if session.AmountCents.Valid {
		return session.AmountCents.Int64, nil
	}
	return 0, nil
}

// verifyPaidTopup proves a paid top-up is one the catalog sells: the currency
// matches, the paid total is an amount the plan accepts, and for a variable
// top-up the paid total equals the amount the customer chose at checkout as
// recorded both locally and on the provider session.
func verifyPaidTopup(obj map[string]any, session *CheckoutSessionRecord, plan *PlanOption, paidCents int64, currency string) error {
	if currency == "" || !strings.EqualFold(currency, plan.Currency) {
		return errors.New("paid top-up currency does not match the catalog")
	}
	if err := ValidatePlanAmount(plan, paidCents); err != nil {
		return fmt.Errorf("paid top-up does not match the catalog: %w", err)
	}
	if !plan.IsVariableAmount {
		return nil
	}
	recorded, recordedOK := requestedAmount(session.Metadata[requestedAmountMetadataKey])
	providerMetadata, _ := obj["metadata"].(map[string]any)
	carried, carriedOK := requestedAmount(providerMetadata[requestedAmountMetadataKey])
	if !recordedOK || !carriedOK || recorded != paidCents || carried != paidCents {
		return errors.New("paid top-up does not match the requested amount")
	}
	return nil
}

// requestedAmount reads a whole-cent amount from local JSON metadata (number)
// or provider metadata (decimal string).
func requestedAmount(value any) (int64, bool) {
	switch v := value.(type) {
	case string:
		n, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
		return n, err == nil && n > 0
	case float64:
		n := int64(v)
		return n, float64(n) == v && n > 0
	case int64:
		return v, v > 0
	case int:
		return int64(v), v > 0
	case json.Number:
		n, err := v.Int64()
		return n, err == nil && n > 0
	default:
		return 0, false
	}
}

func (s *StripeWebhookService) handleCheckoutCompleted(ctx context.Context, obj map[string]interface{}, stripeEventID string, eventLiveMode bool) error {
	sessionID, ok := obj["id"].(string)
	if !ok {
		return errors.New("missing session id")
	}

	// customer_email is only the address the session was opened with. A buyer
	// who was not signed in typed theirs into the payment page, which reports
	// it in customer_details; without it the payment belongs to nobody.
	customerEmail, _ := obj["customer_email"].(string)
	if details, ok := obj["customer_details"].(map[string]interface{}); ok && customerEmail == "" {
		customerEmail, _ = details["email"].(string)
	}
	customerID, _ := obj["customer"].(string)
	subscriptionID, _ := obj["subscription"].(string)

	// Normalize email for consistency
	customerEmail = s.normalizeEmail(customerEmail)

	sessionRec, err := NewStripeRepository(s.db).LoadCheckoutSession(ctx, sessionID)
	if err != nil {
		return err
	}

	if sessionRec == nil {
		return errors.New("checkout session is unknown")
	}
	if sessionRec.Status == "complete" {
		s.log("checkout.session.completed ignored (duplicate)", map[string]interface{}{
			"session_id": sessionID,
		})
		return nil
	}

	var plan *PlanOption
	if sessionRec.PriceID.Valid {
		if p, planErr := s.planService.GetPlanByPriceID(sessionRec.PriceID.String); planErr == nil {
			plan = p
		} else {
			s.log("plan metadata missing during checkout completion", map[string]interface{}{
				"price_id": sessionRec.PriceID.String,
				"error":    planErr.Error(),
			})
		}
	}

	household := sessionRec.SessionType == checkoutSessionHousehold
	topup := !household && plan != nil && plan.Kind == shared.PlanKind_PLAN_KIND_CREDITS_TOPUP
	supporter := plan != nil && plan.Kind == shared.PlanKind_PLAN_KIND_SUPPORTER_CONTRIBUTION
	if sessionRec.SessionType == "credits_topup" && !topup {
		return errors.New("checkout credit plan unavailable")
	}
	// A completion can precede settlement. Leave delayed payments open for
	// the provider's subsequent payment success event.
	if obj["payment_status"] == "unpaid" || (topup || household) && obj["payment_status"] != "paid" {
		return nil
	}

	amountCents, err := checkoutAmount(obj, sessionRec, topup || household)
	if err != nil {
		return err
	}
	currency, _ := obj["currency"].(string)
	if household {
		if err = verifyHouseholdPayment(obj, sessionRec, amountCents, currency, customerEmail); err != nil {
			return err
		}
	}
	// Every checkout has one transactional claim, even when different event
	// IDs race. The grant and conversion must commit with that claim.
	var tx *sql.Tx
	account := strings.TrimSpace(sessionRec.BusinessAccountID.String)
	if topup {
		if err := verifyPaidTopup(obj, sessionRec, plan, amountCents, currency); err != nil {
			return err
		}
		if s.handleCreditTopupTx == nil {
			return errors.New("credit top-up handler unavailable")
		}
		if !sessionRec.BusinessAccountID.Valid || account == "" {
			return ErrBusinessAccountRequired
		}
		var finish func()
		tx, finish, err = beginWalletTransaction(ctx, s.db, account, nil)
		if err != nil {
			return err
		}
		defer finish()
	} else {
		tx, err = s.db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer tx.Rollback()
	}
	result, err := tx.ExecContext(ctx, `
    UPDATE checkout_sessions
    SET status = $1, subscription_id = $2, customer_id = $3, customer_email = $4, completed_at = $5, updated_at = $5
    WHERE session_id = $6 AND status <> $1
      AND business_account_id IS NOT DISTINCT FROM $7
      AND price_id IS NOT DISTINCT FROM $8
 `, "complete", subscriptionID, customerID, customerEmail, time.Now().UTC(), sessionID, sessionRec.BusinessAccountID, sessionRec.PriceID)
	if err != nil {
		return err
	}
	claimed, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if claimed == 0 {
		var status string
		if err := tx.QueryRowContext(ctx, "SELECT status FROM checkout_sessions WHERE session_id=$1", sessionID).Scan(&status); err != nil {
			return err
		}
		if status == "complete" {
			return nil
		}
		return errors.New("checkout account or price changed during settlement")
	}
	switch {
	case topup:
		metadata := map[string]interface{}{"session_id": sessionID, "livemode": eventLiveMode, "payment_intent_id": stripeReference(obj["payment_intent"]), "paid_amount_minor": amountCents, "paid_currency": plan.Currency, "business_account_id": account}
		if err := s.handleCreditTopupTx(ctx, tx, customerEmail, amountCents, plan, stripeEventID, metadata); err != nil {
			return err
		}
	case !supporter && !household:
		if err := s.handleSubscriptionCompletion(ctx, tx, subscriptionID, customerID, customerEmail, plan, sessionRec); err != nil {
			return err
		}
	}
	if currency == "" {
		currency = "usd"
	}
	if err := recordConversion(ctx, tx, sessionRec, amountCents, currency, sessionRec.SessionType, eventLiveMode); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	// Link user account to Stripe customer (creates user if not exists)
	if customerEmail != "" && customerID != "" {
		if err := NewAccountLinkService(s.db).LinkUserToStripeCustomerContext(ctx, customerEmail, customerID); err != nil {
			s.logError("link_stripe_customer_failed", map[string]interface{}{
				"email":       customerEmail,
				"customer_id": customerID,
				"error":       err.Error(),
			})
			// Continue - don't fail checkout for this
		} else {
			s.log("stripe_customer_linked", map[string]interface{}{
				"level":       "info",
				"email":       customerEmail,
				"customer_id": customerID,
			})
		}
	}

	return nil
}

func (s *StripeWebhookService) handleSubscriptionCompletion(ctx context.Context, tx *sql.Tx, subscriptionID, customerID, customerEmail string, plan *PlanOption, session *CheckoutSessionRecord) error {
	if plan == nil {
		// Without plan metadata we cannot create enriched entries
		return nil
	}

	if subscriptionID == "" {
		return errors.New("subscription id required for subscription completion")
	}

	now := time.Now()
	businessAccountID := ""
	if session != nil && session.BusinessAccountID.Valid {
		businessAccountID = strings.TrimSpace(session.BusinessAccountID.String)
	}
	var err error
	if businessAccountID != "" {
		_, err = tx.ExecContext(ctx, `
		INSERT INTO subscriptions (subscription_id, customer_id, customer_email, business_account_id, status, plan_tier, price_id, bundle_key, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
		ON CONFLICT (subscription_id) DO UPDATE
		SET status = $5, customer_email = $3, customer_id = $2, business_account_id = $4, plan_tier = $6, price_id = $7, bundle_key = $8, updated_at = $10
	`, subscriptionID, customerID, customerEmail, businessAccountID, "active", plan.PlanTier, plan.StripePriceId, plan.BundleKey, now, now)
	} else {
		_, err = tx.ExecContext(ctx, `
		INSERT INTO subscriptions (subscription_id, customer_id, customer_email, status, plan_tier, price_id, bundle_key, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
		ON CONFLICT (subscription_id) DO UPDATE
		SET status = $4, customer_email = $3, customer_id = $2, plan_tier = $5, price_id = $6, bundle_key = $7, updated_at = $9
	`, subscriptionID, customerID, customerEmail, "active", plan.PlanTier, plan.StripePriceId, plan.BundleKey, now, now)
	}
	if err != nil {
		return err
	}
	if session != nil {
		if err := copyTrafficAttribution(ctx, tx, subscriptionID, session.Metadata); err != nil {
			return err
		}
	}

	if plan.IntroEnabled && plan.BillingInterval == shared.BillingInterval_BILLING_INTERVAL_MONTH {
		scheduleID, err := s.createSubscriptionSchedule(ctx, tx, subscriptionID, plan)
		if err != nil {
			return err
		}
		if scheduleID != "" && session != nil {
			if _, err := tx.ExecContext(ctx, `
				UPDATE checkout_sessions
				SET schedule_id = $1
				WHERE session_id = $2
			`, scheduleID, session.SessionID); err != nil {
				return err
			}
		}
	}

	meta := map[string]interface{}{
		"customer_email":  customerEmail,
		"customer_id":     customerID,
		"subscription_id": subscriptionID,
		"plan_tier":       plan.PlanTier,
		"price_id":        plan.StripePriceId,
		"session_type":    sessionTypeSubscription,
	}
	if session != nil {
		meta["session_id"] = session.SessionID
	}
	s.log("Checkout session completed", meta)

	return nil
}

func (s *StripeWebhookService) createSubscriptionSchedule(ctx context.Context, tx *sql.Tx, subscriptionID string, plan *PlanOption) (string, error) {
	if plan == nil || subscriptionID == "" {
		return "", nil
	}

	scheduleID := fmt.Sprintf("sched_%d", time.Now().UnixNano())
	nextBilling := time.Now().Add(s.billingIntervalDuration(plan.BillingInterval))

	meta := map[string]interface{}{
		"plan_rank":          plan.PlanRank,
		"intro_enabled":      plan.IntroEnabled,
		"intro_periods":      plan.IntroPeriods,
		"billing_interval":   BillingIntervalLabel(plan.BillingInterval),
		"subscription_price": plan.AmountCents,
	}
	metaBytes, _ := json.Marshal(meta)

	_, err := tx.ExecContext(ctx, `
		INSERT INTO subscription_schedules (
			schedule_id, subscription_id, price_id, billing_interval,
			intro_enabled, intro_amount_cents, intro_periods, normal_amount_cents,
			next_billing_at, status, metadata, created_at, updated_at
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,'active',$10,NOW(),NOW())
		ON CONFLICT (schedule_id) DO UPDATE SET
			subscription_id = EXCLUDED.subscription_id,
			price_id = EXCLUDED.price_id,
			billing_interval = EXCLUDED.billing_interval,
			intro_enabled = EXCLUDED.intro_enabled,
			intro_amount_cents = EXCLUDED.intro_amount_cents,
			intro_periods = EXCLUDED.intro_periods,
			normal_amount_cents = EXCLUDED.normal_amount_cents,
			next_billing_at = EXCLUDED.next_billing_at,
			status = 'active',
			metadata = EXCLUDED.metadata,
			updated_at = NOW()
	`, scheduleID, subscriptionID, plan.StripePriceId, BillingIntervalLabel(plan.BillingInterval),
		plan.IntroEnabled, plan.IntroAmountCents, plan.IntroPeriods, plan.AmountCents,
		nextBilling, string(metaBytes))
	if err != nil {
		return "", err
	}

	return scheduleID, nil
}

func (s *StripeWebhookService) billingIntervalDuration(interval shared.BillingInterval) time.Duration {
	switch interval {
	case shared.BillingInterval_BILLING_INTERVAL_YEAR:
		return 365 * 24 * time.Hour
	case shared.BillingInterval_BILLING_INTERVAL_MONTH:
		return 30 * 24 * time.Hour
	default:
		return 30 * 24 * time.Hour
	}
}

func (s *StripeWebhookService) handleSubscriptionCreated(ctx context.Context, obj map[string]interface{}) error {
	subscriptionID, ok := obj["id"].(string)
	if !ok {
		return errors.New("missing subscription id")
	}

	status, _ := obj["status"].(string)
	customerID, _ := obj["customer"].(string)

	_, err := s.db.ExecContext(ctx, `
		INSERT INTO subscriptions (subscription_id, customer_id, status, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (subscription_id) DO UPDATE
		SET status = $3, updated_at = $5
	`, subscriptionID, customerID, status, time.Now(), time.Now())

	return err
}

func (s *StripeWebhookService) handleSubscriptionUpdated(ctx context.Context, obj map[string]interface{}) error {
	subscriptionID, ok := obj["id"].(string)
	if !ok {
		return errors.New("missing subscription id")
	}
	if _, pending := obj["pending_update"].(map[string]interface{}); pending {
		return s.refreshChangedSubscription(ctx, subscriptionID)
	}
	// A linked subscription controls account entitlements. An ordinary event
	// can carry a snapshot from before an already applied plan change, so
	// reconcile the exact subscription instead of projecting that snapshot.
	linked, err := s.isAccountLinkedSubscription(ctx, subscriptionID)
	if err != nil {
		return err
	}
	if linked {
		return s.refreshChangedSubscription(ctx, subscriptionID)
	}

	status, _ := obj["status"].(string)
	if payload, err := json.Marshal(obj); err == nil {
		var sub StripeSubscription
		if err := json.Unmarshal(payload, &sub); err == nil && sub.ID != "" {
			if _, persistErr := s.subscriptionPersistContext(ctx, "", &sub); persistErr == nil {
				return nil
			}
		}
	}

	// [REQ:SUB-CACHE] Cache invalidation - update subscription status
	_, err = s.db.ExecContext(ctx, `
		UPDATE subscriptions
		SET status = $1, updated_at = $2
		WHERE subscription_id = $3
	`, status, time.Now(), subscriptionID)

	return err
}

func (s *StripeWebhookService) isAccountLinkedSubscription(ctx context.Context, subscriptionID string) (bool, error) {
	if subscriptionID == "" {
		return false, nil
	}
	var linked bool
	if err := s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM subscriptions
		WHERE subscription_id=$1 AND business_account_id IS NOT NULL AND business_account_id<>'')`, subscriptionID).Scan(&linked); err != nil {
		return false, fmt.Errorf("check subscription account binding: %w", err)
	}
	return linked, nil
}

// An upgrade invoice can refer to an unapplied change and can list both the
// old and the proposed price. Reconcile the provider's current subscription
// before changing access. Returning errors keeps the event receipt retryable.
func (s *StripeWebhookService) refreshChangedSubscription(ctx context.Context, subscriptionID string) error {
	if subscriptionID == "" {
		return errors.New("subscription change is missing its subscription reference")
	}
	current, err := s.subscriptionRefreshContext(ctx, "", subscriptionID)
	if err != nil {
		return fmt.Errorf("refresh changed Stripe subscription: %w", err)
	}
	if current == nil {
		return errors.New("Stripe returned no subscription for change reconciliation")
	}
	return nil
}

func stripeInvoiceSubscription(obj map[string]interface{}) string {
	if subscriptionID := stripeReference(obj["subscription"]); subscriptionID != "" {
		return subscriptionID
	}
	parent, _ := obj["parent"].(map[string]interface{})
	details, _ := parent["subscription_details"].(map[string]interface{})
	return stripeReference(details["subscription"])
}

func (s *StripeWebhookService) handleSubscriptionDeleted(ctx context.Context, obj map[string]interface{}) error {
	subscriptionID, ok := obj["id"].(string)
	if !ok {
		return errors.New("missing subscription id")
	}

	now := time.Now()
	if payload, err := json.Marshal(obj); err == nil {
		var sub StripeSubscription
		if err := json.Unmarshal(payload, &sub); err == nil && sub.ID != "" {
			sub.Status = "canceled"
			sub.CanceledAt = now.Unix()
			if _, persistErr := s.subscriptionPersistContext(ctx, "", &sub); persistErr == nil {
				return nil
			}
		}
	}

	_, err := s.db.ExecContext(ctx, `
		UPDATE subscriptions
		SET status = $1, canceled_at = $2, updated_at = $3
		WHERE subscription_id = $4
	`, "canceled", now, now, subscriptionID)

	return err
}

func (s *StripeWebhookService) extractInvoicePriceID(obj map[string]interface{}) string {
	// Invoice price may live under lines.data[0].price.id
	lines, ok := obj["lines"].(map[string]interface{})
	if !ok {
		return ""
	}
	rawData, ok := lines["data"].([]interface{})
	if !ok || len(rawData) == 0 {
		return ""
	}
	first, ok := rawData[0].(map[string]interface{})
	if !ok {
		return ""
	}
	if id := stripeReference(first["price"]); id != "" {
		return id
	}
	pricing, _ := first["pricing"].(map[string]any)
	details, _ := pricing["price_details"].(map[string]any)
	return stripeReference(details["price"])
}

func (s *StripeWebhookService) persistInvoiceStatus(subscriptionID, customerID, customerEmail, priceID, status string) error {
	return s.persistInvoiceStatusContext(context.Background(), subscriptionID, customerID, customerEmail, priceID, status)
}

func (s *StripeWebhookService) persistInvoiceStatusContext(ctx context.Context, subscriptionID, customerID, customerEmail, priceID, status string) error {
	if subscriptionID == "" {
		return nil
	}

	planTier := ""
	bundleKey := s.planService.BundleKey()
	if priceID != "" {
		if plan, err := s.planService.GetPlanByPriceID(priceID); err == nil {
			planTier = plan.PlanTier
			if plan.BundleKey != "" {
				bundleKey = plan.BundleKey
			}
		} else {
			s.log("stripe_plan_lookup_failed", map[string]interface{}{
				"level":    "warn",
				"price_id": priceID,
				"error":    err.Error(),
			})
		}
	}

	if strings.TrimSpace(planTier) == "" {
		var current sql.NullString
		if err := s.db.QueryRowContext(ctx, `SELECT plan_tier FROM subscriptions WHERE subscription_id = $1`, subscriptionID).Scan(&current); err == nil && current.Valid {
			planTier = current.String
		}
	}
	if strings.TrimSpace(planTier) == "" && strings.TrimSpace(priceID) != "" {
		if inferred, ok := DetectTierToken(priceID); ok {
			planTier = inferred
		}
	}
	if strings.TrimSpace(planTier) != "" {
		if _, err := NormalizePlanTier(planTier); err != nil {
			s.log("stripe_subscription_plan_tier_invalid", map[string]interface{}{
				"level":        "warn",
				"plan_tier":    planTier,
				"price_id":     priceID,
				"subscription": subscriptionID,
			})
			planTier = ""
		}
	}

	now := time.Now()
	result, err := s.db.ExecContext(ctx, `
		INSERT INTO subscriptions (subscription_id, customer_id, customer_email, status, plan_tier, price_id, bundle_key, created_at, updated_at)
		VALUES ($1::varchar,$2::varchar,$3::varchar,$4::varchar,$5::varchar,$6::varchar,$7::varchar,COALESCE((SELECT created_at FROM subscriptions WHERE subscription_id = $1::varchar), $8::timestamp), $8::timestamp)
		ON CONFLICT (subscription_id) DO UPDATE SET
			customer_id = COALESCE(EXCLUDED.customer_id, subscriptions.customer_id),
			customer_email = COALESCE(EXCLUDED.customer_email, subscriptions.customer_email),
			status = $4,
			plan_tier = COALESCE(NULLIF($5,''), subscriptions.plan_tier),
			price_id = COALESCE(NULLIF($6,''), subscriptions.price_id),
			bundle_key = COALESCE(NULLIF($7,''), subscriptions.bundle_key),
			updated_at = $8
		WHERE COALESCE(subscriptions.business_account_id,'')=''
	`, subscriptionID, customerID, customerEmail, status, planTier, priceID, bundleKey, now)
	updated, err := oneRow(result, err)
	if err == nil && !updated {
		return errors.New("subscription account binding changed during invoice projection")
	}
	return err
}

// Invoice events describe a payment attempt. For a linked subscription,
// only a current exact subscription read may change account access.
func (s *StripeWebhookService) reconcileInvoiceSubscription(ctx context.Context, id, customerID, email, priceID, status string) (bool, error) {
	linked, err := s.isAccountLinkedSubscription(ctx, id)
	if err != nil {
		return false, err
	}
	if linked {
		return true, s.refreshChangedSubscription(ctx, id)
	}
	return false, s.persistInvoiceStatusContext(ctx, id, customerID, email, priceID, status)
}

func (s *StripeWebhookService) handleInvoicePaid(ctx context.Context, obj map[string]interface{}) error {
	subscriptionID := stripeInvoiceSubscription(obj)
	customerID, _ := obj["customer"].(string)
	customerEmail, _ := obj["customer_email"].(string)
	priceID := s.extractInvoicePriceID(obj)
	billingReason, _ := obj["billing_reason"].(string)
	if billingReason == "subscription_update" {
		return s.refreshChangedSubscription(ctx, subscriptionID)
	}

	linked, err := s.reconcileInvoiceSubscription(ctx, subscriptionID, customerID, customerEmail, priceID, "active")
	if err != nil {
		return err
	}

	// Check if this is a subscription creation with an intro coupon
	// billing_reason == "subscription_create" indicates first invoice
	if billingReason == "subscription_create" && customerEmail != "" {
		couponID := s.extractIntroCouponFromInvoice(obj)
		if couponID != "" {
			// Payment-time eligibility re-check: verify user is still eligible
			// This catches cases where eligibility changed between checkout and payment
			eligible, eligErr := s.checkIntroEligibility(ctx, customerEmail)
			if eligErr != nil {
				s.logError("payment_time_eligibility_check_failed", map[string]interface{}{
					"email":           customerEmail,
					"customer_id":     customerID,
					"coupon_id":       couponID,
					"subscription_id": subscriptionID,
					"error":           eligErr.Error(),
				})
				// Continue processing - eligibility check failure shouldn't block payment
			} else if !eligible {
				// User was ineligible at payment time but coupon was already applied
				// Log anomaly for admin review
				s.logIntroAnomaly(customerEmail, customerID, couponID, "ineligible_at_payment", map[string]interface{}{
					"subscription_id": subscriptionID,
					"price_id":        priceID,
					"billing_reason":  billingReason,
				})
			}

			// Determine plan tier from price
			planTier := ""
			if priceID != "" {
				if plan, err := s.planService.GetPlanByPriceID(priceID); err == nil {
					planTier = plan.PlanTier
				}
			}

			if err := s.markIntroUsed(ctx, customerEmail, customerID, couponID, planTier, subscriptionID); err != nil {
				s.logError("mark_intro_used_failed", map[string]interface{}{
					"email":           customerEmail,
					"customer_id":     customerID,
					"coupon_id":       couponID,
					"subscription_id": subscriptionID,
					"error":           err.Error(),
				})
				// Don't fail the webhook - intro tracking is non-critical
			}
		}
	}

	// Proactively refresh from Stripe if we have an ID to backfill details
	if !linked && subscriptionID != "" {
		if refreshed, err := s.subscriptionRefreshContext(ctx, customerEmail, subscriptionID); err == nil && refreshed != nil {
			return nil
		}
	}
	return nil
}

func (s *StripeWebhookService) handleInvoicePaymentFailed(ctx context.Context, obj map[string]interface{}) error {
	subscriptionID := stripeInvoiceSubscription(obj)
	customerID, _ := obj["customer"].(string)
	customerEmail, _ := obj["customer_email"].(string)
	billingReason, _ := obj["billing_reason"].(string)
	if billingReason == "subscription_update" {
		return s.refreshChangedSubscription(ctx, subscriptionID)
	}
	priceID := s.extractInvoicePriceID(obj)

	_, err := s.reconcileInvoiceSubscription(ctx, subscriptionID, customerID, customerEmail, priceID, "past_due")
	return err
}

// handleCustomerUpdated handles the customer.updated webhook event.
// When a user changes their email in the Stripe billing portal, this updates
// all local records to prevent orphaned data.
func (s *StripeWebhookService) handleCustomerUpdated(ctx context.Context, obj map[string]interface{}) error {
	customerID, ok := obj["id"].(string)
	if !ok || customerID == "" {
		return errors.New("missing customer id in customer.updated event")
	}

	newEmail, _ := obj["email"].(string)
	newEmail = s.normalizeEmail(newEmail)
	if newEmail == "" {
		// No email to update
		return nil
	}

	// Get the previous email from the previous_attributes if available
	var oldEmail string
	if prevAttrs, ok := obj["previous_attributes"].(map[string]interface{}); ok {
		if prevEmail, ok := prevAttrs["email"].(string); ok {
			oldEmail = s.normalizeEmail(prevEmail)
		}
	}

	// If we don't have a previous email, look it up from our database
	if oldEmail == "" {
		err := s.db.QueryRowContext(ctx, `
			SELECT customer_email FROM subscriptions
			WHERE customer_id = $1
			ORDER BY updated_at DESC
			LIMIT 1
		`, customerID).Scan(&oldEmail)
		if err != nil && err != sql.ErrNoRows {
			return fmt.Errorf("lookup old email for customer %s: %w", customerID, err)
		}
		oldEmail = s.normalizeEmail(oldEmail)
	}

	// If emails are the same or we don't have an old email, nothing to update
	if oldEmail == "" || oldEmail == newEmail {
		return nil
	}

	s.log("customer_email_migration_starting", map[string]interface{}{
		"level":       "info",
		"customer_id": customerID,
		"old_email":   oldEmail,
		"new_email":   newEmail,
	})

	// Use transaction to update all tables atomically
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin email migration transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	// Update subscriptions table
	_, err = tx.ExecContext(ctx, `
		UPDATE subscriptions
		SET customer_email = $1, updated_at = NOW()
		WHERE customer_id = $2 OR customer_email = $3
	`, newEmail, customerID, oldEmail)
	if err != nil {
		return fmt.Errorf("migrate subscriptions email: %w", err)
	}

	// Current credit ownership is business-account scoped. Update its email
	// projection and transaction attribution together; the retired
	// email-keyed credit_wallets/credit_transactions tables are intentionally
	// not consulted or mutated by this migration.
	if _, err = tx.ExecContext(ctx, `UPDATE business_account_credit_wallets SET customer_email = $1, updated_at = NOW() WHERE customer_email = $2`, newEmail, oldEmail); err != nil {
		return fmt.Errorf("migrate business account credit wallet email: %w", err)
	}
	if _, err = tx.ExecContext(ctx, `UPDATE business_account_credit_transactions SET customer_email = $1 WHERE customer_email = $2`, newEmail, oldEmail); err != nil {
		return fmt.Errorf("migrate business account credit transaction email: %w", err)
	}

	// Update users table
	_, err = tx.ExecContext(ctx, `
		UPDATE users
		SET email = $1, updated_at = NOW()
		WHERE email = $2 OR stripe_customer_id = $3
	`, newEmail, oldEmail, customerID)
	if err != nil {
		return fmt.Errorf("migrate users email: %w", err)
	}

	// Update intro_coupon_usage table
	_, err = tx.ExecContext(ctx, `
		UPDATE intro_coupon_usage
		SET email = $1
		WHERE email = $2 OR stripe_customer_id = $3
	`, newEmail, oldEmail, customerID)
	if err != nil {
		return fmt.Errorf("migrate intro_coupon_usage email: %w", err)
	}

	// Update checkout_sessions table
	_, err = tx.ExecContext(ctx, `
		UPDATE checkout_sessions
		SET customer_email = $1, updated_at = NOW()
		WHERE customer_email = $2 OR customer_id = $3
	`, newEmail, oldEmail, customerID)
	if err != nil {
		return fmt.Errorf("migrate checkout_sessions email: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit email migration transaction: %w", err)
	}

	s.log("customer_email_migration_completed", map[string]interface{}{
		"level":       "info",
		"customer_id": customerID,
		"old_email":   oldEmail,
		"new_email":   newEmail,
	})

	return nil
}
