package hub

import (
	"context"

	"github.com/vrooli/api-core/decisionquality"
)

// QueueReadiness summarizes the configured inbox without exposing decision
// identifiers or content.
type QueueReadiness struct {
	Open                      int                    `json:"open"`
	Ready                     int                    `json:"ready"`
	NeedsWork                 int                    `json:"needs_work"`
	Refused                   int                    `json:"refused"`
	WithoutDelivery           int                    `json:"without_delivery"`
	UnroutableWithoutDelivery int                    `json:"unroutable_without_delivery"`
	OverdueWithoutDelivery    int                    `json:"overdue_without_delivery"`
	Overdue                   int                    `json:"overdue"`
	Ungraded                  int                    `json:"ungraded"`
	Findings                  QueueReadinessFindings `json:"findings"`
}

// QueueReadinessFindings counts decisions with each kind of stored finding.
// A decision can appear in more than one category.
type QueueReadinessFindings struct {
	Producer int `json:"producer"`
	Page     int `json:"page"`
	Hub      int `json:"hub"`
	Related  int `json:"related"`
}

func (s *Service) ReadQueueReadiness(ctx context.Context) (QueueReadiness, error) {
	recipient := s.ResolveRecipient(ctx)
	if recipient == "" {
		return QueueReadiness{}, ErrNotFound
	}
	var result QueueReadiness
	err := s.db.QueryRowContext(ctx, `WITH open_asks AS (
			SELECT a.id, a.quality_grade, a.quality_report,
				COALESCE((SELECT MIN(r.delivered_at) FROM receipts r WHERE r.notification_id = a.notification_id), '') = '' AS without_delivery,
				(SELECT e.state FROM notification_events e WHERE e.notification_id=n.id ORDER BY e.id DESC LIMIT 1) = 'unroutable' AS unroutable,
				a.deadline <> '' AND a.deadline <= ? AS overdue
			FROM asks a JOIN notifications n ON n.id=a.notification_id
			WHERE n.requested_by=? AND a.kind <> 'status' AND a.state IN ('pending','escalated')
		), findings AS (
			SELECT a.id, CASE WHEN f.type='object' THEN json_extract(f.value,'$.owner') END AS owner,
				CASE WHEN f.type='object' THEN json_extract(f.value,'$.code') END AS code
			FROM open_asks a, json_each(CASE WHEN json_valid(a.quality_report) THEN a.quality_report ELSE '{}' END, '$.findings') f
		)
		SELECT COUNT(*),
			COUNT(CASE WHEN quality_grade=? THEN 1 END),
			COUNT(CASE WHEN quality_grade=? THEN 1 END),
			COUNT(CASE WHEN quality_grade=? THEN 1 END),
			COUNT(CASE WHEN overdue THEN 1 END),
			COUNT(CASE WHEN without_delivery THEN 1 END),
			COUNT(CASE WHEN overdue AND without_delivery THEN 1 END),
			COUNT(CASE WHEN unroutable AND without_delivery THEN 1 END),
			(SELECT COUNT(DISTINCT id) FROM findings WHERE owner=?),
			(SELECT COUNT(DISTINCT id) FROM findings WHERE owner=?),
			(SELECT COUNT(DISTINCT id) FROM findings WHERE owner=?),
			(SELECT COUNT(DISTINCT id) FROM findings WHERE code=?)
		FROM open_asks`,
		storedTime(s.clock.Now()), recipient, decisionquality.Ready, decisionquality.NeedsWork, decisionquality.Refused,
		decisionquality.Producer, decisionquality.Page, decisionquality.Hub, WarnRelatedOpen).
		Scan(&result.Open, &result.Ready, &result.NeedsWork, &result.Refused, &result.Overdue, &result.WithoutDelivery, &result.OverdueWithoutDelivery, &result.UnroutableWithoutDelivery,
			&result.Findings.Producer, &result.Findings.Page, &result.Findings.Hub, &result.Findings.Related)
	result.Ungraded = result.Open - result.Ready - result.NeedsWork - result.Refused
	return result, err
}
