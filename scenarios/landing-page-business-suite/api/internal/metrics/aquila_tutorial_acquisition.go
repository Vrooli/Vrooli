package metrics

import (
	"strings"
	"time"

	lpbsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1"
)

// aquilaTutorialAcquisition projects the tagged tutorial's one qualified action.
// A revision with no eligible rendered views has no measured row. A revision
// with eligible views and zero selections has a measured zero numerator.
func (s *Service) aquilaTutorialAcquisition(start, end time.Time) ([]*lpbsv1.CommerceFunnel, error) {
	const source, medium, campaign, route, artifact = "vrooli-blog", "owned", "aquila-launch-2026-09-17", "/apps/aquila", "code"
	rows, err := s.db.Query(`
		WITH tagged AS (
			SELECT visitor_id, session_id, variant_slug, event_type, event_data, created_at,
				event_data->>'revision' AS revision
			FROM metrics_events
			WHERE traffic_class = 'human' AND created_at >= $1 AND created_at < $2
				AND utm_source = $3 AND utm_medium = $4 AND utm_campaign = $5
				AND landing_path = $6 AND event_data->>'route' = $6
				AND event_data->>'revision' ~ '^[0-9a-f]{64}$'
				AND NULLIF(visitor_id, '') IS NOT NULL
				AND ((event_type = 'page_view' AND event_data->>'presentation_ready' = 'true') OR
					(event_type = 'click' AND event_data->>'element_type' = 'artifact_preview' AND event_data->>'artifact_id' = $7))
		), views AS (
			SELECT t.visitor_id, t.session_id, t.variant_slug, t.revision, MIN(t.created_at) AS viewed_at
			FROM tagged t JOIN experiment_exposures e
				ON e.visitor_id = t.visitor_id AND e.variant_slug = t.variant_slug
				AND e.weight_fingerprint = t.event_data->>'weight_fingerprint'
				AND e.first_seen_at <= t.created_at
			WHERE t.event_type = 'page_view'
			GROUP BY t.visitor_id, t.session_id, t.variant_slug, t.revision
		), previews AS (
			SELECT visitor_id, session_id, variant_slug, revision, MAX(created_at) AS previewed_at
			FROM tagged WHERE event_type = 'click'
			GROUP BY visitor_id, session_id, variant_slug, revision
		)
		SELECT views.revision, COUNT(DISTINCT views.visitor_id), COUNT(DISTINCT previews.visitor_id)
		FROM views LEFT JOIN previews
			ON previews.visitor_id = views.visitor_id AND previews.session_id = views.session_id
			AND previews.variant_slug = views.variant_slug AND previews.revision = views.revision
			AND previews.previewed_at >= views.viewed_at
		GROUP BY views.revision ORDER BY views.revision`, start, end, source, medium, campaign, route, artifact)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var funnels []*lpbsv1.CommerceFunnel
	for rows.Next() {
		var revision string
		var views, previews int64
		if err := rows.Scan(&revision, &views, &previews); err != nil {
			return nil, err
		}
		funnels = append(funnels, &lpbsv1.CommerceFunnel{
			Key:  strings.Join([]string{"artifact-preview", source, medium, campaign, route, revision, artifact}, ":"),
			Mode: "live",
			Steps: []*lpbsv1.FunnelStep{
				funnelStage("rendered_visitors", "Tagged visitors with a rendered Aquila page", views, "", 0),
				funnelStage("artifact_preview", "Opened the code example", previews, "rendered_visitors", views),
			},
		})
	}
	return funnels, rows.Err()
}
