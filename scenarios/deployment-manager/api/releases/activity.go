package releases

import (
	"context"
	"strings"
	"time"

	ledger "deployment-manager/internal/releases"
)

// Activity links a workspace to an authoritative record. No execution
// snapshots, provider messages or signing data belong on the street.
type Activity struct {
	Deployment string    `json:"deployment,omitempty"`
	Kind       string    `json:"kind"`
	ID         string    `json:"id"`
	App        string    `json:"app"`
	Profile    string    `json:"profile"`
	State      string    `json:"state"`
	Channel    string    `json:"channel"`
	Revision   string    `json:"revision"`
	Stage      string    `json:"stage,omitempty"`
	Release    string    `json:"release,omitempty"`
	Updated    time.Time `json:"updated"`
}

// Outstanding includes every unresolved external effect. Older completed
// attempts and replaced candidates remain available in their histories.
func (r *SQLRepository) Outstanding(ctx context.Context) ([]Activity, error) {
	rows, err := r.db.QueryContext(ctx, `
 WITH `+ledger.ReviewScopes+`, attempts AS (
  SELECT o.id, o.profile_id, o.status, o.active_stage, o.release_id, o.updated_at,
         r.channel, r.release_version,s.scope,
         ROW_NUMBER() OVER (PARTITION BY o.profile_id, r.channel, s.scope ORDER BY o.created_at DESC,o.id DESC) AS position
    FROM release_operations o JOIN releases r ON r.id=o.release_id AND r.profile_id=o.profile_id
    JOIN release_scopes s ON s.id=r.id
 ), decisions AS (
  SELECT v.review_key, v.scenario, v.profile_id, v.status, v.channel, v.candidate_commit, v.updated_at,s.scope,
         ROW_NUMBER() OVER (PARTITION BY s.scenario,s.profile_id,s.channel,s.targets_json,s.scope ORDER BY v.created_at DESC,v.review_key DESC) AS position
    FROM readiness_reviews v JOIN review_scopes s ON s.review_key=v.review_key
 )
 SELECT 'operation', a.id AS activity_id, p.scenario, a.profile_id, a.status, a.channel, a.release_version,
        COALESCE(a.active_stage,''),a.release_id,a.scope,a.updated_at AS activity_time
 FROM attempts a JOIN profiles p ON p.id=a.profile_id
 WHERE a.status IN ('running','queued','ambiguous') OR (a.position=1 AND a.status='failed')
 UNION ALL
 SELECT 'review', d.review_key, d.scenario, d.profile_id, d.status, d.channel, d.candidate_commit,'','',d.scope,d.updated_at
 FROM decisions d JOIN profiles p ON p.id=d.profile_id AND p.scenario=d.scenario
 WHERE d.position=1 AND d.status IN ('collecting','blocked','agent_review')
 ORDER BY activity_time DESC,activity_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []Activity{}
	for rows.Next() {
		var item Activity
		var scope string
		if err := rows.Scan(&item.Kind, &item.ID, &item.App, &item.Profile, &item.State, &item.Channel, &item.Revision, &item.Stage, &item.Release, &scope, &item.Updated); err != nil {
			return nil, err
		}
		if id, ok := strings.CutPrefix(scope, "cloud:"); ok {
			item.Deployment = id
		}
		items = append(items, item)
	}
	return items, rows.Err()
}
