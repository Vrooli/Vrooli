package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/vrooli/packages/proto/contracts/placement"
	"landing-page-business-suite-api/internal/metrics"
)

const fixturePlacement = "pl_G8MumkG3LARfD_rvhou7yA"
const otherFixturePlacement = "pl_jf_p2PhRlg36FCJW10UiqA"

const undoFixturePlacement = "pl_ZK06l4rDkuHZEWJU1k09OQ"

func testSelection(t *testing.T, published time.Time) placement.Query {
	t.Helper()
	const root = "https://vrooli.com/apps/aquila?utm_source=youtube&utm_medium=organic_social&utm_campaign=aquila-first-customers&utm_content="
	q := placement.Query{Version: placement.Version}
	for _, key := range []string{fixturePlacement, otherFixturePlacement, undoFixturePlacement} {
		link, err := placement.FromURL(root+key+"#web", published)
		require.NoError(t, err)
		q.Links = append(q.Links, link)
	}
	return q
}

func seedPublishedVisits(t *testing.T) (*sql.Tx, func(string), time.Time) {
	t.Helper()
	db := setupTestDB(t)
	tx, err := db.Begin()
	require.NoError(t, err)
	t.Cleanup(func() { _ = tx.Rollback() })
	run := func(statement string) {
		t.Helper()
		_, err := tx.Exec(statement)
		require.NoError(t, err)
	}
	published := time.Date(2026, 3, 1, 23, 0, 0, 0, time.UTC)

	run(`
    INSERT INTO experiment_exposures(visitor_id,variant_slug,weight_fingerprint,first_seen_at)
      VALUES ('private-person','control','weight','2026-02-01');
    INSERT INTO metrics_events(event_type,session_id,visitor_id,traffic_class,utm_source,utm_medium,utm_campaign,utm_content,landing_path,variant_slug,event_data,created_at)
    SELECT 'page_view', 's'||n,'private-person',
      CASE WHEN n=11 THEN 'bot' WHEN n=12 THEN 'internal' ELSE 'human' END,
      'youtube','organic_social','aquila-first-customers','pl_G8MumkG3LARfD_rvhou7yA','/apps/aquila','control',
      jsonb_build_object('route','/apps/aquila','revision',repeat('a',64),'presentation_ready',true,
        'entry_block',CASE WHEN n=16 THEN 'tab' ELSE 'web' END,
        'weight_fingerprint',CASE WHEN n=15 THEN 'unverified' ELSE 'weight' END),
      CASE WHEN n=13 THEN timestamp '2026-03-01 22:59:59' ELSE timestamp '2026-03-01 23:01' END
    FROM generate_series(1,16) AS n;
    -- One competing touch outside the requested campaign contaminates the session.
    INSERT INTO metrics_events(event_type,session_id,visitor_id,traffic_class,utm_campaign,created_at)
       VALUES ('page_view','s14','private-person','human','other','2026-03-01 23:01');
    INSERT INTO metrics_events(event_type,session_id,visitor_id,traffic_class,utm_source,utm_medium,utm_campaign,utm_content,landing_path,variant_slug,event_data,created_at)
    SELECT 'click',session_id,visitor_id,traffic_class,utm_source,utm_medium,utm_campaign,utm_content,landing_path,variant_slug,
       jsonb_build_object('route',landing_path,'revision',repeat('a',64),'element_type','sample_action',
         'element_id','web','artifact_id','browser_handoff'),'2026-03-01 23:04'
    FROM metrics_events WHERE session_id='s1';
    INSERT INTO checkout_sessions(session_id,status,metadata,price_id,visitor_id,attribution_session_id,utm_source,utm_medium,utm_campaign,utm_content,landing_path,created_at)
    SELECT id,'complete','{"bundle_key":"fixture"}','price_fixture','private-person',visit,'youtube','organic_social','aquila-first-customers',key,'/apps/aquila','2026-03-01 23:30'
    FROM (VALUES ('paid','s1','pl_G8MumkG3LARfD_rvhou7yA'), ('open','s2','pl_G8MumkG3LARfD_rvhou7yA'),
        ('later','s3','pl_G8MumkG3LARfD_rvhou7yA'),('private-unknown','s14','pl_G8MumkG3LARfD_rvhou7yA'),
        ('test','s6','pl_G8MumkG3LARfD_rvhou7yA'),('mixed','s4',NULL),('conflict','s5',NULL)) AS t(id,visit,key);
    INSERT INTO stripe_webhook_events(stripe_event_id,stripe_object_id,livemode,status,event_type,payload_sha256,processed_at)
    SELECT event,id,live,'processed',CASE WHEN event='b' THEN 'checkout.session.async_payment_succeeded' ELSE 'checkout.session.completed' END,
      repeat('a',64),'2026-03-02 00:01'
    FROM (VALUES ('a','paid',true),('b','paid',true),('c','test',false),('d','private-unknown',true),
      ('e','mixed',true),('f','mixed',false),('g','conflict',true),('h','conflict',true)) AS t(event,id,live);
    INSERT INTO stripe_checkout_payment_evidence(stripe_event_id,amount_minor,currency,payment_intent_id)
    SELECT stripe_event_id,CASE stripe_event_id WHEN 'd' THEN 2000 WHEN 'h' THEN 5100 ELSE 5000 END,'usd','pi_'||stripe_object_id
      FROM stripe_webhook_events;
    INSERT INTO stripe_checkout_fees(session_id,livemode,payment_intent_id,transaction_id,currency,amount_minor,fee_minor)
      VALUES ('paid',true,'pi_paid','initial','usd',5000,175),('private-unknown',true,'pi_private-unknown','other','usd',2000,90);
    `)
	return tx, run, published
}
func TestPublishedPlacementEvidence(t *testing.T) {
	tx, run, published := seedPublishedVisits(t)
	q := testSelection(t, published)
	q.Links[0].Price = "price_fixture"
	read := func(days int) placement.Report {
		t.Helper()
		now := published.AddDate(0, 0, days)
		report, err := metrics.PlacementResults(t.Context(), tx, "fixture", q, now)
		require.NoError(t, err)
		require.NoError(t, report.Check(q, now))
		return report
	}
	r := read(30)
	rule := r.Releases[0]
	require.EqualValues(t, 10, rule.Week.Sessions)
	require.EqualValues(t, 3, rule.Week.Starters)
	require.EqualValues(t, 1, rule.Week.Samples)
	require.EqualValues(t, 1, rule.Cohort.Buyers)
	require.EqualValues(t, 1, *rule.Cohort.MatchedOffer)
	require.EqualValues(t, 1, rule.Week.Orders)
	require.EqualValues(t, 5000, rule.Month.Amounts[0].Gross)
	require.EqualValues(t, 175, *rule.Month.Amounts[0].Fees)
	require.Nil(t, rule.Month.Amounts[0].Settlement)
	require.EqualValues(t, 1, r.TouchConflicts)
	require.EqualValues(t, 2, r.PaymentConflicts)
	require.EqualValues(t, 2, r.Bundle[0].Orders)
	require.EqualValues(t, 7000, r.Bundle[0].Gross)
	require.EqualValues(t, 2000, r.Unlinked[0].Gross)
	require.EqualValues(t, 0, r.Releases[1].Month.Sessions)
	raw, _ := json.Marshal(r)
	for _, s := range []string{"private-person", "private-unknown", "pi_paid", "price_fixture", "/apps/aquila", "https://", "weight"} {
		require.NotContains(t, string(raw), s)
	}
	t.Logf("isolated aggregate %s", raw)
	require.False(t, read(13).Releases[0].Cohort.Elapsed)
	require.True(t, read(14).Releases[0].Cohort.Elapsed)
	run(`DELETE FROM stripe_checkout_fees WHERE session_id='paid';
        INSERT INTO stripe_webhook_events(stripe_event_id,stripe_object_id,livemode,status,event_type,payload_sha256,processed_at)
         VALUES ('late','later',true,'processed','checkout.session.completed',repeat('b',64),'2026-03-10');
        INSERT INTO stripe_checkout_payment_evidence(stripe_event_id,amount_minor,currency) VALUES ('late',1000,'eur');
        UPDATE checkout_sessions SET price_id='different' WHERE session_id='later';`)
	after := read(30)
	changed := after.Releases[0]
	require.EqualValues(t, 1, changed.Week.Orders)
	require.EqualValues(t, 1, changed.Cohort.Orders)
	require.EqualValues(t, 2, changed.Month.Orders)
	require.EqualValues(t, 1, changed.LateBuyers)
	require.EqualValues(t, 1, *changed.Month.MatchedOffer)
	require.Len(t, changed.Month.Amounts, 2)
	require.Equal(t, "usd", changed.Month.Amounts[1].Currency)
	require.EqualValues(t, 5000, changed.Month.Amounts[1].Gross)
	require.Nil(t, changed.Month.Amounts[1].Fees)
	require.NotEqual(t, r.Digest, after.Digest)
	require.Equal(t, after.Digest, read(30).Digest)
	// Simultaneous claims for two starting blocks cannot be resolved by
	// filtering out the inconvenient one before grouping the session.
	run(`INSERT INTO metrics_events(event_type,session_id,visitor_id,traffic_class,utm_source,utm_medium,utm_campaign,utm_content,landing_path,variant_slug,event_data,created_at)
         SELECT event_type,session_id,visitor_id,traffic_class,utm_source,utm_medium,utm_campaign,utm_content,landing_path,variant_slug,
           jsonb_set(event_data,'{entry_block}','"tab"'),created_at FROM metrics_events WHERE session_id='s1' AND event_type='page_view'`)
	conflicting := read(30)
	require.EqualValues(t, 9, conflicting.Releases[0].Week.Sessions)
	require.Zero(t, conflicting.Releases[0].Week.Orders)
	require.EqualValues(t, 7000, conflicting.Unlinked[0].Gross)
	require.EqualValues(t, 2, conflicting.TouchConflicts)
	// A different landing revision or fragment has no qualified views.
	q.Links[0].Revision = strings.Repeat("c", 64)
	require.Zero(t, read(30).Releases[0].Week.Sessions)
	// No truncation presented as complete.
	run(`INSERT INTO checkout_sessions(session_id,status,metadata,created_at)
       SELECT 'extra'||n,'open','{"bundle_key":"fixture"}','2026-03-03' FROM generate_series(1,5001) AS n`)
	_, err := metrics.PlacementResults(t.Context(), tx, "fixture", q, published.AddDate(0, 0, 30))
	require.ErrorContains(t, err, "reporting limit")
}

type noPlacementRead struct{}

func (noPlacementRead) QueryContext(context.Context, string, ...any) (*sql.Rows, error) {
	return nil, errors.New("invalid queries must not reach storage")
}

func TestRejectAmbiguousSelectionBeforeReading(t *testing.T) {
	now := time.Now().UTC()
	q := testSelection(t, now.Add(-time.Hour))
	q.Links[1].Key = q.Links[0].Key
	_, err := metrics.PlacementResults(t.Context(), noPlacementRead{}, "fixture", q, now)
	require.ErrorIs(t, err, placement.ErrInvalid)
}
