package main

import (
	"landing-page-business-suite-api/internal/metrics"
	"testing"
	"time"
)

func TestShopSalesBySignedCheckout(t *testing.T) {
	db := setupTestDB(t)
	_, err := db.Exec(`
 INSERT INTO delivery_events(bundle_key,app_key,event_type,platform,created_at) VALUES
 ('hidden','demo','download_authorized','linux','2026-07-21'),
 ('hidden','demo','update_download','linux','2026-07-22'),
 ('hidden','demo','update_check','linux','2026-07-22'),
 ('hidden','demo','download_authorized','linux','2026-08-01');
 INSERT INTO checkout_sessions(session_id,status,metadata,amount_cents) VALUES
 ('cs_a','complete','{"bundle_key":"hidden","app_key":"demo","shop":"website","currency":"usd"}',501),
 ('cs_b','complete','{"bundle_key":"hidden","app_key":"demo","shop":"website","currency":"usd"}',502),
 ('cs_old','complete','{"bundle_key":"hidden"}',500);
 INSERT INTO stripe_webhook_events(stripe_event_id,stripe_object_id,livemode,status,event_type,payload_sha256,processed_at)
 SELECT event,session,live,'processed','checkout.session.completed',repeat('a',64),'2026-07-12'
 FROM (VALUES ('evt_a','cs_a',false),('evt_duplicate','cs_a',false),('evt_b','cs_b',true),('evt_old','cs_old',false)) AS x(event,session,live);
 INSERT INTO stripe_checkout_payment_evidence(stripe_event_id,amount_minor,currency) VALUES
 ('evt_a',501,'usd'),('evt_duplicate',501,'usd'),('evt_b',501,'usd'),('evt_old',500,'usd');`)
	if err != nil {
		t.Fatal(err)
	}
	report, err := metrics.ShopSales(t.Context(), db, "hidden", time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC))
	if err != nil || len(report.Activity) != 1 || report.Activity[0].Downloads != 1 || report.Activity[0].Updates != 1 || len(report.Sales) != 2 || report.Unassigned != 1 || report.Sales[0].Gross != 501 || report.Sales[0].Matched != 1 || report.Sales[0].Live || !report.Sales[1].Live || report.Sales[1].Matched != 0 {
		t.Fatalf("%+v %v", report, err)
	}

	_, err = db.Exec(`UPDATE stripe_checkout_payment_evidence SET payment_intent_id='pi_a' WHERE stripe_event_id IN ('evt_a','evt_duplicate');
 INSERT INTO stripe_checkout_fees(session_id,livemode,payment_intent_id,transaction_id,currency,amount_minor,fee_minor) VALUES
 ('cs_a',false,'pi_a','txn_a','usd',501,31),
 ('cs_b',false,'pi_b','txn_b','usd',501,0)`)
	if err != nil {
		t.Fatal(err)
	}
	read := func() []metrics.ShopTotal {
		data, err := metrics.ShopSales(t.Context(), db, "hidden", time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC))
		if err != nil || len(data.Sales) != 2 {
			t.Fatal(data, err)
		}
		return data.Sales
	}
	totals := read()
	if totals[0].Fees == nil || *totals[0].Fees != 31 || totals[1].Fees != nil {
		t.Fatal(totals)
	}
	_, err = db.Exec(`UPDATE checkout_sessions SET metadata=metadata || '{"app_key":"demo","shop":"website","currency":"usd"}'::jsonb WHERE session_id='cs_old'`)
	if err != nil {
		t.Fatal(err)
	}
	if rows := read(); rows[0].Fees != nil || rows[0].Gross != 1001 {
		t.Fatal("incomplete coverage must retain gross", rows)
	}
}

func TestShopSalesLiveCheckoutCohort(t *testing.T) {
	db := setupTestDB(t)
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	_, err = tx.Exec(`
 INSERT INTO checkout_sessions(session_id,status,metadata,amount_cents,created_at)
 SELECT id,'open','{"bundle_key":"hidden","app_key":"demo","shop":"website","stripe_live":true,"stripe_amount_due":501}'::jsonb || overrides::jsonb,
 501,'2020-07-31 23:00'
 FROM (VALUES
 ('cs_live_paid','{}'),('cs_live_late','{}'),('cs_live_abandoned','{}'),
 ('cs_live_other','{"app_key":"other"}'),
 ('cs_test_probe','{}'),('cs_live_simulated','{"stripe_live":false}'),
 ('cs_live_trial','{"stripe_amount_due":0}'),('cs_live_unknown','{"stripe_amount_due":null}'),
 ('cs_live_shared','{"app_key":null}'),('cs_live_store','{"shop":"store"}'),
 ('cs_live_alias','{"bundle_key":"hidden_"}'),('cs_live_conflict','{}'),
 ('cs_live_rehearsal','{"lpbs_py1_test_run_id":"run"}')) x(id,overrides);
 INSERT INTO stripe_webhook_events(stripe_event_id,stripe_object_id,livemode,status,event_type,payload_sha256,processed_at)
 SELECT event,session,live,'processed','checkout.session.async_payment_succeeded',repeat('a',64),paid::timestamp
 FROM (VALUES ('pay','cs_live_paid',true,'2020-08-01 00:01'),
 ('duplicate','cs_live_paid',true,'2020-08-01 00:02'),
 ('late','cs_live_late',true,'2020-08-01 23:00'),
 ('test','cs_live_conflict',false,'2020-07-31 23:01')) x(event,session,live,paid);
 INSERT INTO stripe_checkout_payment_evidence(stripe_event_id,amount_minor,currency)
 SELECT stripe_event_id,501,'usd' FROM stripe_webhook_events WHERE stripe_event_id IN ('pay','duplicate','late','test');
 INSERT INTO checkout_sessions(session_id,status,metadata,amount_cents,created_at)
 SELECT 'cs_live_recent','open',metadata,501,now() FROM checkout_sessions WHERE session_id='cs_live_paid';`)
	if err != nil {
		t.Fatal(err)
	}
	report, err := metrics.ShopSales(t.Context(), tx, "hidden", time.Date(2020, 7, 1, 0, 0, 0, 0, time.UTC))
	if err != nil || len(report.Checkouts) != 2 || report.Checkouts[0] != (metrics.CheckoutCohort{App: "demo", Shop: "website", Started: 3, Paid: 1}) || report.Checkouts[1] != (metrics.CheckoutCohort{App: "other", Shop: "website", Started: 1}) {
		t.Fatalf("cohorts %+v err %v", report.Checkouts, err)
	}
	var month time.Time
	if err := tx.QueryRow("SELECT date_trunc('month',now())").Scan(&month); err != nil {
		t.Fatal(err)
	}
	report, err = metrics.ShopSales(t.Context(), tx, "hidden", month)
	if err != nil || report.Checkouts == nil || len(report.Checkouts) != 0 {
		t.Fatalf("recent cohort %+v err %v", report.Checkouts, err)
	}
}
