package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/vrooli/api-core/database"
	postgres "github.com/vrooli/scenarios/api-library/api/internal/postgres"
)

func (r Repository) CreateAPI(ctx context.Context, item CatalogAPI) (time.Time, time.Time, error) {
	var created, updated time.Time
	err := r.db.QueryRowContext(ctx, `INSERT INTO apis (id,name,provider,description,base_url,documentation_url,
	 pricing_url,category,status,auth_type,tags,capabilities,source_url) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)
	 RETURNING created_at,updated_at`, item.ID, item.Name, item.Provider, item.Description, item.BaseURL, item.DocumentationURL,
		item.PricingURL, item.Category, item.Status, item.AuthType, postgres.Array(item.Tags), postgres.Array(item.Capabilities), item.SourceURL).Scan(&created, &updated)
	return created, updated, err
}

func (r Repository) API(ctx context.Context, id string) (CatalogAPI, error) {
	var item CatalogAPI
	var description, baseURL, docURL, pricingURL, sourceURL sql.NullString
	var tags, capabilities postgres.StringArray
	err := r.db.QueryRowContext(ctx, `SELECT id,name,provider,COALESCE(description,''),base_url,documentation_url,pricing_url,
	 COALESCE(category,'general'),COALESCE(status,'active'),COALESCE(auth_type,'none'),tags,capabilities,
	 created_at,updated_at,last_refreshed,source_url,COALESCE(version,'') FROM apis WHERE id=$1`, id).Scan(
		&item.ID, &item.Name, &item.Provider, &description, &baseURL, &docURL, &pricingURL, &item.Category, &item.Status, &item.AuthType,
		&tags, &capabilities, &item.CreatedAt, &item.UpdatedAt, &item.LastRefreshed, &sourceURL, &item.Version)
	item.Tags, item.Capabilities = []string(tags), []string(capabilities)
	item.Description = description.String
	item.BaseURL = baseURL.String
	item.DocumentationURL = docURL.String
	item.PricingURL = pricingURL.String
	item.SourceURL = sourceURL.String
	return item, err
}

func (r Repository) APIEndpoints(ctx context.Context, id string) (*sql.Rows, error) {
	return r.db.QueryContext(ctx, `SELECT id,path,method,description,rate_limit_requests,rate_limit_period,
	 request_schema,response_schema,requires_auth,auth_details,created_at,updated_at FROM endpoints WHERE api_id=$1 ORDER BY method,path`, id)
}

func (r Repository) Notes(ctx context.Context, id string) ([]CatalogNote, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT id,content,type,created_at,COALESCE(created_by,'') FROM notes WHERE api_id=$1 ORDER BY created_at DESC,id`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]CatalogNote, 0)
	for rows.Next() {
		var item CatalogNote
		item.APIID = id
		if err := rows.Scan(&item.ID, &item.Content, &item.Type, &item.CreatedAt, &item.CreatedBy); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

type CatalogNote struct {
	ID, APIID, Content, Type string
	CreatedAt                time.Time
	CreatedBy                string
}

type ConfiguredAPI struct {
	ID, Name, Provider, Description, Category, Environment string
	ConfigurationDate                                      *time.Time
}

func (r Repository) ConfiguredAPIs(ctx context.Context) ([]ConfiguredAPI, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT a.id,a.name,a.provider,COALESCE(a.description,''),COALESCE(a.category,''),COALESCE(c.environment,''),c.configuration_date FROM apis a JOIN api_credentials c ON a.id=c.api_id WHERE c.is_configured=true ORDER BY a.name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]ConfiguredAPI, 0)
	for rows.Next() {
		var item ConfiguredAPI
		if err := rows.Scan(&item.ID, &item.Name, &item.Provider, &item.Description, &item.Category, &item.Environment, &item.ConfigurationDate); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (r Repository) MarkConfigured(ctx context.Context, id, environment, notes string) error {
	_, err := r.db.ExecContext(ctx, `INSERT INTO api_credentials(api_id,is_configured,environment,configuration_notes,configuration_date) VALUES($1,true,$2,$3,NOW()) ON CONFLICT(api_id,environment) DO UPDATE SET is_configured=true,configuration_notes=$3,configuration_date=NOW()`, id, environment, notes)
	return err
}

type CatalogCount struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

func (r Repository) ExportAPIs(ctx context.Context) ([]CatalogAPI, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT id,name,provider,COALESCE(description,''),COALESCE(category,''),COALESCE(status,'active'),base_url,documentation_url,pricing_url,COALESCE(auth_type,'none'),source_url,tags,capabilities,COALESCE(version,''),created_at,updated_at,last_refreshed FROM apis ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]CatalogAPI, 0)
	for rows.Next() {
		var i CatalogAPI
		var base, doc, price, source sql.NullString
		var tags, capabilities postgres.StringArray
		if err := rows.Scan(&i.ID, &i.Name, &i.Provider, &i.Description, &i.Category, &i.Status, &base, &doc, &price, &i.AuthType, &source, &tags, &capabilities, &i.Version, &i.CreatedAt, &i.UpdatedAt, &i.LastRefreshed); err != nil {
			return nil, err
		}
		i.Tags, i.Capabilities = []string(tags), []string(capabilities)
		i.BaseURL = base.String
		i.DocumentationURL = doc.String
		i.PricingURL = price.String
		i.SourceURL = source.String
		items = append(items, i)
	}
	return items, rows.Err()
}

func (r Repository) CategoryCounts(ctx context.Context) ([]CatalogCount, error) {
	return r.counts(ctx, `SELECT category,COUNT(*) FROM apis WHERE category IS NOT NULL AND category!='' GROUP BY category ORDER BY 2 DESC`)
}

func (r Repository) TagCounts(ctx context.Context) ([]CatalogCount, error) {
	return r.counts(ctx, `SELECT UNNEST(tags),COUNT(*) FROM apis WHERE tags IS NOT NULL GROUP BY 1 ORDER BY 2 DESC LIMIT 50`)
}

func (r Repository) counts(ctx context.Context, q string) ([]CatalogCount, error) {
	rows, err := r.db.QueryContext(ctx, q)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]CatalogCount, 0)
	for rows.Next() {
		var i CatalogCount
		if err := rows.Scan(&i.Name, &i.Count); err != nil {
			return nil, err
		}
		items = append(items, i)
	}
	return items, rows.Err()
}

type UpdatedTags struct {
	ID   string   `json:"id"`
	Name string   `json:"name"`
	Tags []string `json:"tags"`
}

func (r Repository) UpdateTags(ctx context.Context, id string, tags []string) (UpdatedTags, error) {
	var i UpdatedTags
	var storedTags postgres.StringArray
	err := r.db.QueryRowContext(ctx, `UPDATE apis SET tags=$2,updated_at=NOW() WHERE id=$1 RETURNING id,name,tags`, id, postgres.Array(tags)).Scan(&i.ID, &i.Name, &storedTags)
	i.Tags = []string(storedTags)
	return i, err
}

type UpdatedStatus struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	Status     string     `json:"status"`
	SunsetDate *time.Time `json:"sunset_date,omitempty"`
}

func (r Repository) UpdateStatus(ctx context.Context, id, status string, sunset *time.Time) (UpdatedStatus, error) {
	var i UpdatedStatus
	err := r.db.QueryRowContext(ctx, `UPDATE apis SET status=$2,sunset_date=$3,updated_at=NOW() WHERE id=$1 RETURNING id,name,status,sunset_date`, id, status, sunset).Scan(&i.ID, &i.Name, &i.Status, &i.SunsetDate)
	return i, err
}

type ComparisonRow struct {
	ID, Name, Provider string
	Values             json.RawMessage
}

func (r Repository) CompareAPIs(ctx context.Context, ids []string) ([]ComparisonRow, error) {
	const q = `SELECT id,name,provider,json_build_object('auth_type',auth_type,'category',category,'features',capabilities,'status',status,'pricing',(SELECT json_agg(json_build_object('name',p.name,'price_per_request',price_per_request,'price_per_mb',price_per_mb,'price_per_minute',price_per_minute,'monthly_cost',monthly_cost,'annual_cost',annual_cost,'free_tier_requests',free_tier_requests,'free_tier_mb',free_tier_mb,'max_requests_per_month',max_requests_per_month) ORDER BY p.name) FROM pricing_tiers p WHERE p.api_id=a.id),'rate_limits',(SELECT json_agg(json_build_object('path',path,'method',method,'requests',rate_limit_requests,'period',rate_limit_period) ORDER BY path,method) FROM endpoints e WHERE e.api_id=a.id AND rate_limit_requests IS NOT NULL)) FROM apis a WHERE a.id=ANY($1)`
	rows, err := r.db.QueryContext(ctx, q, postgres.Array(ids))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]ComparisonRow, 0)
	for rows.Next() {
		var i ComparisonRow
		if err := rows.Scan(&i.ID, &i.Name, &i.Provider, &i.Values); err != nil {
			return nil, err
		}
		out = append(out, i)
	}
	return out, rows.Err()
}

func (r Repository) TrackUsage(ctx context.Context, apiID, userID string, requests int, dataMB float64, errors int, at time.Time) error {
	_, err := r.db.ExecContext(ctx, `INSERT INTO api_usage_logs(action,api_id,user_id,requests,data_mb,errors,timestamp) VALUES('use',$1,$2,$3,$4,$5,$6)`, apiID, userID, requests, dataMB, errors, at)
	return err
}

type AnalyticsRow struct {
	Day                     *time.Time
	Requests, Errors, Users int64
	DataMB                  float64
}

const validUsage = "action='use' AND requests>0 AND errors BETWEEN 0 AND requests"

func (r Repository) Analytics(ctx context.Context, apiID string, since time.Time) ([]AnalyticsRow, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT DATE(timestamp),COALESCE(SUM(requests),0),COALESCE(SUM(data_mb),0),COALESCE(SUM(errors),0),COUNT(DISTINCT NULLIF(user_id,'')) FROM api_usage_logs WHERE api_id=$1 AND timestamp >= $2 AND `+validUsage+` GROUP BY GROUPING SETS ((DATE(timestamp)),()) ORDER BY 1 DESC`, apiID, since)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]AnalyticsRow, 0)
	for rows.Next() {
		var i AnalyticsRow
		if err := rows.Scan(&i.Day, &i.Requests, &i.DataMB, &i.Errors, &i.Users); err != nil {
			return nil, err
		}
		out = append(out, i)
	}
	return out, rows.Err()
}

func (r Repository) CreateNote(ctx context.Context, note CatalogNote) (time.Time, error) {
	var createdAt time.Time
	err := r.db.QueryRowContext(ctx, `INSERT INTO notes(id,api_id,content,type,created_by) VALUES($1,$2,$3,$4,$5) RETURNING created_at`, note.ID, note.APIID, note.Content, note.Type, note.CreatedBy).Scan(&createdAt)
	return createdAt, err
}

type CatalogAPI struct {
	ID, Name, Provider, Description, Category, Status          string
	BaseURL, DocumentationURL, PricingURL, AuthType, SourceURL string
	Tags, Capabilities                                         []string
	Version                                                    string
	CreatedAt, UpdatedAt, LastRefreshed                        time.Time
}

func (r Repository) ListAPIs(ctx context.Context, category, status string) ([]CatalogAPI, error) {
	query := `SELECT id,name,provider,COALESCE(description,''),COALESCE(category,''),COALESCE(status,'active') FROM apis WHERE 1=1`
	args := make([]any, 0, 2)
	if category != "" {
		args = append(args, category)
		query += fmt.Sprintf(" AND category=$%d", len(args))
	}
	if status != "" {
		args = append(args, status)
		query += fmt.Sprintf(" AND status=$%d", len(args))
	}
	query += " ORDER BY name"
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]CatalogAPI, 0)
	for rows.Next() {
		var item CatalogAPI
		if err := rows.Scan(&item.ID, &item.Name, &item.Provider, &item.Description, &item.Category, &item.Status); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (r Repository) TrackAPIVersion(ctx context.Context, apiID, newVersion, summary string, breaking bool) error {
	txDB, ok := r.db.(database.SQLTxExecutor)
	if !ok {
		return fmt.Errorf("database does not support version transactions")
	}
	tx, err := txDB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	var current string
	if err := tx.QueryRowContext(ctx, "SELECT COALESCE(version,'') FROM apis WHERE id=$1 FOR UPDATE", apiID).Scan(&current); err != nil {
		return err
	}
	if current == newVersion {
		return tx.Commit()
	}
	if _, err := tx.ExecContext(ctx, "UPDATE apis SET version=$1 WHERE id=$2", newVersion, apiID); err != nil {
		return err
	}
	result, err := tx.ExecContext(ctx, `UPDATE api_versions SET change_summary=$1,breaking_changes=$2
	 WHERE id=(SELECT id FROM api_versions WHERE api_id=$3 AND version=$4 ORDER BY created_at DESC,id DESC LIMIT 1)`,
		summary, breaking, apiID, newVersion)
	if err != nil {
		return err
	}
	if n, err := result.RowsAffected(); err != nil || n != 1 {
		if err != nil {
			return err
		}
		return fmt.Errorf("expected one version history row for API %s version %s, updated %d", apiID, newVersion, n)
	}
	return tx.Commit()
}

func (r Repository) SeedCatalog(ctx context.Context) error {
	seeds := []string{
		`INSERT INTO apis (name,provider,description,base_url,documentation_url,category,auth_type,tags,capabilities)
		 VALUES ('OpenAI API','OpenAI','Access to GPT models for text generation, embeddings, and more',
		 'https://api.openai.com','https://platform.openai.com/docs','AI/ML','bearer',
		 ARRAY['ai','ml','nlp','gpt'],ARRAY['text-generation','embeddings','chat']) ON CONFLICT (name) DO NOTHING`,
		`INSERT INTO apis (name,provider,description,base_url,documentation_url,category,auth_type,tags,capabilities)
		 VALUES ('Stripe API','Stripe','Payment processing and financial services',
		 'https://api.stripe.com','https://stripe.com/docs','Payment','bearer',
		 ARRAY['payment','finance','billing'],ARRAY['payment-processing','subscriptions','invoicing']) ON CONFLICT (name) DO NOTHING`,
	}
	for _, query := range seeds {
		if _, err := r.db.ExecContext(ctx, query); err != nil {
			return err
		}
	}
	return nil
}

func (r Repository) APIVersions(ctx context.Context, apiID string) (*sql.Rows, error) {
	return r.db.QueryContext(ctx, `SELECT id,version,change_summary,breaking_changes,created_at
	 FROM api_versions WHERE api_id=$1 ORDER BY created_at DESC`, apiID)
}

type SearchQuery struct {
	Query             string
	Limit             int
	RequireConfigured bool
	ConfiguredValue   bool
	Categories        []string
	MaxPrice          *float64
}

type SearchHit struct {
	ID, Name, Provider, Description, Category string
	Relevance                                 float64
	Configured                                bool
	MinPrice                                  *float64
}
