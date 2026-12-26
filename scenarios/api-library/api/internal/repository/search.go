package repository

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	postgres "github.com/vrooli/scenarios/api-library/api/internal/postgres"
)

func (r Repository) FullTextSearch(ctx context.Context, params SearchQuery) ([]SearchHit, error) {
	where := []string{"a.search_vector @@ plainto_tsquery('english',$1)"}
	args := []any{params.Query}
	if params.RequireConfigured {
		args = append(args, params.ConfiguredValue)
		index := len(args)
		if params.ConfiguredValue {
			where = append(where, fmt.Sprintf("c.is_configured=$%d", index))
		} else {
			where = append(where, fmt.Sprintf("(c.is_configured IS NULL OR c.is_configured=$%d)", index))
		}
	}
	if len(params.Categories) > 0 {
		args = append(args, postgres.Array(params.Categories))
		where = append(where, fmt.Sprintf("a.category=ANY($%d)", len(args)))
	}
	if params.MaxPrice != nil {
		args = append(args, *params.MaxPrice)
		where = append(where, fmt.Sprintf("p.min_price IS NOT NULL AND p.min_price<=$%d", len(args)))
	}
	args = append(args, params.Limit)
	query := fmt.Sprintf(`SELECT a.id,a.name,a.provider,COALESCE(a.description,''),COALESCE(a.category,''),
	 ts_rank(a.search_vector,plainto_tsquery('english',$1)),COALESCE(c.is_configured,false),p.min_price
	 FROM apis a LEFT JOIN (SELECT api_id,BOOL_OR(is_configured) AS is_configured FROM api_credentials GROUP BY api_id) c ON a.id=c.api_id
	 LEFT JOIN (SELECT api_id,MIN(price_per_request) AS min_price FROM pricing_tiers WHERE price_per_request>=0 GROUP BY api_id) p ON a.id=p.api_id
	 WHERE %s ORDER BY 6 DESC LIMIT $%d`, strings.Join(where, " AND "), len(args))
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	results := make([]SearchHit, 0)
	for rows.Next() {
		var hit SearchHit
		if err := rows.Scan(&hit.ID, &hit.Name, &hit.Provider, &hit.Description, &hit.Category,
			&hit.Relevance, &hit.Configured, &hit.MinPrice); err != nil {
			return nil, fmt.Errorf("scan API search result: %w", err)
		}
		results = append(results, hit)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return results, nil
}

func (r Repository) HydratedSearchRows(ctx context.Context, ids []string) (*sql.Rows, error) {
	return r.db.QueryContext(ctx, `SELECT a.id,a.name,a.provider,COALESCE(a.description,''),COALESCE(a.category,''),
	 COALESCE(c.is_configured,false),p.min_price FROM apis a
	 LEFT JOIN (SELECT api_id,BOOL_OR(is_configured) AS is_configured FROM api_credentials GROUP BY api_id) c ON a.id=c.api_id
	 LEFT JOIN (SELECT api_id,MIN(price_per_request) AS min_price FROM pricing_tiers WHERE price_per_request>=0 GROUP BY api_id) p ON a.id=p.api_id
	 WHERE a.id=ANY($1::uuid[]) ORDER BY array_position($1::uuid[],a.id)`, postgres.Array(ids))
}

type EmbeddingAPI struct{ ID, Name, Provider, Description, Category string }

func (r Repository) APIsForEmbedding(ctx context.Context) ([]EmbeddingAPI, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT id,name,provider,COALESCE(description,''),COALESCE(category,'')
	 FROM apis WHERE status!='deprecated'`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]EmbeddingAPI, 0)
	for rows.Next() {
		var api EmbeddingAPI
		if err := rows.Scan(&api.ID, &api.Name, &api.Provider, &api.Description, &api.Category); err != nil {
			return nil, err
		}
		result = append(result, api)
	}
	return result, rows.Err()
}
