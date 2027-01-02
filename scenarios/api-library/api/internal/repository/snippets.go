package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	postgres "github.com/vrooli/scenarios/api-library/api/internal/postgres"
)

type IntegrationRecipe struct {
	ID                   string                   `json:"id"`
	APIID                string                   `json:"api_id"`
	Name                 string                   `json:"name"`
	Description          string                   `json:"description"`
	UseCase              string                   `json:"use_case"`
	Steps                []map[string]interface{} `json:"steps"`
	Prerequisites        map[string]interface{}   `json:"prerequisites,omitempty"`
	ExpectedOutcome      string                   `json:"expected_outcome"`
	EstimatedTimeMinutes int                      `json:"estimated_time_minutes"`
	DifficultyLevel      string                   `json:"difficulty_level"`
	RelatedAPIIDs        []string                 `json:"related_api_ids,omitempty"`
	TimesUsed            int                      `json:"times_used"`
	SuccessRate          float64                  `json:"success_rate"`
	Rating               float64                  `json:"rating"`
	RatingCount          int                      `json:"rating_count"`
	CreatedAt            time.Time                `json:"created_at"`
	UpdatedAt            time.Time                `json:"updated_at"`
	CreatedBy            string                   `json:"created_by"`
	LastUpdatedBy        string                   `json:"last_updated_by"`
	Tags                 []string                 `json:"tags"`
}

const snippetFields = `s.id, s.api_id, s.title, COALESCE(s.description,''), s.language, COALESCE(s.framework,''),
	s.code, s.dependencies, s.environment_variables, COALESCE(s.prerequisites,''),
	s.snippet_type, s.tags, COALESCE(s.tested,false), COALESCE(s.official,false), COALESCE(s.community_verified,false),
	COALESCE(s.usage_count,0), COALESCE(s.helpful_count,0), COALESCE(s.not_helpful_count,0), s.endpoint_id,
	s.created_at, s.updated_at, COALESCE(s.created_by,''), COALESCE(s.source_url,''), COALESCE(s.version,''),
	s.last_verified, a.name, a.provider`

func (r Repository) Snippets(ctx context.Context, apiID string) (*sql.Rows, error) {
	query := "SELECT " + snippetFields + ` FROM integration_snippets s JOIN apis a ON s.api_id=a.id
		WHERE s.api_id=$1 ORDER BY s.usage_count DESC, s.helpful_count DESC`
	return r.db.QueryContext(ctx, query, apiID)
}

func (r Repository) CreateSnippet(ctx context.Context, id, apiID, title, description, language, framework, code string,
	dependencies json.RawMessage, environment []string, prerequisites, snippetType string, tags []string,
	tested, official bool, endpointID *string, sourceURL, version, createdBy string,
) (time.Time, time.Time, error) {
	const query = `INSERT INTO integration_snippets (
	 id, api_id, title, description, language, framework, code, dependencies, environment_variables, prerequisites,
	 snippet_type, tags, tested, official, endpoint_id, source_url, version, created_by
	) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18) RETURNING created_at,updated_at`
	var createdAt, updatedAt time.Time
	var dependencyValue any
	if len(dependencies) > 0 {
		dependencyValue = string(dependencies)
	}
	err := r.db.QueryRowContext(ctx, query, id, apiID, title, description, language, framework, code, dependencyValue,
		postgres.Array(environment), prerequisites, snippetType, postgres.Array(tags), tested, official, endpointID,
		sourceURL, version, createdBy).Scan(&createdAt, &updatedAt)
	return createdAt, updatedAt, err
}

func (r Repository) PopularSnippets(ctx context.Context, limit int, language, snippetType string) (*sql.Rows, error) {
	query := `SELECT s.id,s.title,COALESCE(s.description,''),s.language,s.snippet_type,a.name,a.provider,
	 s.helpful_count,COALESCE(s.usage_count,0),COALESCE(s.official,false),COALESCE(s.tested,false)
	 FROM integration_snippets s JOIN apis a ON s.api_id=a.id WHERE s.helpful_count>s.not_helpful_count`
	args := make([]any, 0, 3)
	if language != "" {
		args = append(args, language)
		query += fmt.Sprintf(" AND s.language=$%d", len(args))
	}
	if snippetType != "" {
		args = append(args, snippetType)
		query += fmt.Sprintf(" AND s.snippet_type=$%d", len(args))
	}
	args = append(args, limit)
	query += fmt.Sprintf(" ORDER BY s.usage_count DESC,s.helpful_count DESC LIMIT $%d", len(args))
	return r.db.QueryContext(ctx, query, args...)
}

func (r Repository) VoteSnippet(ctx context.Context, id string, helpful bool) (int64, error) {
	column := "not_helpful_count"
	if helpful {
		column = "helpful_count"
	}
	result, err := r.db.ExecContext(ctx, "UPDATE integration_snippets SET "+column+"="+column+"+1 WHERE id=$1", id)
	if err != nil {
		return 0, err
	}
	return result.RowsAffected()
}

func (r Repository) RecordSnippetView(ctx context.Context, id string) *sql.Row {
	query := `WITH viewed AS (
	 UPDATE integration_snippets SET usage_count=COALESCE(usage_count,0)+1 WHERE id=$1 RETURNING *
	) SELECT ` + snippetFields + ` FROM viewed s JOIN apis a ON s.api_id=a.id`
	return r.db.QueryRowContext(ctx, query, id)
}
