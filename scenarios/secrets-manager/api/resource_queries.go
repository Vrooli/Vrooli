package main

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/database"
)

func fetchResourceDetail(ctx context.Context, db *database.RoutedDB, resourceName string) (*ResourceDetail, error) {
	resourceName = strings.TrimSpace(resourceName)
	if resourceName == "" {
		return nil, fmt.Errorf("resource name is required")
	}
	if db == nil {
		return buildDetailFromConfig(resourceName)
	}
	// Seed once before the read. Empty declarations must terminate normally.
	if err := seedResourceSecretsFromManifest(ctx, db, resourceName); err != nil {
		return nil, err
	}
	detail := &ResourceDetail{ResourceName: resourceName, Secrets: []ResourceSecretDetail{}}
	if err := loadResourceHealth(ctx, db, detail); err != nil {
		return nil, err
	}
	secretRows, err := db.QueryContext(ctx, resourceValidationDetailsSQL+" ORDER BY rs.secret_key", resourceName)
	if err != nil {
		return nil, err
	}
	defer secretRows.Close()
	for secretRows.Next() {
		secret, err := scanResourceSecret(secretRows)
		if err != nil {
			return nil, err
		}
		detail.Secrets = append(detail.Secrets, *secret)
	}
	if err := secretRows.Err(); err != nil {
		return nil, err
	}
	return detail, nil
}

func loadResourceHealth(ctx context.Context, db *database.RoutedDB, detail *ResourceDetail) error {
	var (
		totalSecrets   sql.NullInt64
		missingSecrets sql.NullInt64
		validSecrets   sql.NullInt64
		lastValidation sql.NullTime
	)
	if err := db.QueryRowContext(ctx, `
		SELECT total_secrets, missing_required_secrets, valid_secrets, last_validation
		FROM secret_health_summary WHERE resource_name = $1
	`, detail.ResourceName).Scan(&totalSecrets, &missingSecrets, &validSecrets, &lastValidation); err != nil && err != sql.ErrNoRows {
		return err
	}
	if totalSecrets.Valid {
		detail.TotalSecrets = int(totalSecrets.Int64)
	}
	if missingSecrets.Valid {
		detail.MissingSecrets = int(missingSecrets.Int64)
	}
	if validSecrets.Valid {
		detail.ValidSecrets = int(validSecrets.Int64)
	}
	if lastValidation.Valid {
		detail.LastValidation = &lastValidation.Time
	}
	return nil
}

const resourceValidationDetailsSQL = `
		SELECT rs.id, rs.secret_key, rs.secret_type, COALESCE(rs.description,''),
		       COALESCE(rs.classification,'service'), rs.required,
		       COALESCE(rs.owner_team,''), COALESCE(rs.owner_contact,''),
		       COALESCE((
				SELECT validation_status FROM secret_validations
				WHERE resource_secret_id = rs.id
				ORDER BY validation_timestamp DESC LIMIT 1
			), 'unknown') AS validation_status,
		       (
				SELECT validation_timestamp FROM secret_validations
				WHERE resource_secret_id = rs.id
				ORDER BY validation_timestamp DESC LIMIT 1
			) AS validation_timestamp
		FROM resource_secrets rs
		WHERE rs.resource_name = $1`

func scanResourceSecret(row interface{ Scan(...any) error }) (*ResourceSecretDetail, error) {
	var secret ResourceSecretDetail
	err := row.Scan(&secret.ID, &secret.SecretKey, &secret.SecretType, &secret.Description, &secret.Classification, &secret.Required, &secret.OwnerTeam, &secret.OwnerContact, &secret.ValidationState, &secret.LastValidated)
	if err != nil {
		return nil, err
	}
	return &secret, nil
}

// buildDetailFromConfig constructs a ResourceDetail from canonical resource.json descriptors when no database is available.
func buildDetailFromConfig(resourceName string) (*ResourceDetail, error) {
	descriptors, err := credentialDescriptorsForResource(resourceName)
	if err != nil {
		return &ResourceDetail{ResourceName: resourceName, Secrets: []ResourceSecretDetail{}}, nil
	}

	secrets := make([]ResourceSecretDetail, 0, len(descriptors))
	for _, descriptor := range descriptors {
		key := strings.TrimSpace(descriptor.Env)
		if key == "" {
			continue
		}
		secret := ResourceSecretDetail{
			ID:             descriptor.LogicalID + ":" + descriptor.Field,
			SecretKey:      key,
			SecretType:     ClassifySecretType(key),
			Description:    strings.TrimSpace(descriptor.Description),
			Classification: "service",
			Required:       descriptor.Required,
			ValidationState: func() string {
				if descriptor.Required {
					return "missing"
				}
				return "unknown"
			}(),
		}
		secrets = append(secrets, secret)
	}

	return &ResourceDetail{
		ResourceName:   resourceName,
		Secrets:        secrets,
		TotalSecrets:   len(secrets),
		MissingSecrets: countMissingRequired(secrets),
		ValidSecrets:   0,
	}, nil
}

// seedResourceSecretsFromManifest persists resource.json credential declarations when none exist.
func seedResourceSecretsFromManifest(ctx context.Context, db *database.RoutedDB, resourceName string) error {
	if db == nil {
		return nil
	}

	var existing int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM resource_secrets WHERE resource_name = $1`, resourceName).Scan(&existing); err != nil {
		return err
	}
	if existing > 0 {
		return nil
	}

	descriptors, err := credentialDescriptorsForResource(resourceName)
	if err != nil {
		return err
	}

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	stmt, err := tx.PrepareContext(ctx, `
		INSERT INTO resource_secrets (
			id, resource_name, secret_key, secret_type, required, description, classification, created_at, updated_at
		) VALUES ($1,$2,$3,$4,$5,$6,$7,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP)
		ON CONFLICT (resource_name, secret_key) DO UPDATE SET
			secret_type = EXCLUDED.secret_type,
			required = EXCLUDED.required,
			description = EXCLUDED.description,
			classification = EXCLUDED.classification,
			updated_at = CURRENT_TIMESTAMP
	`)
	if err != nil {
		return err
	}
	defer stmt.Close()

	for _, descriptor := range descriptors {
		key := strings.TrimSpace(descriptor.Env)
		if key == "" {
			continue
		}

		if _, err := stmt.ExecContext(
			ctx,
			uuid.NewString(),
			resourceName,
			key,
			ClassifySecretType(key),
			descriptor.Required,
			strings.TrimSpace(descriptor.Description),
			"service",
		); err != nil {
			return err
		}
	}

	return tx.Commit()
}

func countMissingRequired(secrets []ResourceSecretDetail) int {
	count := 0
	for _, s := range secrets {
		if s.Required {
			count++
		}
	}
	return count
}

func fetchSingleSecretDetail(ctx context.Context, db *database.RoutedDB, resourceName, secretKey string) (*ResourceSecretDetail, error) {
	if db == nil {
		return nil, fmt.Errorf("database not initialized")
	}
	row := db.QueryRowContext(ctx, resourceValidationDetailsSQL+" AND rs.secret_key = $2", resourceName, secretKey)
	return scanResourceSecret(row)
}

func getResourceSecretID(ctx context.Context, db *database.RoutedDB, resourceName, secretKey string) (string, error) {
	if db == nil {
		return "", fmt.Errorf("database not initialized")
	}
	var id string
	if err := db.QueryRowContext(ctx, `SELECT id FROM resource_secrets WHERE resource_name = $1 AND secret_key = $2`, resourceName, secretKey).Scan(&id); err != nil {
		return "", err
	}
	return id, nil
}
