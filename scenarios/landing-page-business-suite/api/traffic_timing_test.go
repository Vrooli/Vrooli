package main

import (
	"testing"
	"time"

	"connectrpc.com/connect"
	lpbsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1"
	metricshttp "landing-page-business-suite-api/handlers/metrics"
)

func TestGetTrafficBreakdownAttributesOnlyAfterFirstView(t *testing.T) {
	db, service := setupMetricsTestDB(t)
	_, err := db.Exec(`
 INSERT INTO metrics_events(visitor_id,event_id,session_id,event_type,traffic_class,utm_source,created_at) VALUES
 ('early','early-view','a','page_view','human','demo',TIMESTAMP '2026-12-29 12:00:00'-interval '2 hours'),
 ('early','early-pay','a','conversion','human','demo',TIMESTAMP '2026-12-29 12:00:00'-interval '3 hours'),
 ('late','late-view','b','page_view','human','demo',TIMESTAMP '2026-12-29 12:00:00'-interval '2 hours'),
 ('late','late-pay','b','conversion','human','demo',TIMESTAMP '2026-12-29 12:00:00'-interval '1 hour');
 INSERT INTO checkout_sessions(visitor_id,session_id,session_type,status,amount_cents,created_at,completed_at)
 SELECT visitor,session,'subscription','complete',amount,'2026-12-29 08:00',stamp::timestamp
 FROM (VALUES
 ('early','cs_live_BEFOREVIEW',2900,'2026-12-29 09:00'),
 ('late','cs_live_AFTERVIEW',5900,'2026-12-29 11:00')
 ) AS x(visitor,session,amount,stamp);
 INSERT INTO stripe_webhook_events(stripe_event_id,stripe_object_id,livemode,status,event_type,payload_sha256,processed_at)
 SELECT 'evt_time_'||session_id,session_id,true,'processed','checkout.session.completed',repeat('b',64),completed_at
 FROM checkout_sessions WHERE session_id IN ('cs_live_BEFOREVIEW','cs_live_AFTERVIEW');
 INSERT INTO stripe_checkout_payment_evidence(stripe_event_id,amount_minor,currency)
 SELECT 'evt_time_'||session_id,amount_cents,'usd' FROM checkout_sessions WHERE session_id IN ('cs_live_BEFOREVIEW','cs_live_AFTERVIEW')`)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Exec(`DELETE FROM stripe_checkout_payment_evidence WHERE stripe_event_id IN ('evt_time_cs_live_BEFOREVIEW','evt_time_cs_live_AFTERVIEW');
 DELETE FROM stripe_webhook_events WHERE stripe_event_id IN ('evt_time_cs_live_BEFOREVIEW','evt_time_cs_live_AFTERVIEW');
 DELETE FROM checkout_sessions WHERE session_id IN ('cs_live_BEFOREVIEW','cs_live_AFTERVIEW')`)
	day := time.Date(2026, 12, 29, 0, 0, 0, 0, time.UTC)
	result, err := service.GetTrafficBreakdown("utm_source", day, day.Add(24*time.Hour), 10, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Rows) != 1 || result.Rows[0].Sessions != 2 || result.Rows[0].Conversions != 1 || result.Rows[0].RevenueMinor != 5900 {
		t.Fatalf("expected two visitors and one subsequent conversion worth 5900, got %+v", result.Rows)
	}
}

func TestTrafficSeriesFirstRecordedVisitors(t *testing.T) {
	db, service := setupMetricsTestDB(t)
	_, err := db.Exec(`
 INSERT INTO metrics_events(visitor_id,session_id,event_type,traffic_class,created_at) VALUES
 ('old','old1','page_view','human','2026-11-30'),
 ('old','old2','page_view','human','2026-12-01'),
 ('new','x','click','human','2026-11-30'),
 ('new','x','page_view','human','2026-12-01'),
 ('new','y','page_view','human','2026-12-02'),
 ('other','z','page_view','bot','2026-11-30'),
 ('other','z','page_view','human','2026-12-02'),
 ('','anon','page_view','human','2026-12-02'),
 (NULL,'anon2','page_view','human','2026-12-02'),
 ('staff','test','page_view','internal','2026-12-02'),
 ('later','q','page_view','human','2026-12-04')`)
	if err != nil {
		t.Fatal(err)
	}
	day := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	for offset := 0; offset < 2; offset++ {
		result, err := service.GetTrafficSeries("first_visitors", day.AddDate(0, 0, offset), day.AddDate(0, 0, 3).Add(-time.Microsecond), "day")
		if err != nil {
			t.Fatal(err)
		}
		want := []float64{1, 1, 0}[offset:]
		if len(result.Points) != len(want) {
			t.Fatalf("unexpected days %+v", result.Points)
		}
		for i, n := range want {
			if result.Points[i].Value != n {
				t.Fatalf("want %v got %+v", want, result.Points)
			}
		}
	}
}

func TestTrafficBreakdownFirstVisitsUsesOriginalCampaign(t *testing.T) {
	db, svc := setupMetricsTestDB(t)
	_, err := db.Exec(`INSERT INTO metrics_events(visitor_id,session_id,event_type,traffic_class,utm_campaign,created_at) VALUES
 ('returning','a','page_view','human','old','2026-11-01'),
 ('returning','b','page_view','human','demo','2026-12-01'),
 ('one','c','page_view','human','launch','2026-12-01'),
 ('one','d','page_view','human','demo','2026-12-01'),
 ('one','d','conversion','human','demo','2026-12-02'),
 ('two','e','page_view','human','demo','2026-12-02'),
 ('two','f','page_view','human','launch','2026-12-03'),
 ('three','g','page_view','human','launch','2026-12-03'),
 ('','one','conversion','human','demo','2026-12-03'),
 ('','two','conversion','human','demo','2026-12-03'),
 ('','h','page_view','human','demo','2026-12-03')`)
	if err != nil {
		t.Fatal(err)
	}
	start := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	end := start.AddDate(0, 1, 0).Add(-time.Microsecond)
	r, err := svc.GetTrafficBreakdown("utm_campaign", start, end, 10, true)
	if err != nil {
		t.Fatal(err)
	}
	if !r.FirstVisitsOnly || len(r.Rows) != 2 || r.TotalSessions != 3 || r.Rows[0].Key != "launch" || r.Rows[0].Sessions != 2 || r.Rows[0].Conversions != 1 || r.Rows[1].Key != "demo" || r.Rows[1].Conversions != 0 {
		t.Fatalf("wrong first visits %+v", r)
	}
	series, err := svc.GetTrafficSeries("first_visitors", start, end, "day")
	if err != nil {
		t.Fatal(err)
	}
	var sum float64
	for _, point := range series.Points {
		sum += point.Value
	}
	if sum != float64(r.TotalSessions) {
		t.Fatalf("series %f disagrees with breakdown %+v", sum, r)
	}
	handler := metricshttp.NewConnectHandler(metricshttp.ConnectDependencies{Traffic: svc})
	response, err := handler.GetTrafficBreakdown(t.Context(), connect.NewRequest(&lpbsv1.GetTrafficBreakdownRequest{
		Dimension: lpbsv1.TrafficDimension_UTM_CAMPAIGN, StartDate: "2026-12-01", EndDate: "2026-12-31", Limit: 1, FirstVisitsOnly: true,
	}))
	if err != nil {
		t.Fatal(err)
	}
	limited := response.Msg
	if !limited.FirstVisitsOnly || limited.TotalVisitors != 3 || limited.OtherVisitors != 1 || len(limited.Rows) != 1 || limited.Rows[0].Share != 2.0/3.0 {
		t.Fatalf("bad limited result %v", limited)
	}
}

func TestTrafficBreakdownCountsOnlyVerifiedLiveUSDOnce(t *testing.T) {
	db, svc := setupMetricsTestDB(t)
	_, err := db.Exec(`
 INSERT INTO metrics_events(visitor_id,session_id,event_type,traffic_class,utm_campaign,created_at)
 VALUES ('buyer','visit','page_view','human','launch','2026-11-11 08:00');
 INSERT INTO checkout_sessions(visitor_id,session_id,status,amount_cents,created_at,completed_at)
 SELECT 'buyer','cs_traffic_'||n,'complete',1000,'2026-11-11 09:00','2026-11-11 10:00' FROM generate_series(1,8) n;
 INSERT INTO stripe_webhook_events(stripe_event_id,stripe_object_id,livemode,status,event_type,payload_sha256,processed_at)
 SELECT 'evt_traffic_'||event,'cs_traffic_'||session,live,state,'checkout.session.completed',repeat('a',64),stamp::timestamp
 FROM (VALUES
 ('paid',1,true,'processed','2026-11-11 10:00'),
 ('retry',1,true,'processed','2026-11-11 10:01'),
 ('test',2,false,'processed','2026-11-11 10:00'),
 ('eur',3,true,'processed','2026-11-11 10:00'),
 ('open',4,true,'processing','2026-11-11 10:00'),
 ('wrong',5,true,'processed','2026-11-11 10:00'),
 ('conflict',5,true,'processed','2026-11-11 10:01'),
 ('future',6,true,'processed','2026-11-12 10:00'),
 ('unpaid',7,true,'processed','2026-11-11 10:00')
 ) AS x(event,session,live,state,stamp);
 INSERT INTO stripe_checkout_payment_evidence(stripe_event_id,amount_minor,currency)
 SELECT 'evt_traffic_'||event,amount,currency FROM (VALUES
 ('paid',750,'usd'),('retry',750,'usd'),('test',1000,'usd'),('eur',1000,'eur'),('open',1000,'usd'),
 ('wrong',1000,'usd'),('conflict',900,'usd'),('future',1000,'usd')) AS x(event,amount,currency)`)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Exec(`DELETE FROM stripe_checkout_payment_evidence WHERE starts_with(stripe_event_id,'evt_traffic_');
 DELETE FROM stripe_webhook_events WHERE starts_with(stripe_event_id,'evt_traffic_');
 DELETE FROM checkout_sessions WHERE starts_with(session_id,'cs_traffic_')`)
	day := time.Date(2026, 11, 11, 0, 0, 0, 0, time.UTC)
	for _, first := range []bool{false, true} {
		r, err := svc.GetTrafficBreakdown("utm_campaign", day, day.Add(24*time.Hour-time.Microsecond), 10, first)
		if err != nil {
			t.Fatal(err)
		}
		if len(r.Rows) != 1 || r.Rows[0].RevenueMinor != 750 || r.Currency != "usd" {
			t.Fatalf("expected 750 verified live cents once for first=%v, got %+v", first, r.Rows)
		}
	}

	// Only the browser session should receive credit. Its text happens to
	// equal another visitor's stable ID.
	_, err = db.Exec(`UPDATE checkout_sessions SET visitor_id=NULL, attribution_session_id='buyer' WHERE session_id='cs_traffic_1';
 INSERT INTO metrics_events(session_id,event_type,traffic_class,utm_campaign,created_at)
 VALUES ('buyer','page_view','human','session-only','2026-11-11 09:00')`)
	if err != nil {
		t.Fatal(err)
	}
	for _, first := range []bool{false, true} {
		r, err := svc.GetTrafficBreakdown("utm_campaign", day, day.Add(24*time.Hour-time.Microsecond), 10, first)
		if err != nil {
			t.Fatal(err)
		}
		if first && (len(r.Rows) != 1 || r.Rows[0].RevenueMinor != 0) {
			t.Fatalf("session payment assigned to stable visitor: %+v", r.Rows)
		}
		if !first && (len(r.Rows) != 2 || r.Rows[0].Key != "launch" || r.Rows[0].RevenueMinor != 0 || r.Rows[1].Key != "session-only" || r.Rows[1].RevenueMinor != 750) {
			t.Fatalf("session payment misplaced: %+v", r.Rows)
		}
	}
}

func TestFirstPaidSuiteAccounts(t *testing.T) {
	db, svc := setupMetricsTestDB(t)
	t.Cleanup(func() {
		_, _ = db.Exec(`DELETE FROM stripe_cycle_payment_evidence WHERE stripe_event_id LIKE 'evt-firstsuite-%';
 DELETE FROM stripe_checkout_payment_evidence WHERE stripe_event_id LIKE 'evt-firstsuite-%';
 DELETE FROM stripe_webhook_events WHERE stripe_event_id LIKE 'evt-firstsuite-%';
 DELETE FROM checkout_sessions WHERE session_id LIKE 'cs-firstsuite-%';
 DELETE FROM subscriptions WHERE subscription_id LIKE 'sub-firstsuite-%'`)
	})
	_, err := db.Exec(`
 INSERT INTO subscriptions(subscription_id,business_account_id,status,bundle_key)
 SELECT 'sub-firstsuite-'||id,account,CASE WHEN id='one' THEN 'canceled' ELSE 'active' END,
 CASE WHEN id='other' THEN 'other' ELSE 'business_suite' END
 FROM (VALUES ('one','a'),('second','a'),('old','b'),('return','b'),('test','c'),('unpaid','d'),('other','e'),('missing',''),('conflict','f'),('new','g')) x(id,account);
 INSERT INTO checkout_sessions(session_id,subscription_id,session_type,status,completed_at)
 SELECT replace(subscription_id,'sub-','cs-'),subscription_id,'subscription','complete',
 CASE WHEN subscription_id='sub-firstsuite-old' THEN TIMESTAMP '2026-11-01'
 WHEN subscription_id IN ('sub-firstsuite-new','sub-firstsuite-second') THEN TIMESTAMP '2026-12-02'
 ELSE TIMESTAMP '2026-12-01' END FROM subscriptions WHERE subscription_id LIKE 'sub-firstsuite-%';
 INSERT INTO stripe_webhook_events(stripe_event_id,stripe_object_id,livemode,status,event_type,payload_sha256,processed_at)
 SELECT replace(session_id,'cs-','evt-'),session_id,session_id!='cs-firstsuite-test','processed','checkout.session.completed',repeat('c',64),completed_at
 FROM checkout_sessions WHERE session_id LIKE 'cs-firstsuite-%';
 INSERT INTO stripe_webhook_events(stripe_event_id,stripe_object_id,livemode,status,event_type,payload_sha256,processed_at)
 VALUES ('evt-firstsuite-mixed','sub-firstsuite-conflict',false,'processed','customer.subscription.updated',repeat('a',64),'2026-12-01');
 INSERT INTO stripe_checkout_payment_evidence(stripe_event_id,amount_minor,currency)
 SELECT stripe_event_id,2900,'usd' FROM stripe_webhook_events WHERE stripe_event_id LIKE 'evt-firstsuite-%' AND stripe_event_id NOT IN ('evt-firstsuite-unpaid','evt-firstsuite-mixed')`)
	if err != nil {
		t.Fatal(err)
	}
	start := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	for offset := 0; offset < 2; offset++ {
		out, err := svc.GetTrafficSeries("first_paid_suite_accounts", start.AddDate(0, 0, offset), start.AddDate(0, 0, 2), "day")
		if err != nil {
			t.Fatal(err)
		}
		want := []float64{1, 1, 0}[offset:]
		if len(out.Points) != len(want) {
			t.Fatalf("unexpected points %+v", out)
		}
		for i, n := range want {
			if out.Points[i].Value != n {
				t.Fatalf("expected %v got %+v", want, out.Points)
			}
		}
	}
	if _, err := db.Exec(`INSERT INTO stripe_webhook_events(stripe_event_id,stripe_object_id,livemode,status,event_type,payload_sha256,processed_at)
 VALUES ('evt-firstsuite-renew','in-firstsuite',true,'processed','invoice.paid',repeat('d',64),'2026-12-03 21:00');
 INSERT INTO stripe_cycle_payment_evidence(stripe_event_id,subscription_id,amount_minor,currency,paid_at)
 VALUES ('evt-firstsuite-renew','sub-firstsuite-old',2900,'usd','2026-12-03 21:00')`); err != nil {
		t.Fatal(err)
	}
	handler := metricshttp.NewConnectHandler(metricshttp.ConnectDependencies{Traffic: svc})
	response, err := handler.GetTrafficSeries(t.Context(), connect.NewRequest(&lpbsv1.GetTrafficSeriesRequest{
		Metric: "first_paid_suite_accounts", StartDate: "2026-12-02", EndDate: "2026-12-03", Bucket: "day",
	}))
	if err != nil {
		t.Fatal(err)
	}
	points := response.Msg.Points
	if len(points) != 2 || points[0].Value != 1 || points[1].Value != 0 {
		t.Fatalf("expected one first payment and no new account on renewal day, got %v", points)
	}

	// A later subscription from the same buyer cannot move their first
	// payment to another page. A visit after checkout gets no credit.
	_, err = db.Exec(`
 UPDATE checkout_sessions SET visitor_id=CASE session_id WHEN 'cs-firstsuite-one' THEN 'first' WHEN 'cs-firstsuite-new' THEN 'late' ELSE 'other' END WHERE session_id LIKE 'cs-firstsuite-%';
 INSERT INTO metrics_events(visitor_id,event_id,session_id,event_type,traffic_class,landing_path,created_at) VALUES
 ('first','v1','a','page_view','human','/apps/vega','2026-11-30 10:00'),
 ('first','v2','b','page_view','human','/pricing','2026-11-30 10:30'),
 ('late','v3','c','page_view','human','/apps/worlds','2026-12-02 11:00'),
 ('other','v4','d','page_view','human','/pricing','2026-11-30 10:00')`)
	if err != nil {
		t.Fatal(err)
	}
	check := func(want int64) {
		t.Helper()
		result, err := handler.GetTrafficBreakdown(t.Context(), connect.NewRequest(&lpbsv1.GetTrafficBreakdownRequest{Dimension: lpbsv1.TrafficDimension_LANDING_PATH, StartDate: "2026-11-30", EndDate: "2026-12-03", FirstVisitsOnly: true}))
		if err != nil {
			t.Fatal(err)
		}
		if len(result.Msg.Rows) != 3 {
			t.Fatalf("pages: %v", result.Msg.Rows)
		}
		for _, r := range result.Msg.Rows {
			n := int64(0)
			if r.Key == "/apps/vega" {
				n = want
			}
			if r.FirstPaidSuiteAccounts == nil || r.GetFirstPaidSuiteAccounts() != n {
				t.Fatalf("expected %d buyer(s) on %s, got %v", n, r.Key, r)
			}
		}
	}
	check(1)
	if _, err = db.Exec(`UPDATE stripe_webhook_events SET processed_at='2026-12-01' WHERE stripe_event_id='evt-firstsuite-second'`); err != nil {
		t.Fatal(err)
	}
	check(0)
	if _, err = db.Exec(`UPDATE checkout_sessions SET visitor_id=NULL WHERE session_id='cs-firstsuite-one'`); err != nil {
		t.Fatal(err)
	}
	check(0)

}
