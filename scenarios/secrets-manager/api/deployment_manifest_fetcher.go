// Package main provides data fetching abstractions for deployment manifest generation.
//
// This file contains interfaces and implementations for:
//   - SecretStore: Database abstraction for fetching and persisting deployment secrets
//   - AnalyzerClient: HTTP client abstraction for the scenario-dependency-analyzer service
//
// Using interfaces enables dependency injection and testability via mocks.
package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/discovery"
)

// -----------------------------------------------------------------------------
// Interfaces
// -----------------------------------------------------------------------------

// SecretStore abstracts database access for deployment secrets.
type SecretStore interface {
	// FetchSecrets retrieves secrets for the given resources and tier.
	// If scenario is non-empty, applies scenario-specific overrides.
	FetchSecrets(ctx context.Context, scenario, tier string, resources []string, includeOptional bool) ([]DeploymentSecretEntry, error)

	// PersistManifest stores manifest telemetry for audit and debugging.
	PersistManifest(ctx context.Context, scenario, tier string, manifest *DeploymentManifest) error
}

// AnalyzerClient abstracts calls to the scenario-dependency-analyzer service.
type AnalyzerClient interface {
	// FetchDeploymentReport retrieves the analyzer report for a scenario.
	// Returns nil (without error) if the analyzer is unavailable.
	FetchDeploymentReport(ctx context.Context, scenario string) (*analyzerDeploymentReport, error)
}

// seam: HTTPDoer performs outbound analyzer requests. Production wires an
// http.Client; tests provide a deterministic response without a network call.
type HTTPDoer interface {
	Do(*http.Request) (*http.Response, error)
}

var _ HTTPDoer = (*http.Client)(nil)

// -----------------------------------------------------------------------------
// PostgresSecretStore Implementation
// -----------------------------------------------------------------------------

// PostgresSecretStore implements SecretStore using PostgreSQL.
type PostgresSecretStore struct {
	db     *database.RoutedDB
	logger *Logger
}

// NewPostgresSecretStore creates a production SecretStore backed by PostgreSQL.
func NewPostgresSecretStore(db *database.RoutedDB, logger *Logger) *PostgresSecretStore {
	return &PostgresSecretStore{db: db, logger: logger}
}

// FetchSecrets retrieves deployment secrets from the database for the specified
// tier and resources. It joins resource_secrets with secret_deployment_strategies
// to include tier-specific handling information.
// If scenario is non-empty, applies scenario-specific overrides from scenario_secret_strategy_overrides.
func (s *PostgresSecretStore) FetchSecrets(ctx context.Context, scenario, tier string, resources []string, includeOptional bool) ([]DeploymentSecretEntry, error) {
	// Build query with optional scenario override support
	// COALESCE precedence: scenario override > resource default > fallback
	query := `
		SELECT
			rs.id,
			rs.resource_name,
			rs.secret_key,
			rs.secret_type,
			COALESCE(rs.validation_pattern, '') as validation_pattern,
			rs.required,
			COALESCE(rs.description, '') as description,
			COALESCE(rs.classification, 'service') as classification,
			COALESCE(rs.owner_team, '') as owner_team,
			COALESCE(rs.owner_contact, '') as owner_contact,
			COALESCE(sso.handling_strategy, sds.handling_strategy, '') as handling_strategy,
			COALESCE(sso.fallback_strategy, sds.fallback_strategy, '') as fallback_strategy,
			COALESCE(sso.requires_user_input, sds.requires_user_input, false) as requires_user_input,
			COALESCE(sso.prompt_label, sds.prompt_label, '') as prompt_label,
			COALESCE(sso.prompt_description, sds.prompt_description, '') as prompt_description,
			COALESCE(sso.generator_template, sds.generator_template) as generator_template,
			COALESCE(sso.bundle_hints, sds.bundle_hints) as bundle_hints,
			COALESCE(tiers.tier_map, '{}'::jsonb) as tier_map
		FROM resource_secrets rs
		LEFT JOIN secret_deployment_strategies sds
			ON sds.resource_secret_id = rs.id AND sds.tier = $1
		LEFT JOIN scenario_secret_strategy_overrides sso
			ON sso.resource_secret_id = rs.id
			AND sso.tier = $1
			AND sso.scenario_name = $2
		LEFT JOIN (
			SELECT resource_secret_id, jsonb_object_agg(tier, handling_strategy) AS tier_map
			FROM secret_deployment_strategies
			GROUP BY resource_secret_id
		) tiers ON tiers.resource_secret_id = rs.id
	`

	args := []interface{}{tier, scenario}
	var filters []string
	argPos := 3

	if len(resources) > 0 {
		resourcesJSON, err := json.Marshal(resources)
		if err != nil {
			return nil, fmt.Errorf("encode resource filter: %w", err)
		}
		filters = append(filters, fmt.Sprintf("rs.resource_name = ANY(ARRAY(SELECT jsonb_array_elements_text($%d::jsonb)))", argPos))
		args = append(args, string(resourcesJSON))
	}
	if !includeOptional {
		filters = append(filters, "rs.required = TRUE")
	}
	if len(filters) > 0 {
		query = fmt.Sprintf("%s WHERE %s", query, strings.Join(filters, " AND "))
	}
	query += " ORDER BY rs.resource_name, rs.secret_key"

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("query secrets: %w", err)
	}
	defer rows.Close()

	var entries []DeploymentSecretEntry
	for rows.Next() {
		entry, err := s.scanSecretRow(rows)
		if err != nil {
			return nil, fmt.Errorf("scan secret row: %w", err)
		}
		enrichDeclarationIdentity(getVrooliRoot(), &entry, scenario)
		entries = append(entries, entry)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate secrets: %w", err)
	}

	return entries, nil
}

// enrichDeclarationIdentity carries the canonical scenario/resource identity
// into deployment entries. Database rows retain the historical resource/env
// names, while the bundle runtime needs the declaration-backed logical_id and
// field to resolve the same authority entry in every tier.
func enrichDeclarationIdentity(root string, entry *DeploymentSecretEntry, scenario string) {
	if entry == nil || strings.TrimSpace(root) == "" {
		return
	}
	candidates := []string{
		filepath.Join(root, "resources", strings.TrimSpace(entry.ResourceName), "resource.json"),
		filepath.Join(root, "scenarios", strings.TrimSpace(scenario), ".vrooli", "service.json"),
	}
	for _, path := range candidates {
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		var manifest struct {
			Credentials struct {
				Descriptors []credentialDescriptor `json:"descriptors"`
			} `json:"credentials"`
		}
		if json.Unmarshal(data, &manifest) != nil {
			continue
		}
		for _, descriptor := range manifest.Credentials.Descriptors {
			if !strings.EqualFold(strings.TrimSpace(descriptor.Env), strings.TrimSpace(entry.SecretKey)) || strings.TrimSpace(descriptor.LogicalID) == "" {
				continue
			}
			entry.LogicalID = strings.TrimSpace(descriptor.LogicalID)
			entry.Field = strings.TrimSpace(descriptor.Field)
			if entry.Field == "" {
				entry.Field = "value"
			}
			return
		}
	}
}

// scanSecretRow extracts a DeploymentSecretEntry from a database row.
func (s *PostgresSecretStore) scanSecretRow(rows *sql.Rows) (DeploymentSecretEntry, error) {
	var (
		secretID          string
		resourceName      string
		secretKey         string
		secretType        string
		validationPattern string
		required          bool
		description       string
		classification    string
		ownerTeam         string
		ownerContact      string
		handlingStrategy  string
		fallbackStrategy  string
		requiresUser      bool
		promptLabel       string
		promptDesc        string
		generatorJSON     []byte
		bundleJSON        []byte
		tierMapJSON       []byte
	)

	if err := rows.Scan(
		&secretID, &resourceName, &secretKey, &secretType,
		&validationPattern, &required, &description, &classification,
		&ownerTeam, &ownerContact, &handlingStrategy, &fallbackStrategy,
		&requiresUser, &promptLabel, &promptDesc,
		&generatorJSON, &bundleJSON, &tierMapJSON,
	); err != nil {
		return DeploymentSecretEntry{}, err
	}

	entry := DeploymentSecretEntry{
		ID:                secretID,
		ResourceName:      resourceName,
		SecretKey:         secretKey,
		SecretType:        secretType,
		Required:          required,
		Classification:    classification,
		Description:       description,
		ValidationPattern: validationPattern,
		OwnerTeam:         ownerTeam,
		OwnerContact:      ownerContact,
		HandlingStrategy:  handlingStrategy,
		FallbackStrategy:  fallbackStrategy,
		RequiresUserInput: requiresUser,
		GeneratorTemplate: decodeJSONMap(generatorJSON),
		BundleHints:       decodeJSONMap(bundleJSON),
		TierStrategies:    decodeStringMap(tierMapJSON),
	}

	// Apply defaults for missing strategies
	if entry.HandlingStrategy == "" {
		entry.HandlingStrategy = "unspecified"
	}

	// Set prompt metadata if provided
	if promptLabel != "" || promptDesc != "" {
		entry.Prompt = &PromptMetadata{Label: promptLabel, Description: promptDesc}
	}

	return entry, nil
}

// PersistManifest stores the generated manifest as telemetry for audit purposes.
func (s *PostgresSecretStore) PersistManifest(ctx context.Context, scenario, tier string, manifest *DeploymentManifest) error {
	payload, err := json.Marshal(manifest)
	if err != nil {
		if s.logger != nil {
			s.logger.Info("failed to marshal deployment manifest for telemetry: %v", err)
		}
		return err
	}

	_, err = s.db.ExecContext(ctx,
		`INSERT INTO deployment_manifests (scenario_name, tier, manifest) VALUES ($1, $2, $3)`,
		scenario, tier, payload,
	)
	if err != nil {
		if s.logger != nil {
			s.logger.Info("failed to persist deployment manifest telemetry: %v", err)
		}
		return err
	}
	return nil
}

// -----------------------------------------------------------------------------
// HTTPAnalyzerClient Implementation
// -----------------------------------------------------------------------------

// HTTPAnalyzerClient implements AnalyzerClient using HTTP calls to the analyzer service.
type HTTPAnalyzerClient struct {
	logger     *Logger
	httpClient HTTPDoer
	resolveURL func(context.Context) (string, error)
}

// NewHTTPAnalyzerClient creates a production AnalyzerClient using HTTP.
func NewHTTPAnalyzerClient(logger *Logger) *HTTPAnalyzerClient {
	return NewHTTPAnalyzerClientWithDeps(logger, &http.Client{}, func(ctx context.Context) (string, error) {
		return discovery.ResolveScenarioURLDefault(ctx, "scenario-dependency-analyzer")
	})
}

// NewHTTPAnalyzerClientWithDeps constructs an analyzer client with explicit
// outbound dependencies for deterministic tests and alternate transports.
func NewHTTPAnalyzerClientWithDeps(logger *Logger, httpClient HTTPDoer, resolveURL func(context.Context) (string, error)) *HTTPAnalyzerClient {
	return &HTTPAnalyzerClient{logger: logger, httpClient: httpClient, resolveURL: resolveURL}
}

// FetchDeploymentReport retrieves the analyzer report for a scenario.
// Scenario Dependency Analyzer is the sole durable owner of its reports.
func (c *HTTPAnalyzerClient) FetchDeploymentReport(ctx context.Context, scenario string) (*analyzerDeploymentReport, error) {
	if scenario == "" {
		return nil, nil
	}

	remoteReport, err := c.fetchFromService(ctx, scenario)
	if err != nil {
		if c.logger != nil {
			c.logger.Info("deployment analyzer request failed for %s: %v", scenario, err)
		}
		return nil, nil
	}

	if remoteReport == nil {
		return nil, nil
	}

	return remoteReport, nil
}

// fetchFromService makes an HTTP request to the analyzer service.
func (c *HTTPAnalyzerClient) fetchFromService(ctx context.Context, scenario string) (*analyzerDeploymentReport, error) {
	if c.httpClient == nil {
		return nil, fmt.Errorf("analyzer HTTP client is not configured")
	}
	if c.resolveURL == nil {
		return nil, fmt.Errorf("analyzer URL resolver is not configured")
	}

	baseURL, err := c.resolveURL(ctx)
	if err != nil {
		return nil, err
	}

	requestCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	url := fmt.Sprintf("%s/api/v1/scenarios/%s/deployment", baseURL, scenario)
	req, err := http.NewRequestWithContext(requestCtx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return nil, fmt.Errorf("analyzer responded with status %d: %s", resp.StatusCode, string(body))
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	var report analyzerDeploymentReport
	if err := json.Unmarshal(body, &report); err != nil {
		return nil, err
	}
	return &report, nil
}
