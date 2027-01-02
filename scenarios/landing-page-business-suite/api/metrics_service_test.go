package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/encoding/protojson"
	"landing-page-business-suite-api/internal/experimentation"
	domainmetrics "landing-page-business-suite-api/internal/metrics"
)

func TestBusinessDigestCommerceSeparatesTestAndLiveOrderCohorts(t *testing.T) {
	db, service := setupMetricsTestDB(t)
	_, err := db.Exec(`
		INSERT INTO checkout_sessions(session_id, session_type, status, metadata, completed_at, created_at)
		VALUES ('cs_test_COMMERCE1','subscription','complete','{"bundle_key":"business_suite"}', NOW()-interval '1 hour', NOW()-interval '2 hours'),
		       ('cs_test_COMMERCE2','subscription','open','{"bundle_key":"business_suite"}', NULL, NOW()-interval '2 hours'),
		       ('cs_live_COMMERCE1','subscription','complete','{"bundle_key":"business_suite"}', NOW()-interval '1 hour', NOW()-interval '2 hours'),
		       ('cs_test_COMMERCE3','credits_topup','complete','{"bundle_key":"business_suite"}',NOW()-interval '1 hour', NOW()-interval '2 hours');
		INSERT INTO py1_test_economic_receipts(stripe_event_id, checkout_session_id, payment_intent_id, run_id, outcome, amount_minor, currency,
			payment_status, money_ledger_external_id, money_ledger_status, money_ledger_posting_id, money_ledger_receipt_id, created_at, posted_at)
		VALUES ('evt_commerce', 'cs_test_COMMERCE1','pi_commerce','py1-commerce','subscription',1000,'usd','paid',
			'test-commerce-external','posted','test-commerce-posting','test-commerce-receipt',NOW()-interval '1 hour',NOW()-interval '30 minutes');
		INSERT INTO service_orders(id, job_id, idempotency_key, terms_sha256, offer_id, offer_version, amount_minor, currency, door, mode, state, ledger_receipt_id, created_at)
		VALUES ('00000000-0000-4000-8000-000000000001','00000000-0001-4000-8000-000000000001','commerce1',repeat('0',64),'company-market-scan',1,4900,'USD','browser','sandbox','reconciled','test-service-receipt',NOW()-interval '2 hours'),
		       ('00000000-0000-4000-8000-000000000002','00000000-0001-4000-8000-000000000002','commerce2',repeat('0',64),'company-market-scan',1,4900,'USD','agent_manager_x402','sandbox','ledger_pending',NULL,NOW()-interval '2 hours'),
		       ('00000000-0000-4000-8000-000000000003','00000000-0001-4000-8000-000000000003','commerce3',repeat('0',64),'company-market-scan',1,4900,'USD','browser','sandbox','voided',NULL,NOW()-interval '2 hours'),
		       ('00000000-0000-4000-8000-000000000004','00000000-0001-4000-8000-000000000004','commerce4',repeat('0',64),'other-service',1,5000,'USD','browser','sandbox','verified',NULL,NOW()-interval '2 hours');
		INSERT INTO service_order_events(order_id,event_id,event_kind,payload_sha256,created_at)
		SELECT o.id, o.idempotency_key || '-' || event_kind, event_kind, repeat('1',64), NOW()-interval '1 hour'
		FROM service_orders o
		CROSS JOIN (VALUES ('verification_passed'),('capture'),('ledger_reconciled')) stages(event_kind)
		WHERE (o.idempotency_key IN ('commerce1','commerce2','commerce4') AND event_kind='verification_passed')
		   OR (o.idempotency_key IN ('commerce1','commerce2') AND event_kind='capture')
		   OR (o.idempotency_key='commerce1' AND event_kind='ledger_reconciled')
	`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		_, _ = db.Exec(`DELETE FROM py1_test_economic_receipts WHERE stripe_event_id='evt_commerce';
			DELETE FROM service_order_events WHERE event_id LIKE 'commerce%';
			DELETE FROM service_orders WHERE idempotency_key IN ('commerce1','commerce2','commerce3','commerce4');
			DELETE FROM checkout_sessions WHERE session_id IN ('cs_test_COMMERCE1','cs_test_COMMERCE2','cs_test_COMMERCE3','cs_live_COMMERCE1')`)
	}()
	digest, err := service.GetBusinessDigest(t.Context(), 30)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"business-suite:live":      "started=1 completed=1 ",
		"business-suite:test":      "started=2 completed=1 paid=1 reconciled=1 delivered=0 ",
		"company-market-scan:test": "started=3 verified=2 paid=2 reconciled=1 delivered=0 ",
		"other-service:test":       "started=1 verified=1 paid=0 reconciled=0 delivered=0 ",
	}
	for _, funnel := range digest.GetCommerceFunnels() {
		var got strings.Builder
		for _, step := range funnel.GetSteps() {
			fmt.Fprintf(&got, "%s=%d ", step.GetKey(), step.GetValue())
		}
		key := funnel.GetKey() + ":" + funnel.GetMode()
		if got.String() != want[key] {
			t.Fatalf("%s = %q; want %q", key, got.String(), want[key])
		}
		delete(want, key)
	}
	if len(want) != 0 {
		t.Fatalf("missing commerce funnels: %v", want)
	}
	if path := os.Getenv("LPBS_COMMERCE_DIGEST_EVIDENCE"); path != "" {
		payload, err := protojson.MarshalOptions{Indent: "  "}.Marshal(digest)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, payload, 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

type digestVariantReader struct{}

func (digestVariantReader) ListVariants() []*experimentation.VariantSnapshot {
	return []*experimentation.VariantSnapshot{{Variant: experimentation.VariantSnapshotMeta{Slug: "control", Weight: 50, Status: "active"}}}
}

func TestBusinessDigestRetentionUsesPaidSubscriptionCohort(t *testing.T) {
	db, service := setupMetricsTestDB(t)
	service.SetVariantConfigReader(digestVariantReader{})
	t.Cleanup(func() {
		_, _ = db.Exec(`DELETE FROM stripe_cycle_payment_evidence WHERE stripe_event_id LIKE 'evt-digest-%';
 DELETE FROM stripe_checkout_payment_evidence WHERE stripe_event_id LIKE 'evt-digest-%';
 DELETE FROM stripe_webhook_events WHERE stripe_event_id LIKE 'evt-digest-%';
 DELETE FROM checkout_sessions WHERE session_id LIKE 'cs-digest-%';
 DELETE FROM subscriptions WHERE subscription_id LIKE 'digest-retention-%'`)
	})
	if _, err := db.Exec(`
 INSERT INTO subscriptions(subscription_id, customer_id, customer_email, status, created_at, updated_at)
 SELECT 'digest-retention-'||id,'cus-'||id,id||'@example.invalid',state,NOW()-days*interval '1 day',NOW()
 FROM (VALUES ('retained','active',75),('churned','canceled',45),('test','active',45),
 ('unknown','active',45),('mixed','active',45),('trial','trialing',45),('recent','canceled',45),
 ('conflict','active',45),('unpaid','active',45),('testtrial','trialing',2)) x(id,state,days);
 INSERT INTO checkout_sessions(session_id,subscription_id,session_type,status,completed_at)
 SELECT 'cs-digest-'||id,'digest-retention-'||id,'subscription','complete',NOW()-interval '45 days'
 FROM unnest(ARRAY['retained','churned','test','mixed','trial','recent','conflict','unpaid','testtrial']) id;
 INSERT INTO stripe_webhook_events(stripe_event_id,stripe_object_id,livemode,status,event_type,payload_sha256,processed_at)
 SELECT 'evt-digest-'||id,'cs-digest-'||id,id NOT IN ('test','testtrial'),'processed','checkout.session.completed',repeat('a',64),
 NOW()-(CASE WHEN id='recent' THEN 2 ELSE 45 END)*interval '1 day'
 FROM unnest(ARRAY['retained','churned','test','mixed','trial','recent','conflict','unpaid','testtrial']) id;
 INSERT INTO stripe_webhook_events(stripe_event_id,stripe_object_id,livemode,status,event_type,payload_sha256,processed_at) VALUES
 ('evt-digest-mixed2','digest-retention-mixed',false,'processed','customer.subscription.updated',repeat('a',64),NOW()),
 ('evt-digest-conflict2','cs-digest-conflict',true,'processed','checkout.session.async_payment_succeeded',repeat('b',64),NOW()),
 ('evt-digest-duplicate','cs-digest-retained',true,'processed','checkout.session.async_payment_succeeded',repeat('b',64),NOW());
 INSERT INTO stripe_checkout_payment_evidence(stripe_event_id,amount_minor,currency)
 SELECT stripe_event_id,CASE WHEN stripe_event_id='evt-digest-conflict2' THEN 7900 ELSE 2900 END,'usd'
 FROM stripe_webhook_events WHERE stripe_event_id LIKE 'evt-digest-%'
 AND stripe_event_id NOT IN ('evt-digest-unpaid','evt-digest-trial','evt-digest-testtrial','evt-digest-mixed2')`); err != nil {
		t.Fatalf("seed retention cohort: %v", err)
	}
	for _, event := range []domainmetrics.Event{
		{EventType: "page_view", EventID: "digest-page", VariantSlug: "control", SessionID: "digest-session", VisitorID: "digest-visitor"},
		{EventType: "click", EventID: "digest-click-1", VariantSlug: "control", SessionID: "digest-session", VisitorID: "digest-visitor", EventData: map[string]interface{}{"element_type": "cta"}},
		{EventType: "click", EventID: "digest-click-2", VariantSlug: "control", SessionID: "digest-session", VisitorID: "digest-visitor", EventData: map[string]interface{}{"element_type": "cta"}},
	} {
		if err := service.TrackEvent(event); err != nil {
			t.Fatalf("seed digest event %s: %v", event.EventID, err)
		}
	}
	fingerprint := experimentation.WeightFingerprint(digestVariantReader{}.ListVariants())
	if err := service.RecordExposure("digest-visitor", "control", fingerprint); err != nil {
		t.Fatalf("seed digest exposure: %v", err)
	}

	digest, err := service.GetBusinessDigest(context.Background(), 30)
	if err != nil {
		t.Fatalf("GetBusinessDigest() returned error: %v", err)
	}
	if g := digest.GetGrowth(); g.GetNewPaidSubscriptions() != 1 || g.GetTrialsStarted() != 0 {
		t.Errorf("expected one recent paid start and no live trials, got %v", g)
	}
	if digest.GetRetention().GetWithPaidCycleInvoice() != 0 {
		t.Fatal("activity alone counted as payment")
	}
	if _, err := db.Exec(`
 INSERT INTO stripe_webhook_events(stripe_event_id,stripe_object_id,livemode,status,event_type,payload_sha256,processed_at)
 SELECT 'evt-digest-cycle-'||id,'in-'||invoice,live,'processed','invoice.paid',repeat('a',64),NOW()
 FROM (VALUES ('valid','valid',true),('duplicate','valid',true),('test','test',false),
 ('early','early',true),('future','future',true),('conflict','conflict',true),('conflict2','conflict',true)) v(id,invoice,live);
 INSERT INTO stripe_cycle_payment_evidence(stripe_event_id,subscription_id,amount_minor,currency,paid_at)
 SELECT stripe_event_id, CASE WHEN stripe_object_id='in-valid' THEN 'digest-retention-churned' ELSE 'digest-retention-retained' END,
 CASE WHEN stripe_event_id='evt-digest-cycle-conflict2' THEN 7900 ELSE 2900 END,'usd',
 NOW()-CASE stripe_object_id WHEN 'in-early' THEN 65 WHEN 'in-future' THEN -2 ELSE 14 END * interval '1 day'
 FROM stripe_webhook_events WHERE stripe_event_id LIKE 'evt-digest-cycle-%'`); err != nil {
		t.Fatal(err)
	}
	digest, err = service.GetBusinessDigest(t.Context(), 30)
	if err != nil {
		t.Fatal(err)
	}
	if got := digest.GetRetention().GetWithPaidCycleInvoice(); got != 1 {
		t.Fatalf("expected only the canceled subscriber's paid cycle, got %d", got)
	}
	if digest.GetRetention().GetCohortSize() != 2 {
		t.Fatalf("expected two paid subscriptions in the 60-30 day cohort, got %d", digest.GetRetention().GetCohortSize())
	}
	if digest.GetRetention().GetStillActive() != 1 {
		t.Fatalf("expected one active subscription in the cohort, got %d", digest.GetRetention().GetStillActive())
	}
	if got := digest.GetFunnel().GetSteps()[1].GetValue(); got != 1 {
		t.Fatalf("expected CTA clickers to count unique visitors, got %d", got)
	}
	if got := digest.GetFunnel().GetSteps()[1].GetDenominator(); got != 1 {
		t.Fatalf("expected CTA clicker denominator to be measured visitors, got %d", got)
	}
	if got := digest.GetExperiment().GetArms()[0].GetCtaClick().GetTrials(); got != 1 {
		t.Fatalf("expected experiment CTA trials to use exposures, got %d", got)
	}
	if got := digest.GetRetention().GetCohortEnd().AsTime(); got.After(digest.GetWindow().GetEnd().AsTime().AddDate(0, 0, -29)) || got.Before(digest.GetWindow().GetEnd().AsTime().AddDate(0, 0, -31)) {
		t.Fatalf("retention cohort end is not 30 days before the digest end: %s", got)
	}
}

func setupMetricsTestDB(t *testing.T) (*sql.DB, *domainmetrics.Service) {
	t.Helper()
	db := setupTestDB(t)

	// Clean up test data
	if _, err := db.Exec("DELETE FROM metrics_events"); err != nil {
		t.Fatalf("failed to clean metrics_events: %v", err)
	}

	t.Cleanup(func() {
		if err := db.Ping(); err == nil {
			if _, err := db.Exec("DELETE FROM metrics_events"); err != nil {
				t.Fatalf("failed to clean metrics_events: %v", err)
			}
		}
		_ = db.Close()
	})

	service := NewMetricsService(db)
	return db, service
}

// [REQ:METRIC-TAG] Tracked events preserve the variant identity supplied by the client.
// TestTrackEvent_Valid tests successful event tracking
func TestTrackEvent_Valid(t *testing.T) {
	db, service := setupMetricsTestDB(t)

	event := domainmetrics.Event{
		EventType:   "page_view",
		VariantSlug: "control",
		SessionID:   "test-session-123",
		VisitorID:   "visitor-456",
		EventData: map[string]interface{}{
			"page": "/",
		},
	}

	err := service.TrackEvent(event)
	if err != nil {
		t.Errorf("Expected no error, got %v", err)
	}

	// Verify event was inserted
	var count int
	var storedVariant string
	if err := db.QueryRow("SELECT COUNT(*), MIN(variant_slug) FROM metrics_events WHERE session_id = $1", event.SessionID).Scan(&count, &storedVariant); err != nil {
		t.Fatalf("failed to load metrics event: %v", err)
	}
	if count != 1 {
		t.Errorf("Expected 1 event, got %d", count)
	}
	if storedVariant != event.VariantSlug {
		t.Errorf("Expected variant %q, got %q", event.VariantSlug, storedVariant)
	}
}

// [REQ:METRIC-IDEMPOTENT] Duplicate event IDs do not create additional metric rows.
// TestTrackEvent_Idempotency tests that duplicate events are ignored
func TestTrackEvent_Idempotency(t *testing.T) {
	db, service := setupMetricsTestDB(t)

	event := domainmetrics.Event{
		EventType:   "page_view",
		VariantSlug: "control",
		SessionID:   "test-session-idem",
		EventID:     "unique-event-123",
	}

	// Track event twice
	err1 := service.TrackEvent(event)
	err2 := service.TrackEvent(event)

	if err1 != nil {
		t.Errorf("First track failed: %v", err1)
	}
	if err2 != nil {
		t.Errorf("Second track failed: %v", err2)
	}

	// Verify only one event was inserted
	var count int
	if err := db.QueryRow("SELECT COUNT(*) FROM metrics_events WHERE session_id = $1", event.SessionID).Scan(&count); err != nil {
		t.Fatalf("failed to count metrics events: %v", err)
	}
	if count != 1 {
		t.Errorf("Expected 1 event (idempotency), got %d", count)
	}
}

func TestTrackEvent_AppendsGeneratedEventID(t *testing.T) {
	db, service := setupMetricsTestDB(t)

	event := domainmetrics.Event{
		EventType:   "page_view",
		VariantSlug: "control",
		SessionID:   "test-session-generated",
		EventData: map[string]interface{}{
			"page": "/",
		},
	}

	if err := service.TrackEvent(event); err != nil {
		t.Fatalf("expected no error, got %v", err)
	}

	var storedEventID, page string
	if err := db.QueryRow(`
		SELECT event_data->>'event_id', event_data->>'page'
		FROM metrics_events
		WHERE session_id = $1
	`, event.SessionID).Scan(&storedEventID, &page); err != nil {
		t.Fatalf("failed to load stored event data: %v", err)
	}
	if storedEventID == "" {
		t.Fatal("expected generated event_id to be persisted")
	}
	if page != "/" {
		t.Fatalf("expected page metadata preserved, got %q", page)
	}
}

func TestTrackEvent_IdempotencyCheckError(t *testing.T) {
	db, service := setupMetricsTestDB(t)
	db.Close()

	err := service.TrackEvent(domainmetrics.Event{
		EventType:   "page_view",
		VariantSlug: "control",
		SessionID:   "session-closed-db",
	})
	if err == nil {
		t.Fatalf("expected error when idempotency check fails")
	}
	if !strings.Contains(err.Error(), "idempotency check failed") {
		t.Fatalf("expected idempotency failure in error, got %v", err)
	}
}

// TestTrackEvent_InvalidEventType tests validation of event_type
func TestTrackEvent_InvalidEventType(t *testing.T) {
	_, service := setupMetricsTestDB(t)

	event := domainmetrics.Event{
		EventType:   "invalid_type",
		VariantSlug: "control",
		SessionID:   "test-session",
	}

	err := service.TrackEvent(event)
	var validationErr *domainmetrics.ValidationError
	if !errors.As(err, &validationErr) {
		t.Fatalf("expected MetricValidationError, got %v", err)
	}
	if validationErr.Field != "event_type" {
		t.Fatalf("expected field event_type, got %s", validationErr.Field)
	}
}

func TestTrackEvent_MissingRequiredFields(t *testing.T) {
	_, service := setupMetricsTestDB(t)

	event := domainmetrics.Event{
		EventType:   "page_view",
		VariantSlug: "",
		SessionID:   "",
	}

	var validationErr *domainmetrics.ValidationError
	if err := service.TrackEvent(event); !errors.As(err, &validationErr) {
		t.Fatalf("expected MetricValidationError, got %v", err)
	}
}

func TestTrackEvent_MissingVariantSlug(t *testing.T) {
	_, service := setupMetricsTestDB(t)

	event := domainmetrics.Event{
		EventType: "page_view",
		SessionID: "test-session",
		// VariantSlug is missing
	}

	err := service.TrackEvent(event)
	var validationErr *domainmetrics.ValidationError
	if !errors.As(err, &validationErr) {
		t.Fatalf("expected MetricValidationError, got %v", err)
	}
	if validationErr.Field != "variant_slug" {
		t.Fatalf("expected field variant_slug, got %s", validationErr.Field)
	}
}

// TestGetVariantStats tests variant statistics retrieval
func TestGetVariantStats(t *testing.T) {
	db, service := setupMetricsTestDB(t)

	// Insert test events
	events := []domainmetrics.Event{
		{EventType: "page_view", VariantSlug: "control", SessionID: "session1", EventID: "evt1"},
		{EventType: "page_view", VariantSlug: "control", SessionID: "session2", EventID: "evt2"},
		{EventType: "click", VariantSlug: "control", SessionID: "session1", EventID: "evt3", EventData: map[string]interface{}{"element_type": "cta"}},
		{EventType: "conversion", VariantSlug: "control", SessionID: "session1", EventID: "evt4"},
		{EventType: "download", VariantSlug: "control", SessionID: "session1", EventID: "evt_download", EventData: map[string]interface{}{"platform": "windows"}},
		{EventType: "page_view", VariantSlug: "variant-a", SessionID: "session3", EventID: "evt5"},
	}

	for _, evt := range events {
		if err := service.TrackEvent(evt); err != nil {
			t.Fatalf("failed to track event: %v", err)
		}
	}
	if _, err := db.Exec(`INSERT INTO experiment_exposures (visitor_id, variant_slug, weight_fingerprint) VALUES
		('visitor-1', 'control', 'weights-v1'), ('visitor-2', 'control', 'weights-v1')`); err != nil {
		t.Fatalf("failed to seed exposures: %v", err)
	}

	// Get stats for all variants
	startDate := time.Now().AddDate(0, 0, -1)
	endDate := time.Now().AddDate(0, 0, 1)
	stats, err := service.GetVariantStats(startDate, endDate, "")
	if err != nil {
		t.Fatalf("GetVariantStats failed: %v", err)
	}

	if len(stats) < 2 {
		t.Errorf("Expected stats for at least 2 variants, got %d", len(stats))
	}

	// Find control stats
	var controlStats *domainmetrics.VariantStats
	for i := range stats {
		if stats[i].VariantSlug == "control" {
			controlStats = &stats[i]
			break
		}
	}

	if controlStats == nil {
		t.Fatal("No stats found for control variant")
	}

	if controlStats.Views != 2 {
		t.Errorf("Expected 2 views for control, got %d", controlStats.Views)
	}
	if controlStats.CTAClicks != 1 {
		t.Errorf("Expected 1 CTA click for control, got %d", controlStats.CTAClicks)
	}
	if controlStats.Conversions != 1 {
		t.Errorf("Expected 1 conversion for control, got %d", controlStats.Conversions)
	}
	if controlStats.Downloads != 1 {
		t.Errorf("Expected 1 download for control, got %d", controlStats.Downloads)
	}
	if controlStats.Exposures != 2 {
		t.Errorf("Expected 2 exposures, got %d", controlStats.Exposures)
	}
	if controlStats.ConversionRate != 50.0 {
		t.Errorf("Expected 50%% exposure conversion rate, got %.2f", controlStats.ConversionRate)
	}
}

// [REQ:METRIC-FILTER] Analytics can be narrowed to one landing variant.
// TestGetVariantStats_FilterBySlug tests filtering stats by variant slug
func TestGetVariantStats_FilterBySlug(t *testing.T) {
	_, service := setupMetricsTestDB(t)

	// Insert test events for multiple variants
	if err := service.TrackEvent(domainmetrics.Event{
		EventType:   "page_view",
		VariantSlug: "control",
		SessionID:   "session1",
		EventID:     "evt-filter-1",
	}); err != nil {
		t.Fatalf("failed to track event: %v", err)
	}

	if err := service.TrackEvent(domainmetrics.Event{
		EventType:   "page_view",
		VariantSlug: "variant-a",
		SessionID:   "session2",
		EventID:     "evt-filter-2",
	}); err != nil {
		t.Fatalf("failed to track event: %v", err)
	}

	startDate := time.Now().AddDate(0, 0, -1)
	endDate := time.Now().AddDate(0, 0, 1)

	// Filter by "control" slug
	stats, err := service.GetVariantStats(startDate, endDate, "control")
	if err != nil {
		t.Fatalf("GetVariantStats with filter failed: %v", err)
	}

	if len(stats) != 1 {
		t.Errorf("Expected 1 variant (control), got %d", len(stats))
	}
	if len(stats) > 0 && stats[0].VariantSlug != "control" {
		t.Errorf("Expected control variant, got %s", stats[0].VariantSlug)
	}
}

// [REQ:METRIC-SUMMARY] Analytics summary includes visitors, variant conversion data, and CTA CTR.
// TestGetAnalyticsSummary tests the analytics summary aggregation
func TestGetAnalyticsSummary(t *testing.T) {
	_, service := setupMetricsTestDB(t)

	// Insert test events
	events := []domainmetrics.Event{
		{EventType: "page_view", VariantSlug: "control", SessionID: "session1", EventID: "sum1"},
		{EventType: "page_view", VariantSlug: "control", SessionID: "session2", EventID: "sum2"},
		{EventType: "click", VariantSlug: "control", SessionID: "session1", EventID: "sum3", EventData: map[string]interface{}{"element_id": "hero-cta", "element_type": "cta"}},
		{EventType: "click", VariantSlug: "control", SessionID: "session2", EventID: "sum4", EventData: map[string]interface{}{"element_id": "hero-cta", "element_type": "cta"}},
		{EventType: "conversion", VariantSlug: "control", SessionID: "session1", EventID: "sum5"},
		{EventType: "download", VariantSlug: "control", SessionID: "session1", EventID: "sum6"},
	}

	for _, evt := range events {
		if err := service.TrackEvent(evt); err != nil {
			t.Fatalf("failed to track event: %v", err)
		}
	}

	startDate := time.Now().AddDate(0, 0, -1)
	endDate := time.Now().AddDate(0, 0, 1)

	summary, err := service.GetAnalyticsSummary(startDate, endDate)
	if err != nil {
		t.Fatalf("GetAnalyticsSummary failed: %v", err)
	}

	if summary.TotalVisitors != 2 {
		t.Errorf("Expected 2 unique visitors, got %d", summary.TotalVisitors)
	}

	if summary.TopCTA != "hero-cta" {
		t.Errorf("Expected top CTA 'hero-cta', got '%s'", summary.TopCTA)
	}

	// CTR = (2 clicks / 2 views) * 100 = 100%
	if summary.TopCTACTR != 100.0 {
		t.Errorf("Expected top CTA CTR 100%%, got %.2f", summary.TopCTACTR)
	}

	if len(summary.VariantStats) == 0 {
		t.Error("Expected variant stats in summary, got none")
	}
	if summary.TotalDownloads != 1 {
		t.Errorf("Expected 1 download, got %d", summary.TotalDownloads)
	}
	if summary.ObservedAt == nil || summary.ObservedAt.After(time.Now().UTC()) {
		t.Errorf("Expected producer observation time at or before now, got %v", summary.ObservedAt)
	}
}

func TestGetAnalyticsSummary_NoCTAEvents(t *testing.T) {
	_, service := setupMetricsTestDB(t)

	if err := service.TrackEvent(domainmetrics.Event{
		EventType:   "page_view",
		VariantSlug: "control",
		SessionID:   "lonely-session",
		EventID:     "summary-no-cta",
	}); err != nil {
		t.Fatalf("failed to seed page view: %v", err)
	}

	startDate := time.Now().AddDate(0, 0, -1)
	endDate := time.Now().AddDate(0, 0, 1)

	summary, err := service.GetAnalyticsSummary(startDate, endDate)
	if err != nil {
		t.Fatalf("GetAnalyticsSummary failed: %v", err)
	}

	if summary.TotalVisitors != 1 {
		t.Fatalf("expected one visitor, got %d", summary.TotalVisitors)
	}
	if summary.TopCTA != "" || summary.TopCTACTR != 0 {
		t.Fatalf("expected no CTA leader when none clicked, got id=%q ctr=%.2f", summary.TopCTA, summary.TopCTACTR)
	}
}

func TestGetAnalyticsSummaryCountsStableVisitorsAcrossSessions(t *testing.T) {
	_, service := setupMetricsTestDB(t)
	for _, event := range []domainmetrics.Event{
		{EventType: "page_view", VariantSlug: "control", SessionID: "session-a", VisitorID: "visitor-stable", EventID: "visitor-session-a"},
		{EventType: "page_view", VariantSlug: "control", SessionID: "session-b", VisitorID: "visitor-stable", EventID: "visitor-session-b"},
	} {
		if err := service.TrackEvent(event); err != nil {
			t.Fatalf("failed to track event: %v", err)
		}
	}

	summary, err := service.GetAnalyticsSummary(time.Now().AddDate(0, 0, -1), time.Now().AddDate(0, 0, 1))
	if err != nil {
		t.Fatalf("GetAnalyticsSummary failed: %v", err)
	}
	if summary.TotalVisitors != 1 {
		t.Fatalf("expected one stable visitor across two sessions, got %d", summary.TotalVisitors)
	}
}

func TestGetTrafficBreakdownKeepsFullShareDenominatorWhenLimited(t *testing.T) {
	_, service := setupMetricsTestDB(t)
	for i, campaign := range []string{"alpha", "beta", "gamma"} {
		if err := service.TrackEvent(domainmetrics.Event{
			EventType: "page_view", VariantSlug: "control", SessionID: fmt.Sprintf("breakdown-session-%d", i),
			VisitorID: fmt.Sprintf("breakdown-visitor-%d", i), EventID: fmt.Sprintf("breakdown-event-%d", i), UTMCampaign: campaign,
		}); err != nil {
			t.Fatalf("failed to track breakdown event: %v", err)
		}
	}

	breakdown, err := service.GetTrafficBreakdown("utm_campaign", time.Now().AddDate(0, 0, -1), time.Now().AddDate(0, 0, 1), 2, false)
	if err != nil {
		t.Fatalf("GetTrafficBreakdown failed: %v", err)
	}
	if len(breakdown.Rows) != 2 || breakdown.Exhaustive {
		t.Fatalf("expected two ranked rows and a truncated result, got rows=%d exhaustive=%v", len(breakdown.Rows), breakdown.Exhaustive)
	}
	if breakdown.TotalSessions != 3 {
		t.Fatalf("expected full session denominator of 3, got %d", breakdown.TotalSessions)
	}
	if breakdown.Rows[0].Share != 1.0/3.0 {
		t.Fatalf("expected top-row share to use full denominator, got %v", breakdown.Rows[0].Share)
	}
}

// TestGenerateEventID tests the event ID generation for idempotency
func TestGenerateEventID(t *testing.T) {
	event1 := domainmetrics.Event{
		EventType:   "page_view",
		VariantSlug: "control",
		SessionID:   "session1",
	}
	event2 := domainmetrics.Event{
		EventType:   "page_view",
		VariantSlug: "control",
		SessionID:   "session1",
	}

	// Same event attributes should generate same ID (within same second)
	id1 := generateEventID(event1)
	id2 := generateEventID(event2)

	if id1 != id2 {
		t.Errorf("Expected same event ID for identical events, got %s and %s", id1, id2)
	}

	// Different session should generate different ID
	event3 := domainmetrics.Event{
		EventType:   "page_view",
		VariantSlug: "control",
		SessionID:   "session2",
	}
	id3 := generateEventID(event3)

	if id1 == id3 {
		t.Error("Expected different event IDs for different sessions")
	}
}
