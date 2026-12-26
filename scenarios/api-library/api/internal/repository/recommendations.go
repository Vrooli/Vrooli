package repository

import (
	"context"
	"fmt"
)

type RecommendationRow struct {
	ID, Name, Provider, Description, Category string
	Requests, Errors                          int64
	Price                                     *float64
}

func (r Repository) Recommendations(ctx context.Context, capability string, maxPrice *float64) ([]RecommendationRow, error) {
	const query = `SELECT a.id,a.name,a.provider,COALESCE(a.description,''),COALESCE(a.category,''),
 COALESCE(u.requests,0),COALESCE(u.errors,0),p.min_price
 FROM apis a LEFT JOIN (
 SELECT api_id, MIN(price_per_request) AS min_price
 FROM pricing_tiers WHERE price_per_request >= 0 GROUP BY api_id
 ) p ON a.id = p.api_id
 LEFT JOIN (
 SELECT api_id, SUM(requests) AS requests, SUM(errors) AS errors
 FROM api_usage_logs WHERE action='use' AND requests>0 AND errors BETWEEN 0 AND requests
 GROUP BY api_id
 ) u ON a.id=u.api_id
 WHERE a.status='active'
 AND ($1='' OR a.name ILIKE '%'||$1||'%' OR a.description ILIKE '%'||$1||'%' OR a.category ILIKE '%'||$1||'%' OR EXISTS (SELECT FROM unnest(a.capabilities) cap WHERE cap ILIKE '%'||$1||'%'))
 AND ($2::numeric IS NULL OR p.min_price <= $2)
 ORDER BY u.requests DESC NULLS LAST, u.errors::numeric/NULLIF(u.requests,0) ASC NULLS LAST, a.name
 LIMIT 10`
	rows, err := r.db.QueryContext(ctx, query, capability, maxPrice)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]RecommendationRow, 0)
	for rows.Next() {
		var row RecommendationRow
		if err := rows.Scan(&row.ID, &row.Name, &row.Provider, &row.Description, &row.Category, &row.Requests, &row.Errors, &row.Price); err != nil {
			return nil, err
		}
		result = append(result, row)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read recommendation rows: %w", err)
	}
	return result, nil
}
