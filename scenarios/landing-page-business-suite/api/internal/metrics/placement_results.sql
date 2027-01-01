-- Appended to stripefacts.CheckoutEvidence. One statement fixes one snapshot
-- for visitor denominators, charges, fee coverage and unlinked bundle totals.
, links AS (
 SELECT * FROM jsonb_to_recordset($1::jsonb) AS p(
   key text, source text, medium text, campaign text, path text, block text,
   published timestamptz, revision text)
), candidates AS (
 SELECT DISTINCT m.session_id, m.visitor_id
 FROM metrics_events m JOIN links l ON l.key=m.utm_content
 WHERE m.event_type='page_view' AND m.traffic_class='human'
   AND m.created_at >= $2 AND m.created_at < $3
   AND NULLIF(m.session_id,'') IS NOT NULL AND NULLIF(m.visitor_id,'') IS NOT NULL
), sessions AS (
 -- Group BEFORE matching the requested campaign, including earlier direct
 -- visits and other placements in the same visitor/session.
 SELECT m.session_id, m.visitor_id, min(m.created_at) AS first_at,
    count(DISTINCT (m.utm_content,m.utm_campaign,m.utm_source,m.utm_medium,m.landing_path))<>1
        OR NOT bool_and(m.traffic_class='human') AS conflicting
 FROM candidates c JOIN metrics_events m USING (session_id,visitor_id)
 WHERE m.event_type='page_view' AND m.created_at < $3
 GROUP BY m.session_id,m.visitor_id
), touches AS (
 -- Two first pages recorded at the same instant must agree on the block,
 -- experiment and document revision before either can claim this session.
 SELECT s.session_id,s.visitor_id,s.first_at,s.conflicting OR
   count(DISTINCT (m.event_data->>'entry_block',m.event_data->>'revision',m.variant_slug,
                   m.event_data->>'weight_fingerprint',m.event_data->>'route'))<>1 AS conflicting
 FROM sessions s JOIN metrics_events m USING(session_id,visitor_id)
 WHERE m.event_type='page_view' AND m.created_at=s.first_at
 GROUP BY s.session_id,s.visitor_id,s.first_at,s.conflicting
), qualified AS (
 SELECT m.session_id, m.visitor_id, min(m.id) AS row_id, l.key,
   min(m.created_at) AS visited_at, min(m.variant_slug) AS variant,
   min(m.event_data->>'revision') AS revision
 FROM touches t JOIN metrics_events m USING(session_id,visitor_id)
 JOIN links l ON l.key=m.utm_content AND l.source=m.utm_source AND l.medium=m.utm_medium
     AND l.campaign=m.utm_campaign AND l.path=m.landing_path
 JOIN experiment_exposures x ON x.visitor_id=m.visitor_id AND x.variant_slug=m.variant_slug
     AND x.weight_fingerprint=m.event_data->>'weight_fingerprint' AND x.first_seen_at<=m.created_at
 WHERE NOT t.conflicting AND m.event_type='page_view' AND m.created_at=t.first_at
   AND m.created_at >= l.published AT TIME ZONE 'UTC'
   AND m.created_at < (l.published AT TIME ZONE 'UTC') + interval '30 days'
   AND m.event_data->>'route'=l.path AND coalesce(m.event_data->>'entry_block','')=l.block
   AND m.event_data->>'presentation_ready'='true'
   AND m.event_data->>'revision' ~ '^[a-f0-9]{64}$'
   AND (l.revision IS NULL OR m.event_data->>'revision'=l.revision)
 GROUP BY m.session_id,m.visitor_id,l.key
 HAVING count(DISTINCT (m.variant_slug,m.event_data->>'revision'))=1
), visits AS (
 SELECT v.*, (
   SELECT min(m.created_at)
   FROM metrics_events m WHERE m.session_id=v.session_id AND m.visitor_id=v.visitor_id
   AND m.event_type='click' AND m.traffic_class='human' AND m.utm_content=v.key
   AND m.variant_slug=v.variant AND m.created_at>=v.visited_at AND m.created_at<$3
   AND (m.utm_source,m.utm_medium,m.utm_campaign,m.landing_path)=(l.source,l.medium,l.campaign,l.path)
   AND m.event_data->>'route'=l.path AND m.event_data->>'revision'=v.revision
   AND m.event_data->>'element_type'='sample_action'
   AND m.event_data->>'element_id'=l.block
   AND (l.block,m.event_data->>'artifact_id') IN (('web','browser_handoff'),('tab','tab_decision'))
 ) AS sampled_at, l.source,l.medium,l.campaign,l.path
 FROM qualified v JOIN links l USING(key)
), checkouts AS (
 SELECT c.*,e.paid_at,e.amount_minor AS paid_minor,e.currency,f.fee_minor,matched.settlement,
   e.payment_facts>1 OR (e.payment_facts>0 AND e.livemode IS NULL) AS conflicting
 FROM checkout_sessions c
 LEFT JOIN stripe_checkout_evidence e ON e.session_id=c.session_id
 LEFT JOIN stripe_checkout_fees f ON f.session_id=e.session_id AND f.livemode=e.livemode
   AND f.amount_minor=e.amount_minor AND f.currency=e.currency AND f.payment_intent_id=e.payment_intent_id
 LEFT JOIN LATERAL (
   SELECT s.settlement FROM stripe_reconciled_checkouts s
   WHERE s.session_id=c.session_id AND s.livemode=e.livemode AND s.through<=$5
     AND s.transaction_id=f.transaction_id AND s.payment_intent_id=f.payment_intent_id
     AND s.charge_id=f.charge_id AND s.currency=f.currency AND s.gross_minor=f.amount_minor AND s.fee_minor=f.fee_minor
     AND s.subscription_id IS NOT DISTINCT FROM nullif(c.subscription_id,'') AND e.paid_at<s.through
   ORDER BY s.through DESC LIMIT 1
 ) matched ON true
 WHERE c.metadata->>'bundle_key'=$4 AND NOT (c.metadata ? 'lpbs_py1_test_run_id')
   AND ((c.created_at >= $2 AND c.created_at < $3) OR (e.paid_at >= $2 AND e.paid_at < $3))
   AND e.livemode IS DISTINCT FROM false
   AND (e.livemode IS TRUE OR c.metadata->>'stripe_live' IS DISTINCT FROM 'false')
)
SELECT v.row_id, v.key, v.revision, v.visited_at, v.sampled_at, c.created_at, c.paid_at,
 c.paid_minor, c.currency, c.fee_minor, c.price_id, c.settlement, coalesce(c.conflicting,false), false
FROM visits v FULL JOIN checkouts c
 ON c.attribution_session_id=v.session_id AND c.visitor_id=v.visitor_id
 AND (c.utm_content,c.utm_source,c.utm_medium,c.utm_campaign,c.landing_path)=(v.key,v.source,v.medium,v.campaign,v.path)
 AND c.created_at >= v.visited_at AND c.created_at < v.visited_at + interval '30 days'
UNION ALL
SELECT NULL,NULL,NULL,NULL,NULL,NULL,NULL,NULL,NULL,NULL,NULL,NULL,false,true FROM touches WHERE conflicting
LIMIT 5001
