package metrics

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
)

func (s *insightReader) providerUsage(ctx context.Context, filter telemetryFilter) ([]ProviderUsage, error) {
	reasons, err := s.providerDegradationReasons(ctx, filter)
	if err != nil {
		return nil, err
	}
	// Transfer a single latency vector per provider and reuse it across rows.
	// Order legs independently of latency, including an empty latest leg.
	q := `
SELECT p.provider_id, COUNT(*), SUM(p.hit_count),
 SUM(p.degraded = 1 AND NOT (` + sharedSubstrateReasonSQL + `)),
 json_group_array(p.latency_ms),
 json_extract(json_group_array(p.reranker_leg ORDER BY ` + queryTime + ` DESC, t.id DESC), '$[0]')
` + providerRows + filter.where + `
GROUP BY p.provider_id ORDER BY p.provider_id`
	rows, err := s.db.QueryContext(ctx, q, filter.args...)
	if err != nil {
		return nil, fmt.Errorf("aggregate provider usage: %w", err)
	}
	defer rows.Close()
	out := make([]ProviderUsage, 0)
	var latencies []int64
	for rows.Next() {
		var u ProviderUsage
		var raw sql.RawBytes
		if err := rows.Scan(&u.ProviderID, &u.TimesRouted, &u.TotalHits, &u.DegradedCount, &raw, &u.ActiveRerankerLeg); err != nil {
			return nil, fmt.Errorf("scan provider usage: %w", err)
		}
		if int64(cap(latencies)) < u.TimesRouted {
			latencies = make([]int64, 0, u.TimesRouted)
		}
		if err := json.Unmarshal(raw, &latencies); err != nil {
			return nil, fmt.Errorf("decode provider latencies: %w", err)
		}
		u.LatencyP50Ms, u.LatencyP95Ms = latencyPercentiles(latencies)
		u.DegradationRate = rate(u.DegradedCount, u.TimesRouted)
		u.DegradationReasons = reasons[u.ProviderID]
		if u.DegradationReasons == nil {
			u.DegradationReasons = []ProviderDegradationReason{}
		}
		out = append(out, u)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate provider usage: %w", err)
	}
	return out, nil
}

func (s *insightReader) providerDegradationReasons(ctx context.Context, filter telemetryFilter) (map[string][]ProviderDegradationReason, error) {
	q := `SELECT p.provider_id, p.degrade_reason, COUNT(*) AS count
` + providerRows + ` AND p.degraded = 1 AND p.degrade_reason <> '' AND NOT (` + sharedSubstrateReasonSQL + `)` + filter.where + `
GROUP BY p.provider_id, p.degrade_reason
ORDER BY p.provider_id, count DESC, p.degrade_reason`
	rows, err := s.db.QueryContext(ctx, q, filter.args...)
	if err != nil {
		return nil, fmt.Errorf("aggregate provider degradation reasons: %w", err)
	}
	defer rows.Close()
	reasons := make(map[string][]ProviderDegradationReason)
	for rows.Next() {
		var id string
		var r ProviderDegradationReason
		if err := rows.Scan(&id, &r.Reason, &r.Count); err != nil {
			return nil, fmt.Errorf("scan provider degradation reason: %w", err)
		}
		reasons[id] = append(reasons[id], r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate provider degradation reasons: %w", err)
	}
	return reasons, nil
}
