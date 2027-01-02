package store

import "context"

// Verdict is a read of the current editorial decision, never a publishing grant.
// Keep the submitted scale on Review. Compare normalized numbers only.
type Verdict struct {
	Review
	WorkID, Title, Format, Scope, Purpose, Digest string
	Blocked, Flagship                             bool
}

// Expose one ten-point projection of the current event, preserving the
// submitted rating and scale in the full review history. A zero is a score.
const currentReviews = `WITH ranked_reviews AS (
 SELECT *,row_number() OVER (PARTITION BY version_id ORDER BY reviewed_at DESC,created_at DESC,rowid DESC) AS seq
 FROM reviews WHERE reviewer='operator' AND (rating IS NOT NULL OR decision<>'')
), current_reviews AS (
 SELECT *,CASE WHEN scale>0 AND rating BETWEEN 0 AND scale THEN rating*10.0/scale END AS score
 FROM ranked_reviews WHERE seq=1
) `

func (v Verdict) Score() *float64 { return v.OperatorScore }

func (v Verdict) Approved() bool {
	n := v.Score()
	if n == nil || v.Blocked || v.Reviewer != "operator" {
		return false
	}
	if v.Flagship {
		return *n == 10 && v.Decision == "publish_as_is"
	}
	return *n >= 9.5 && (v.Decision == "publish_as_is" || v.Decision == "publishable")
}

// Verdicts reads one event per version. A hold or a new score supersedes an
// earlier decision. A comment cannot supply or remove an approval. Use rowid
// to order edits made within the same clock tick.
func (s *Store) Verdicts(ctx context.Context) (map[string]Verdict, error) {
	rows, err := s.db.QueryContext(ctx, currentReviews+` SELECT r.id,r.version_id,r.reviewer,r.rating,r.scale,r.decision,r.feedback,r.source,r.reviewed_at,r.created_at,r.score,
        w.id,w.title,w.format_key,w.scope,w.purpose,v.sha256,
        coalesce(json_extract(p.plan_json,'$.flagship'),0),
        EXISTS (SELECT 1 FROM quality_findings f WHERE f.version_id=v.id AND f.status IN ('open','investigating') AND f.severity IN ('high','blocker'))
        OR EXISTS (SELECT 1 FROM quality_flags g WHERE g.status NOT IN ('dismissed','resolved')
          AND (g.target_version_id=v.id OR (g.target_kind='version' AND g.target_id=v.id)
            OR (g.target_kind='production' AND g.target_id=p.id)))
 FROM current_reviews r JOIN versions v ON v.id=r.version_id JOIN works w ON w.id=v.work_id
 LEFT JOIN production_snapshots snap ON snap.version_id=v.id
 LEFT JOIN productions p ON p.id=coalesce(nullif(snap.production_id,''),w.id)
`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[string]Verdict)
	for rows.Next() {
		var v Verdict
		if err := rows.Scan(&v.ID, &v.VersionID, &v.Reviewer, &v.Rating, &v.Scale, &v.Decision, &v.Feedback, &v.Source, &v.ReviewedAt, &v.CreatedAt, &v.OperatorScore,
			&v.WorkID, &v.Title, &v.Format, &v.Scope, &v.Purpose, &v.Digest, &v.Flagship, &v.Blocked); err != nil {
			return nil, err
		}
		out[v.VersionID] = v
	}
	return out, rows.Err()
}
