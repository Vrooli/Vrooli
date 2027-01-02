package repository

import (
	"context"
	"encoding/json"

	postgres "github.com/vrooli/scenarios/api-library/api/internal/postgres"
)

func (r Repository) UpdateAPI(ctx context.Context, id string, fields UpdateAPIFields) error {
	const query = `UPDATE apis SET
 name=COALESCE($2,name), provider=COALESCE($3,provider), description=COALESCE($4,description),
 base_url=COALESCE($5,base_url), documentation_url=COALESCE($6,documentation_url),
 pricing_url=COALESCE($7,pricing_url),category=COALESCE($8,category),status=COALESCE($9,status),
 auth_type=COALESCE($10,auth_type),tags=COALESCE($11,tags),capabilities=COALESCE($12,capabilities),
 source_url=COALESCE($13,source_url),updated_at=NOW() WHERE id=$1 RETURNING id`
	return r.db.QueryRowContext(ctx, query, id, fields.Name, fields.Provider, fields.Description, fields.BaseURL,
		fields.DocumentationURL, fields.PricingURL, fields.Category, fields.Status, fields.AuthType,
		postgres.Array(fields.Tags), postgres.Array(fields.Capabilities), fields.SourceURL).Scan(&id)
}

type UpdateAPIFields struct {
	Name, Provider, Description, BaseURL, DocumentationURL, PricingURL *string
	Category, Status, AuthType, SourceURL                              *string
	Tags, Capabilities                                                 []string
}

func (r Repository) DeleteAPI(ctx context.Context, id string) error {
	return r.db.QueryRowContext(ctx, "DELETE FROM apis WHERE id=$1 RETURNING id", id).Scan(&id)
}

func (r Repository) CodeGenSpec(ctx context.Context, id string) (api, endpoints, snippets json.RawMessage, auth string, err error) {
	const query = `SELECT json_build_object('id',id,'name',name,'provider',provider,'description',description,
 'base_url',base_url,'documentation',documentation_url,'auth_type',auth_type,'version',version),COALESCE(auth_type,''),
 COALESCE((SELECT json_agg(json_build_object('path',path,'method',method,'description',description,
 'parameters',request_schema,'response_schema',response_schema,'requires_auth',requires_auth,
 'rate_limit',json_build_object('requests',rate_limit_requests,'period',rate_limit_period))
 ORDER BY method,path) FROM endpoints WHERE api_id=a.id),'[]'),
 COALESCE((SELECT json_agg(s) FROM (
 SELECT id,language,code,description,dependencies,official,tested,community_verified,
 COALESCE(helpful_count,0)-COALESCE(not_helpful_count,0) AS vote_count
 FROM verified_snippets WHERE api_id=a.id ORDER BY official DESC NULLS LAST,vote_count DESC,id LIMIT 5
 ) s),'[]') FROM apis a WHERE id=$1`
	err = r.db.QueryRowContext(ctx, query, id).Scan(&api, &auth, &endpoints, &snippets)
	return
}

type SnippetCoverage struct {
	APIID     string
	Count     int
	Languages []string
}

func (r Repository) CodeGenCoverage(ctx context.Context, ids, languages []string) ([]SnippetCoverage, error) {
	if len(ids) == 0 {
		return []SnippetCoverage{}, nil
	}
	rows, err := r.db.QueryContext(ctx, `SELECT api_id,COUNT(*),array_agg(DISTINCT language ORDER BY language)
 FROM verified_snippets WHERE api_id=ANY($1) AND (COALESCE(cardinality($2::text[]),0)=0 OR language=ANY($2)) GROUP BY api_id`,
		postgres.Array(ids), postgres.Array(languages))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	coverage := make([]SnippetCoverage, 0)
	for rows.Next() {
		var item SnippetCoverage
		var langs postgres.StringArray
		if err := rows.Scan(&item.APIID, &item.Count, &langs); err != nil {
			return nil, err
		}
		item.Languages = langs
		coverage = append(coverage, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return coverage, nil
}
