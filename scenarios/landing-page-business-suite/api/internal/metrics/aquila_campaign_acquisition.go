package metrics

import (
	"context"
	"errors"
	"strings"
	"time"

	lpbsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1"
	"google.golang.org/protobuf/types/known/timestamppb"
)

var ErrIncompleteAquilaWindow = errors.New("the Aquila release window has not ended")

// GetAquilaAcquisition reads the completed cohort anchored to the publication receipt.
func (s *Service) GetAquilaAcquisition(ctx context.Context, releasedAt time.Time, days int32) (*lpbsv1.AquilaAcquisition, error) {
	start := releasedAt.UTC()
	end := start.AddDate(0, 0, int(days))
	if end.After(s.clock.Now()) {
		return nil, ErrIncompleteAquilaWindow
	}
	placements, err := s.aquilaCampaignAcquisition(ctx, start, end)
	if err != nil {
		return nil, err
	}
	return &lpbsv1.AquilaAcquisition{
		Window:     &lpbsv1.DigestWindow{Start: timestamppb.New(start), End: timestamppb.New(end), Days: days},
		Placements: placements,
	}, nil
}

// aquilaCampaignAcquisition projects the qualified action by tagged Aquila placement.
// A revision with no eligible rendered views has no measured row. A revision
// with eligible views and zero selections has a measured zero numerator.
func (s *Service) aquilaCampaignAcquisition(ctx context.Context, start, end time.Time) ([]*lpbsv1.CommerceFunnel, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	const medium, campaign, route, artifact = "owned", "aquila-launch-2026-09-17", "/apps/aquila", "code"
	rows, err := s.db.Query(`
		WITH tagged AS (
			SELECT visitor_id, session_id, variant_slug, utm_source, event_type, event_data, created_at,
				event_data->>'revision' AS revision
			FROM metrics_events
			WHERE traffic_class = 'human' AND created_at >= $1 AND created_at < $2
				AND utm_source IN ('vrooli-blog', 'vrooli-video') AND utm_medium = $3 AND utm_campaign = $4
				AND landing_path = $5 AND event_data->>'route' = $5
				AND event_data->>'revision' ~ '^[0-9a-f]{64}$'
				AND NULLIF(visitor_id, '') IS NOT NULL
				AND ((event_type = 'page_view' AND event_data->>'presentation_ready' = 'true') OR
					(event_type = 'click' AND event_data->>'element_type' = 'artifact_preview' AND event_data->>'artifact_id' = $6))
		), views AS (
			SELECT t.visitor_id, t.session_id, t.variant_slug, t.utm_source, t.revision, MIN(t.created_at) AS viewed_at
			FROM tagged t JOIN experiment_exposures e
				ON e.visitor_id = t.visitor_id AND e.variant_slug = t.variant_slug
				AND e.weight_fingerprint = t.event_data->>'weight_fingerprint'
				AND e.first_seen_at <= t.created_at
			WHERE t.event_type = 'page_view'
			GROUP BY t.visitor_id, t.session_id, t.variant_slug, t.utm_source, t.revision
		), previews AS (
			SELECT visitor_id, session_id, variant_slug, utm_source, revision, MAX(created_at) AS previewed_at
			FROM tagged WHERE event_type = 'click'
			GROUP BY visitor_id, session_id, variant_slug, utm_source, revision
		)
		SELECT views.utm_source, views.revision, COUNT(DISTINCT views.visitor_id), COUNT(DISTINCT previews.visitor_id)
		FROM views LEFT JOIN previews
			ON previews.visitor_id = views.visitor_id AND previews.session_id = views.session_id
			AND previews.utm_source = views.utm_source AND previews.variant_slug = views.variant_slug AND previews.revision = views.revision
			AND previews.previewed_at >= views.viewed_at
		GROUP BY views.utm_source, views.revision ORDER BY views.utm_source, views.revision`, start, end, medium, campaign, route, artifact)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var funnels []*lpbsv1.CommerceFunnel
	for rows.Next() {
		var source, revision string
		var views, previews int64
		if err := rows.Scan(&source, &revision, &views, &previews); err != nil {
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
