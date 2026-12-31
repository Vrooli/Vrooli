package main

import (
	"landing-page-business-suite-api/internal/metrics"
	"slices"
	"testing"
	"time"
)

func TestChannelResultsOnlySignedLivePayments(t *testing.T) {
	db := setupTestDB(t)
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	_, err = tx.Exec(`
 INSERT INTO metrics_events(event_type,session_id,visitor_id,traffic_class,utm_source,utm_medium,utm_campaign,landing_path,created_at)
 SELECT kind,s,'v',traffic,'x','cm-97','spring','/apps/test','2026-03-01' FROM (VALUES
 ('page_view','visit','human'),('page_view','visit','human'),('conversion','visit','human'),
 ('page_view','bot','bot'),('page_view','staff','internal')) AS t(kind,s,traffic);
 INSERT INTO checkout_sessions(session_id,status,metadata,visitor_id,attribution_session_id,utm_source,utm_medium,utm_campaign,landing_path,created_at)
 SELECT s,'complete','{"bundle_key":"hidden"}','v',session,'x',medium,'spring','/apps/test','2026-03-02'
 FROM (VALUES ('paid','visit','cm-97'),('test','visit','cm-97'),('other','visit','cm-98'),
 ('bot','bot','cm-97'),('unclear','visit','cm-97'),('staff','staff','cm-97'),('unpaid','visit','cm-97')) AS t(s,session,medium);
 INSERT INTO stripe_webhook_events(stripe_event_id,stripe_object_id,livemode,status,event_type,payload_sha256,processed_at)
 SELECT event,s,live,'processed','checkout.session.completed',repeat('a',64),'2026-03-03'
 FROM (VALUES ('e1','paid',true),('e2','paid',true),('e3','test',false),('e4','other',true),('e5','bot',true),('e6','staff',true),
 ('e7','unclear',true),('e8','unclear',false)) AS t(event,s,live);
 INSERT INTO stripe_checkout_payment_evidence(stripe_event_id,amount_minor,currency)
 SELECT stripe_event_id,501,'usd' FROM stripe_webhook_events WHERE stripe_event_id LIKE 'e_';`)
	if err != nil {
		t.Fatal(err)
	}
	through := time.Date(2026, 3, 4, 0, 0, 0, 0, time.UTC)
	want := []metrics.ChannelDay{
		{Day: "2026-03-01", Medium: "cm-97", Source: "x", Path: "/apps/test", Visits: 1},
		{Day: "2026-03-03", Medium: "cm-97", Source: "x", Path: "/apps/test", Orders: 1},
	}
	days, err := metrics.ChannelResults(t.Context(), tx, "hidden", "spring", through)
	if err != nil || !slices.Equal(days, want) {
		t.Fatalf("%+v %v", days, err)
	}
	days, err = metrics.ChannelResults(t.Context(), tx, "hidden", "spring", through.AddDate(0, 0, 4))
	if err != nil || !slices.Equal(days, want[1:]) {
		t.Fatalf("%+v %v", days, err)
	}
}
